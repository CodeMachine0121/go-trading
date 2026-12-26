package backtest

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

type BacktestRequestDto struct {
	Symbol string `json:"Symbol"`
	// AggregationInterval is raw caller input; the domain parses it, including the empty case.
	AggregationInterval string `json:"AggregationInterval"`
	// StartTime and EndTime are inclusive; a future end is read as now.
	StartTime time.Time `json:"StartTime"`
	EndTime   time.Time `json:"EndTime"`
	Script    string    `json:"Script"`
	// Parameters and ParameterValues travel with the run because the replayed script may
	// never have been saved.
	Parameters      []strategyscript.StrategyScriptParameterWriteDto `json:"Parameters"`
	ParameterValues []strategyscript.StrategyScriptParameterValueDto `json:"ParameterValues"`
	// InitialCapital must be above zero.
	InitialCapital decimal.Decimal `json:"InitialCapital"`
	// PositionSizingValue is a percentage or an amount depending on PositionSizingMode, and
	// is ignored when staking everything.
	PositionSizingMode  string          `json:"PositionSizingMode"`
	PositionSizingValue decimal.Decimal `json:"PositionSizingValue"`
	// TradingMode is carried only so a request for an unsupported mode can be refused.
	TradingMode string `json:"TradingMode"`
	// StopLossPercentage and TakeProfitPercentage are optional percentages from entry; zero
	// means no such exit.
	StopLossPercentage   decimal.Decimal `json:"StopLossPercentage"`
	TakeProfitPercentage decimal.Decimal `json:"TakeProfitPercentage"`
	// Leverage of nothing, zero or one means fully paid; anything above one is carried only
	// to be refused.
	Leverage decimal.Decimal `json:"Leverage"`
	// MaintenanceMarginRate is carried only to be refused, since an unleveraged account
	// cannot be liquidated.
	MaintenanceMarginRate decimal.Decimal `json:"MaintenanceMarginRate"`
	// EntryCostPercentage and ExitCostPercentage are optional percentages of traded value; a
	// missing exit cost defaults to the entry cost.
	EntryCostPercentage decimal.Decimal `json:"EntryCostPercentage"`
	ExitCostPercentage  decimal.Decimal `json:"ExitCostPercentage"`
	// SlippagePercentage is an optional percentage every fill moves against the trader; zero
	// means none.
	SlippagePercentage decimal.Decimal `json:"SlippagePercentage"`
	// FillTiming is close (blank) or nextOpen.
	FillTiming string `json:"FillTiming"`
	// ValidationStartTime splits the replay for validation; zero is no split.
	ValidationStartTime time.Time `json:"ValidationStartTime"`
	// TimeAllowance bounds the whole replay; zero sets no bound beyond the caller's context.
	TimeAllowance time.Duration `json:"TimeAllowance"`
	// DefaultWarmupBarCount is read before the stretch when the script declares no look-back count.
	DefaultWarmupBarCount int `json:"DefaultWarmupBarCount"`
	// Execution is blank for a single position; stored requests leave it out then, as they did before it existed.
	Execution BacktestExecutionDto `json:"Execution,omitzero"`
}

// BacktestExecutionDto is how a spot replay spends its money, as declared; its zero value is the single position every replay used before accumulation existed.
type BacktestExecutionDto struct {
	ExecutionMode string `json:"executionMode,omitempty"`
	// AllowScaleIn is nil when undeclared, since accumulating defaults it to true.
	AllowScaleIn     *bool                `json:"allowScaleIn,omitempty"`
	RecurringDeposit *RecurringDepositDto `json:"recurringDeposit,omitempty"`
	OrderSizing      *OrderSizingDto      `json:"orderSizing,omitempty"`
}

// ScaledBy is a copy with every fixed amount of money cut to a share, sharing nothing the caller could see change.
func (executionDto BacktestExecutionDto) ScaledBy(share decimal.Decimal) BacktestExecutionDto {
	if executionDto.RecurringDeposit != nil {
		recurringDeposit := *executionDto.RecurringDeposit
		recurringDeposit.Amount = recurringDeposit.Amount.Mul(share)
		executionDto.RecurringDeposit = &recurringDeposit
	}
	if executionDto.OrderSizing != nil {
		orderSizing := *executionDto.OrderSizing
		orderSizing.Value = orderSizing.Value.Mul(share)
		executionDto.OrderSizing = &orderSizing
	}

	return executionDto
}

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

type BacktestSummaryDto struct {
	BacktestTradeStatisticsDto
	BacktestRiskAdjustedReturnDto
	BacktestBuyAndHoldBenchmarkDto
	InitialCapital decimal.Decimal `json:"initialCapital"`
	// FinalEquity includes the still-open position valued at the last candle's close.
	FinalEquity     decimal.Decimal `json:"finalEquity"`
	TotalReturnRate float64         `json:"totalReturnRate"`
	MaximumDrawdown float64         `json:"maximumDrawdown"`
	// WinRate is nil when nothing closed, so it is not confused with every trade losing.
	WinRate *float64 `json:"winRate"`
	// PositionOpenCount excludes openings skipped for lack of cash and includes the position
	// still open at the end.
	PositionOpenCount int `json:"positionOpenCount"`
	// StopLossExitCount and TakeProfitExitCount count trades closed at the given exit
	// levels; there is no liquidation count because spot replays never borrow.
	StopLossExitCount   int `json:"stopLossExitCount"`
	TakeProfitExitCount int `json:"takeProfitExitCount"`
	// TotalTransactionCost covers both charges on closed trades plus the entry charge of a
	// still-open position; it excludes that position's pending exit charge and any per-order
	// minimum fee.
	TotalTransactionCost decimal.Decimal `json:"totalTransactionCost"`
	// ConflictedCandleCount counts candles where both conditions held and nothing was done;
	// single-script replays always report zero.
	ConflictedCandleCount int `json:"conflictedCandleCount"`
}
