package contractorderflow

import (
	"context"
	"fmt"
	"time"
)

// contractOrderFlowDayGatherer gets one day's trades from memory, the day's archive or the live venue, and remembers
// what it got. Which source a day comes from is the day's own rule (ReadsFromArchive, ArchiveMayStillBeComing).
type contractOrderFlowDayGatherer struct {
	contractTradeHistoryProxy IContractTradeHistoryProxy
	now                       func() time.Time
	memory                    *ContractOrderFlowMemory
}

// gather holds the day's gathering lock from the recall that finds it missing to the keep that fills it, so two runs never fetch the same day at once. The day's clock is read after the lock is won, so a long wait never leaves it stale.
func (dayGatherer *contractOrderFlowDayGatherer) gather(
	executionContext context.Context, reach OrderFlowReachDomain, dayStart time.Time,
) (ContractOrderFlowDayDomain, error) {
	symbol := reach.Symbol()
	priceStep := reach.PriceStep()

	releaseGathering, waitError := dayGatherer.memory.Gathering(executionContext, symbol, dayStart, priceStep)
	if waitError != nil {
		return ContractOrderFlowDayDomain{}, waitError
	}
	defer releaseGathering()

	day, isRemembered := dayGatherer.memory.Recall(symbol, dayStart, priceStep)
	if !isRemembered {
		day = NewContractOrderFlowDayDomain(priceStep, dayStart)
	}
	neededUntil := day.NeededUntil(reach.End())
	if day.Covers(neededUntil) {
		return day, nil
	}

	now := dayGatherer.now()
	if day.ReadsFromArchive(now) {
		ledger := NewOrderFlowMinuteLedgerDomain(priceStep)
		isPublished, archiveError := dayGatherer.contractTradeHistoryProxy.VisitDailyTrades(
			executionContext, symbol, dayStart, ledger.Record)
		if archiveError != nil {
			return ContractOrderFlowDayDomain{}, archiveError
		}
		if isPublished {
			day = day.Extending(ledger, dayStart.AddDate(0, 0, 1))
			dayGatherer.memory.Keep(symbol, day)

			return day, nil
		}
		if !day.ArchiveMayStillBeComing(now) {
			return ContractOrderFlowDayDomain{}, fmt.Errorf(
				"%w：%s 的 %s 歷史檔不存在", ErrContractOrderFlowUnavailable,
				symbol, dayStart.Format(time.DateOnly))
		}
	}

	from := day.CoveredUntil()
	ledger := NewOrderFlowMinuteLedgerDomain(priceStep)
	liveError := dayGatherer.contractTradeHistoryProxy.VisitTradesBetween(
		executionContext, symbol, from, neededUntil, ledger.Record)
	if liveError != nil {
		// Whole minutes read before the interruption are kept, so the next attempt only asks for the rest.
		dayGatherer.memory.Keep(symbol, day.Extending(ledger, ledger.CompleteUntil(from)))

		return ContractOrderFlowDayDomain{}, liveError
	}

	day = day.Extending(ledger, neededUntil)
	dayGatherer.memory.Keep(symbol, day)

	return day, nil
}
