package job

import (
	"context"
	"log"
	"time"
)

// SymbolScreeningRunWorkerJob screens on the duty replica only, which keeps the whole system to one run at a time; losing duty or stopping cuts the run off as interrupted.
type SymbolScreeningRunWorkerJob struct {
	*workerRound
}

func NewSymbolScreeningRunWorkerJob(
	screeningRuns ISymbolScreeningRunner,
	jobLeadershipUseCase IJobLeadershipReader,
	interval time.Duration,
) *SymbolScreeningRunWorkerJob {
	return &SymbolScreeningRunWorkerJob{workerRound: newWorkerRound(newRepeatingRound(interval,
		func(executionContext context.Context) {
			if !jobLeadershipUseCase.IsLeader() {
				screeningRuns.StopRunner()

				return
			}

			started, claimError := screeningRuns.RunClaimedScreening(executionContext)
			if claimError != nil {
				log.Printf("symbol screening runs could not be claimed this round: %v", claimError)
			}
			if started {
				log.Printf("symbol screening worker started a run")
			}
		}), screeningRuns.StopRunner)}
}
