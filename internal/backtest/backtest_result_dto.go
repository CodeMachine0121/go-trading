package backtest

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/position"
)

// BacktestResultDto is never stored, and reports the stretch actually replayed since it can
// differ from the one requested when the end falls in an unfinished interval.
type BacktestResultDto struct {
	Symbol          string             `json:"symbol"`
	Interval        string             `json:"interval"`
	StartTime       time.Time          `json:"startTime"`
	EndTime         time.Time          `json:"endTime"`
	UsedCandleCount int                `json:"usedCandleCount"`
	Summary         BacktestSummaryDto `json:"summary"`
	// ClosedTrades holds only finished round trips, earliest first, and is empty rather than
	// nil when nothing traded.
	ClosedTrades []position.ClosedTradeDto `json:"closedTrades"`
	EquityCurve  []EquityPointDto          `json:"equityCurve"`
	// FillTiming is close or nextOpen.
	FillTiming string `json:"fillTiming"`
	// ValidationStartTime is nil when the replay was not split.
	ValidationStartTime *time.Time `json:"validationStartTime"`
	// InSample and Validation are each replayed independently from the initial capital, and
	// are nil when not split.
	InSample   *BacktestResultDto `json:"inSample,omitempty"`
	Validation *BacktestResultDto `json:"validation,omitempty"`
	// DcaReportDto is nil, and adds no key, unless the replay accumulated.
	*DcaReportDto
	// PortfolioReportDto is nil, and adds no key, unless several symbols were replayed together.
	*PortfolioReportDto
}

func (resultDto BacktestResultDto) ToBacktestRunSummaryDto() BacktestRunSummaryDto {
	return BacktestRunSummaryDto{
		TotalReturnRate: resultDto.Summary.TotalReturnRate,
		MaximumDrawdown: resultDto.Summary.MaximumDrawdown,
		TradeCount:      resultDto.Summary.PositionOpenCount,
	}
}

// ToParameterSweepCellDto keeps the summaries only, so a matrix of many cells stays small.
func (resultDto BacktestResultDto) ToParameterSweepCellDto(values []decimal.Decimal) ParameterSweepCellDto {
	summary := resultDto.Summary
	cellDto := ParameterSweepCellDto{Values: values, Summary: &ParameterSweepSummaryDto{Spot: &summary}}
	if resultDto.InSample != nil {
		inSampleSummary := resultDto.InSample.Summary
		cellDto.InSampleSummary = &ParameterSweepSummaryDto{Spot: &inSampleSummary}
	}
	if resultDto.Validation != nil {
		validationSummary := resultDto.Validation.Summary
		cellDto.ValidationSummary = &ParameterSweepSummaryDto{Spot: &validationSummary}
	}

	return cellDto
}
