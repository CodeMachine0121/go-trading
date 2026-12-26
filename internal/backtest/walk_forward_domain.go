package backtest

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

const (
	// maximumWalkForwardWindowCount is fixed: no operator setting moves it.
	maximumWalkForwardWindowCount = 24
	walkForwardDay                = 24 * time.Hour
	walkForwardDaysPerYear        = 365
	// walkForwardNegligibleReturn is how close to zero a tuning mean counts as zero: annualised returns that cancel out leave a floating-point crumb, which would otherwise divide into a huge efficiency.
	walkForwardNegligibleReturn = 1e-12
)

// walkForwardSelectionMetrics lists the selection metrics in the order a refusal names them.
var walkForwardSelectionMetrics = []WalkForwardSelectionMetricVo{
	WalkForwardSelectionTotalReturnRate,
	WalkForwardSelectionMaximumDrawdown,
	WalkForwardSelectionWinRate,
}

// WalkForwardValidationDomain is a validated walk-forward validation over one request: the windows it rolls through and how their results add up.
type WalkForwardValidationDomain struct {
	kind            BacktestRunKindVo
	request         BacktestRunRequestDto
	validation      WalkForwardValidationDto
	selectionMetric WalkForwardSelectionMetricVo
	windows         []WalkForwardWindowVo
}

