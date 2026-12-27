package job

import (
	"context"
	"log"
	"time"
)

// SymbolScreeningRunWorkerJob screens on the duty replica only, which keeps the whole system to one run at a time; losing duty or stopping cuts the run off as interrupted.
type SymbolScreeningRunWorkerJob struct {
	*repeatingRound
	screeningRuns ISymbolScreeningRunner
	finished      chan struct{}
}

func NewSymbolScreeningRunWorkerJob(
	screeningRuns ISymbolScreeningRunner,
	jobLeadershipUseCase IJobLeadershipReader,
	interval time.Duration,
) *SymbolScreeningRunWorkerJob {
	return &SymbolScreeningRunWorkerJob{
		repeatingRound: newRepeatingRound(interval, func(executionContext context.Context) {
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
		}),
		screeningRuns: screeningRuns,
		finished:      make(chan struct{}),
	}
}

func (workerJob *SymbolScreeningRunWorkerJob) Start(executionContext context.Context) {
	workerJob.repeatingRound.Start(executionContext)
	go func() {
		<-workerJob.repeatingRound.Finished()
		workerJob.screeningRuns.StopRunner()
		close(workerJob.finished)
	}()
}

func (workerJob *SymbolScreeningRunWorkerJob) Finished() <-chan struct{} {
	return workerJob.finished
}
