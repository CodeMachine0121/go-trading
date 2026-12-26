package backtest

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/position"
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
