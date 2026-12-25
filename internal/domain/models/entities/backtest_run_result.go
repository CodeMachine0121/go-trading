package entities

import "github.com/CodeMachine0121/go-trading/internal/domain/models/dto"

// BacktestRunResult keeps the full report apart from the run, so listing runs never carries equity curves around.
type BacktestRunResult struct {
	BacktestRunID  uint                           `gorm:"column:backtest_run_id;primaryKey"`
	SpotResult     *dto.BacktestResultDto         `gorm:"column:spot_result;serializer:json;type:jsonb"`
	ContractResult *dto.ContractBacktestResultDto `gorm:"column:contract_result;serializer:json;type:jsonb"`
	// ParameterSweepResult is the matrix of a sweep, which keeps no single report.
	ParameterSweepResult *dto.ParameterSweepResultDto `gorm:"column:parameter_sweep_result;serializer:json;type:jsonb"`
	// WalkForwardValidationResult is the windows of a walk-forward validation, which keeps no single report or matrix.
	WalkForwardValidationResult *dto.WalkForwardValidationResultDto `gorm:"column:walk_forward_validation_result;serializer:json;type:jsonb"`
}

func (backtestRunResult BacktestRunResult) TableName() string {
	return "BacktestRunResults"
}

func (backtestRunResult BacktestRunResult) ToDto() dto.BacktestRunResultDto {
	return dto.BacktestRunResultDto{
		Spot:                  backtestRunResult.SpotResult,
		Contract:              backtestRunResult.ContractResult,
		ParameterSweep:        backtestRunResult.ParameterSweepResult,
		WalkForwardValidation: backtestRunResult.WalkForwardValidationResult,
	}
}
