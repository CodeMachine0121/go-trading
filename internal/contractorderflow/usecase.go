package contractorderflow

import (
	"context"
	"errors"
	"fmt"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
)

// contractOrderFlowConcurrentDays is how many days one run gathers at once; the proxy separately limits archive downloads across all runs.
const contractOrderFlowConcurrentDays = 4

// ContractOrderFlowUseCase attaches order flow footprints to contract bars when the script declared a price step: it works out which days are needed, gathers them within the time allowed and has the reach merge them into bars. Nothing is stored.
type ContractOrderFlowUseCase struct {
	dayGatherer *contractOrderFlowDayGatherer
	now         func() time.Time
}

func NewContractOrderFlowUseCase(
	contractTradeHistoryProxy IContractTradeHistoryProxy,
	now func() time.Time,
	memory *ContractOrderFlowMemory,
) *ContractOrderFlowUseCase {
	return &ContractOrderFlowUseCase{
		dayGatherer: &contractOrderFlowDayGatherer{
			contractTradeHistoryProxy: contractTradeHistoryProxy, now: now, memory: memory},
		now: now,
	}
}

// AttachFootprints returns the bars unchanged when the reach needs no order flow; otherwise every bar carries its footprint. A positive preparation allowance bounds the gathering: running out is ErrContractOrderFlowNotReady, and what was gathered is kept for next time.
func (contractOrderFlowUseCase *ContractOrderFlowUseCase) AttachFootprints(
	executionContext context.Context,
	reach OrderFlowReachDomain,
	bars []contractkcandle.ContractKCandleVo,
	preparationAllowance time.Duration,
) ([]contractkcandle.ContractKCandleVo, error) {
	if reach.NeedsNothing() {
		return bars, nil
	}

	gatheringContext := executionContext
	if preparationAllowance > 0 {
		boundedContext, stopGathering := context.WithTimeout(executionContext, preparationAllowance)
		defer stopGathering()
		gatheringContext = boundedContext
	}

	// The last bar's final trades may not have reached the live venue yet; reading before they settle would remember its minute as whole without them. Waited once, before any day's lock is held, so nobody queues behind a sleep.
	settleError := error(nil)
	if settledAt := reach.LiveSettledAt(); contractOrderFlowUseCase.now().Before(settledAt) {
		select {
		case <-time.After(settledAt.Sub(contractOrderFlowUseCase.now())):
		case <-gatheringContext.Done():
			settleError = gatheringContext.Err()
		}
	}

	reachedDays := reach.Days()
	days := make([]ContractOrderFlowDayDomain, len(reachedDays))
	gathering, groupContext := errgroup.WithContext(gatheringContext)
	gathering.SetLimit(contractOrderFlowConcurrentDays)
	if settleError == nil {
		for dayIndex, dayStart := range reachedDays {
			gathering.Go(func() error {
				day, gatherError := contractOrderFlowUseCase.dayGatherer.gather(groupContext, reach, dayStart)
				days[dayIndex] = day

				return gatherError
			})
		}
	}

	gatherError := gathering.Wait()
	if settleError != nil {
		gatherError = settleError
	}
	if gatherError != nil {
		// Judged by whose time ran out, never by the error's own kind: a venue connection timing out also reads as a deadline, and that is the venue failing, not the allowance.
		switch {
		// The caller's own deadline or cancellation is the caller's to report, e.g. a replay out of time.
		case executionContext.Err() != nil:
			return nil, executionContext.Err()
		case gatheringContext.Err() != nil:
			return nil, fmt.Errorf("%w：%s 內沒能備齊", ErrContractOrderFlowNotReady, preparationAllowance)
		case errors.Is(gatherError, ErrContractOrderFlowUnavailable):
			return nil, gatherError
		default:
			return nil, fmt.Errorf("%w：%w", ErrContractOrderFlowUnavailable, gatherError)
		}
	}

	return reach.Footprinting(bars, days)
}
