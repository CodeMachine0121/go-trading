package config

import "time"

// BacktestRunConfig sets how queued replays are carried out and how long their reports are kept.
type BacktestRunConfig struct {
	WorkerCount      int
	OwnerActiveLimit int
	// TimeAllowance bounds one background replay; it is independent of the on-demand allowance that sits under the
	// reverse proxy's timeout.
	TimeAllowance time.Duration
	Retention     time.Duration
	// PollInterval is how often a replica looks at the queue; the first look after a submit is at most this late.
	PollInterval           time.Duration
	ProgressWriteEveryBars int
	// StatusCheckInterval is how soon a run cancelled on another replica stops using this replica's worker place.
	StatusCheckInterval time.Duration
	// ParameterSweepMaximumCellCount caps the combinations one sweep may replay.
	ParameterSweepMaximumCellCount int
	// ParameterSweepTimeAllowance bounds a whole sweep, all its cells together.
	ParameterSweepTimeAllowance time.Duration
}

func newBacktestRunConfig() BacktestRunConfig {
	return BacktestRunConfig{
		WorkerCount:                    positiveIntWithDefault("BACKTEST_RUN_WORKER_COUNT", 2),
		OwnerActiveLimit:               positiveIntWithDefault("BACKTEST_RUN_OWNER_ACTIVE_LIMIT", 3),
		TimeAllowance:                  positiveDurationWithDefault("BACKTEST_RUN_TIME_ALLOWANCE_MINUTES", 30, time.Minute),
		Retention:                      positiveDurationWithDefault("BACKTEST_RUN_RETENTION_DAYS", 30, 24*time.Hour),
		PollInterval:                   positiveDurationWithDefault("BACKTEST_RUN_POLL_INTERVAL_SECONDS", 2, time.Second),
		ProgressWriteEveryBars:         positiveIntWithDefault("BACKTEST_RUN_PROGRESS_WRITE_EVERY_BARS", 100),
		StatusCheckInterval:            positiveDurationWithDefault("BACKTEST_RUN_STATUS_CHECK_INTERVAL_SECONDS", 2, time.Second),
		ParameterSweepMaximumCellCount: positiveIntWithDefault("BACKTEST_PARAMETER_SWEEP_MAXIMUM_CELL_COUNT", 100),
		ParameterSweepTimeAllowance:    positiveDurationWithDefault("BACKTEST_PARAMETER_SWEEP_TIME_ALLOWANCE_MINUTES", 120, time.Minute),
	}
}
