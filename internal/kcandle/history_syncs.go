package kcandle

import (
	"context"
	"errors"
	"log"
	"runtime/debug"
	"sync"
	"time"
)

var ErrKCandleHistorySyncRunNotFound = errors.New("k candle history sync run not found")

// kCandleHistorySyncInterrupted is the failure reason for a run cut off by a restart; re-requesting is cheap because stored candles are never fetched twice.
const kCandleHistorySyncInterrupted = "interrupted by restart"

// A progress write gets one attempt since the next chunk rewrites it; the closing write is the run's last word, so it is retried.
const (
	progressWriteAttempts = 1
	endingWriteAttempts   = 3
	betweenWriteAttempts  = 2 * time.Second
)

// KCandleHistorySyncs keeps one market's history syncs findable from before their first fetch to their ending, because
// a multi-year fetch outlives any request. It knows how a run is recorded, not what is fetched.
type KCandleHistorySyncs[Run any] struct {
	// name says in the log and in a broken-down run which market's sync it was.
	name          string
	runRepository IHistorySyncRunRepository[Run]
	now           func() time.Time
	sleep         func(time.Duration)
	capacity      KCandleHistorySyncCapacityDomain
	// startMutex makes counting and recording one step, so two starts cannot both take the last place.
	startMutex sync.Mutex
}

func NewKCandleHistorySyncs[Run any](
	name string,
	runRepository IHistorySyncRunRepository[Run],
	now func() time.Time,
	sleep func(time.Duration),
	capacity KCandleHistorySyncCapacityDomain,
) *KCandleHistorySyncs[Run] {
	return &KCandleHistorySyncs[Run]{
		name: name, runRepository: runRepository, now: now, sleep: sleep, capacity: capacity,
	}
}

// Start writes the run down while there is a place for it. Without a findable run nothing can observe or sweep the
// work, so a caller refused here starts nothing.
func (syncs *KCandleHistorySyncs[Run]) Start(executionContext context.Context, syncRun Run) (Run, error) {
	syncs.startMutex.Lock()
	defer syncs.startMutex.Unlock()

	var notStarted Run
	runningCount, countError := syncs.runRepository.CountRunning(executionContext)
	if countError != nil {
		return notStarted, countError
	}

	if admitError := syncs.capacity.CheckRunningCount(runningCount); admitError != nil {
		return notStarted, admitError
	}

	return syncs.runRepository.Save(executionContext, syncRun)
}

// Carry does the work of a started run and writes down its ending. It deliberately uses a background context, so the
// work survives the caller disconnecting. An error the work returns is this system breaking; a source that refused is
// something the run found out, and is on its progress.
func (syncs *KCandleHistorySyncs[Run]) Carry(
	syncRun IHistorySyncRunDomain[Run], work func(executionContext context.Context) error,
) {
	// An unrecovered panic here would crash the whole process; recover and close the run as failed so it does not stay running until restart.
	defer func() {
		panicValue := recover()
		if panicValue == nil {
			return
		}

		log.Printf("%s %d panicked: %v\n%s", syncs.name, syncRun.ID(), panicValue, debug.Stack())

		syncs.end(syncRun, syncs.name+" broke down")
	}()

	failureReason := ""
	if workError := work(context.Background()); workError != nil {
		failureReason = workError.Error()
	}

	syncs.end(syncRun, failureReason)
}

// SaveProgress writes down where the run has got to, so a slow run can be told from a stalled one.
func (syncs *KCandleHistorySyncs[Run]) SaveProgress(syncRun IHistorySyncRunDomain[Run]) {
	syncs.save(syncRun.ID(), syncRun.InProgress(), progressWriteAttempts)
}

func (syncs *KCandleHistorySyncs[Run]) Get(executionContext context.Context, id uint) (Run, error) {
	var notFound Run
	syncRun, found, findError := syncs.runRepository.FindByID(executionContext, id)
	if findError != nil {
		return notFound, findError
	}
	if !found {
		return notFound, ErrKCandleHistorySyncRunNotFound
	}

	return syncRun, nil
}

// FailInterrupted fails runs left running by replicas no longer alive, since a run lives only in the replica that started it.
func (syncs *KCandleHistorySyncs[Run]) FailInterrupted(
	executionContext context.Context, liveReplicaNames []string,
) (int, error) {
	return syncs.runRepository.FailRunningOutside(
		executionContext, liveReplicaNames, kCandleHistorySyncInterrupted, syncs.now())
}

// end closes the run at what it actually reached, not at the planned total, so an early failure never reads as finished.
// The clock is read now, so the recorded duration is real.
func (syncs *KCandleHistorySyncs[Run]) end(syncRun IHistorySyncRunDomain[Run], failureReason string) {
	syncs.save(syncRun.ID(), syncRun.Ended(
		KCandleHistorySyncEndingVo{FinishedAt: syncs.now(), FailureReason: failureReason}), endingWriteAttempts)
}

// save writes the run up to attempts times, logging each failure; a lost closing write would leave the row running until the next restart sweep.
func (syncs *KCandleHistorySyncs[Run]) save(id uint, syncRun Run, attempts int) {
	for attempt := range attempts {
		_, saveError := syncs.runRepository.Save(context.Background(), syncRun)
		if saveError == nil {
			return
		}

		log.Printf("%s %d could not be brought up to date: %v", syncs.name, id, saveError)

		if attempt+1 < attempts {
			syncs.sleep(betweenWriteAttempts)
		}
	}
}
