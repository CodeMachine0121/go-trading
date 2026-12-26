package service

import (
	"context"

	domaininterface "github.com/CodeMachine0121/go-trading/internal/domain/interface"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
)

// BacktestWalkForwardValidationService rolls a sweep through windows: each window sweeps its tuning stretch, chooses a cell, and replays only that cell over its validation stretch. Every replay goes through the sweep; this service only cuts, chooses and adds up.
type BacktestWalkForwardValidationService struct {
	parameterSweepService *BacktestParameterSweepService
	clockProxy            domaininterface.IClockProxy
	// maximumTrialCount is the sweep's own cell cap, so a walk-forward validation is never heavier than one full sweep.
	maximumTrialCount int
}

func NewBacktestWalkForwardValidationService(
	parameterSweepService *BacktestParameterSweepService,
	clockProxy domaininterface.IClockProxy,
	maximumTrialCount int,
) *BacktestWalkForwardValidationService {
	return &BacktestWalkForwardValidationService{
		parameterSweepService: parameterSweepService,
		clockProxy:            clockProxy,
		maximumTrialCount:     maximumTrialCount,
	}
}

// ValidateWalkForwardValidation judges the walk-forward validation the request carries, after its sweep has been judged: the two lengths, the selection metric, no validation start, at least one window, the window cap and the trial cap.
func (walkForwardService *BacktestWalkForwardValidationService) ValidateWalkForwardValidation(
	kind string, request dto.BacktestRunRequestDto,
) error {
	runKind := vo.NewBacktestRunKindVo(kind)
	cellCount := 0
	if request.ParameterSweep != nil {
		sweepDomain, sweepError := domains.NewParameterSweepDomain(runKind, request, *request.ParameterSweep, 0)
		if sweepError != nil {
			return sweepError
		}
		cellCount = sweepDomain.CellCount()
	}
	_, walkForwardError := domains.NewWalkForwardValidationDomain(
		runKind, request, cellCount, walkForwardService.maximumTrialCount, walkForwardService.clockProxy.Now())

	return walkForwardError
}

// RunWalkForwardValidation runs the windows one after another and reports one step of progress per finished window. A window whose tuning stretch has nothing to choose skips its validation stretch; a failing validation replay is recorded on its window. A cancel or the allowance running out ends it with no result.
func (walkForwardService *BacktestWalkForwardValidationService) RunWalkForwardValidation(
	executionContext context.Context,
	requestDto dto.WalkForwardValidationRequestDto,
	progress indicator.IReplayProgressSink,
) (dto.WalkForwardValidationResultDto, error) {
	allowance := domains.NewReplayAllowanceDomain(requestDto.TimeAllowance)
	walkForwardContext, stopValidating := allowance.Bound(executionContext)
	defer stopValidating()

	runKind := vo.NewBacktestRunKindVo(requestDto.Kind)
	// Judged against the caps when submitted, so the trial count is not read again: one already queued runs even if a cap is lowered meanwhile. The walk-forward validation is judged first, since it refuses a request without a sweep.
	walkForwardDomain, walkForwardError := domains.NewWalkForwardValidationDomain(
		runKind, requestDto.Request, 0, 0, requestDto.SubmittedAt)
	if walkForwardError != nil {
		return dto.WalkForwardValidationResultDto{}, walkForwardError
	}
	sweepDomain, sweepError := domains.NewParameterSweepDomain(runKind, requestDto.Request, *requestDto.Request.ParameterSweep, 0)
	if sweepError != nil {
		return dto.WalkForwardValidationResultDto{}, sweepError
	}

	windows := walkForwardDomain.Windows()
	windowDtos := make([]dto.WalkForwardWindowDto, 0, len(windows))
	for windowIndex, window := range windows {
		tuningResult, tuningError := walkForwardService.parameterSweepService.RunSweep(
			walkForwardContext, walkForwardDomain.TuningSweepRequest(window), nil)
		if tuningError != nil {
			return dto.WalkForwardValidationResultDto{}, allowance.RefusalFor(walkForwardContext, tuningError)
		}

		tuningDomain := domains.NewWalkForwardTuningDomain(tuningResult, walkForwardDomain.SelectionMetric())
		validationCell := dto.ParameterSweepCellDto{}
		if chosenCell, isChosen := tuningDomain.ChosenCell(); isChosen {
			validationResult, validationError := walkForwardService.parameterSweepService.RunSweep(
				walkForwardContext, walkForwardDomain.ValidationSweepRequest(window, chosenCell.Values), nil)
			if validationError != nil {
				return dto.WalkForwardValidationResultDto{}, allowance.RefusalFor(walkForwardContext, validationError)
			}
			validationCell = validationResult.Cells[0]
		}
		windowDtos = append(windowDtos, tuningDomain.ToWindowDto(window, validationCell))

		if progress != nil {
			progress.ReplayAdvanced(windowIndex+1, len(windows))
		}
	}

	return walkForwardDomain.ToResultDto(sweepDomain.ToDescriptionDto().Axes, windowDtos), nil
}
