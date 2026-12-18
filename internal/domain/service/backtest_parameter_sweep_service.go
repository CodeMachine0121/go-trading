package service

import (
	"context"
	"fmt"
	"strings"

	domaininterface "github.com/CodeMachine0121/go-trading/internal/domain/interface"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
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

// ValidateSweep judges the axes, then every value of every axis by the rules a single replay of its kind is judged by, naming the first value refused, and last the cell count.
func (sweepService *BacktestParameterSweepService) ValidateSweep(
	executionContext context.Context, kind string, request dto.BacktestRunRequestDto, sweepDto dto.ParameterSweepDto,
) error {
	runKind := vo.NewBacktestRunKindVo(kind)
	sweepDomain, sweepError := domains.NewParameterSweepDomain(runKind, request, sweepDto, sweepService.maximumCellCount)
	if sweepError != nil {
		return sweepError
	}

	// The description lists the axes in the order the requests vary them, which is how a refusal finds its axis and value.
	refusedValues := []string{}
	for _, axis := range sweepDomain.ToDescriptionDto().Axes {
		for _, value := range axis.Values {
			refusedValues = append(refusedValues, fmt.Sprintf("%s 的 %s", axis.Label, value.String()))
		}
	}

	for requestIndex, axisValueRequest := range sweepDomain.AxisValueRequests() {
		validationError := error(nil)
		switch runKind {
		case vo.BacktestRunSpotScript:
			validationError = sweepService.backtestService.ValidateBacktest(*axisValueRequest.SpotScript)
		case vo.BacktestRunSpotTradingStrategy:
			validationError = sweepService.backtestService.ValidateTradingStrategyBacktest(
				*axisValueRequest.SpotTradingStrategy)
		case vo.BacktestRunContractScript:
			validationError = sweepService.contractBacktestService.ValidateContractBacktest(
				executionContext, *axisValueRequest.ContractScript)
		case vo.BacktestRunContractTradingStrategy:
			validationError = sweepService.contractBacktestService.ValidateContractTradingStrategyBacktest(
				executionContext, *axisValueRequest.ContractTradingStrategy)
		}
		if validationError != nil {
			return fmt.Errorf("%w: %s 不合法——%w", domains.ErrParameterSweepInvalid,
				refusedValues[requestIndex], validationError)
		}
	}

	return sweepDomain.RequireWithin(sweepService.maximumCellCount)
}

// RunSweep replays the cells one after another, each exactly as a single replay of that request would run; a failing cell is recorded and the rest still run, while a cancel or the sweep's own allowance running out ends it with no matrix.
func (sweepService *BacktestParameterSweepService) RunSweep(
	executionContext context.Context, requestDto dto.ParameterSweepRequestDto, progress domaininterface.IReplayProgressSink,
) (dto.ParameterSweepResultDto, error) {
	allowance := domains.NewReplayAllowanceDomain(requestDto.TimeAllowance)
	sweepContext, stopSweeping := allowance.Bound(executionContext)
	defer stopSweeping()

	runKind := vo.NewBacktestRunKindVo(requestDto.Kind)
	// A sweep is judged against the cell cap when submitted; one already queued runs even if the cap is lowered meanwhile.
	sweepDomain, sweepError := domains.NewParameterSweepDomain(runKind, requestDto.Request, requestDto.Sweep, 0)
	if sweepError != nil {
		return dto.ParameterSweepResultDto{}, sweepError
	}

	cells := sweepDomain.Cells()
	cellDtos := make([]dto.ParameterSweepCellDto, 0, len(cells))
	for cellIndex, values := range cells {
		cellRequest := sweepDomain.CellRequest(values)
		cellProgress := newSweepProgressSink(progress, cellIndex, len(cells))
		cellDto, cellError := dto.ParameterSweepCellDto{}, error(nil)

		// Each cell is bounded only by the sweep, so the sweep holds the one allowance.
		switch runKind {
		case vo.BacktestRunSpotScript:
			cellReplayRequest := *cellRequest.SpotScript
			cellReplayRequest.TimeAllowance = 0
			resultDto, replayError := sweepService.backtestService.RunBacktest(sweepContext, cellReplayRequest, cellProgress)
			cellDto, cellError = resultDto.ToParameterSweepCellDto(values), replayError
		case vo.BacktestRunSpotTradingStrategy:
			cellReplayRequest := *cellRequest.SpotTradingStrategy
			cellReplayRequest.TimeAllowance = 0
			resultDto, replayError := sweepService.backtestService.RunTradingStrategyBacktest(
				sweepContext, cellReplayRequest, cellProgress)
			cellDto, cellError = resultDto.ToParameterSweepCellDto(values), replayError
		case vo.BacktestRunContractScript:
			cellReplayRequest := *cellRequest.ContractScript
			cellReplayRequest.TimeAllowance = 0
			resultDto, replayError := sweepService.contractBacktestService.RunContractBacktest(
				sweepContext, cellReplayRequest, cellProgress)
			cellDto, cellError = resultDto.ToParameterSweepCellDto(values), replayError
		case vo.BacktestRunContractTradingStrategy:
			cellReplayRequest := *cellRequest.ContractTradingStrategy
			cellReplayRequest.TimeAllowance = 0
			resultDto, replayError := sweepService.contractBacktestService.RunContractTradingStrategyBacktest(
				sweepContext, cellReplayRequest, cellProgress)
			cellDto, cellError = resultDto.ToParameterSweepCellDto(values), replayError
		}

		if cellError != nil {
			if sweepContext.Err() != nil {
				return dto.ParameterSweepResultDto{}, allowance.RefusalFor(sweepContext, context.Cause(sweepContext))
			}
			cellDto = dto.ParameterSweepCellDto{
				Values: values, FailureReason: strings.TrimSpace(cellError.Error()),
			}
		}
		cellDtos = append(cellDtos, cellDto)
	}

	return sweepDomain.ToResultDto(cellDtos), nil
}
