package backtest

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// TradingStrategyBacktestRequestDto has no interval because each signal source carries its own.
type TradingStrategyBacktestRequestDto struct {
	Symbol string `json:"Symbol"`
	// StartTime and EndTime are inclusive; a future end is read as now.
	StartTime time.Time `json:"StartTime"`
	EndTime   time.Time `json:"EndTime"`
	// SignalSources arrive with scripts already resolved and access-checked by the application.
	SignalSources []ResolvedSignalSourceDto `json:"SignalSources"`
	// TradingStrategyMarketDataKind lets contract trading strategies be refused here.
	TradingStrategyMarketDataKind string                                      `json:"TradingStrategyMarketDataKind"`
	BuyCondition                  tradingstrategy.TradingStrategyConditionDto `json:"BuyCondition"`
	SellCondition                 tradingstrategy.TradingStrategyConditionDto `json:"SellCondition"`
	// InitialCapital must be above zero.
	InitialCapital      decimal.Decimal `json:"InitialCapital"`
	PositionSizingMode  string          `json:"PositionSizingMode"`
	PositionSizingValue decimal.Decimal `json:"PositionSizingValue"`
	// StopLossPercentage and TakeProfitPercentage are optional; zero means no such exit.
	StopLossPercentage   decimal.Decimal `json:"StopLossPercentage"`
	TakeProfitPercentage decimal.Decimal `json:"TakeProfitPercentage"`
	// TradingMode is carried only so a request for an unsupported mode can be refused.
	TradingMode string `json:"TradingMode"`
	// Leverage of nothing, zero or one means fully paid; anything above one is carried only
	// to be refused.
	Leverage decimal.Decimal `json:"Leverage"`
	// MaintenanceMarginRate is carried only to be refused, since an unleveraged account
	// cannot be liquidated.
	MaintenanceMarginRate decimal.Decimal `json:"MaintenanceMarginRate"`
	// EntryCostPercentage and ExitCostPercentage are optional; a missing exit cost defaults
	// to the entry cost.
	EntryCostPercentage decimal.Decimal `json:"EntryCostPercentage"`
	ExitCostPercentage  decimal.Decimal `json:"ExitCostPercentage"`
	// SlippagePercentage is optional; zero means every fill lands at its own price.
	SlippagePercentage decimal.Decimal `json:"SlippagePercentage"`
	// FillTiming is close (blank) or nextOpen.
	FillTiming string `json:"FillTiming"`
	// ValidationStartTime splits the replay for validation; zero is no split.
	ValidationStartTime   time.Time     `json:"ValidationStartTime"`
	TimeAllowance         time.Duration `json:"TimeAllowance"`
	DefaultWarmupBarCount int           `json:"DefaultWarmupBarCount"`
	// Execution is blank for a single position; stored requests leave it out then, as they did before it existed.
	Execution BacktestExecutionDto `json:"Execution,omitzero"`
}

// ResolvedSignalSourceDto has its script pre-fetched because read access is checked outside
// the replay.
type ResolvedSignalSourceDto struct {
	Label               string                                           `json:"Label"`
	AggregationInterval string                                           `json:"AggregationInterval"`
	Script              string                                           `json:"Script"`
	MarketDataKind      string                                           `json:"MarketDataKind"`
	Parameters          []strategyscript.StrategyScriptParameterWriteDto `json:"Parameters"`
	ParameterValues     []strategyscript.StrategyScriptParameterValueDto `json:"ParameterValues"`
}

// ToBacktestRequestDto builds the shared replay conditions once the signal sources' replay pace
// interval is known; scripts and parameters stay per source.
func (requestDto TradingStrategyBacktestRequestDto) ToBacktestRequestDto(
	paceAggregationInterval string,
) BacktestRequestDto {
	return BacktestRequestDto{
		Symbol:               requestDto.Symbol,
		AggregationInterval:  paceAggregationInterval,
		StartTime:            requestDto.StartTime,
		EndTime:              requestDto.EndTime,
		InitialCapital:       requestDto.InitialCapital,
		PositionSizingMode:   requestDto.PositionSizingMode,
		PositionSizingValue:  requestDto.PositionSizingValue,
		TradingMode:          requestDto.TradingMode,
		StopLossPercentage:   requestDto.StopLossPercentage,
		TakeProfitPercentage: requestDto.TakeProfitPercentage,

		Leverage:              requestDto.Leverage,
		MaintenanceMarginRate: requestDto.MaintenanceMarginRate,

		EntryCostPercentage:   requestDto.EntryCostPercentage,
		ExitCostPercentage:    requestDto.ExitCostPercentage,
		SlippagePercentage:    requestDto.SlippagePercentage,
		FillTiming:            requestDto.FillTiming,
		ValidationStartTime:   requestDto.ValidationStartTime,
		TimeAllowance:         requestDto.TimeAllowance,
		DefaultWarmupBarCount: requestDto.DefaultWarmupBarCount,
		Execution:             requestDto.Execution,
	}
}
