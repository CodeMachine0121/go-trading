package backtest

import (
	"context"
	"log"
	"time"
)

// cancellationWatch re-reads a claimed run now and then, so a cancel from any replica stops a replay that is waiting for a compartment or reading candles, not only one that is writing progress.
type cancellationWatch struct {
	backtestRunRepository IBacktestRunRepository
	claimed               BacktestRun
	checkInterval         time.Duration
	// stopRun ends the replay without writing anything more for the run.
	stopRun func()
}

func newCancellationWatch(
	backtestRunRepository IBacktestRunRepository, claimed BacktestRun, checkInterval time.Duration, stopRun func(),
) cancellationWatch {
	return cancellationWatch{
		backtestRunRepository: backtestRunRepository,
		claimed:               claimed,
		checkInterval:         checkInterval,
		stopRun:               stopRun,
	}
}

// Follow returns once the replay is over or the run is no longer this replica's to finish.
func (c cancellationWatch) Follow(replayContext context.Context) {
	statusCheck := time.NewTicker(c.checkInterval)
	defer statusCheck.Stop()

	for {
		select {
		case <-replayContext.Done():
			return
		case <-statusCheck.C:
		}

		readContext, endRead := context.WithTimeout(replayContext, backtestRunWriteTimeout)
		stored, found, readError := c.backtestRunRepository.FindByOwnerAndID(
			readContext, c.claimed.OwnerID, c.claimed.ID)
		endRead()
		if readError != nil {
			if replayContext.Err() == nil {
				log.Printf("backtest run %d could not be checked for a cancel: %v", c.claimed.ID, readError)
			}
			continue
		}
		if !found || !NewBacktestRunDomain(stored).IsRunningOn(c.claimed.ReplicaName) {
			c.stopRun()
			return
		}
	}
}
