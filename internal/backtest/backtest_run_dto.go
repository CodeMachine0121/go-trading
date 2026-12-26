package backtest

import (
	"encoding/json"
	"time"

	"github.com/shopspring/decimal"
)

type BacktestRunDto struct {
	ID              uint      `json:"id"`
	Kind            string    `json:"kind"`
	Status          string    `json:"status"`
	ProgressPercent int       `json:"progressPercent"`
	Symbol          string    `json:"symbol"`
	Interval        string    `json:"interval"`
	StartTime       time.Time `json:"startTime"`
	EndTime         time.Time `json:"endTime"`
	// Leverage and TradingMode are nil for spot replays.
	Leverage    *decimal.Decimal `json:"leverage"`
	TradingMode *string          `json:"tradingMode"`
	// ExecutionMode is singlePosition or dcaAccumulation; everything but an accumulating spot replay is a single position.
	ExecutionMode     string     `json:"executionMode"`
	StrategyScriptID  *uint      `json:"strategyScriptId"`
	TradingStrategyID *uint      `json:"tradingStrategyId"`
	SubjectName       string     `json:"subjectName"`
	SubmittedAt       time.Time  `json:"submittedAt"`
	StartedAt         *time.Time `json:"startedAt"`
	FinishedAt        *time.Time `json:"finishedAt"`
	// ParameterSweep is nil for a single replay.
	// It is left out of a single replay's answer, which stays exactly as it was before sweeps.
	ParameterSweep *ParameterSweepDescriptionDto `json:"parameterSweep,omitempty"`
	// WalkForwardValidation is nil, and left out, for anything but a walk-forward validation, whose parameterSweep then counts the cells of each window's sweep; read it first.
	WalkForwardValidation *WalkForwardValidationDescriptionDto `json:"walkForwardValidation,omitempty"`
	// TotalReturnRate, MaximumDrawdown and TradeCount are nil until the run succeeds, and always for a sweep.
	TotalReturnRate *float64 `json:"totalReturnRate"`
	MaximumDrawdown *float64 `json:"maximumDrawdown"`
	TradeCount      *int     `json:"tradeCount"`
	FailureReason   string   `json:"failureReason"`
}

type BacktestRunDetailDto struct {
	BacktestRunDto
	Result *BacktestRunResultDto `json:"result"`
}

type BacktestRunResultDto struct {
	Spot           *BacktestResultDto
	Contract       *ContractBacktestResultDto
	ParameterSweep *ParameterSweepResultDto
	// WalkForwardValidation is the windows of a walk-forward validation, which keeps no sweep matrix.
	WalkForwardValidation *WalkForwardValidationResultDto
}

// MarshalJSON writes the one report present as itself, so a run's result reads exactly like the on-demand answer.
func (resultDto BacktestRunResultDto) MarshalJSON() ([]byte, error) {
	if resultDto.WalkForwardValidation != nil {
		return json.Marshal(resultDto.WalkForwardValidation)
	}
	if resultDto.ParameterSweep != nil {
		return json.Marshal(resultDto.ParameterSweep)
	}
	if resultDto.Contract != nil {
		return json.Marshal(resultDto.Contract)
	}
	if resultDto.Spot != nil {
		return json.Marshal(resultDto.Spot)
	}

	return []byte("null"), nil
}

type BacktestRunPageDto struct {
	Runs       []BacktestRunDto `json:"runs"`
	TotalCount int64            `json:"totalCount"`
}

type BacktestRunListQueryDto struct {
	Status            string
	StrategyScriptID  uint
	TradingStrategyID uint
	Limit             int
}

type BacktestRunSummaryDto struct {
	TotalReturnRate float64
	MaximumDrawdown float64
	TradeCount      int
	// CombinedValidationReturnRate and WalkForwardEfficiency are a walk-forward validation's two figures; nil cannot be worked out, and always for anything else.
	CombinedValidationReturnRate *float64
	WalkForwardEfficiency        *float64
}
