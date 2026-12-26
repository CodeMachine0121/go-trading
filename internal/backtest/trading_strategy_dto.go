package backtest

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// ContractTradingStrategyBacktestRequestDto takes sources, conditions and kind from the trading
// strategy; the rest, the trading mode included, is per replay.
type ContractTradingStrategyBacktestRequestDto struct {
	Symbol    string    `json:"Symbol"`
	StartTime time.Time `json:"StartTime"`
	EndTime   time.Time `json:"EndTime"`

	SignalSources                 []ResolvedSignalSourceDto                   `json:"SignalSources"`
	BuyCondition                  tradingstrategy.TradingStrategyConditionDto `json:"BuyCondition"`
	SellCondition                 tradingstrategy.TradingStrategyConditionDto `json:"SellCondition"`
	TradingStrategyMarketDataKind string                                      `json:"TradingStrategyMarketDataKind"`

	InitialCapital       decimal.Decimal `json:"InitialCapital"`
	PositionSizingMode   string          `json:"PositionSizingMode"`
	PositionSizingValue  decimal.Decimal `json:"PositionSizingValue"`
	StopLossPercentage   decimal.Decimal `json:"StopLossPercentage"`
	TakeProfitPercentage decimal.Decimal `json:"TakeProfitPercentage"`
	EntryCostPercentage  decimal.Decimal `json:"EntryCostPercentage"`
	ExitCostPercentage   decimal.Decimal `json:"ExitCostPercentage"`
	// FillTiming is close (blank) or nextOpen.
	FillTiming string `json:"FillTiming"`
	// ValidationStartTime splits the replay for validation; zero is no split.
	ValidationStartTime time.Time       `json:"ValidationStartTime"`
	Leverage            decimal.Decimal `json:"Leverage"`
	SlippagePercentage  decimal.Decimal `json:"SlippagePercentage"`
	// MaintenanceMarginRate is carried only to be refused, since the symbol's margin ladder
	// decides it.
	MaintenanceMarginRate decimal.Decimal `json:"MaintenanceMarginRate"`
	// TradingMode is longShort (blank), longOnly or shortOnly: the directions this replay faces.
	TradingMode string `json:"TradingMode"`
	// LegacyTradingStrategyTradingMode is the mode a replay queued before trading strategies stopped holding one was stored under; it stands in when TradingMode is blank, so such a run replays as recorded.
	LegacyTradingStrategyTradingMode string        `json:"TradingStrategyTradingMode,omitempty"`
	TimeAllowance                    time.Duration `json:"TimeAllowance"`
	DefaultWarmupBarCount            int           `json:"DefaultWarmupBarCount"`
	// Execution and Portfolio are carried only to be refused, since only a spot replay takes them.
	Execution BacktestExecutionDto  `json:"Execution,omitzero"`
	Portfolio *BacktestPortfolioDto `json:"Portfolio,omitempty"`
}

func (requestDto ContractTradingStrategyBacktestRequestDto) ToContractBacktestRequestDto(
	paceAggregationInterval string,
) ContractBacktestRequestDto {
	return ContractBacktestRequestDto{
		Symbol:                requestDto.Symbol,
		AggregationInterval:   paceAggregationInterval,
		StartTime:             requestDto.StartTime,
		EndTime:               requestDto.EndTime,
		InitialCapital:        requestDto.InitialCapital,
		PositionSizingMode:    requestDto.PositionSizingMode,
		PositionSizingValue:   requestDto.PositionSizingValue,
		StopLossPercentage:    requestDto.StopLossPercentage,
		TakeProfitPercentage:  requestDto.TakeProfitPercentage,
		EntryCostPercentage:   requestDto.EntryCostPercentage,
		ExitCostPercentage:    requestDto.ExitCostPercentage,
		FillTiming:            requestDto.FillTiming,
		ValidationStartTime:   requestDto.ValidationStartTime,
		Leverage:              requestDto.Leverage,
		TradingMode:           requestDto.tradingMode(),
		SlippagePercentage:    requestDto.SlippagePercentage,
		MaintenanceMarginRate: requestDto.MaintenanceMarginRate,
		TimeAllowance:         requestDto.TimeAllowance,
		DefaultWarmupBarCount: requestDto.DefaultWarmupBarCount,
		Execution:             requestDto.Execution,
		Portfolio:             requestDto.Portfolio,
	}
}

// WarmingUpByDefault fills in the server's default warm-up when the request names none, so judging a replay and running it read the same stretch.
func (requestDto ContractTradingStrategyBacktestRequestDto) WarmingUpByDefault(defaultWarmupBarCount int) ContractTradingStrategyBacktestRequestDto {
	if requestDto.DefaultWarmupBarCount == 0 {
		requestDto.DefaultWarmupBarCount = defaultWarmupBarCount
	}

	return requestDto
}

// tradingMode falls back to the key a replay queued before the upgrade stored its mode under.
func (requestDto ContractTradingStrategyBacktestRequestDto) tradingMode() string {
	if requestDto.TradingMode == "" {
		return requestDto.LegacyTradingStrategyTradingMode
	}

	return requestDto.TradingMode
}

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