// NewWalkForwardValidationDomain judges the walk-forward validation in the request in the order a person fixes it, then cuts its windows by UTC day. cellCount is the cells of each window's sweep; a maximumTrialCount of zero checks no trial count, for a run already accepted. A stretch ending in the future is cut as if it ended at cutAt.
func NewWalkForwardValidationDomain(
	kind BacktestRunKindVo, request BacktestRunRequestDto, cellCount int, maximumTrialCount int, cutAt time.Time,
) (WalkForwardValidationDomain, error) {
	if request.WalkForwardValidation == nil {
		return WalkForwardValidationDomain{}, fmt.Errorf("%w: 沒有帶滾動驗證", ErrWalkForwardValidationInvalid)
	}
	validation := *request.WalkForwardValidation
	if request.ParameterSweep == nil || len(request.ParameterSweep.Axes) == 0 {
		return WalkForwardValidationDomain{}, fmt.Errorf("%w: 滾動驗證要有一到兩個掃描軸", ErrWalkForwardValidationInvalid)
	}
	if validation.TuningStretchDays <= 0 {
		return WalkForwardValidationDomain{}, fmt.Errorf("%w: 調參段長度要是正整數天", ErrWalkForwardValidationInvalid)
	}
	if validation.ValidationStretchDays <= 0 {
		return WalkForwardValidationDomain{}, fmt.Errorf("%w: 驗證段長度要是正整數天", ErrWalkForwardValidationInvalid)
	}

	selectionMetric := WalkForwardSelectionMetricVo(strings.TrimSpace(validation.SelectionMetric))
	if selectionMetric == "" {
		selectionMetric = WalkForwardSelectionTotalReturnRate
	}
	if !slices.Contains(walkForwardSelectionMetrics, selectionMetric) {
		selectable := make([]string, 0, len(walkForwardSelectionMetrics))
		for _, metric := range walkForwardSelectionMetrics {
			selectable = append(selectable, string(metric))
		}

		return WalkForwardValidationDomain{}, fmt.Errorf("%w: 選優指標 %q 不在清單裡，可選的有 %s（總報酬率、最大回撤、勝率）",
			ErrWalkForwardValidationInvalid, validation.SelectionMetric, strings.Join(selectable, "、"))
	}

	var startTime, endTime, validationStartTime time.Time
	switch {
	case kind == BacktestRunSpotScript && request.SpotScript != nil:
		startTime, endTime = request.SpotScript.StartTime, request.SpotScript.EndTime
		validationStartTime = request.SpotScript.ValidationStartTime
	case kind == BacktestRunContractScript && request.ContractScript != nil:
		startTime, endTime = request.ContractScript.StartTime, request.ContractScript.EndTime
		validationStartTime = request.ContractScript.ValidationStartTime
	case kind == BacktestRunSpotTradingStrategy && request.SpotTradingStrategy != nil:
		startTime, endTime = request.SpotTradingStrategy.StartTime, request.SpotTradingStrategy.EndTime
		validationStartTime = request.SpotTradingStrategy.ValidationStartTime
	case kind == BacktestRunContractTradingStrategy && request.ContractTradingStrategy != nil:
		startTime, endTime = request.ContractTradingStrategy.StartTime, request.ContractTradingStrategy.EndTime
		validationStartTime = request.ContractTradingStrategy.ValidationStartTime
	default:
		return WalkForwardValidationDomain{}, fmt.Errorf("%w: 滾動驗證沒有帶要驗證的回測要求", ErrWalkForwardValidationInvalid)
	}
	if !validationStartTime.IsZero() {
		return WalkForwardValidationDomain{}, fmt.Errorf("%w: 滾動驗證會自己切調參段與驗證段，不能再指定驗證起點",
			ErrWalkForwardValidationInvalid)
	}

	// Both ends are whole UTC days, so a window never starts or stops inside a day.
	firstDay := startTime.UTC().Truncate(walkForwardDay)
	lastDay := effectiveEndTime(endTime, cutAt).UTC().Truncate(walkForwardDay)
	stretchDays := int(lastDay.Sub(firstDay)/walkForwardDay) + 1
	windowCount := 0
	// Compared without adding the two lengths, so no length overflows the sum.
	if validation.TuningStretchDays < stretchDays &&
		validation.ValidationStretchDays <= stretchDays-validation.TuningStretchDays {
		windowCount = (stretchDays-validation.TuningStretchDays-validation.ValidationStretchDays)/
			validation.ValidationStretchDays + 1
	}
	if windowCount == 0 {
		return WalkForwardValidationDomain{}, fmt.Errorf(
			"%w: 這段期間 %d 天，放不下任何一個窗格（調參段 %d 天＋驗證段 %d 天）",
			ErrWalkForwardValidationInvalid, stretchDays, validation.TuningStretchDays, validation.ValidationStretchDays)
	}
	if windowCount > maximumWalkForwardWindowCount {
		return WalkForwardValidationDomain{}, fmt.Errorf("%w: 滾動驗證最多 %d 個窗格，這次是 %d 個",
			ErrWalkForwardValidationInvalid, maximumWalkForwardWindowCount, windowCount)
	}
	if trialCount := windowCount * cellCount; maximumTrialCount > 0 && trialCount > maximumTrialCount {
		return WalkForwardValidationDomain{}, fmt.Errorf(
			"%w: 試算最多 %d 次（窗格數 × 每次掃描的格數），這次是 %d 次（%d 個窗格 × %d 格）",
			ErrWalkForwardValidationInvalid, maximumTrialCount, trialCount, windowCount, cellCount)
	}

	tuningLength := time.Duration(validation.TuningStretchDays) * walkForwardDay
	validationLength := time.Duration(validation.ValidationStretchDays) * walkForwardDay
	windows := make([]WalkForwardWindowVo, 0, windowCount)
	for windowIndex := range windowCount {
		tuningStartTime := firstDay.Add(time.Duration(windowIndex) * validationLength)
		validationStartTime := tuningStartTime.Add(tuningLength)
		windows = append(windows, WalkForwardWindowVo{
			TuningStartTime:     tuningStartTime,
			TuningEndTime:       validationStartTime.Add(-time.Nanosecond),
			ValidationStartTime: validationStartTime,
			ValidationEndTime:   validationStartTime.Add(validationLength - time.Nanosecond),
		})
	}

	return WalkForwardValidationDomain{
		kind: kind, request: request, validation: validation, selectionMetric: selectionMetric, windows: windows,
	}, nil
}

func (walkForwardValidationDomain WalkForwardValidationDomain) WindowCount() int {
	return len(walkForwardValidationDomain.windows)
}

func (walkForwardValidationDomain WalkForwardValidationDomain) Windows() []WalkForwardWindowVo {
	return slices.Clone(walkForwardValidationDomain.windows)
}

func (walkForwardValidationDomain WalkForwardValidationDomain) SelectionMetric() WalkForwardSelectionMetricVo {
	return walkForwardValidationDomain.selectionMetric
}

