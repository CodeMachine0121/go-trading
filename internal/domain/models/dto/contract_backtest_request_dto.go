package dto

import (
	"time"

	"github.com/shopspring/decimal"
)

type ContractBacktestRequestDto struct {
	Symbol               string
	AggregationInterval  string
	StartTime            time.Time
	EndTime              time.Time
	Script               string
	Parameters           []StrategyScriptParameterWriteDto
	ParameterValues      []StrategyScriptParameterValueDto
	InitialCapital       decimal.Decimal
	PositionSizingMode   string
	PositionSizingValue  decimal.Decimal
	StopLossPercentage   decimal.Decimal
	TakeProfitPercentage decimal.Decimal
	EntryCostPercentage  decimal.Decimal
	ExitCostPercentage   decimal.Decimal
	// FillTiming is close (blank) or nextOpen.
	FillTiming string
	// ValidationStartTime splits the replay for validation; zero is no split.
	ValidationStartTime time.Time
	// Leverage blank or zero is one.
	Leverage    decimal.Decimal
	TradingMode string
	// SlippagePercentage blank is none.
	SlippagePercentage decimal.Decimal
	// MaintenanceMarginRate is carried only to be refused, since the symbol's margin ladder
	// decides it.
	MaintenanceMarginRate decimal.Decimal
	TimeAllowance         time.Duration
	DefaultWarmupBarCount int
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
