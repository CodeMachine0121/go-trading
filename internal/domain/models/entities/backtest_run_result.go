package entities

import (
	"github.com/CodeMachine0121/go-trading/internal/backtest"
)

// BacktestRunResult keeps the full report apart from the run, so listing runs never carries equity curves around.
type BacktestRunResult struct {
	BacktestRunID  uint                                `gorm:"column:backtest_run_id;primaryKey"`
	SpotResult     *backtest.BacktestResultDto         `gorm:"column:spot_result;serializer:json;type:jsonb"`
	ContractResult *backtest.ContractBacktestResultDto `gorm:"column:contract_result;serializer:json;type:jsonb"`
	// ParameterSweepResult is the matrix of a sweep, which keeps no single report.
	ParameterSweepResult *backtest.ParameterSweepResultDto `gorm:"column:parameter_sweep_result;serializer:json;type:jsonb"`
	// WalkForwardValidationResult is the windows of a walk-forward validation, which keeps no single report or matrix.
	WalkForwardValidationResult *backtest.WalkForwardValidationResultDto `gorm:"column:walk_forward_validation_result;serializer:json;type:jsonb"`
}

func (backtestRunResult BacktestRunResult) TableName() string {
	return "BacktestRunResults"
}

func (backtestRunResult BacktestRunResult) ToDto() backtest.BacktestRunResultDto {
	return backtest.BacktestRunResultDto{
		Spot:                  backtestRunResult.SpotResult,
		Contract:              backtestRunResult.ContractResult,
		ParameterSweep:        backtestRunResult.ParameterSweepResult,
		WalkForwardValidation: backtestRunResult.WalkForwardValidationResult,
	}
}
