package backtest

import (
	"context"
	"errors"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/indicator"
)

// anyKindReplay judges and replays a request by the kind of its run, so a run and a sweep need not tell the four kinds apart.
type anyKindReplay struct {
	backtestService         *BacktestService
	contractBacktestService *ContractBacktestService
}

func newAnyKindReplay(
	backtestService *BacktestService, contractBacktestService *ContractBacktestService,
) anyKindReplay {
	return anyKindReplay{backtestService: backtestService, contractBacktestService: contractBacktestService}
}

// ValidateAll judges one or more requests that differ only in their numbers, so a contract's venue rules are read once for all of them; it answers the index of the first request refused, or -1 when none was or the rules themselves cannot be read.
func (anyKindReplay anyKindReplay) ValidateAll(
	executionContext context.Context, kind BacktestRunKindVo, requests []BacktestRunRequestDto,
) (int, error) {
	switch kind {
	case BacktestRunSpotScript:
		for requestIndex, request := range requests {
			if refusal := anyKindReplay.backtestService.ValidateBacktest(*request.SpotScript); refusal != nil {
				return requestIndex, refusal
			}
		}
	case BacktestRunSpotTradingStrategy:
		for requestIndex, request := range requests {
			if refusal := anyKindReplay.backtestService.ValidateTradingStrategyBacktest(
				*request.SpotTradingStrategy); refusal != nil {
				return requestIndex, refusal
			}
		}
	case BacktestRunContractScript:
		contractRequests := make([]ContractBacktestRequestDto, 0, len(requests))
		for _, request := range requests {
			contractRequests = append(contractRequests, *request.ContractScript)
		}

		return anyKindReplay.contractBacktestService.ValidateContractBacktests(
			executionContext, contractRequests[0].Symbol, contractRequests)
	case BacktestRunContractTradingStrategy:
		contractRequests := make([]ContractTradingStrategyBacktestRequestDto, 0, len(requests))
		for _, request := range requests {
			contractRequests = append(contractRequests, *request.ContractTradingStrategy)
		}

		return anyKindReplay.contractBacktestService.ValidateContractTradingStrategyBacktests(
			executionContext, contractRequests[0].Symbol, contractRequests)
	}

	return -1, nil
}

// Replay answers the one report of the request's kind; a time allowance of zero leaves only the context to bound it.
func (anyKindReplay anyKindReplay) Replay(
	executionContext context.Context,
	kind BacktestRunKindVo,
	request BacktestRunRequestDto,
	timeAllowance time.Duration,
	progress indicator.IReplayProgressSink,
) (BacktestRunResultDto, error) {
	switch kind {
	case BacktestRunSpotScript:
		requestDto := *request.SpotScript
		requestDto.TimeAllowance = timeAllowance
		resultDto, replayError := anyKindReplay.backtestService.RunBacktest(executionContext, requestDto, progress)

		return BacktestRunResultDto{Spot: &resultDto}, replayError
	case BacktestRunSpotTradingStrategy:
		requestDto := *request.SpotTradingStrategy
		requestDto.TimeAllowance = timeAllowance
		resultDto, replayError := anyKindReplay.backtestService.RunTradingStrategyBacktest(
			executionContext, requestDto, progress)

		return BacktestRunResultDto{Spot: &resultDto}, replayError
	case BacktestRunContractScript:
		requestDto := *request.ContractScript
		requestDto.TimeAllowance = timeAllowance
		resultDto, replayError := anyKindReplay.contractBacktestService.RunContractBacktest(
			executionContext, requestDto, progress)

		return BacktestRunResultDto{Contract: &resultDto}, replayError
	case BacktestRunContractTradingStrategy:
		requestDto := *request.ContractTradingStrategy
		requestDto.TimeAllowance = timeAllowance
		resultDto, replayError := anyKindReplay.contractBacktestService.RunContractTradingStrategyBacktest(
			executionContext, requestDto, progress)

		return BacktestRunResultDto{Contract: &resultDto}, replayError
	default:
		return BacktestRunResultDto{}, errors.New("認不得的回測種類，這筆沒有跑")
	}
}
