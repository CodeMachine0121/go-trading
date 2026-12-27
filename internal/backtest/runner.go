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
	backtestRunUseCase *BacktestRunUseCase
	backtestRunID      uint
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

func newBacktestRunner(backtestRunUseCase *BacktestRunUseCase, run BacktestRunDomain) *backtestRunner {
	replayContext, stopReplaying := context.WithCancel(context.Background())

	return &backtestRunner{
		backtestRunUseCase: backtestRunUseCase,
		backtestRunID:      run.ToEntity().ID,
		claimedRun:         run,
		replayContext:      replayContext,
		stopReplaying:      stopReplaying,
		backtestRun:        run,
	}
}

func (backtestRunner *backtestRunner) run() {
	service := backtestRunner.backtestRunUseCase
	defer service.runners.End(backtestRunner.backtestRunID)
	defer backtestRunner.stopReplaying()
	defer func() {
		if panicValue := recover(); panicValue != nil {
			log.Printf("backtest run %d panicked: %v\n%s", backtestRunner.backtestRunID, panicValue, debug.Stack())
			backtestRunner.end(ErrBacktestRunBrokeDown, BacktestRunResultDto{})
		}
	}()
	go newCancellationWatch(service.backtestRunRepository, backtestRunner.claimedRun.ToEntity(),
		service.settings.StatusCheckInterval, backtestRunner.cancel).Follow(backtestRunner.replayContext)

	resultDto, replayError := service.replayClaimed(backtestRunner.replayContext, backtestRunner.claimedRun, backtestRunner)
	backtestRunner.end(replayError, resultDto)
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
	if barsSinceWrite >= 0 && barsSinceWrite < backtestRunner.backtestRunUseCase.settings.ProgressWriteEveryBars &&
		completedBarCount != totalBarCount {
		return
	}
	backtestRunner.writtenBarCount = completedBarCount

	writeContext, endWrite := context.WithTimeout(context.Background(), backtestRunWriteTimeout)
	defer endWrite()
	stillRunning, writeError := backtestRunner.backtestRunUseCase.backtestRunRepository.UpdateIfRunning(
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
	defer backtestRunner.progressMutex.Unlock()

	backtestRunner.cancelled = true
	backtestRunner.stopReplaying()
}

func (backtestRunner *backtestRunner) interrupt() {
	backtestRunner.progressMutex.Lock()
	defer backtestRunner.progressMutex.Unlock()

	backtestRunner.interrupted = true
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

	service := backtestRunner.backtestRunUseCase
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
