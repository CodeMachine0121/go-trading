package backtest

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/position"
)

// ContractBacktestResultDto is never stored.
type ContractBacktestResultDto struct {
	Symbol          string                            `json:"symbol"`
	Interval        string                            `json:"interval"`
	TradingMode     string                            `json:"tradingMode"`
	Leverage        decimal.Decimal                   `json:"leverage"`
	StartTime       time.Time                         `json:"startTime"`
	EndTime         time.Time                         `json:"endTime"`
	UsedCandleCount int                               `json:"usedCandleCount"`
	Summary         ContractBacktestSummaryDto        `json:"summary"`
	ClosedTrades    []position.ContractClosedTradeDto `json:"closedTrades"`
	EquityCurve     []EquityPointDto                  `json:"equityCurve"`
	// OpenPositionEntryTime is set only when a position is still held when the replay ends.
	OpenPositionEntryTime *time.Time `json:"openPositionEntryTime,omitempty"`
	// FillTiming is close or nextOpen.
	FillTiming string `json:"fillTiming"`
	// ValidationStartTime is nil when the replay was not split.
	ValidationStartTime *time.Time `json:"validationStartTime"`
	// InSample and Validation are each replayed independently from the initial capital, and
	// are nil when not split.
	InSample   *ContractBacktestResultDto `json:"inSample,omitempty"`
	Validation *ContractBacktestResultDto `json:"validation,omitempty"`
}

func (resultDto ContractBacktestResultDto) ToBacktestRunSummaryDto() BacktestRunSummaryDto {
	return BacktestRunSummaryDto{
		TotalReturnRate: resultDto.Summary.TotalReturnRate,
		MaximumDrawdown: resultDto.Summary.MaximumDrawdown,
		TradeCount:      resultDto.Summary.PositionOpenCount,
	}
}

// ToParameterSweepCellDto keeps the summaries only, so a matrix of many cells stays small.
func (resultDto ContractBacktestResultDto) ToParameterSweepCellDto(values []decimal.Decimal) ParameterSweepCellDto {
	summary := resultDto.Summary
	cellDto := ParameterSweepCellDto{Values: values, Summary: &ParameterSweepSummaryDto{Contract: &summary}}
	if resultDto.InSample != nil {
		inSampleSummary := resultDto.InSample.Summary
		cellDto.InSampleSummary = &ParameterSweepSummaryDto{Contract: &inSampleSummary}
	}
	if resultDto.Validation != nil {
		validationSummary := resultDto.Validation.Summary
		cellDto.ValidationSummary = &ParameterSweepSummaryDto{Contract: &validationSummary}
	}

	return cellDto
}
