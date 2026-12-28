package backtest

import (
	"errors"
	"time"

	"github.com/shopspring/decimal"
)

const (
	// BacktestRunInterruptedReason is written on a run whose replica is gone; the request is kept, so it can simply be
	// submitted again.
	BacktestRunInterruptedReason   = "被重新啟動打斷"
	backtestRunBrokeDownReason     = "回測服務壞掉了，這筆沒有跑完"
	backtestRunOverAllowanceReason = "超過時間上限"
)

// BacktestRunDomain decides how a run moves from queued to an ending, and what a reader is told about it.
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

func (b BacktestRunDomain) Kind() BacktestRunKindVo {
	return b.kind
}

func (b BacktestRunDomain) Request() BacktestRunRequestDto {
	return b.backtestRun.Request
}

func (b BacktestRunDomain) IsActive() bool {
	return b.status == BacktestRunQueued || b.status == BacktestRunRunning
}

// IsRunningOn is false once the run was ended or handed to another replica.
func (b BacktestRunDomain) IsRunningOn(replicaName string) bool {
	return b.status == BacktestRunRunning && b.backtestRun.ReplicaName == replicaName
}

// ProgressPercent is whole bars done out of the total, floored so 100 is only reported when every bar is done.
func (b BacktestRunDomain) ProgressPercent() int {
	if b.status == BacktestRunSucceeded {
		return 100
	}
	if b.backtestRun.TotalBarCount <= 0 {
		return 0
	}

	return min(100, b.backtestRun.CompletedBarCount*100/b.backtestRun.TotalBarCount)
}

func (b BacktestRunDomain) Claimed(replicaName string, startedAt time.Time) BacktestRunDomain {
	startedAtUtc := startedAt.UTC()
	b.backtestRun.Status = string(BacktestRunRunning)
	b.backtestRun.ReplicaName = replicaName
	b.backtestRun.StartedAt = &startedAtUtc
	b.status = BacktestRunRunning

	return b
}

// Advanced records how far the replay has got; the total is given each time because a strategy with several sources
// counts every source's bars.
func (b BacktestRunDomain) Advanced(completedBarCount int, totalBarCount int) BacktestRunDomain {
	b.backtestRun.CompletedBarCount = completedBarCount
	b.backtestRun.TotalBarCount = totalBarCount

	return b
}

func (b BacktestRunDomain) Succeeded(
	summary BacktestRunSummaryDto, finishedAt time.Time,
) BacktestRunDomain {
	finishedAtUtc := finishedAt.UTC()
	b.backtestRun.Status = string(BacktestRunSucceeded)
	b.backtestRun.TotalReturnRate = &summary.TotalReturnRate
	b.backtestRun.MaximumDrawdown = &summary.MaximumDrawdown
	b.backtestRun.TradeCount = &summary.TradeCount
	b.backtestRun.CombinedValidationReturnRate = summary.CombinedValidationReturnRate
	b.backtestRun.WalkForwardEfficiency = summary.WalkForwardEfficiency
	b.backtestRun.CompletedBarCount = b.backtestRun.TotalBarCount
	b.backtestRun.FinishedAt = &finishedAtUtc
	b.status = BacktestRunSucceeded

	return b
}

// FailedFor closes the run with why it did not finish, in the words the person reads; a stop for a restart says so
// whatever the replay reported.
func (b BacktestRunDomain) FailedFor(
	err error, interrupted bool, finishedAt time.Time,
) BacktestRunDomain {
	reason := backtestRunBrokeDownReason
	switch {
	case interrupted:
		reason = BacktestRunInterruptedReason
	case errors.Is(err, ErrBacktestTimeAllowanceSpent):
		reason = backtestRunOverAllowanceReason
	case err != nil && !errors.Is(err, ErrBacktestRunBrokeDown):
		reason = err.Error()
	}

	finishedAtUtc := finishedAt.UTC()
	b.backtestRun.Status = string(BacktestRunFailed)
	b.backtestRun.FailureReason = reason
	b.backtestRun.FinishedAt = &finishedAtUtc
	b.status = BacktestRunFailed

	return b
}

func (b BacktestRunDomain) Cancelled(cancelledAt time.Time) (BacktestRunDomain, error) {
	if !b.IsActive() {
		return BacktestRunDomain{}, ErrBacktestRunAlreadyEnded
	}

	cancelledAtUtc := cancelledAt.UTC()
	b.backtestRun.Status = string(BacktestRunCancelled)
	b.backtestRun.FinishedAt = &cancelledAtUtc
	b.status = BacktestRunCancelled

	return b, nil
}

func (b BacktestRunDomain) ToEntity() BacktestRun {
	return b.backtestRun
}

func (b BacktestRunDomain) ToDto() BacktestRunDto {
	backtestRun := b.backtestRun

	leverage := (*decimal.Decimal)(nil)
	tradingMode := (*string)(nil)
	if backtestRun.Leverage.Valid {
		leverageValue := backtestRun.Leverage.Decimal
		leverage = &leverageValue
		tradingModeValue := backtestRun.TradingMode
		tradingMode = &tradingModeValue
	}

	// A sweep has no single report, so it carries its description instead of the headline figures.
	sweep := NewSweptRunDomain(b)
	totalReturnRate, maximumDrawdown, tradeCount := backtestRun.TotalReturnRate, backtestRun.MaximumDrawdown, backtestRun.TradeCount
	if backtestRun.Request.ParameterSweep != nil {
		totalReturnRate, maximumDrawdown, tradeCount = nil, nil, nil
	}

	// Only a request already judged is stored, so an unreadable execution can only be the default.
	plan, _ := NewDcaPlanDomain(backtestRun.Request.SpotExecution())

	return BacktestRunDto{
		ID:                    backtestRun.ID,
		Kind:                  string(b.kind),
		Status:                string(b.status),
		ProgressPercent:       b.ProgressPercent(),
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
	sweepDomain, err := NewParameterSweepDomain(run.kind, request, *request.ParameterSweep, 0)
	if err != nil {
		return SweptRunDomain{run: run}
	}
	description := sweepDomain.ToDescriptionDto()

	return SweptRunDomain{run: run, description: &description}
}

func (s SweptRunDomain) ParameterSweepDto() *ParameterSweepDescriptionDto {
	return s.description
}

// WalkForwardValidationDto cuts the windows as of the submit, so a list shows the ones the run went through.
func (s SweptRunDomain) WalkForwardValidationDto() *WalkForwardValidationDescriptionDto {
	backtestRun := s.run.backtestRun
	if s.description == nil || backtestRun.Request.WalkForwardValidation == nil {
		return nil
	}
	walkForwardDomain, err := NewWalkForwardValidationDomain(s.run.kind,
		backtestRun.Request, s.description.CellCount, 0, backtestRun.SubmittedAt)
	if err != nil {
		return nil
	}
	walkForwardDescription := walkForwardDomain.ToDescriptionDto(
		backtestRun.WalkForwardEfficiency, backtestRun.CombinedValidationReturnRate)

	return &walkForwardDescription
}

func (b BacktestRunDomain) ToDetailDto(result *BacktestRunResultDto) BacktestRunDetailDto {
	return BacktestRunDetailDto{BacktestRunDto: b.ToDto(), Result: result}
}

var ErrBacktestRunNotFound = errors.New("backtest run not found")

// ErrBacktestRunBrokeDown stands for a replay that panicked, so its run ends without exposing the panic.
var ErrBacktestRunBrokeDown = errors.New("backtest run broke down")

var ErrBacktestRunAlreadyEnded = errors.New("這筆回測已經結束，不能取消")
