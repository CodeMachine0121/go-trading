package models

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/utilities/submitteddecimal"
)

// TradingStrategyBacktestRequest takes the strategy from the path and carries no interval or script, since the strategy already defines both.
type TradingStrategyBacktestRequest struct {
	Symbol string `json:"symbol"`
	// Carried only to be refused; an undeclared field would be silently dropped and yield a spot report.
	TradingMode    string                              `json:"tradingMode"`
	StartTime      time.Time                           `json:"startTime"`
	EndTime        time.Time                           `json:"endTime"`
	InitialCapital submitteddecimal.SubmittedDecimalVo `json:"initialCapital"`
	// Staking everything needs no PositionSizingValue.
	PositionSizingMode  string                              `json:"positionSizingMode"`
	PositionSizingValue submitteddecimal.SubmittedDecimalVo `json:"positionSizingValue"`
	// Asked for per run because the strategy has no opinion on exit distances.
	StopLossPercentage   submitteddecimal.SubmittedDecimalVo `json:"stopLossPercentage"`
	TakeProfitPercentage submitteddecimal.SubmittedDecimalVo `json:"takeProfitPercentage"`
	// Only carried to refuse borrowing: empty, zero and one mean fully paid, anything above one is refused.
	Leverage submitteddecimal.SubmittedDecimalVo `json:"leverage"`
	// Carried only to be refused; an undeclared field would be silently dropped.
	MaintenanceMarginRate submitteddecimal.SubmittedDecimalVo `json:"maintenanceMarginRate"`
	// Asked for per run because trading costs depend on the owner's broker, not the strategy.
	EntryCostPercentage submitteddecimal.SubmittedDecimalVo `json:"entryCostPercentage"`
	ExitCostPercentage  submitteddecimal.SubmittedDecimalVo `json:"exitCostPercentage"`
	// SlippagePercentage moves every fill against the trader by this many percent; empty means none.
	SlippagePercentage submitteddecimal.SubmittedDecimalVo `json:"slippagePercentage"`
	// FillTiming is close (default, the signalling bar's close) or nextOpen (the next bar's open).
	FillTiming string `json:"fillTiming"`
	// ValidationStartTime, when given, splits the replay into in-sample and validation parts, each starting from the initial capital.
	ValidationStartTime time.Time `json:"validationStartTime"`
	// ParameterSweep, when given, replays this request once per combination of its axes.
	ParameterSweep *ParameterSweepRequest `json:"parameterSweep"`
	// WalkForwardValidation, when given with a sweep, rolls that sweep through windows instead of running it once.
	WalkForwardValidation *WalkForwardValidationRequest `json:"walkForwardValidation"`
	BacktestExecutionRequest
}

// ToRequestDto omits signal sources, conditions and trading mode, which come from the strategy named by the path.
func (request TradingStrategyBacktestRequest) ToRequestDto() backtest.TradingStrategyBacktestRequestDto {
	return backtest.TradingStrategyBacktestRequestDto{
		Symbol:               request.Symbol,
		TradingMode:          request.TradingMode,
		StartTime:            request.StartTime,
		EndTime:              request.EndTime,
		InitialCapital:       request.InitialCapital.ToDecimal(),
		PositionSizingMode:   request.PositionSizingMode,
		PositionSizingValue:  request.PositionSizingValue.ToDecimal(),
		StopLossPercentage:   request.StopLossPercentage.ToDecimal(),
		TakeProfitPercentage: request.TakeProfitPercentage.ToDecimal(),

		Leverage:              request.Leverage.ToDecimal(),
		MaintenanceMarginRate: request.MaintenanceMarginRate.ToDecimal(),

		EntryCostPercentage: request.EntryCostPercentage.ToDecimal(),
		ExitCostPercentage:  request.ExitCostPercentage.ToDecimal(),
		SlippagePercentage:  request.SlippagePercentage.ToDecimal(),
		FillTiming:          request.FillTiming,
		ValidationStartTime: request.ValidationStartTime,
		Execution:           request.ToExecutionDto(),
	}
}
