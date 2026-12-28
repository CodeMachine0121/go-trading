package backtest

import (
	"context"
	"errors"
	"strings"

	"github.com/CodeMachine0121/go-trading/internal/indicator"
)

// BacktestParameterSweepUseCase replays one request once per combination of one or two varied numbers; it knows nothing of backtest runs, so any caller can sweep any stretch.
type BacktestParameterSweepUseCase struct {
	replay           anyKindReplay
	maximumCellCount int
}

func NewBacktestParameterSweepUseCase(
	backtestUseCase *BacktestUseCase,
	contractBacktestUseCase *ContractBacktestUseCase,
	maximumCellCount int,
) *BacktestParameterSweepUseCase {
	return &BacktestParameterSweepUseCase{
		replay:           newAnyKindReplay(backtestUseCase, contractBacktestUseCase),
		maximumCellCount: maximumCellCount,
	}
}

// ValidateSweep judges the axes, then every value of every axis by the rules a single replay of its kind is judged by, naming the first value refused, then the cell count, and last every whole cell, naming the first combination refused. Every request it judges is a cell that will run: a value is judged beside the other axis' first value, never beside the number the swept field was submitted with, so nothing that never runs can refuse a sweep. Contract venue rules are read once for the whole sweep; a failure to read them, or any other failure that is not a refusal, comes back unchanged.
func (sweepUseCase *BacktestParameterSweepUseCase) ValidateSweep(
	executionContext context.Context, kind string, request BacktestRunRequestDto, sweepDto ParameterSweepDto,
) error {
	runKind := NewBacktestRunKindVo(kind)
	sweepDomain, sweepError := NewParameterSweepDomain(runKind, request, sweepDto, sweepUseCase.maximumCellCount)
	if sweepError != nil {
		return sweepError
	}

	trials := sweepDomain.AxisValueTrials()
	// The combinations are listed only once they fit the cap.
	cellCountError := sweepDomain.CheckCellCount(sweepUseCase.maximumCellCount)
	if cellCountError == nil {
		trials = append(trials, sweepDomain.CombinationTrials()...)
	}
	judgedRequests := make([]BacktestRunRequestDto, 0, len(trials))
	for _, trial := range trials {
		judgedRequests = append(judgedRequests, trial.Request())
	}

	refusedIndex, validationError := sweepUseCase.replay.ValidateAll(executionContext, runKind, judgedRequests)
	if validationError != nil {
		if refusedIndex < 0 || !errors.Is(validationError, ErrBacktestValidation) {
			return validationError
		}

		return trials[refusedIndex].RefusedFor(validationError)
	}

	return cellCountError
}

// RunSweep replays the cells one after another, each exactly as a single replay of that request would run; a failing cell is recorded and the rest still run, while a cancel or the sweep's own allowance running out ends it with no matrix. It checks no cell cap and judges no value: callers run only a sweep ValidateSweep accepted when it was submitted.
func (sweepUseCase *BacktestParameterSweepUseCase) RunSweep(
	executionContext context.Context, requestDto ParameterSweepRequestDto, progress indicator.IReplayProgressSink,
) (ParameterSweepResultDto, error) {
	allowance := NewReplayAllowanceDomain(requestDto.TimeAllowance)
	sweepContext, stopSweeping := allowance.Bound(executionContext)
	defer stopSweeping()

	runKind := NewBacktestRunKindVo(requestDto.Kind)
	// A sweep is judged against the cell cap when submitted; one already queued runs even if the cap is lowered meanwhile.
	sweepDomain, sweepError := NewParameterSweepDomain(runKind, requestDto.Request, requestDto.Sweep, 0)
	if sweepError != nil {
		return ParameterSweepResultDto{}, sweepError
	}

	cells := sweepDomain.Cells()
	cellDtos := make([]ParameterSweepCellDto, 0, len(cells))
	for cellIndex, values := range cells {
		// Each cell is bounded only by the sweep, so the sweep holds the one allowance.
		resultDto, replayError := sweepUseCase.replay.Replay(sweepContext, runKind, sweepDomain.CellRequest(values), 0,
			newSweepProgressSink(progress, cellIndex, len(cells)))
		if replayError != nil {
			if sweepContext.Err() != nil {
				return ParameterSweepResultDto{}, allowance.RefusalFor(sweepContext, context.Cause(sweepContext))
			}
			cellDtos = append(cellDtos, ParameterSweepCellDto{
				Values: values, FailureReason: strings.TrimSpace(replayError.Error()),
			})

			continue
		}
		cellDtos = append(cellDtos, resultDto.ToParameterSweepCellDto(values))
	}

	return sweepDomain.ToResultDto(cellDtos), nil
}
