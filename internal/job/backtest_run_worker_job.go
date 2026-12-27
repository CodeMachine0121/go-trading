package job

import (
	"context"
	"log"
	"time"
)

// BacktestRunWorkerJob fills this replica's worker places from the queue every few seconds, on every replica; once stopped it cuts the runs in flight off and marks them interrupted.
type BacktestRunWorkerJob struct {
	*repeatingRound
	backtestRunUseCase IBacktestRunner
	finished           chan struct{}
}

func NewBacktestRunWorkerJob(
	backtestRunUseCase IBacktestRunner, interval time.Duration,
) *BacktestRunWorkerJob {
	return &BacktestRunWorkerJob{
		repeatingRound: newRepeatingRound(interval, func(executionContext context.Context) {
			started, claimError := backtestRunUseCase.RunClaimedBacktests(executionContext)
			if claimError != nil {
				log.Printf("backtest runs could not be claimed this round: %v", claimError)
			}
			if started > 0 {
				log.Printf("backtest run worker started %d run(s)", started)
			}
		}),
		backtestRunUseCase: backtestRunUseCase,
		finished:           make(chan struct{}),
	}
}

// Start polls until stopped; the runners are cut off only after polling has ended, so none is claimed after the cut.
func (backtestRunWorkerJob *BacktestRunWorkerJob) Start(executionContext context.Context) {
	backtestRunWorkerJob.repeatingRound.Start(executionContext)

	go func() {
		<-backtestRunWorkerJob.repeatingRound.Finished()
		backtestRunWorkerJob.backtestRunUseCase.StopRunners()
		close(backtestRunWorkerJob.finished)
	}()
}

func (backtestRunWorkerJob *BacktestRunWorkerJob) Finished() <-chan struct{} {
	return backtestRunWorkerJob.finished
}
