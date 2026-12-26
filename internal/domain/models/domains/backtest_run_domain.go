package domains

import (
	"errors"
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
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
	backtestRun entities.BacktestRun
	status      backtest.BacktestRunStatusVo
	kind        backtest.BacktestRunKindVo
}

// NewBacktestRunDomain reads a stored run, settling an unrecognised status to failed and an unrecognised kind to none.
func NewBacktestRunDomain(backtestRun entities.BacktestRun) BacktestRunDomain {
	return BacktestRunDomain{
		backtestRun: backtestRun,
		status:      backtest.NewBacktestRunStatusVo(backtestRun.Status),
		kind:        backtest.NewBacktestRunKindVo(backtestRun.Kind),
	}
}

func NewSubmittedBacktestRunDomain(
	ownerID uint, submission backtest.BacktestRunSubmissionDto, submittedAt time.Time,
) (BacktestRunDomain, error) {
	backtestRun := entities.BacktestRun{
		OwnerID:           ownerID,
		Kind:              submission.Kind,
		StrategyScriptID:  submission.StrategyScriptID,
		TradingStrategyID: submission.TradingStrategyID,
		SubjectName:       submission.SubjectName,
		Request:           submission.Request,
		Status:            string(backtest.BacktestRunQueued),
		SubmittedAt:       submittedAt.UTC(),
	}

	strategySources := []backtest.ResolvedSignalSourceDto{}

	switch backtest.NewBacktestRunKindVo(submission.Kind) {
	case backtest.BacktestRunSpotScript:
		request := submission.Request.SpotScript
		if request == nil {
			return BacktestRunDomain{}, fmt.Errorf("%w: 現貨腳本回測沒有帶請求", ErrBacktestValidation)
		}
		backtestRun.Symbol, backtestRun.Interval = request.Symbol, request.AggregationInterval
		backtestRun.StartTime, backtestRun.EndTime = request.StartTime.UTC(), request.EndTime.UTC()
	case backtest.BacktestRunContractScript:
		request := submission.Request.ContractScript
		if request == nil {
			return BacktestRunDomain{}, fmt.Errorf("%w: 合約腳本回測沒有帶請求", ErrBacktestValidation)
		}
		backtestRun.Symbol, backtestRun.Interval = request.Symbol, request.AggregationInterval
		backtestRun.StartTime, backtestRun.EndTime = request.StartTime.UTC(), request.EndTime.UTC()
		backtestRun.Leverage = decimal.NewNullDecimal(request.Leverage)
		if request.Leverage.IsZero() {
			backtestRun.Leverage = decimal.NewNullDecimal(smallestBacktestLeverage)
		}
		tradingMode, tradingModeError := position.NewContractTradingModeDomain(request.TradingMode)
		if tradingModeError != nil {
			return BacktestRunDomain{}, BacktestValidationFailure(BacktestTradingModeField, tradingModeError.Error())
		}
		backtestRun.TradingMode = string(tradingMode.Value())
	case backtest.BacktestRunSpotTradingStrategy:
		request := submission.Request.SpotTradingStrategy
		if request == nil || len(request.SignalSources) == 0 {
			return BacktestRunDomain{}, fmt.Errorf("%w: 現貨交易策略回測沒有帶請求", ErrBacktestValidation)
		}
		backtestRun.Symbol, strategySources = request.Symbol, request.SignalSources
		backtestRun.StartTime, backtestRun.EndTime = request.StartTime.UTC(), request.EndTime.UTC()
	case backtest.BacktestRunContractTradingStrategy:
		request := submission.Request.ContractTradingStrategy
		if request == nil || len(request.SignalSources) == 0 {
			return BacktestRunDomain{}, fmt.Errorf("%w: 合約交易策略回測沒有帶請求", ErrBacktestValidation)
		}
		backtestRun.Symbol, strategySources = request.Symbol, request.SignalSources
		backtestRun.StartTime, backtestRun.EndTime = request.StartTime.UTC(), request.EndTime.UTC()
		backtestRun.Leverage = decimal.NewNullDecimal(request.Leverage)
		if request.Leverage.IsZero() {
			backtestRun.Leverage = decimal.NewNullDecimal(smallestBacktestLeverage)
		}
		tradingMode, tradingModeError := position.NewContractTradingModeDomain(request.TradingMode)
		if tradingModeError != nil {
			return BacktestRunDomain{}, BacktestValidationFailure(BacktestTradingModeField, tradingModeError.Error())
		}
		backtestRun.TradingMode = string(tradingMode.Value())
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

	// A trading strategy replays at its finest source interval; an unreadable one is refused when the replay starts.
	readableIntervals := make([]market.AggregationIntervalDomain, 0, len(strategySources))
	for _, source := range strategySources {
		if sourceInterval, intervalError := market.NewAggregationIntervalDomain(source.AggregationInterval); intervalError == nil {
			readableIntervals = append(readableIntervals, sourceInterval)
		}
	}
	switch {
	case len(readableIntervals) > 0:
		backtestRun.Interval = string(NewReplayPaceDomain(readableIntervals, make([]int, len(readableIntervals))).Interval().Value())
	case len(strategySources) > 0:
		backtestRun.Interval = strategySources[0].AggregationInterval
	}

	return NewBacktestRunDomain(backtestRun), nil
}

func (backtestRunDomain BacktestRunDomain) Kind() backtest.BacktestRunKindVo {
	return backtestRunDomain.kind
}

func (backtestRunDomain BacktestRunDomain) Request() backtest.BacktestRunRequestDto {
	return backtestRunDomain.backtestRun.Request
}

func (backtestRunDomain BacktestRunDomain) IsActive() bool {
	return backtestRunDomain.status == backtest.BacktestRunQueued || backtestRunDomain.status == backtest.BacktestRunRunning
}

// ProgressPercent is whole bars done out of the total, floored so 100 is only reported when every bar is done.
func (backtestRunDomain BacktestRunDomain) ProgressPercent() int {
	if backtestRunDomain.status == backtest.BacktestRunSucceeded {
		return 100
	}
	if backtestRunDomain.backtestRun.TotalBarCount <= 0 {
		return 0
	}

	return min(100, backtestRunDomain.backtestRun.CompletedBarCount*100/backtestRunDomain.backtestRun.TotalBarCount)
}

func (backtestRunDomain BacktestRunDomain) Claimed(replicaName string, startedAt time.Time) BacktestRunDomain {
	startedAtUtc := startedAt.UTC()
	backtestRunDomain.backtestRun.Status = string(backtest.BacktestRunRunning)
	backtestRunDomain.backtestRun.ReplicaName = replicaName
	backtestRunDomain.backtestRun.StartedAt = &startedAtUtc
	backtestRunDomain.status = backtest.BacktestRunRunning

	return backtestRunDomain
}

// Advanced records how far the replay has got; the total is given each time because a strategy with several sources counts every source's bars.
func (backtestRunDomain BacktestRunDomain) Advanced(completedBarCount int, totalBarCount int) BacktestRunDomain {
	backtestRunDomain.backtestRun.CompletedBarCount = completedBarCount
	backtestRunDomain.backtestRun.TotalBarCount = totalBarCount

	return backtestRunDomain
}

func (backtestRunDomain BacktestRunDomain) Succeeded(
	summary backtest.BacktestRunSummaryDto, finishedAt time.Time,
) BacktestRunDomain {
	finishedAtUtc := finishedAt.UTC()
	backtestRunDomain.backtestRun.Status = string(backtest.BacktestRunSucceeded)
	backtestRunDomain.backtestRun.TotalReturnRate = &summary.TotalReturnRate
	backtestRunDomain.backtestRun.MaximumDrawdown = &summary.MaximumDrawdown
	backtestRunDomain.backtestRun.TradeCount = &summary.TradeCount
	backtestRunDomain.backtestRun.CombinedValidationReturnRate = summary.CombinedValidationReturnRate
	backtestRunDomain.backtestRun.WalkForwardEfficiency = summary.WalkForwardEfficiency
	backtestRunDomain.backtestRun.CompletedBarCount = backtestRunDomain.backtestRun.TotalBarCount
	backtestRunDomain.backtestRun.FinishedAt = &finishedAtUtc
	backtestRunDomain.status = backtest.BacktestRunSucceeded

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
	backtestRunDomain.backtestRun.Status = string(backtest.BacktestRunFailed)
	backtestRunDomain.backtestRun.FailureReason = reason
	backtestRunDomain.backtestRun.FinishedAt = &finishedAtUtc
	backtestRunDomain.status = backtest.BacktestRunFailed

	return backtestRunDomain
}

func (backtestRunDomain BacktestRunDomain) Cancelled(cancelledAt time.Time) (BacktestRunDomain, error) {
	if !backtestRunDomain.IsActive() {
		return BacktestRunDomain{}, ErrBacktestRunAlreadyEnded
	}

	cancelledAtUtc := cancelledAt.UTC()
	backtestRunDomain.backtestRun.Status = string(backtest.BacktestRunCancelled)
	backtestRunDomain.backtestRun.FinishedAt = &cancelledAtUtc
	backtestRunDomain.status = backtest.BacktestRunCancelled

	return backtestRunDomain, nil
}

func (backtestRunDomain BacktestRunDomain) ToEntity() entities.BacktestRun {
	return backtestRunDomain.backtestRun
}

func (backtestRunDomain BacktestRunDomain) ToDto() backtest.BacktestRunDto {
	backtestRun := backtestRunDomain.backtestRun

	leverage := (*decimal.Decimal)(nil)
	tradingMode := (*string)(nil)
	if backtestRun.Leverage.Valid {
		leverageValue := backtestRun.Leverage.Decimal
		leverage = &leverageValue
		tradingModeValue := backtestRun.TradingMode
		tradingMode = &tradingModeValue
	}
	startedAt := (*time.Time)(nil)
	if backtestRun.StartedAt != nil {
		startedAtUtc := backtestRun.StartedAt.UTC()
		startedAt = &startedAtUtc
	}
	finishedAt := (*time.Time)(nil)
	if backtestRun.FinishedAt != nil {
		finishedAtUtc := backtestRun.FinishedAt.UTC()
		finishedAt = &finishedAtUtc
	}

	// A sweep has no single report, so it carries its description instead of the headline figures.
	parameterSweep := (*backtest.ParameterSweepDescriptionDto)(nil)
	walkForwardValidation := (*backtest.WalkForwardValidationDescriptionDto)(nil)
	totalReturnRate, maximumDrawdown, tradeCount := backtestRun.TotalReturnRate, backtestRun.MaximumDrawdown, backtestRun.TradeCount
	if backtestRun.Request.ParameterSweep != nil {
		totalReturnRate, maximumDrawdown, tradeCount = nil, nil, nil
		if sweepDomain, sweepError := NewParameterSweepDomain(
			backtestRunDomain.kind, backtestRun.Request, *backtestRun.Request.ParameterSweep, 0); sweepError == nil {
			description := sweepDomain.ToDescriptionDto()
			parameterSweep = &description
			// A walk-forward validation is cut at its submit, so the list shows the windows it ran.
			if backtestRun.Request.WalkForwardValidation != nil {
				if walkForwardDomain, walkForwardError := NewWalkForwardValidationDomain(backtestRunDomain.kind,
					backtestRun.Request, description.CellCount, 0, backtestRun.SubmittedAt); walkForwardError == nil {
					walkForwardDescription := walkForwardDomain.ToDescriptionDto(
						backtestRun.WalkForwardEfficiency, backtestRun.CombinedValidationReturnRate)
					walkForwardValidation = &walkForwardDescription
				}
			}
		}
	}

	// Only a request already judged is stored, so an unreadable execution can only be the default.
	plan, _ := NewDcaPlanDomain(backtestRun.Request.SpotExecution())

	return backtest.BacktestRunDto{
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
		StartedAt:             startedAt,
		FinishedAt:            finishedAt,
		ParameterSweep:        parameterSweep,
		WalkForwardValidation: walkForwardValidation,
		TotalReturnRate:       totalReturnRate,
		MaximumDrawdown:       maximumDrawdown,
		TradeCount:            tradeCount,
		FailureReason:         backtestRun.FailureReason,
	}
}

func (backtestRunDomain BacktestRunDomain) ToDetailDto(result *backtest.BacktestRunResultDto) backtest.BacktestRunDetailDto {
	return backtest.BacktestRunDetailDto{BacktestRunDto: backtestRunDomain.ToDto(), Result: result}
}
