package backtest

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

type ContractBacktestRequestDto struct {
	Symbol               string                                           `json:"Symbol"`
	AggregationInterval  string                                           `json:"AggregationInterval"`
	StartTime            time.Time                                        `json:"StartTime"`
	EndTime              time.Time                                        `json:"EndTime"`
	Script               string                                           `json:"Script"`
	Parameters           []strategyscript.StrategyScriptParameterWriteDto `json:"Parameters"`
	ParameterValues      []strategyscript.StrategyScriptParameterValueDto `json:"ParameterValues"`
	InitialCapital       decimal.Decimal                                  `json:"InitialCapital"`
	PositionSizingMode   string                                           `json:"PositionSizingMode"`
	PositionSizingValue  decimal.Decimal                                  `json:"PositionSizingValue"`
	StopLossPercentage   decimal.Decimal                                  `json:"StopLossPercentage"`
	TakeProfitPercentage decimal.Decimal                                  `json:"TakeProfitPercentage"`
	EntryCostPercentage  decimal.Decimal                                  `json:"EntryCostPercentage"`
	ExitCostPercentage   decimal.Decimal                                  `json:"ExitCostPercentage"`
	// FillTiming is close (blank) or nextOpen.
	FillTiming string `json:"FillTiming"`
	// ValidationStartTime splits the replay for validation; zero is no split.
	ValidationStartTime time.Time `json:"ValidationStartTime"`
	// Leverage blank or zero is one.
	Leverage    decimal.Decimal `json:"Leverage"`
	TradingMode string          `json:"TradingMode"`
	// SlippagePercentage blank is none.
	SlippagePercentage decimal.Decimal `json:"SlippagePercentage"`
	// MaintenanceMarginRate is carried only to be refused, since the symbol's margin ladder
	// decides it.
	MaintenanceMarginRate decimal.Decimal `json:"MaintenanceMarginRate"`
	TimeAllowance         time.Duration   `json:"TimeAllowance"`
	DefaultWarmupBarCount int             `json:"DefaultWarmupBarCount"`
	// Execution and Portfolio are carried only to be refused, since only a spot replay takes them.
	Execution BacktestExecutionDto  `json:"Execution,omitzero"`
	Portfolio *BacktestPortfolioDto `json:"Portfolio,omitempty"`
}

// ToBacktestRequestDto extracts the spot-compatible part so it is validated by the same
// rules as a spot replay.
func (requestDto ContractBacktestRequestDto) ToBacktestRequestDto() BacktestRequestDto {
	return BacktestRequestDto{
		Symbol:                requestDto.Symbol,
		AggregationInterval:   requestDto.AggregationInterval,
		StartTime:             requestDto.StartTime,
		EndTime:               requestDto.EndTime,
		Script:                requestDto.Script,
		Parameters:            requestDto.Parameters,
		ParameterValues:       requestDto.ParameterValues,
		InitialCapital:        requestDto.InitialCapital,
		PositionSizingMode:    requestDto.PositionSizingMode,
		PositionSizingValue:   requestDto.PositionSizingValue,
		StopLossPercentage:    requestDto.StopLossPercentage,
		TakeProfitPercentage:  requestDto.TakeProfitPercentage,
		EntryCostPercentage:   requestDto.EntryCostPercentage,
		ExitCostPercentage:    requestDto.ExitCostPercentage,
		SlippagePercentage:    requestDto.SlippagePercentage,
		FillTiming:            requestDto.FillTiming,
		ValidationStartTime:   requestDto.ValidationStartTime,
		TimeAllowance:         requestDto.TimeAllowance,
		DefaultWarmupBarCount: requestDto.DefaultWarmupBarCount,
	}
}

// WarmingUpByDefault fills in the server's default warm-up when the request names none, so judging a replay and running it read the same stretch.
func (requestDto ContractBacktestRequestDto) WarmingUpByDefault(defaultWarmupBarCount int) ContractBacktestRequestDto {
	if requestDto.DefaultWarmupBarCount == 0 {
		requestDto.DefaultWarmupBarCount = defaultWarmupBarCount
	}

	return requestDto
}
