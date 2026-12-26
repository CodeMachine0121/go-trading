package backtest

import (
	"time"

	"github.com/shopspring/decimal"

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