// TuningSweepRequest is the submitted sweep over the window's tuning stretch, bounded only by the walk-forward validation's own allowance. A replay leaves out the bar its end falls in, so the stretch is handed over ending at the next midnight, which keeps its last bar.
func (walkForwardValidationDomain WalkForwardValidationDomain) TuningSweepRequest(
	window WalkForwardWindowVo,
) ParameterSweepRequestDto {
	return ParameterSweepRequestDto{
		Kind: string(walkForwardValidationDomain.kind),
		Request: walkForwardValidationDomain.request.WithinStretch(
			window.TuningStartTime, window.TuningEndTime.Add(time.Nanosecond)),
		Sweep: *walkForwardValidationDomain.request.ParameterSweep,
	}
}

// ValidationSweepRequest is a one-cell sweep over the window's validation stretch, ending at the next midnight as the tuning sweep does: every axis lists only the value the tuning stretch chose, so the replay is an ordinary one from the initial capital with no position.
func (walkForwardValidationDomain WalkForwardValidationDomain) ValidationSweepRequest(
	window WalkForwardWindowVo, chosenValues []decimal.Decimal,
) ParameterSweepRequestDto {
	axes := make([]ParameterSweepAxisDto, 0, len(walkForwardValidationDomain.request.ParameterSweep.Axes))
	for axisIndex, axis := range walkForwardValidationDomain.request.ParameterSweep.Axes {
		axis.From, axis.To, axis.Step = nil, nil, nil
		axis.Values = []decimal.Decimal{chosenValues[axisIndex]}
		axes = append(axes, axis)
	}

	return ParameterSweepRequestDto{
		Kind: string(walkForwardValidationDomain.kind),
		Request: walkForwardValidationDomain.request.WithinStretch(
			window.ValidationStartTime, window.ValidationEndTime.Add(time.Nanosecond)),
		Sweep: ParameterSweepDto{Axes: axes},
	}
}

// ToResultDto adds up only the windows that chose a cell and have a validation summary: their validation returns compounded in order, and the mean annualised validation return over the mean annualised tuning return of the chosen cells. Either figure is nil when no window counts; the efficiency is also nil when the tuning mean is not above zero. A figure too large for a float64 cannot be worked out either, so it is nil and the result can always be stored.
func (walkForwardValidationDomain WalkForwardValidationDomain) ToResultDto(
	axes []ParameterSweepAxisResultDto, windowDtos []WalkForwardWindowDto,
) WalkForwardValidationResultDto {
	// annualised compounds a return over a stretch of so many days to a year; a loss beyond everything reads as losing everything.
	annualised := func(returnRate float64, stretchDays int) float64 {
		return math.Pow(math.Max(1+returnRate, 0), float64(walkForwardDaysPerYear)/float64(stretchDays)) - 1
	}
	isFinite := func(figure float64) bool {
		return !math.IsInf(figure, 0) && !math.IsNaN(figure)
	}

	countedCount := 0
	compounded := 1.0
	validationAnnualisedSum, tuningAnnualisedSum := 0.0, 0.0
	for _, windowDto := range windowDtos {
		// A chosen window always has its tuning summary, since a cell without one is never chosen.
		if windowDto.ChosenValues == nil || windowDto.ValidationSummary == nil {
			continue
		}
		validationReturnRate := NewBacktestSummaryFiguresVo(*windowDto.ValidationSummary).TotalReturnRate
		tuningReturnRate := NewBacktestSummaryFiguresVo(*windowDto.TuningSummary).TotalReturnRate
		countedCount++
		compounded *= 1 + validationReturnRate
		validationAnnualisedSum += annualised(validationReturnRate, walkForwardValidationDomain.validation.ValidationStretchDays)
		tuningAnnualisedSum += annualised(tuningReturnRate, walkForwardValidationDomain.validation.TuningStretchDays)
	}

	resultDto := WalkForwardValidationResultDto{
		SelectionMetric: string(walkForwardValidationDomain.selectionMetric),
		Axes:            axes,
		Windows:         windowDtos,
	}
	if countedCount == 0 {
		return resultDto
	}
	if combinedValidationReturnRate := compounded - 1; isFinite(combinedValidationReturnRate) {
		resultDto.CombinedValidationReturnRate = &combinedValidationReturnRate
	}
	// Both means divide by the same count, so the sums give the same ratio. The tuning sum is checked on its own, since dividing by infinity gives a plausible zero.
	if isFinite(tuningAnnualisedSum) && tuningAnnualisedSum/float64(countedCount) > walkForwardNegligibleReturn {
		if walkForwardEfficiency := validationAnnualisedSum / tuningAnnualisedSum; isFinite(walkForwardEfficiency) {
			resultDto.WalkForwardEfficiency = &walkForwardEfficiency
		}
	}

	return resultDto
}

