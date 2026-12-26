package backtest

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/user"
)

// BacktestRun is written when a replay request is accepted, so the row itself is the work that replicas claim, callers poll and a restart sweeps up.
type BacktestRun struct {
	ID      uint   `gorm:"column:id;primaryKey;index:idx_backtest_runs_owner_id_id,priority:2,sort:desc;index:idx_backtest_runs_status_id,priority:2"`
	OwnerID uint   `gorm:"column:owner_id;not null;index:idx_backtest_runs_owner_id_id,priority:1"`
	Kind    string `gorm:"column:kind;size:32;not null"`
	// Symbol is every symbol joined with commas for a portfolio.
	Symbol            string              `gorm:"column:symbol;size:255;not null"`
	Interval          string              `gorm:"column:interval;size:8;not null"`
	StartTime         time.Time           `gorm:"column:start_time;type:timestamptz;not null"`
	EndTime           time.Time           `gorm:"column:end_time;type:timestamptz;not null"`
	Leverage          decimal.NullDecimal `gorm:"column:leverage;type:numeric(38,18)"`
	TradingMode       string              `gorm:"column:trading_mode;size:16;not null;default:''"`
	StrategyScriptID  *uint               `gorm:"column:strategy_script_id;index:idx_BacktestRuns_strategy_script_id"`
	TradingStrategyID *uint               `gorm:"column:trading_strategy_id;index:idx_BacktestRuns_trading_strategy_id"`
	SubjectName       string              `gorm:"column:subject_name;type:text;not null;default:''"`
	// Request is the resolved request, scripts included, so a later edit of the script cannot change what this run replays.
	Request           BacktestRunRequestDto `gorm:"column:request;serializer:json;type:jsonb;not null"`
	Status            string                `gorm:"column:status;size:16;not null;index:idx_backtest_runs_status_id,priority:1"`
	CompletedBarCount int                   `gorm:"column:completed_bar_count;not null;default:0"`
	TotalBarCount     int                   `gorm:"column:total_bar_count;not null;default:0"`
	// ReplicaName is the replica running it, so only that replica vanishing marks it interrupted.
	ReplicaName   string `gorm:"column:replica_name;size:255;not null;default:''"`
	FailureReason string `gorm:"column:failure_reason;type:text;not null;default:''"`
	// The headline figures are nil until the run succeeds, so a list never reads the report.
	TotalReturnRate *float64 `gorm:"column:total_return_rate;type:double precision"`
	MaximumDrawdown *float64 `gorm:"column:maximum_drawdown;type:double precision"`
	TradeCount      *int     `gorm:"column:trade_count"`
	// CombinedValidationReturnRate and WalkForwardEfficiency are a finished walk-forward validation's figures, nil when they cannot be worked out and for every other run.
	CombinedValidationReturnRate *float64   `gorm:"column:combined_validation_return_rate;type:double precision"`
	WalkForwardEfficiency        *float64   `gorm:"column:walk_forward_efficiency;type:double precision"`
	SubmittedAt                  time.Time  `gorm:"column:submitted_at;type:timestamptz;not null"`
	StartedAt                    *time.Time `gorm:"column:started_at;type:timestamptz"`
	FinishedAt                   *time.Time `gorm:"column:finished_at;type:timestamptz;index:idx_BacktestRuns_finished_at"`

	Owner  user.User          `gorm:"foreignKey:OwnerID;constraint:fk_Users_backtest_runs,OnDelete:CASCADE"`
	Result *BacktestRunResult `gorm:"foreignKey:BacktestRunID;constraint:fk_BacktestRuns_result,OnDelete:CASCADE"`
}

func (backtestRun BacktestRun) TableName() string {
	return "BacktestRuns"
}

// BacktestRunResult keeps the full report apart from the run, so listing runs never carries equity curves around.
type BacktestRunResult struct {
	BacktestRunID  uint                       `gorm:"column:backtest_run_id;primaryKey"`
	SpotResult     *BacktestResultDto         `gorm:"column:spot_result;serializer:json;type:jsonb"`
	ContractResult *ContractBacktestResultDto `gorm:"column:contract_result;serializer:json;type:jsonb"`
	// ParameterSweepResult is the matrix of a sweep, which keeps no single report.
	ParameterSweepResult *ParameterSweepResultDto `gorm:"column:parameter_sweep_result;serializer:json;type:jsonb"`
	// WalkForwardValidationResult is the windows of a walk-forward validation, which keeps no single report or matrix.
	WalkForwardValidationResult *WalkForwardValidationResultDto `gorm:"column:walk_forward_validation_result;serializer:json;type:jsonb"`
}

func (backtestRunResult BacktestRunResult) TableName() string {
	return "BacktestRunResults"
}

func (backtestRunResult BacktestRunResult) ToDto() BacktestRunResultDto {
	return BacktestRunResultDto{
		Spot:                  backtestRunResult.SpotResult,
		Contract:              backtestRunResult.ContractResult,
		ParameterSweep:        backtestRunResult.ParameterSweepResult,
		WalkForwardValidation: backtestRunResult.WalkForwardValidationResult,
	}
}
