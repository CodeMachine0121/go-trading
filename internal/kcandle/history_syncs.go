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
func (k *KCandleHistorySyncs[Run]) Start(executionContext context.Context, syncRun Run) (Run, error) {
	k.startMutex.Lock()
	defer k.startMutex.Unlock()

	var notStarted Run
	runningCount, countError := k.runRepository.CountRunning(executionContext)
	if countError != nil {
		return notStarted, countError
	}

	if admitError := k.capacity.CheckRunningCount(runningCount); admitError != nil {
		return notStarted, admitError
	}

	return k.runRepository.Save(executionContext, syncRun)
}

// Carry does the work of a started run and writes down its ending. It deliberately uses a background context, so the
// work survives the caller disconnecting. An error the work returns is this system breaking; a source that refused is
// something the run found out, and is on its progress.
func (k *KCandleHistorySyncs[Run]) Carry(
	syncRun IHistorySyncRunDomain[Run], work func(executionContext context.Context) error,
) {
	// An unrecovered panic here would crash the whole process; recover and close the run as failed so it does not stay running until restart.
	defer func() {
		panicValue := recover()
		if panicValue == nil {
			return
		}

		log.Printf("%s %d panicked: %v\n%s", k.name, syncRun.ID(), panicValue, debug.Stack())

		k.end(syncRun, k.name+" broke down")
	}()

	failureReason := ""
	if workError := work(context.Background()); workError != nil {
		failureReason = workError.Error()
	}

	k.end(syncRun, failureReason)
}

// SaveProgress writes down where the run has got to, so a slow run can be told from a stalled one.
func (k *KCandleHistorySyncs[Run]) SaveProgress(syncRun IHistorySyncRunDomain[Run]) {
	k.save(syncRun.ID(), syncRun.InProgress(), progressWriteAttempts)
}

func (k *KCandleHistorySyncs[Run]) Get(executionContext context.Context, id uint) (Run, error) {
	var notFound Run
	syncRun, found, findError := k.runRepository.FindByID(executionContext, id)
	if findError != nil {
		return notFound, findError
	}
	if !found {
		return notFound, ErrKCandleHistorySyncRunNotFound
	}

	return syncRun, nil
}

// FailInterrupted fails runs left running by replicas no longer alive, since a run lives only in the replica that started it.
func (k *KCandleHistorySyncs[Run]) FailInterrupted(
	executionContext context.Context, liveReplicaNames []string,
) (int, error) {
	return k.runRepository.FailRunningOutside(
		executionContext, liveReplicaNames, kCandleHistorySyncInterrupted, k.now())
}

// end closes the run at what it actually reached, not at the planned total, so an early failure never reads as finished.
// The clock is read now, so the recorded duration is real.
func (k *KCandleHistorySyncs[Run]) end(syncRun IHistorySyncRunDomain[Run], failureReason string) {
	k.save(syncRun.ID(), syncRun.Ended(
		KCandleHistorySyncEndingVo{FinishedAt: k.now(), FailureReason: failureReason}), endingWriteAttempts)
}

// save writes the run up to attempts times, logging each failure; a lost closing write would leave the row running until the next restart sweep.
func (k *KCandleHistorySyncs[Run]) save(id uint, syncRun Run, attempts int) {
	for attempt := range attempts {
		_, saveError := k.runRepository.Save(context.Background(), syncRun)
		if saveError == nil {
			return
		}

		log.Printf("%s %d could not be brought up to date: %v", k.name, id, saveError)

		if attempt+1 < attempts {
			k.sleep(betweenWriteAttempts)
		}
	}
}
