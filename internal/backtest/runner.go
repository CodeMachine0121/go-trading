package backtest

import (
	"context"
	"log"
	"runtime/debug"
	"sync"
	"time"
)

// backtestRunWriteTimeout keeps a stuck database from holding a runner, and with it a graceful stop, forever.
const backtestRunWriteTimeout = 10 * time.Second

type backtestRunner struct {
	backtestRunService *BacktestRunService
	backtestRunID      uint
	ownerID            uint
	// claimedRun is the run as it was claimed, which nothing changes while it is replayed.
	claimedRun BacktestRunDomain
	// replayContext is not derived from any request, so the replay outlives the submit.
	replayContext context.Context
	stopReplaying context.CancelFunc
	// progressMutex guards the run's state, which the proxy's reader goroutine may still be advancing after a cancel or a timeout.
	progressMutex   sync.Mutex
	backtestRun     BacktestRunDomain
	writtenBarCount int
	ended           bool
	interrupted     bool
	cancelled       bool
}

func newBacktestRunner(backtestRunService *BacktestRunService, run BacktestRunDomain) *backtestRunner {
	replayContext, stopReplaying := context.WithCancel(context.Background())
	claimed := run.ToEntity()

	return &backtestRunner{
		backtestRunService: backtestRunService,
		backtestRunID:      claimed.ID,
		ownerID:            claimed.OwnerID,
		claimedRun:         run,
		replayContext:      replayContext,
		stopReplaying:      stopReplaying,
		backtestRun:        run,
	}
}

func (backtestRunner *backtestRunner) run() {
	service := backtestRunner.backtestRunService
	defer service.runnerEnded(backtestRunner.backtestRunID)
	defer backtestRunner.stopReplaying()
	defer func() {
		if panicValue := recover(); panicValue != nil {
			log.Printf("backtest run %d panicked: %v\n%s", backtestRunner.backtestRunID, panicValue, debug.Stack())
			backtestRunner.end(ErrBacktestRunBrokeDown, BacktestRunResultDto{})
		}
	}()
	go backtestRunner.watchForCancellation()

	resultDto, replayError := service.replayClaimed(backtestRunner.replayContext, backtestRunner.claimedRun, backtestRunner)
	backtestRunner.end(replayError, resultDto)
}

// watchForCancellation re-reads the run now and then, so a cancel from any replica stops a replay that is waiting for a compartment or reading candles, not only one that is writing progress.
func (backtestRunner *backtestRunner) watchForCancellation() {
	service := backtestRunner.backtestRunService
	statusCheck := time.NewTicker(service.statusCheckInterval)
	defer statusCheck.Stop()

	for {
		select {
		case <-backtestRunner.replayContext.Done():
			return
		case <-statusCheck.C:
		}

		readContext, endRead := context.WithTimeout(backtestRunner.replayContext, backtestRunWriteTimeout)
		stored, found, readError := service.backtestRunRepository.FindOneOwned(
			readContext, backtestRunner.ownerID, backtestRunner.backtestRunID)
		endRead()
		if readError != nil {
			if backtestRunner.replayContext.Err() == nil {
				log.Printf("backtest run %d could not be checked for a cancel: %v", backtestRunner.backtestRunID, readError)
			}
			continue
		}
		if !found || stored.Status != string(BacktestRunRunning) || stored.ReplicaName != service.replicaName {
			backtestRunner.cancel()
			return
		}
	}
}

// ReplayAdvanced lands progress every so many bars; a refused write means the run is no longer running (cancelled or swept), so the replay is stopped.
func (backtestRunner *backtestRunner) ReplayAdvanced(completedBarCount int, totalBarCount int) {
	backtestRunner.progressMutex.Lock()
	defer backtestRunner.progressMutex.Unlock()

	if backtestRunner.ended || backtestRunner.cancelled {
		return
	}
	backtestRunner.backtestRun = backtestRunner.backtestRun.Advanced(completedBarCount, totalBarCount)
	// Parts of different lengths each count the whole in their own bars, so a shorter one may start below what the last one wrote.
	barsSinceWrite := completedBarCount - backtestRunner.writtenBarCount
	if barsSinceWrite >= 0 && barsSinceWrite < backtestRunner.backtestRunService.progressWriteEveryBars &&
		completedBarCount != totalBarCount {
		return
	}
	backtestRunner.writtenBarCount = completedBarCount

	writeContext, endWrite := context.WithTimeout(context.Background(), backtestRunWriteTimeout)
	defer endWrite()
	stillRunning, writeError := backtestRunner.backtestRunService.backtestRunRepository.UpdateIfRunning(
		writeContext, backtestRunner.backtestRun.ToEntity())
	if writeError != nil {
		log.Printf("backtest run %d progress could not be written: %v", backtestRunner.backtestRunID, writeError)

		return
	}
	if !stillRunning {
		backtestRunner.cancelled = true
		backtestRunner.stopReplaying()
	}
}

// cancel stops a run that has already been ended elsewhere, so nothing more is written for it.
func (backtestRunner *backtestRunner) cancel() {
	backtestRunner.progressMutex.Lock()
	backtestRunner.cancelled = true
	backtestRunner.progressMutex.Unlock()

	backtestRunner.stopReplaying()
}

func (backtestRunner *backtestRunner) interrupt() {
	backtestRunner.progressMutex.Lock()
	backtestRunner.interrupted = true
	backtestRunner.progressMutex.Unlock()

	backtestRunner.stopReplaying()
}

// end derives the ending from the run's current state under the lock; a refused write means the run was cancelled or swept meanwhile, so the report is dropped.
func (backtestRunner *backtestRunner) end(replayError error, resultDto BacktestRunResultDto) {
	backtestRunner.progressMutex.Lock()
	defer backtestRunner.progressMutex.Unlock()

	if backtestRunner.ended {
		return
	}
	backtestRunner.ended = true
	if backtestRunner.cancelled {
		return
	}

	service := backtestRunner.backtestRunService
	now := service.now()
	if replayError == nil {
		backtestRunner.backtestRun = backtestRunner.backtestRun.Succeeded(
			resultDto.ToBacktestRunSummaryDto(), now)
	} else {
		backtestRunner.backtestRun = backtestRunner.backtestRun.FailedFor(replayError, backtestRunner.interrupted, now)
	}
	ending := backtestRunner.backtestRun.ToEntity()

	writeContext, endWrite := context.WithTimeout(context.Background(), backtestRunWriteTimeout)
	defer endWrite()
	writeError := service.transactionRepository.Atomically(writeContext,
		func(transactionContext context.Context) error {
			stillRunning, updateError := service.backtestRunRepository.UpdateIfRunning(transactionContext, ending)
			if updateError != nil || !stillRunning || replayError != nil {
				return updateError
			}

			return service.backtestRunResultRepository.Save(
				transactionContext, resultDto.ToEntity(backtestRunner.backtestRunID))
		})
	if writeError != nil {
		log.Printf("backtest run %d ending could not be written: %v", backtestRunner.backtestRunID, writeError)
	}
}