// ToDescriptionDto describes the run in a list, with the two figures it finished with.
func (walkForwardValidationDomain WalkForwardValidationDomain) ToDescriptionDto(
	walkForwardEfficiency *float64, combinedValidationReturnRate *float64,
) WalkForwardValidationDescriptionDto {
	return WalkForwardValidationDescriptionDto{
		TuningStretchDays:            walkForwardValidationDomain.validation.TuningStretchDays,
		ValidationStretchDays:        walkForwardValidationDomain.validation.ValidationStretchDays,
		SelectionMetric:              string(walkForwardValidationDomain.selectionMetric),
		WindowCount:                  len(walkForwardValidationDomain.windows),
		WalkForwardEfficiency:        walkForwardEfficiency,
		CombinedValidationReturnRate: combinedValidationReturnRate,
	}
}

// WalkForwardTuningDomain is one window's tuning sweep and the cell it chooses: the best by the selection metric among cells that replayed and opened at least once.
type WalkForwardTuningDomain struct {
	metric       WalkForwardSelectionMetricVo
	chosen       ParameterSweepCellDto
	isChosen     bool
	chosenFigure float64
}

// NewWalkForwardTuningDomain walks the cells in matrix order and changes its choice only for a strictly better figure, so a tie keeps the earlier cell. A failed cell, one that opened nothing, and, when choosing by win rate, one that closed nothing take no part.
func NewWalkForwardTuningDomain(
	sweepResult ParameterSweepResultDto, metric WalkForwardSelectionMetricVo,
) WalkForwardTuningDomain {
	tuningDomain := WalkForwardTuningDomain{metric: metric}
	for _, cell := range sweepResult.Cells {
		// A failed cell carries a reason and no summary.
		if cell.Summary == nil {
			continue
		}
		figures := NewBacktestSummaryFiguresVo(*cell.Summary)
		if figures.PositionOpenCount == 0 {
			continue
		}

		figure, isBetter := figures.TotalReturnRate, figures.TotalReturnRate > tuningDomain.chosenFigure
		switch metric {
		case WalkForwardSelectionMaximumDrawdown:
			figure, isBetter = figures.MaximumDrawdown, figures.MaximumDrawdown < tuningDomain.chosenFigure
		case WalkForwardSelectionWinRate:
			if figures.WinRate == nil {
				continue
			}
			figure, isBetter = *figures.WinRate, *figures.WinRate > tuningDomain.chosenFigure
		}
		if !tuningDomain.isChosen || isBetter {
			tuningDomain.chosen, tuningDomain.isChosen, tuningDomain.chosenFigure = cell, true, figure
		}
	}

	return tuningDomain
}

// ChosenCell is false when no cell could be chosen.
func (tuningDomain WalkForwardTuningDomain) ChosenCell() (ParameterSweepCellDto, bool) {
	return tuningDomain.chosen, tuningDomain.isChosen
}

// ToWindowDto is the window's row; validationCell is the one cell of the validation sweep, and is not read when nothing was chosen.
func (tuningDomain WalkForwardTuningDomain) ToWindowDto(
	window WalkForwardWindowVo, validationCell ParameterSweepCellDto,
) WalkForwardWindowDto {
	windowDto := WalkForwardWindowDto{
		TuningStartTime:     window.TuningStartTime,
		TuningEndTime:       window.TuningEndTime,
		ValidationStartTime: window.ValidationStartTime,
		ValidationEndTime:   window.ValidationEndTime,
		NoSelectableValues:  !tuningDomain.isChosen,
	}
	if !tuningDomain.isChosen {
		return windowDto
	}

	chosenFigure := tuningDomain.chosenFigure
	windowDto.ChosenValues = slices.Clone(tuningDomain.chosen.Values)
	windowDto.TuningSelectionFigure = &chosenFigure
	windowDto.TuningSummary = tuningDomain.chosen.Summary
	windowDto.ValidationSummary = validationCell.Summary
	windowDto.FailureReason = validationCell.FailureReason

	return windowDto
}

// ErrWalkForwardValidationInvalid marks a walk-forward validation refused at submit, before any run is recorded; the message says why.
var ErrWalkForwardValidationInvalid = errors.New("walk-forward validation invalid")
