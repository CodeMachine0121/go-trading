package backtest

import (
	"errors"
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

const (
	// BacktestRunInterruptedReason is written on a run whose replica is gone; the request is kept, so it can simply be submitted again.
	BacktestRunInterruptedReason   = "被重新啟動打斷"
	backtestRunBrokeDownReason     = "回測服務壞掉了，這筆沒有跑完"
	backtestRunOverAllowanceReason = "超過時間上限"
)

type BacktestRunDomain struct {
	backtestRun BacktestRun
	status      BacktestRunStatusVo
	kind        BacktestRunKindVo
}

// NewBacktestRunDomain reads a stored run, settling an unrecognised status to failed and an unrecognised kind to none.
func NewBacktestRunDomain(backtestRun BacktestRun) BacktestRunDomain {
	return BacktestRunDomain{
		backtestRun: backtestRun,
		status:      NewBacktestRunStatusVo(backtestRun.Status),
		kind:        NewBacktestRunKindVo(backtestRun.Kind),
	}
}

func NewSubmittedBacktestRunDomain(
	ownerID uint, submission BacktestRunSubmissionDto, submittedAt time.Time,
) (BacktestRunDomain, error) {
	backtestRun := BacktestRun{
		OwnerID:           ownerID,
		Kind:              submission.Kind,
		StrategyScriptID:  submission.StrategyScriptID,
		TradingStrategyID: submission.TradingStrategyID,
		SubjectName:       submission.SubjectName,
		Request:           submission.Request,
		Status:            string(BacktestRunQueued),
		SubmittedAt:       submittedAt.UTC(),
	}

	switch NewBacktestRunKindVo(submission.Kind) {
	case BacktestRunSpotScript:
		request := submission.Request.SpotScript
		if request == nil {
			return BacktestRunDomain{}, fmt.Errorf("%w: 現貨腳本回測沒有帶請求", ErrBacktestValidation)
		}
		backtestRun.Symbol, backtestRun.Interval = request.Symbol, request.AggregationInterval
		backtestRun.StartTime, backtestRun.EndTime = request.StartTime.UTC(), request.EndTime.UTC()
	case BacktestRunContractScript:
		request := submission.Request.ContractScript
		if request == nil {
			return BacktestRunDomain{}, fmt.Errorf("%w: 合約腳本回測沒有帶請求", ErrBacktestValidation)
		}
		backtestRun.Symbol, backtestRun.Interval = request.Symbol, request.AggregationInterval
		backtestRun.StartTime, backtestRun.EndTime = request.StartTime.UTC(), request.EndTime.UTC()
		terms, termsError := NewContractRunTermsDomain(request.Leverage, request.TradingMode)
		if termsError != nil {
			return BacktestRunDomain{}, termsError
		}
		backtestRun.Leverage, backtestRun.TradingMode = terms.Leverage(), terms.TradingMode()
	case BacktestRunSpotTradingStrategy:
		request := submission.Request.SpotTradingStrategy
		if request == nil || len(request.SignalSources) == 0 {
			return BacktestRunDomain{}, fmt.Errorf("%w: 現貨交易策略回測沒有帶請求", ErrBacktestValidation)
		}
		backtestRun.Symbol = request.Symbol
		backtestRun.Interval = NewSignalSourceIntervalsDomain(request.SignalSources).Finest()
		backtestRun.StartTime, backtestRun.EndTime = request.StartTime.UTC(), request.EndTime.UTC()
	case BacktestRunContractTradingStrategy:
		request := submission.Request.ContractTradingStrategy
		if request == nil || len(request.SignalSources) == 0 {
			return BacktestRunDomain{}, fmt.Errorf("%w: 合約交易策略回測沒有帶請求", ErrBacktestValidation)
		}
		backtestRun.Symbol = request.Symbol
		backtestRun.Interval = NewSignalSourceIntervalsDomain(request.SignalSources).Finest()
		backtestRun.StartTime, backtestRun.EndTime = request.StartTime.UTC(), request.EndTime.UTC()
		terms, termsError := NewContractRunTermsDomain(request.Leverage, request.TradingMode)
		if termsError != nil {
			return BacktestRunDomain{}, termsError
		}
		backtestRun.Leverage, backtestRun.TradingMode = terms.Leverage(), terms.TradingMode()
	default:
		return BacktestRunDomain{}, fmt.Errorf("%w: 認不得的回測種類 %q", ErrBacktestValidation, submission.Kind)
	}

	if submission.Request.Portfolio != nil {
		portfolio, portfolioError := NewBacktestPortfolioDomain(submission.Request)
		if portfolioError != nil {
			return BacktestRunDomain{}, portfolioError
		}
		backtestRun.Symbol = portfolio.JoinedSymbol()
	}

	return NewBacktestRunDomain(backtestRun), nil
}

// ContractRunTermsDomain is what a contract run was submitted with, the undeclared settled to what the replay will use.
type ContractRunTermsDomain struct {
	leverage    decimal.Decimal
	tradingMode position.ContractTradingModeDomain
}

func NewContractRunTermsDomain(
	declaredLeverage decimal.Decimal, declaredTradingMode string,
) (ContractRunTermsDomain, error) {
	tradingMode, tradingModeError := position.NewContractTradingModeDomain(declaredTradingMode)
	if tradingModeError != nil {
		return ContractRunTermsDomain{}, BacktestValidationFailure(BacktestTradingModeField, tradingModeError.Error())
	}
	if declaredLeverage.IsZero() {
		declaredLeverage = smallestBacktestLeverage
	}

	return ContractRunTermsDomain{leverage: declaredLeverage, tradingMode: tradingMode}, nil
}

func (termsDomain ContractRunTermsDomain) Leverage() decimal.NullDecimal {
	return decimal.NewNullDecimal(termsDomain.leverage)
}

func (termsDomain ContractRunTermsDomain) TradingMode() string {
	return string(termsDomain.tradingMode.Value())
}

// SignalSourceIntervalsDomain is the intervals a trading strategy's sources declare; it expects at least one source.
type SignalSourceIntervalsDomain struct {
	readable []market.AggregationIntervalDomain
	// firstDeclared stands in when none is readable, which is refused when the replay starts.
	firstDeclared string
}

func NewSignalSourceIntervalsDomain(signalSources []ResolvedSignalSourceDto) SignalSourceIntervalsDomain {
	readable := make([]market.AggregationIntervalDomain, 0, len(signalSources))
	for _, source := range signalSources {
		if sourceInterval, intervalError := market.NewAggregationIntervalDomain(source.AggregationInterval); intervalError == nil {
			readable = append(readable, sourceInterval)
		}
	}

	return SignalSourceIntervalsDomain{readable: readable, firstDeclared: signalSources[0].AggregationInterval}
}

// Finest is the interval the trading strategy replays at.
func (intervalsDomain SignalSourceIntervalsDomain) Finest() string {
	if len(intervalsDomain.readable) == 0 {
		return intervalsDomain.firstDeclared
	}

	return string(NewReplayPaceDomain(
		intervalsDomain.readable, make([]int, len(intervalsDomain.readable))).Interval().Value())
}

func (backtestRunDomain BacktestRunDomain) Kind() BacktestRunKindVo {
	return backtestRunDomain.kind
}

func (backtestRunDomain BacktestRunDomain) Request() BacktestRunRequestDto {
	return backtestRunDomain.backtestRun.Request
}

func (backtestRunDomain BacktestRunDomain) IsActive() bool {
	return backtestRunDomain.status == BacktestRunQueued || backtestRunDomain.status == BacktestRunRunning
}

// IsRunningOn is false once the run was ended or handed to another replica.
func (backtestRunDomain BacktestRunDomain) IsRunningOn(replicaName string) bool {
	return backtestRunDomain.status == BacktestRunRunning && backtestRunDomain.backtestRun.ReplicaName == replicaName
}

// ProgressPercent is whole bars done out of the total, floored so 100 is only reported when every bar is done.
func (backtestRunDomain BacktestRunDomain) ProgressPercent() int {
	if backtestRunDomain.status == BacktestRunSucceeded {
		return 100
	}
	if backtestRunDomain.backtestRun.TotalBarCount <= 0 {
		return 0
	}

	return min(100, backtestRunDomain.backtestRun.CompletedBarCount*100/backtestRunDomain.backtestRun.TotalBarCount)
}

func (backtestRunDomain BacktestRunDomain) Claimed(replicaName string, startedAt time.Time) BacktestRunDomain {
	startedAtUtc := startedAt.UTC()
	backtestRunDomain.backtestRun.Status = string(BacktestRunRunning)
	backtestRunDomain.backtestRun.ReplicaName = replicaName
	backtestRunDomain.backtestRun.StartedAt = &startedAtUtc
	backtestRunDomain.status = BacktestRunRunning

	return backtestRunDomain
}

// Advanced records how far the replay has got; the total is given each time because a strategy with several sources counts every source's bars.
func (backtestRunDomain BacktestRunDomain) Advanced(completedBarCount int, totalBarCount int) BacktestRunDomain {
	backtestRunDomain.backtestRun.CompletedBarCount = completedBarCount
	backtestRunDomain.backtestRun.TotalBarCount = totalBarCount

	return backtestRunDomain
}

func (backtestRunDomain BacktestRunDomain) Succeeded(
	summary BacktestRunSummaryDto, finishedAt time.Time,
) BacktestRunDomain {
	finishedAtUtc := finishedAt.UTC()
	backtestRunDomain.backtestRun.Status = string(BacktestRunSucceeded)
	backtestRunDomain.backtestRun.TotalReturnRate = &summary.TotalReturnRate
	backtestRunDomain.backtestRun.MaximumDrawdown = &summary.MaximumDrawdown
	backtestRunDomain.backtestRun.TradeCount = &summary.TradeCount
	backtestRunDomain.backtestRun.CombinedValidationReturnRate = summary.CombinedValidationReturnRate
	backtestRunDomain.backtestRun.WalkForwardEfficiency = summary.WalkForwardEfficiency
	backtestRunDomain.backtestRun.CompletedBarCount = backtestRunDomain.backtestRun.TotalBarCount
	backtestRunDomain.backtestRun.FinishedAt = &finishedAtUtc
	backtestRunDomain.status = BacktestRunSucceeded

	return backtestRunDomain
}

// FailedFor closes the run with why it did not finish, in the words the person reads; a stop for a restart says so whatever the replay reported.
func (backtestRunDomain BacktestRunDomain) FailedFor(
	replayError error, interrupted bool, finishedAt time.Time,
) BacktestRunDomain {
	reason := backtestRunBrokeDownReason
	switch {
	case interrupted:
		reason = BacktestRunInterruptedReason
	case errors.Is(replayError, ErrBacktestTimeAllowanceSpent):
		reason = backtestRunOverAllowanceReason
	case replayError != nil && !errors.Is(replayError, ErrBacktestRunBrokeDown):
		reason = replayError.Error()
	}

	finishedAtUtc := finishedAt.UTC()
	backtestRunDomain.backtestRun.Status = string(BacktestRunFailed)
	backtestRunDomain.backtestRun.FailureReason = reason
	backtestRunDomain.backtestRun.FinishedAt = &finishedAtUtc
	backtestRunDomain.status = BacktestRunFailed

	return backtestRunDomain
}

func (backtestRunDomain BacktestRunDomain) Cancelled(cancelledAt time.Time) (BacktestRunDomain, error) {
	if !backtestRunDomain.IsActive() {
		return BacktestRunDomain{}, ErrBacktestRunAlreadyEnded
	}

	cancelledAtUtc := cancelledAt.UTC()
	backtestRunDomain.backtestRun.Status = string(BacktestRunCancelled)
	backtestRunDomain.backtestRun.FinishedAt = &cancelledAtUtc
	backtestRunDomain.status = BacktestRunCancelled

	return backtestRunDomain, nil
}

func (backtestRunDomain BacktestRunDomain) ToEntity() BacktestRun {
	return backtestRunDomain.backtestRun
}

func (backtestRunDomain BacktestRunDomain) ToDto() BacktestRunDto {
	backtestRun := backtestRunDomain.backtestRun

	leverage := (*decimal.Decimal)(nil)
	tradingMode := (*string)(nil)
	if backtestRun.Leverage.Valid {
		leverageValue := backtestRun.Leverage.Decimal
		leverage = &leverageValue
		tradingModeValue := backtestRun.TradingMode
		tradingMode = &tradingModeValue
	}

	// A sweep has no single report, so it carries its description instead of the headline figures.
	sweep := NewSweptRunDomain(backtestRunDomain)
	totalReturnRate, maximumDrawdown, tradeCount := backtestRun.TotalReturnRate, backtestRun.MaximumDrawdown, backtestRun.TradeCount
	if backtestRun.Request.ParameterSweep != nil {
		totalReturnRate, maximumDrawdown, tradeCount = nil, nil, nil
	}

	// Only a request already judged is stored, so an unreadable execution can only be the default.
	plan, _ := NewDcaPlanDomain(backtestRun.Request.SpotExecution())

	return BacktestRunDto{
		ID:                    backtestRun.ID,
		Kind:                  string(backtestRunDomain.kind),
		Status:                string(backtestRunDomain.status),
		ProgressPercent:       backtestRunDomain.ProgressPercent(),
		Symbol:                backtestRun.Symbol,
		Interval:              backtestRun.Interval,
		StartTime:             backtestRun.StartTime.UTC(),
		EndTime:               backtestRun.EndTime.UTC(),
		Leverage:              leverage,
		TradingMode:           tradingMode,
		ExecutionMode:         string(plan.ExecutionMode()),
		StrategyScriptID:      backtestRun.StrategyScriptID,
		TradingStrategyID:     backtestRun.TradingStrategyID,
		SubjectName:           backtestRun.SubjectName,
		SubmittedAt:           backtestRun.SubmittedAt.UTC(),
		StartedAt:             momentInUtc(backtestRun.StartedAt),
		FinishedAt:            momentInUtc(backtestRun.FinishedAt),
		ParameterSweep:        sweep.ParameterSweepDto(),
		WalkForwardValidation: sweep.WalkForwardValidationDto(),
		TotalReturnRate:       totalReturnRate,
		MaximumDrawdown:       maximumDrawdown,
		TradeCount:            tradeCount,
		FailureReason:         backtestRun.FailureReason,
	}
}

func momentInUtc(moment *time.Time) *time.Time {
	if moment == nil {
		return nil
	}
	momentUtc := moment.UTC()

	return &momentUtc
}

// SweptRunDomain describes what a run swept; both descriptions are nil for a run that swept nothing.
type SweptRunDomain struct {
	run         BacktestRunDomain
	description *ParameterSweepDescriptionDto
}

func NewSweptRunDomain(run BacktestRunDomain) SweptRunDomain {
	request := run.backtestRun.Request
	if request.ParameterSweep == nil {
		return SweptRunDomain{run: run}
	}
	sweepDomain, sweepError := NewParameterSweepDomain(run.kind, request, *request.ParameterSweep, 0)
	if sweepError != nil {
		return SweptRunDomain{run: run}
	}
	description := sweepDomain.ToDescriptionDto()

	return SweptRunDomain{run: run, description: &description}
}

func (sweptRunDomain SweptRunDomain) ParameterSweepDto() *ParameterSweepDescriptionDto {
	return sweptRunDomain.description
}

// WalkForwardValidationDto cuts the windows as of the submit, so a list shows the ones the run went through.
func (sweptRunDomain SweptRunDomain) WalkForwardValidationDto() *WalkForwardValidationDescriptionDto {
	backtestRun := sweptRunDomain.run.backtestRun
	if sweptRunDomain.description == nil || backtestRun.Request.WalkForwardValidation == nil {
		return nil
	}
	walkForwardDomain, walkForwardError := NewWalkForwardValidationDomain(sweptRunDomain.run.kind,
		backtestRun.Request, sweptRunDomain.description.CellCount, 0, backtestRun.SubmittedAt)
	if walkForwardError != nil {
		return nil
	}
	walkForwardDescription := walkForwardDomain.ToDescriptionDto(
		backtestRun.WalkForwardEfficiency, backtestRun.CombinedValidationReturnRate)

	return &walkForwardDescription
}

func (backtestRunDomain BacktestRunDomain) ToDetailDto(result *BacktestRunResultDto) BacktestRunDetailDto {
	return BacktestRunDetailDto{BacktestRunDto: backtestRunDomain.ToDto(), Result: result}
}

// BacktestRunAdmissionDomain is the per-owner cap on runs queued or running at once: the queue is shared, so one person cannot fill it.
type BacktestRunAdmissionDomain struct {
	ownerActiveLimit int
}

const defaultBacktestRunOwnerActiveLimit = 3

func NewBacktestRunAdmissionDomain(ownerActiveLimit int) BacktestRunAdmissionDomain {
	if ownerActiveLimit <= 0 {
		ownerActiveLimit = defaultBacktestRunOwnerActiveLimit
	}

	return BacktestRunAdmissionDomain{ownerActiveLimit: ownerActiveLimit}
}

func (admissionDomain BacktestRunAdmissionDomain) Admit(ownerActiveCount int) error {
	if ownerActiveCount >= admissionDomain.ownerActiveLimit {
		return &backtestRunOwnerLimitError{limit: admissionDomain.ownerActiveLimit}
	}

	return nil
}

// BacktestRunCompositionDomain is one submission whose parts can be replayed together; it is judged before any part is, so a clash is named as a clash.
type BacktestRunCompositionDomain struct{}

func NewBacktestRunCompositionDomain(request BacktestRunRequestDto) (BacktestRunCompositionDomain, error) {
	plan, planError := NewDcaPlanDomain(request.SpotExecution())
	if planError != nil {
		return BacktestRunCompositionDomain{}, planError
	}
	if request.Portfolio != nil {
		if _, portfolioError := NewBacktestPortfolioDomain(request); portfolioError != nil {
			return BacktestRunCompositionDomain{}, portfolioError
		}
	}
	if !plan.Accumulates() && request.Portfolio == nil {
		return BacktestRunCompositionDomain{}, nil
	}

	switch {
	case request.ParameterSweep != nil:
		return BacktestRunCompositionDomain{}, BacktestValidationFailure(
			BacktestParameterSweepField, "定期定額累積與投資組合都不能做參數掃描")
	case request.WalkForwardValidation != nil:
		return BacktestRunCompositionDomain{}, BacktestValidationFailure(
			BacktestWalkForwardValidationField, "定期定額累積與投資組合都不能做滾動驗證")
	}

	return BacktestRunCompositionDomain{}, nil
}

var ErrBacktestRunNotFound = errors.New("backtest run not found")

// ErrBacktestRunBrokeDown stands for a replay that panicked, so its run ends without exposing the panic.
var ErrBacktestRunBrokeDown = errors.New("backtest run broke down")

var ErrBacktestRunAlreadyEnded = errors.New("這筆回測已經結束，不能取消")

var ErrBacktestRunOwnerLimitReached = errors.New("backtest run owner limit reached")

type backtestRunOwnerLimitError struct {
	limit int
}

func (ownerLimitError *backtestRunOwnerLimitError) Error() string {
	return fmt.Sprintf("你同時最多 %d 筆回測在排隊或進行中，等其中一筆結束再送", ownerLimitError.limit)
}

func (ownerLimitError *backtestRunOwnerLimitError) Unwrap() error {
	return ErrBacktestRunOwnerLimitReached
}

func BacktestRunOwnerLimit(err error) (int, bool) {
	var ownerLimitError *backtestRunOwnerLimitError
	if !errors.As(err, &ownerLimitError) {
		return 0, false
	}

	return ownerLimitError.limit, true
}
