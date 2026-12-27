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

// ToBacktestRunSummaryDto is empty for a sweep, which has no single report to head a list with.
func (resultDto BacktestRunResultDto) ToBacktestRunSummaryDto() BacktestRunSummaryDto {
	switch {
	case resultDto.WalkForwardValidation != nil:
		return BacktestRunSummaryDto{
			CombinedValidationReturnRate: resultDto.WalkForwardValidation.CombinedValidationReturnRate,
			WalkForwardEfficiency:        resultDto.WalkForwardValidation.WalkForwardEfficiency,
		}
	case resultDto.Contract != nil:
		return resultDto.Contract.ToBacktestRunSummaryDto()
	case resultDto.Spot != nil:
		return resultDto.Spot.ToBacktestRunSummaryDto()
	}

	return BacktestRunSummaryDto{}
}

// ToParameterSweepCellDto expects the report of a single replay.
func (resultDto BacktestRunResultDto) ToParameterSweepCellDto(values []decimal.Decimal) ParameterSweepCellDto {
	if resultDto.Contract != nil {
		return resultDto.Contract.ToParameterSweepCellDto(values)
	}

	return resultDto.Spot.ToParameterSweepCellDto(values)
}

func (resultDto BacktestRunResultDto) ToEntity(backtestRunID uint) BacktestRunResult {
	return BacktestRunResult{
		BacktestRunID:               backtestRunID,
		SpotResult:                  resultDto.Spot,
		ContractResult:              resultDto.Contract,
		ParameterSweepResult:        resultDto.ParameterSweep,
		WalkForwardValidationResult: resultDto.WalkForwardValidation,
	}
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

// BacktestRunRequestDto is the request a run replays, kept whole so the run can be replayed later exactly as submitted; exactly one of the four is set.
type BacktestRunRequestDto struct {
	SpotScript              *BacktestRequestDto                        `json:"spotScript,omitempty"`
	ContractScript          *ContractBacktestRequestDto                `json:"contractScript,omitempty"`
	SpotTradingStrategy     *TradingStrategyBacktestRequestDto         `json:"spotTradingStrategy,omitempty"`
	ContractTradingStrategy *ContractTradingStrategyBacktestRequestDto `json:"contractTradingStrategy,omitempty"`
	// ParameterSweep makes the run a sweep over the request above; runs stored before sweeps existed read it as nil.
	ParameterSweep *ParameterSweepDto `json:"parameterSweep,omitempty"`
	// Portfolio spreads the spot request above over several symbols; runs stored before portfolios existed read it as nil.
	Portfolio *BacktestPortfolioDto `json:"portfolio,omitempty"`
	// WalkForwardValidation makes the sweep a walk-forward validation over rolling windows; runs stored before it existed read it as nil.
	WalkForwardValidation *WalkForwardValidationDto `json:"walkForwardValidation,omitempty"`
}

// SpotExecution is how the spot request spends its money; a contract request, which cannot say, reads as the undeclared default.
func (requestDto BacktestRunRequestDto) SpotExecution() BacktestExecutionDto {
	switch {
	case requestDto.SpotScript != nil:
		return requestDto.SpotScript.Execution
	case requestDto.SpotTradingStrategy != nil:
		return requestDto.SpotTradingStrategy.Execution
	}

	return BacktestExecutionDto{}
}

// WithinStretch is a copy whose request replays only startTime to endTime, unsplit, sharing nothing the caller could see change.
func (requestDto BacktestRunRequestDto) WithinStretch(startTime time.Time, endTime time.Time) BacktestRunRequestDto {
	stretched := requestDto
	switch {
	case requestDto.SpotScript != nil:
		spotRequest := *requestDto.SpotScript
		spotRequest.StartTime, spotRequest.EndTime, spotRequest.ValidationStartTime = startTime, endTime, time.Time{}
		stretched.SpotScript = &spotRequest
	case requestDto.ContractScript != nil:
		contractRequest := *requestDto.ContractScript
		contractRequest.StartTime, contractRequest.EndTime, contractRequest.ValidationStartTime = startTime, endTime, time.Time{}
		stretched.ContractScript = &contractRequest
	case requestDto.SpotTradingStrategy != nil:
		strategyRequest := *requestDto.SpotTradingStrategy
		strategyRequest.StartTime, strategyRequest.EndTime, strategyRequest.ValidationStartTime = startTime, endTime, time.Time{}
		stretched.SpotTradingStrategy = &strategyRequest
	case requestDto.ContractTradingStrategy != nil:
		strategyRequest := *requestDto.ContractTradingStrategy
		strategyRequest.StartTime, strategyRequest.EndTime, strategyRequest.ValidationStartTime = startTime, endTime, time.Time{}
		stretched.ContractTradingStrategy = &strategyRequest
	}

	return stretched
}

type BacktestRunSubmissionDto struct {
	Kind              string
	Request           BacktestRunRequestDto
	StrategyScriptID  *uint
	TradingStrategyID *uint
	SubjectName       string
}
