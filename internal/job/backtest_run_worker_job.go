package job

import (
	"context"
	"log"
	"time"
)

// BacktestRunWorkerJob fills this replica's worker places from the queue every few seconds, on every replica; once stopped it cuts the runs in flight off and marks them interrupted.
type BacktestRunWorkerJob struct {
	*workerRound
}

func NewBacktestRunWorkerJob(
	backtestRunUseCase IBacktestRunner, interval time.Duration,
) *BacktestRunWorkerJob {
	return &BacktestRunWorkerJob{workerRound: newWorkerRound(newRepeatingRound(interval,
		func(executionContext context.Context) {
			started, claimError := backtestRunUseCase.RunClaimedBacktests(executionContext)
			if claimError != nil {
				log.Printf("backtest runs could not be claimed this round: %v", claimError)
			}
			if started > 0 {
				log.Printf("backtest run worker started %d run(s)", started)
			}
		}), backtestRunUseCase.StopRunners)}
}
