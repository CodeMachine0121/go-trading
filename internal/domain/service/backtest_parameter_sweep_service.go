package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
)

// BacktestParameterSweepService replays one request once per combination of one or two varied numbers; it knows nothing of backtest runs, so any caller can sweep any stretch.
type BacktestParameterSweepService struct {
	backtestService         *BacktestService
	contractBacktestService *ContractBacktestService
	maximumCellCount        int
}

func NewBacktestParameterSweepService(
	backtestService *BacktestService,
	contractBacktestService *ContractBacktestService,
	maximumCellCount int,
) *BacktestParameterSweepService {
	return &BacktestParameterSweepService{
		backtestService:         backtestService,
		contractBacktestService: contractBacktestService,
		maximumCellCount:        maximumCellCount,
	}
}

// ValidateSweep judges the axes, then every value of every axis by the rules a single replay of its kind is judged by, naming the first value refused, then the cell count, and last every whole cell, naming the first combination refused. Every request it judges is a cell that will run: a value is judged beside the other axis' first value, never beside the number the swept field was submitted with, so nothing that never runs can refuse a sweep. Contract venue rules are read once for the whole sweep; a failure to read them, or any other failure that is not a refusal, comes back unchanged.
func (sweepService *BacktestParameterSweepService) ValidateSweep(
	executionContext context.Context, kind string, request backtest.BacktestRunRequestDto, sweepDto backtest.ParameterSweepDto,
) error {
	runKind := backtest.NewBacktestRunKindVo(kind)
	sweepDomain, sweepError := domains.NewParameterSweepDomain(runKind, request, sweepDto, sweepService.maximumCellCount)
	if sweepError != nil {
		return sweepError
	}

	// The description lists the axes in the order the cells vary them, which is how a refusal finds its axis and value.
	axes := sweepDomain.ToDescriptionDto().Axes
	axisValueCells := sweepDomain.AxisValueCells()
	judgedRequests := make([]backtest.BacktestRunRequestDto, 0, len(axisValueCells))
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

	refusedIndex, validationError := -1, error(nil)
	switch runKind {
	case backtest.BacktestRunSpotScript:
		for requestIndex, judgedRequest := range judgedRequests {
			if refusal := sweepService.backtestService.ValidateBacktest(*judgedRequest.SpotScript); refusal != nil {
				refusedIndex, validationError = requestIndex, refusal
				break
			}
		}
	case backtest.BacktestRunSpotTradingStrategy:
		for requestIndex, judgedRequest := range judgedRequests {
			if refusal := sweepService.backtestService.ValidateTradingStrategyBacktest(
				*judgedRequest.SpotTradingStrategy); refusal != nil {
				refusedIndex, validationError = requestIndex, refusal
				break
			}
		}
	case backtest.BacktestRunContractScript:
		contractRequests := make([]backtest.ContractBacktestRequestDto, 0, len(judgedRequests))
		for _, judgedRequest := range judgedRequests {
			contractRequests = append(contractRequests, *judgedRequest.ContractScript)
		}
		refusedIndex, validationError = sweepService.contractBacktestService.ValidateContractBacktests(
			executionContext, request.ContractScript.Symbol, contractRequests)
	case backtest.BacktestRunContractTradingStrategy:
		contractRequests := make([]backtest.ContractTradingStrategyBacktestRequestDto, 0, len(judgedRequests))
		for _, judgedRequest := range judgedRequests {
			contractRequests = append(contractRequests, *judgedRequest.ContractTradingStrategy)
		}
		refusedIndex, validationError = sweepService.contractBacktestService.ValidateContractTradingStrategyBacktests(
			executionContext, request.ContractTradingStrategy.Symbol, contractRequests)
	}
	if validationError != nil {
		if refusedIndex < 0 || !errors.Is(validationError, domains.ErrBacktestValidation) {
			return validationError
		}
		return fmt.Errorf("%w: %s——%w", domains.ErrParameterSweepInvalid, refusals[refusedIndex], validationError)
	}

	return cellCountError
}

// RunSweep replays the cells one after another, each exactly as a single replay of that request would run; a failing cell is recorded and the rest still run, while a cancel or the sweep's own allowance running out ends it with no matrix. It checks no cell cap and judges no value: callers run only a sweep ValidateSweep accepted when it was submitted.
func (sweepService *BacktestParameterSweepService) RunSweep(
	executionContext context.Context, requestDto backtest.ParameterSweepRequestDto, progress indicator.IReplayProgressSink,
) (backtest.ParameterSweepResultDto, error) {
	allowance := domains.NewReplayAllowanceDomain(requestDto.TimeAllowance)
	sweepContext, stopSweeping := allowance.Bound(executionContext)
	defer stopSweeping()

	runKind := backtest.NewBacktestRunKindVo(requestDto.Kind)
	// A sweep is judged against the cell cap when submitted; one already queued runs even if the cap is lowered meanwhile.
	sweepDomain, sweepError := domains.NewParameterSweepDomain(runKind, requestDto.Request, requestDto.Sweep, 0)
	if sweepError != nil {
		return backtest.ParameterSweepResultDto{}, sweepError
	}

	cells := sweepDomain.Cells()
	cellDtos := make([]backtest.ParameterSweepCellDto, 0, len(cells))
	for cellIndex, values := range cells {
		cellRequest := sweepDomain.CellRequest(values)
		cellProgress := newSweepProgressSink(progress, cellIndex, len(cells))
		cellDto, cellError := backtest.ParameterSweepCellDto{}, error(nil)

		// Each cell is bounded only by the sweep, so the sweep holds the one allowance.
		switch runKind {
		case backtest.BacktestRunSpotScript:
			cellReplayRequest := *cellRequest.SpotScript
			cellReplayRequest.TimeAllowance = 0
			resultDto, replayError := sweepService.backtestService.RunBacktest(sweepContext, cellReplayRequest, cellProgress)
			cellDto, cellError = resultDto.ToParameterSweepCellDto(values), replayError
		case backtest.BacktestRunSpotTradingStrategy:
			cellReplayRequest := *cellRequest.SpotTradingStrategy
			cellReplayRequest.TimeAllowance = 0
			resultDto, replayError := sweepService.backtestService.RunTradingStrategyBacktest(
				sweepContext, cellReplayRequest, cellProgress)
			cellDto, cellError = resultDto.ToParameterSweepCellDto(values), replayError
		case backtest.BacktestRunContractScript:
			cellReplayRequest := *cellRequest.ContractScript
			cellReplayRequest.TimeAllowance = 0
			resultDto, replayError := sweepService.contractBacktestService.RunContractBacktest(
				sweepContext, cellReplayRequest, cellProgress)
			cellDto, cellError = resultDto.ToParameterSweepCellDto(values), replayError
		case backtest.BacktestRunContractTradingStrategy:
			cellReplayRequest := *cellRequest.ContractTradingStrategy
			cellReplayRequest.TimeAllowance = 0
			resultDto, replayError := sweepService.contractBacktestService.RunContractTradingStrategyBacktest(
				sweepContext, cellReplayRequest, cellProgress)
			cellDto, cellError = resultDto.ToParameterSweepCellDto(values), replayError
		}

		if cellError != nil {
			if sweepContext.Err() != nil {
				return backtest.ParameterSweepResultDto{}, allowance.RefusalFor(sweepContext, context.Cause(sweepContext))
			}
			cellDto = backtest.ParameterSweepCellDto{
				Values: values, FailureReason: strings.TrimSpace(cellError.Error()),
			}
		}
		cellDtos = append(cellDtos, cellDto)
	}

	return sweepDomain.ToResultDto(cellDtos), nil
}
