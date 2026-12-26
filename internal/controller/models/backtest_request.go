package models

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/utilities/submitteddecimal"
)

// BacktestRequest either names a strategy script or carries an unsaved one, never both; it declares no value kind since a replay reads signals.
type BacktestRequest struct {
	StrategyScriptID uint   `json:"strategyScriptId"`
	Symbol           string `json:"symbol"`
	// Read only when no strategy script is named.
	Script              string                                          `json:"script"`
	Parameters          []strategyscript.StrategyScriptParameterRequest `json:"parameters"`
	AggregationInterval string                                          `json:"aggregationInterval"`
	StartTime           time.Time                                       `json:"startTime"`
	EndTime             time.Time                                       `json:"endTime"`
	// Used for this replay only and never written back.
	ParameterValues []strategyscript.StrategyScriptParameterValueRequest `json:"parameterValues"`
	InitialCapital  submitteddecimal.SubmittedDecimalVo                  `json:"initialCapital"`
	// Staking everything needs no PositionSizingValue.
	PositionSizingMode  string                              `json:"positionSizingMode"`
	PositionSizingValue submitteddecimal.SubmittedDecimalVo `json:"positionSizingValue"`
	// Anything other than spot is refused rather than silently treated as spot.
	TradingMode string `json:"tradingMode"`
	// Both empty means no simulated exits.
	StopLossPercentage   submitteddecimal.SubmittedDecimalVo `json:"stopLossPercentage"`
	TakeProfitPercentage submitteddecimal.SubmittedDecimalVo `json:"takeProfitPercentage"`
	// Only carried to refuse borrowing: empty, zero and one mean fully paid, anything above one is refused.
	Leverage submitteddecimal.SubmittedDecimalVo `json:"leverage"`
	// Carried only to be refused, since nothing here borrows.
	MaintenanceMarginRate submitteddecimal.SubmittedDecimalVo `json:"maintenanceMarginRate"`
	// Percentages of traded notional; both empty means free trading, and an empty exit cost equals the entry cost.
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

func (backtestRequest BacktestRequest) ToParameterWriteDtos() []strategyscript.StrategyScriptParameterWriteDto {
	parameterWriteDtos := make([]strategyscript.StrategyScriptParameterWriteDto, 0, len(backtestRequest.Parameters))
	for _, parameterRequest := range backtestRequest.Parameters {
		parameterWriteDtos = append(parameterWriteDtos, parameterRequest.ToWriteDto())
	}

	return parameterWriteDtos
}

func (backtestRequest BacktestRequest) ToRequestDto() backtest.BacktestRequestDto {
	return backtest.BacktestRequestDto{
		Symbol:               backtestRequest.Symbol,
		AggregationInterval:  backtestRequest.AggregationInterval,
		StartTime:            backtestRequest.StartTime,
		EndTime:              backtestRequest.EndTime,
		ParameterValues:      backtestRequest.parameterValueDtos(),
		InitialCapital:       backtestRequest.InitialCapital.ToDecimal(),
		PositionSizingMode:   backtestRequest.PositionSizingMode,
		PositionSizingValue:  backtestRequest.PositionSizingValue.ToDecimal(),
		TradingMode:          backtestRequest.TradingMode,
		StopLossPercentage:   backtestRequest.StopLossPercentage.ToDecimal(),
		TakeProfitPercentage: backtestRequest.TakeProfitPercentage.ToDecimal(),

		Leverage:              backtestRequest.Leverage.ToDecimal(),
		MaintenanceMarginRate: backtestRequest.MaintenanceMarginRate.ToDecimal(),

		EntryCostPercentage: backtestRequest.EntryCostPercentage.ToDecimal(),
		ExitCostPercentage:  backtestRequest.ExitCostPercentage.ToDecimal(),
		SlippagePercentage:  backtestRequest.SlippagePercentage.ToDecimal(),
		FillTiming:          backtestRequest.FillTiming,
		ValidationStartTime: backtestRequest.ValidationStartTime,
		Execution:           backtestRequest.ToExecutionDto(),
	}
}

func (backtestRequest BacktestRequest) parameterValueDtos() []strategyscript.StrategyScriptParameterValueDto {
	parameterValueDtos := make([]strategyscript.StrategyScriptParameterValueDto, 0, len(backtestRequest.ParameterValues))
	for _, valueRequest := range backtestRequest.ParameterValues {
		parameterValueDtos = append(parameterValueDtos, valueRequest.ToValueDto())
	}

	return parameterValueDtos
}
