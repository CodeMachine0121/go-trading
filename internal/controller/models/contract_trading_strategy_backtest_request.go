package models

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
)

// ContractTradingStrategyBacktestRequest takes the strategy from the path; its sources, conditions and trading mode come from the strategy itself.
type ContractTradingStrategyBacktestRequest struct {
	Symbol               string          `json:"symbol"`
	StartTime            time.Time       `json:"startTime"`
	EndTime              time.Time       `json:"endTime"`
	InitialCapital       decimal.Decimal `json:"initialCapital"`
	PositionSizingMode   string          `json:"positionSizingMode"`
	PositionSizingValue  decimal.Decimal `json:"positionSizingValue"`
	StopLossPercentage   decimal.Decimal `json:"stopLossPercentage"`
	TakeProfitPercentage decimal.Decimal `json:"takeProfitPercentage"`
	EntryCostPercentage  decimal.Decimal `json:"entryCostPercentage"`
	ExitCostPercentage   decimal.Decimal `json:"exitCostPercentage"`
	// FillTiming is close (default, the signalling bar's close) or nextOpen (the next bar's open).
	FillTiming string `json:"fillTiming"`
	// ValidationStartTime, when given, splits the replay into in-sample and validation parts, each starting from the initial capital.
	ValidationStartTime time.Time       `json:"validationStartTime"`
	Leverage            decimal.Decimal `json:"leverage"`
	SlippagePercentage  decimal.Decimal `json:"slippagePercentage"`
	// TradingMode is longShort (blank), longOnly or shortOnly: the directions this replay faces.
	TradingMode string `json:"tradingMode"`
	// MaintenanceMarginRate is carried only to be refused: the symbol's ladder says it.
	MaintenanceMarginRate decimal.Decimal `json:"maintenanceMarginRate"`
	// ParameterSweep, when given, replays this request once per combination of its axes.
	ParameterSweep *ParameterSweepRequest `json:"parameterSweep"`
	// WalkForwardValidation, when given with a sweep, rolls that sweep through windows instead of running it once.
	WalkForwardValidation *WalkForwardValidationRequest `json:"walkForwardValidation"`
	BacktestExecutionRequest
}

func (request ContractTradingStrategyBacktestRequest) ToRequestDto() dto.ContractTradingStrategyBacktestRequestDto {
	return dto.ContractTradingStrategyBacktestRequestDto{
		Symbol:                request.Symbol,
		StartTime:             request.StartTime,
		EndTime:               request.EndTime,
		InitialCapital:        request.InitialCapital,
		PositionSizingMode:    request.PositionSizingMode,
		PositionSizingValue:   request.PositionSizingValue,
		StopLossPercentage:    request.StopLossPercentage,
		TakeProfitPercentage:  request.TakeProfitPercentage,
		EntryCostPercentage:   request.EntryCostPercentage,
		ExitCostPercentage:    request.ExitCostPercentage,
		FillTiming:            request.FillTiming,
		ValidationStartTime:   request.ValidationStartTime,
		Leverage:              request.Leverage,
		SlippagePercentage:    request.SlippagePercentage,
		TradingMode:           request.TradingMode,
		MaintenanceMarginRate: request.MaintenanceMarginRate,
		Execution:             request.ToExecutionDto(),
		Portfolio:             request.Portfolio.ToDto(),
	}
}
