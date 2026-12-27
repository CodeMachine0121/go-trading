package backtest

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/CodeMachine0121/go-trading/internal/indicator"
)

// BacktestParameterSweepService replays one request once per combination of one or two varied numbers; it knows nothing of backtest runs, so any caller can sweep any stretch.
type BacktestParameterSweepService struct {
	replay           anyKindReplay
	maximumCellCount int
}

func NewBacktestParameterSweepService(
	backtestService *BacktestService,
	contractBacktestService *ContractBacktestService,
	maximumCellCount int,
) *BacktestParameterSweepService {
	return &BacktestParameterSweepService{
		replay:           newAnyKindReplay(backtestService, contractBacktestService),
		maximumCellCount: maximumCellCount,
	}
}

// ValidateSweep judges the axes, then every value of every axis by the rules a single replay of its kind is judged by, naming the first value refused, then the cell count, and last every whole cell, naming the first combination refused. Every request it judges is a cell that will run: a value is judged beside the other axis' first value, never beside the number the swept field was submitted with, so nothing that never runs can refuse a sweep. Contract venue rules are read once for the whole sweep; a failure to read them, or any other failure that is not a refusal, comes back unchanged.
func (sweepService *BacktestParameterSweepService) ValidateSweep(
	executionContext context.Context, kind string, request BacktestRunRequestDto, sweepDto ParameterSweepDto,
) error {
	runKind := NewBacktestRunKindVo(kind)
	sweepDomain, sweepError := NewParameterSweepDomain(runKind, request, sweepDto, sweepService.maximumCellCount)
	if sweepError != nil {
		return sweepError
	}

	// The description lists the axes in the order the cells vary them, which is how a refusal finds its axis and value.
	axes := sweepDomain.ToDescriptionDto().Axes
	axisValueCells := sweepDomain.AxisValueCells()
	judgedRequests := make([]BacktestRunRequestDto, 0, len(axisValueCells))
	refusals := make([]string, 0, len(axisValueCells))
	for axisIndex, axis := range axes {
		for _, value := range axis.Values {
			values := axisValueCells[len(judgedRequests)]
			judgedRequests = append(judgedRequests, sweepDomain.CellRequest(values))
			refusal := fmt.Sprintf("%s 的 %s 不合法", axis.Label, value.String())
			// With two axes a value is judged in a real cell, and the refusal names the value it sat beside.
			for partnerIndex, partner := range axes {
				if partnerIndex != axisIndex {
					refusal += fmt.Sprintf("（搭配 %s %s）", partner.Label, values[partnerIndex].String())
				}
			}
			refusals = append(refusals, refusal)
		}
	}
	// A single axis' cells are exactly its values, so only two axes have combinations left to judge, and only once they fit the cap.
	cellCountError := sweepDomain.RequireWithin(sweepService.maximumCellCount)
	if cellCountError == nil && len(axes) > 1 {
		for _, values := range sweepDomain.Cells() {
			combination := make([]string, 0, len(values))
			for axisIndex, value := range values {
				combination = append(combination, fmt.Sprintf("%s %s", axes[axisIndex].Label, value.String()))
			}
			judgedRequests = append(judgedRequests, sweepDomain.CellRequest(values))
			refusals = append(refusals, strings.Join(combination, " × ")+" 這一格 不合法")
		}
	}

	refusedIndex, validationError := sweepService.replay.ValidateAll(executionContext, runKind, judgedRequests)
	if validationError != nil {
		if refusedIndex < 0 || !errors.Is(validationError, ErrBacktestValidation) {
			return validationError
		}
		return fmt.Errorf("%w: %s——%w", ErrParameterSweepInvalid, refusals[refusedIndex], validationError)
	}

	return cellCountError
}

// RunSweep replays the cells one after another, each exactly as a single replay of that request would run; a failing cell is recorded and the rest still run, while a cancel or the sweep's own allowance running out ends it with no matrix. It checks no cell cap and judges no value: callers run only a sweep ValidateSweep accepted when it was submitted.
func (sweepService *BacktestParameterSweepService) RunSweep(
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
		resultDto, replayError := sweepService.replay.Replay(sweepContext, runKind, sweepDomain.CellRequest(values), 0,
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
