package kcandle

import (
	"errors"
	"fmt"
)

// ErrKCandleHistorySyncCapacityReached refuses rather than queues a sync while the limit is full, since a queued sync
// would outlive the request with nobody able to see it waiting.
var ErrKCandleHistorySyncCapacityReached = errors.New("k candle history sync capacity reached")

// KCandleHistorySyncCapacityDomain caps how many history syncs of one kind may run at once, since every running sync
// draws on the same venue allowance as scheduled ingestion.
type KCandleHistorySyncCapacityDomain struct {
	maximumConcurrentSyncs int
}

// NewKCandleHistorySyncCapacityDomain raises a non-positive limit to one so a bad setting cannot disable history sync
// altogether.
func NewKCandleHistorySyncCapacityDomain(maximumConcurrentSyncs int) KCandleHistorySyncCapacityDomain {
	return KCandleHistorySyncCapacityDomain{maximumConcurrentSyncs: max(maximumConcurrentSyncs, 1)}
}

func (k KCandleHistorySyncCapacityDomain) CheckRunningCount(runningCount int) error {
	if runningCount >= k.maximumConcurrentSyncs {
		return fmt.Errorf("%w: 同時最多 %d 趟歷史同步，等其中一趟結束再開",
			ErrKCandleHistorySyncCapacityReached,
			k.maximumConcurrentSyncs)
	}

	return nil
}

// KCandleHistorySyncRunDomain is a spot sync under way: the row it was started with and the progress it has made, so
// any ending, even a panic, reports what actually happened. It changes in place, hence the pointer.
type KCandleHistorySyncRunDomain struct {
	syncRun KCandleHistorySyncRun
	// fetchFailureReason is only told by the ending, never by a progress write.
	fetchFailureReason string
}

func NewKCandleHistorySyncRunDomain(syncRun KCandleHistorySyncRun) *KCandleHistorySyncRunDomain {
	return &KCandleHistorySyncRunDomain{syncRun: syncRun}
}

func (k *KCandleHistorySyncRunDomain) ID() uint {
	return k.syncRun.ID
}

func (k *KCandleHistorySyncRunDomain) NoteCandles(
	completedChunks int, symbolReport KCandleSymbolIngestionReportDto,
) {
	k.syncRun.CompletedChunks = completedChunks
	k.syncRun.StoredCount = symbolReport.StoredCount
	k.syncRun.SkippedCount = symbolReport.SkippedCount
	k.syncRun.PresumedClosedDayCount = symbolReport.PresumedClosedDayCount
	k.fetchFailureReason = symbolReport.FetchFailureReason
}

func (k *KCandleHistorySyncRunDomain) InProgress() KCandleHistorySyncRun {
	return k.syncRun
}

func (k *KCandleHistorySyncRunDomain) Ended(ending KCandleHistorySyncEndingVo) KCandleHistorySyncRun {
	endedRun := k.syncRun
	endedRun.FetchFailureReason = k.fetchFailureReason
	endedRun.FailureReason = ending.FailureReason
	endedRun.FinishedAt = &ending.FinishedAt
	endedRun.Status = string(ending.Status())

	return endedRun
}
