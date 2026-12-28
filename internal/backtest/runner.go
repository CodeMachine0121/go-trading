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

func (b *backtestRunner) run() {
	service := b.backtestRunUseCase
	defer service.runners.End(b.backtestRunID)
	defer b.stopReplaying()
	defer func() {
		if panicValue := recover(); panicValue != nil {
			log.Printf("backtest run %d panicked: %v\n%s", b.backtestRunID, panicValue, debug.Stack())
			b.end(ErrBacktestRunBrokeDown, BacktestRunResultDto{})
		}
	}()
	go newCancellationWatch(service.backtestRunRepository, b.claimedRun.ToEntity(),
		service.settings.StatusCheckInterval, b.cancel).Follow(b.replayContext)

	resultDto, replayError := service.replayClaimed(b.replayContext, b.claimedRun, b)
	b.end(replayError, resultDto)
}

// ReplayAdvanced lands progress every so many bars; a refused write means the run is no longer running (cancelled or swept), so the replay is stopped.
func (b *backtestRunner) ReplayAdvanced(completedBarCount int, totalBarCount int) {
	b.progressMutex.Lock()
	defer b.progressMutex.Unlock()

	if b.ended || b.cancelled {
		return
	}
	b.backtestRun = b.backtestRun.Advanced(completedBarCount, totalBarCount)
	// Parts of different lengths each count the whole in their own bars, so a shorter one may start below what the last one wrote.
	barsSinceWrite := completedBarCount - b.writtenBarCount
	if barsSinceWrite >= 0 && barsSinceWrite < b.backtestRunUseCase.settings.ProgressWriteEveryBars &&
		completedBarCount != totalBarCount {
		return
	}
	b.writtenBarCount = completedBarCount

	writeContext, endWrite := context.WithTimeout(context.Background(), backtestRunWriteTimeout)
	defer endWrite()
	stillRunning, writeError := b.backtestRunUseCase.backtestRunRepository.UpdateIfRunning(
		writeContext, b.backtestRun.ToEntity())
	if writeError != nil {
		log.Printf("backtest run %d progress could not be written: %v", b.backtestRunID, writeError)

		return
	}
	if !stillRunning {
		b.cancelled = true
		b.stopReplaying()
	}
}

// cancel stops a run that has already been ended elsewhere, so nothing more is written for it.
func (b *backtestRunner) cancel() {
	b.progressMutex.Lock()
	defer b.progressMutex.Unlock()

	b.cancelled = true
	b.stopReplaying()
}

func (b *backtestRunner) interrupt() {
	b.progressMutex.Lock()
	defer b.progressMutex.Unlock()

	b.interrupted = true
	b.stopReplaying()
}

// end derives the ending from the run's current state under the lock; a refused write means the run was cancelled or swept meanwhile, so the report is dropped.
func (b *backtestRunner) end(replayError error, resultDto BacktestRunResultDto) {
	b.progressMutex.Lock()
	defer b.progressMutex.Unlock()

	if b.ended {
		return
	}
	b.ended = true
	if b.cancelled {
		return
	}

	service := b.backtestRunUseCase
	now := service.now()
	if replayError == nil {
		b.backtestRun = b.backtestRun.Succeeded(
			resultDto.ToBacktestRunSummaryDto(), now)
	} else {
		b.backtestRun = b.backtestRun.FailedFor(replayError, b.interrupted, now)
	}
	ending := b.backtestRun.ToEntity()

	writeContext, endWrite := context.WithTimeout(context.Background(), backtestRunWriteTimeout)
	defer endWrite()
	writeError := service.transactionRepository.Atomically(writeContext,
		func(transactionContext context.Context) error {
			stillRunning, updateError := service.backtestRunRepository.UpdateIfRunning(transactionContext, ending)
			if updateError != nil || !stillRunning || replayError != nil {
				return updateError
			}

			return service.backtestRunResultRepository.Save(
				transactionContext, resultDto.ToEntity(b.backtestRunID))
		})
	if writeError != nil {
		log.Printf("backtest run %d ending could not be written: %v", b.backtestRunID, writeError)
	}
}
