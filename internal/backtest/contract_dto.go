package backtest

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// ContractBacktestRequestDto is one contract replay as asked for. It is stored with the run, so its JSON keys never
// change.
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
func (c ContractBacktestRequestDto) ToBacktestRequestDto() BacktestRequestDto {
	return BacktestRequestDto{
		Symbol:                c.Symbol,
		AggregationInterval:   c.AggregationInterval,
		StartTime:             c.StartTime,
		EndTime:               c.EndTime,
		Script:                c.Script,
		Parameters:            c.Parameters,
		ParameterValues:       c.ParameterValues,
		InitialCapital:        c.InitialCapital,
		PositionSizingMode:    c.PositionSizingMode,
		PositionSizingValue:   c.PositionSizingValue,
		StopLossPercentage:    c.StopLossPercentage,
		TakeProfitPercentage:  c.TakeProfitPercentage,
		EntryCostPercentage:   c.EntryCostPercentage,
		ExitCostPercentage:    c.ExitCostPercentage,
		SlippagePercentage:    c.SlippagePercentage,
		FillTiming:            c.FillTiming,
		ValidationStartTime:   c.ValidationStartTime,
		TimeAllowance:         c.TimeAllowance,
		DefaultWarmupBarCount: c.DefaultWarmupBarCount,
	}
}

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

func (c ContractBacktestResultDto) ToBacktestRunSummaryDto() BacktestRunSummaryDto {
	return BacktestRunSummaryDto{
		TotalReturnRate: c.Summary.TotalReturnRate,
		MaximumDrawdown: c.Summary.MaximumDrawdown,
		TradeCount:      c.Summary.PositionOpenCount,
	}
}

// ToParameterSweepCellDto keeps the summaries only, so a matrix of many cells stays small.
func (c ContractBacktestResultDto) ToParameterSweepCellDto(values []decimal.Decimal) ParameterSweepCellDto {
	summary := c.Summary
	cellDto := ParameterSweepCellDto{Values: values, Summary: &ParameterSweepSummaryDto{Contract: &summary}}
	if c.InSample != nil {
		inSampleSummary := c.InSample.Summary
		cellDto.InSampleSummary = &ParameterSweepSummaryDto{Contract: &inSampleSummary}
	}
	if c.Validation != nil {
		validationSummary := c.Validation.Summary
		cellDto.ValidationSummary = &ParameterSweepSummaryDto{Contract: &validationSummary}
	}

	return cellDto
}

// ContractBacktestSummaryDto is a contract replay in figures; it is stored with the run's report.
type ContractBacktestSummaryDto struct {
	BacktestTradeStatisticsDto
	BacktestRiskAdjustedReturnDto
	BacktestBuyAndHoldBenchmarkDto
	InitialCapital       decimal.Decimal `json:"initialCapital"`
	FinalEquity          decimal.Decimal `json:"finalEquity"`
	TotalReturnRate      float64         `json:"totalReturnRate"`
	MaximumDrawdown      float64         `json:"maximumDrawdown"`
	WinRate              *float64        `json:"winRate"`
	PositionOpenCount    int             `json:"positionOpenCount"`
	StopLossExitCount    int             `json:"stopLossExitCount"`
	TakeProfitExitCount  int             `json:"takeProfitExitCount"`
	LiquidationExitCount int             `json:"liquidationExitCount"`
	TotalTransactionCost decimal.Decimal `json:"totalTransactionCost"`
	// TotalFundingFee is net paid; negative is net income.
	TotalFundingFee decimal.Decimal `json:"totalFundingFee"`
	LongTradeCount  int             `json:"longTradeCount"`
	// LongWinRate and ShortWinRate are nil when that side never finished a trade.
	LongWinRate     *float64 `json:"longWinRate"`
	ShortTradeCount int      `json:"shortTradeCount"`
	ShortWinRate    *float64 `json:"shortWinRate"`
	// BlockedOpeningCount counts openings refused by venue rules (minimum quantity, minimum
	// notional, tier leverage), not ones the cash could not afford.
	BlockedOpeningCount    int                                `json:"blockedOpeningCount"`
	ConflictedCandleCount  int                                `json:"conflictedCandleCount"`
	MaintenanceMarginBasis position.MaintenanceMarginBasisDto `json:"maintenanceMarginBasis"`
}
