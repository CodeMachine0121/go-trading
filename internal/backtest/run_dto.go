package backtest

import (
	"encoding/json"
	"time"

	"github.com/shopspring/decimal"
)

// BacktestRunDto is a run without its report.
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
	// ExecutionMode is singlePosition or dcaAccumulation; everything but an accumulating spot replay is a single
	// position.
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
	// WalkForwardValidation is nil, and left out, for anything but a walk-forward validation, whose parameterSweep then
	// counts the cells of each window's sweep; read it first.
	WalkForwardValidation *WalkForwardValidationDescriptionDto `json:"walkForwardValidation,omitempty"`
	// TotalReturnRate, MaximumDrawdown and TradeCount are nil until the run succeeds, and always for a sweep.
	TotalReturnRate *float64 `json:"totalReturnRate"`
	MaximumDrawdown *float64 `json:"maximumDrawdown"`
	TradeCount      *int     `json:"tradeCount"`
	FailureReason   string   `json:"failureReason"`
}

// BacktestRunDetailDto adds the report, null until the run succeeded.
type BacktestRunDetailDto struct {
	BacktestRunDto
	Result *BacktestRunResultDto `json:"result"`
}

// BacktestRunResultDto holds at most one kind of report.
type BacktestRunResultDto struct {
	Spot           *BacktestResultDto
	Contract       *ContractBacktestResultDto
	ParameterSweep *ParameterSweepResultDto
	// WalkForwardValidation is the windows of a walk-forward validation, which keeps no sweep matrix.
	WalkForwardValidation *WalkForwardValidationResultDto
}

// MarshalJSON writes the one report present as itself, so a run's result reads exactly like the on-demand answer.
func (b BacktestRunResultDto) MarshalJSON() ([]byte, error) {
	if b.WalkForwardValidation != nil {
		return json.Marshal(b.WalkForwardValidation)
	}
	if b.ParameterSweep != nil {
		return json.Marshal(b.ParameterSweep)
	}
	if b.Contract != nil {
		return json.Marshal(b.Contract)
	}
	if b.Spot != nil {
		return json.Marshal(b.Spot)
	}

	return []byte("null"), nil
}

// ToBacktestRunSummaryDto is empty for a sweep, which has no single report to head a list with.
func (b BacktestRunResultDto) ToBacktestRunSummaryDto() BacktestRunSummaryDto {
	switch {
	case b.WalkForwardValidation != nil:
		return BacktestRunSummaryDto{
			CombinedValidationReturnRate: b.WalkForwardValidation.CombinedValidationReturnRate,
			WalkForwardEfficiency:        b.WalkForwardValidation.WalkForwardEfficiency,
		}
	case b.Contract != nil:
		return b.Contract.ToBacktestRunSummaryDto()
	case b.Spot != nil:
		return b.Spot.ToBacktestRunSummaryDto()
	}

	return BacktestRunSummaryDto{}
}

// ToParameterSweepCellDto expects the report of a single replay.
func (b BacktestRunResultDto) ToParameterSweepCellDto(values []decimal.Decimal) ParameterSweepCellDto {
	if b.Contract != nil {
		return b.Contract.ToParameterSweepCellDto(values)
	}

	return b.Spot.ToParameterSweepCellDto(values)
}

func (b BacktestRunResultDto) ToEntity(backtestRunID uint) BacktestRunResult {
	return BacktestRunResult{
		BacktestRunID:               backtestRunID,
		SpotResult:                  b.Spot,
		ContractResult:              b.Contract,
		ParameterSweepResult:        b.ParameterSweep,
		WalkForwardValidationResult: b.WalkForwardValidation,
	}
}

// BacktestRunPageDto is the newest runs that match, with the count of all of them.
type BacktestRunPageDto struct {
	Runs       []BacktestRunDto `json:"runs"`
	TotalCount int64            `json:"totalCount"`
}

// BacktestRunListQueryDto narrows a person's runs; a blank or zero filter matches everything.
type BacktestRunListQueryDto struct {
	Status            string
	StrategyScriptID  uint
	TradingStrategyID uint
	Limit             int
}

// BacktestRunSummaryDto is the figures a list shows, kept on the run so that no report has to be read for them.
type BacktestRunSummaryDto struct {
	TotalReturnRate float64
	MaximumDrawdown float64
	TradeCount      int
	// CombinedValidationReturnRate and WalkForwardEfficiency are a walk-forward validation's two figures; nil cannot be
	// worked out, and always for anything else.
	CombinedValidationReturnRate *float64
	WalkForwardEfficiency        *float64
}

// BacktestRunRequestDto is the request a run replays, kept whole so the run can be replayed later exactly as submitted;
// exactly one of the four is set.
type BacktestRunRequestDto struct {
	SpotScript              *BacktestRequestDto                        `json:"spotScript,omitempty"`
	ContractScript          *ContractBacktestRequestDto                `json:"contractScript,omitempty"`
	SpotTradingStrategy     *TradingStrategyBacktestRequestDto         `json:"spotTradingStrategy,omitempty"`
	ContractTradingStrategy *ContractTradingStrategyBacktestRequestDto `json:"contractTradingStrategy,omitempty"`
	// ParameterSweep makes the run a sweep over the request above; runs stored before sweeps existed read it as nil.
	ParameterSweep *ParameterSweepDto `json:"parameterSweep,omitempty"`
	// Portfolio spreads the spot request above over several symbols; runs stored before portfolios existed read it as
	// nil.
	Portfolio *BacktestPortfolioDto `json:"portfolio,omitempty"`
	// WalkForwardValidation makes the sweep a walk-forward validation over rolling windows; runs stored before it
	// existed read it as nil.
	WalkForwardValidation *WalkForwardValidationDto `json:"walkForwardValidation,omitempty"`
}

// SpotExecution is how the spot request spends its money; a contract request, which cannot say, reads as the undeclared
// default.
func (b BacktestRunRequestDto) SpotExecution() BacktestExecutionDto {
	switch {
	case b.SpotScript != nil:
		return b.SpotScript.Execution
	case b.SpotTradingStrategy != nil:
		return b.SpotTradingStrategy.Execution
	}

	return BacktestExecutionDto{}
}

// BacktestRunSubmissionDto is a run to queue, with the name of what it replays as it is called today.
type BacktestRunSubmissionDto struct {
	Kind              string
	Request           BacktestRunRequestDto
	StrategyScriptID  *uint
	TradingStrategyID *uint
	SubjectName       string
}

// BacktestRunSettingsDto is how this replica works through the queue.
type BacktestRunSettingsDto struct {
	// ReplicaName marks the runs this replica works on.
	ReplicaName string
	// TimeAllowance bounds one replay; ParameterSweepTimeAllowance bounds a whole sweep or walk-forward validation.
	TimeAllowance               time.Duration
	ParameterSweepTimeAllowance time.Duration
	// ProgressWriteEveryBars and StatusCheckInterval say how often a run writes how far it is, and how often it looks
	// whether it was cancelled.
	ProgressWriteEveryBars int
	StatusCheckInterval    time.Duration
	WorkerCount            int
	Retention              time.Duration
}
