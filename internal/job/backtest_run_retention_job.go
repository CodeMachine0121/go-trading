package job

import (
	"context"
	"log"
	"time"
)

// BacktestRunRetentionInterval is hourly: runs are kept for days, so clearing them out is not urgent.
const BacktestRunRetentionInterval = time.Hour

// BacktestRunRetentionJob clears out runs that ended longer ago than the retention; it works only on duty.
type BacktestRunRetentionJob struct {
	*repeatingRound
}

func NewBacktestRunRetentionJob(
	backtestRunUseCase IExpiredBacktestRunDeleter,
	jobLeadershipUseCase IJobLeadershipReader,
	interval time.Duration,
) *BacktestRunRetentionJob {
	return &BacktestRunRetentionJob{repeatingRound: newRepeatingRoundOnDuty(jobLeadershipUseCase, interval,
		func(ctx context.Context) {
			deleted, err := backtestRunUseCase.DeleteExpiredRuns(ctx)
			if err != nil {
				log.Printf("expired backtest runs could not be cleared: %v", err)

				return
			}
			if deleted > 0 {
				log.Printf("cleared %d expired backtest run(s)", deleted)
			}
		})}
}
