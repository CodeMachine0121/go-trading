package models

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/utilities/submitteddecimal"
)

// ContractTradingStrategyBacktestRequest takes the strategy from the path; its sources, conditions and trading mode come from the strategy itself.
type ContractTradingStrategyBacktestRequest struct {
	Symbol               string                              `json:"symbol"`
	StartTime            time.Time                           `json:"startTime"`
	EndTime              time.Time                           `json:"endTime"`
	InitialCapital       submitteddecimal.SubmittedDecimalVo `json:"initialCapital"`
	PositionSizingMode   string                              `json:"positionSizingMode"`
	PositionSizingValue  submitteddecimal.SubmittedDecimalVo `json:"positionSizingValue"`
	StopLossPercentage   submitteddecimal.SubmittedDecimalVo `json:"stopLossPercentage"`
	TakeProfitPercentage submitteddecimal.SubmittedDecimalVo `json:"takeProfitPercentage"`
	EntryCostPercentage  submitteddecimal.SubmittedDecimalVo `json:"entryCostPercentage"`
	ExitCostPercentage   submitteddecimal.SubmittedDecimalVo `json:"exitCostPercentage"`
	// FillTiming is close (default, the signalling bar's close) or nextOpen (the next bar's open).
	FillTiming string `json:"fillTiming"`
	// ValidationStartTime, when given, splits the replay into in-sample and validation parts, each starting from the initial capital.
	ValidationStartTime time.Time                           `json:"validationStartTime"`
	Leverage            submitteddecimal.SubmittedDecimalVo `json:"leverage"`
	SlippagePercentage  submitteddecimal.SubmittedDecimalVo `json:"slippagePercentage"`
	// TradingMode is longShort (blank), longOnly or shortOnly: the directions this replay faces.
	TradingMode string `json:"tradingMode"`
	// MaintenanceMarginRate is carried only to be refused: the symbol's ladder says it.
	MaintenanceMarginRate submitteddecimal.SubmittedDecimalVo `json:"maintenanceMarginRate"`
	// ParameterSweep, when given, replays this request once per combination of its axes.
	ParameterSweep *ParameterSweepRequest `json:"parameterSweep"`
	// WalkForwardValidation, when given with a sweep, rolls that sweep through windows instead of running it once.
	WalkForwardValidation *WalkForwardValidationRequest `json:"walkForwardValidation"`
	BacktestExecutionRequest
}

func (request ContractTradingStrategyBacktestRequest) ToRequestDto() backtest.ContractTradingStrategyBacktestRequestDto {
	return backtest.ContractTradingStrategyBacktestRequestDto{
		Symbol:                request.Symbol,
		StartTime:             request.StartTime,
		EndTime:               request.EndTime,
		InitialCapital:        request.InitialCapital.ToDecimal(),
		PositionSizingMode:    request.PositionSizingMode,
		PositionSizingValue:   request.PositionSizingValue.ToDecimal(),
		StopLossPercentage:    request.StopLossPercentage.ToDecimal(),
		TakeProfitPercentage:  request.TakeProfitPercentage.ToDecimal(),
		EntryCostPercentage:   request.EntryCostPercentage.ToDecimal(),
		ExitCostPercentage:    request.ExitCostPercentage.ToDecimal(),
		FillTiming:            request.FillTiming,
		ValidationStartTime:   request.ValidationStartTime,
		Leverage:              request.Leverage.ToDecimal(),
		SlippagePercentage:    request.SlippagePercentage.ToDecimal(),
		TradingMode:           request.TradingMode,
		MaintenanceMarginRate: request.MaintenanceMarginRate.ToDecimal(),
		Execution:             request.ToExecutionDto(),
		Portfolio:             request.Portfolio.ToDto(),
	}
}
