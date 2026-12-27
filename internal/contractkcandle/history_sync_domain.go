package contractkcandle

import (
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

// KCandleContractHistorySyncRunDomain is a contract sync under way: the row it was started with and the progress of
// both its walks, so neither write rolls back the other. It changes in place, hence the pointer.
type KCandleContractHistorySyncRunDomain struct {
	syncRun KCandleContractHistorySyncRun
}

func NewKCandleContractHistorySyncRunDomain(
	syncRun KCandleContractHistorySyncRun,
) *KCandleContractHistorySyncRunDomain {
	return &KCandleContractHistorySyncRunDomain{syncRun: syncRun}
}

func (syncRunDomain *KCandleContractHistorySyncRunDomain) ID() uint {
	return syncRunDomain.syncRun.ID
}

func (syncRunDomain *KCandleContractHistorySyncRunDomain) NoteCandles(
	completedChunks int, symbolReport kcandle.KCandleSymbolIngestionReportDto,
) {
	syncRunDomain.syncRun.CompletedChunks = completedChunks
	syncRunDomain.syncRun.StoredCount = symbolReport.StoredCount
	syncRunDomain.syncRun.SkippedCount = symbolReport.SkippedCount
	syncRunDomain.syncRun.FetchFailureReason = symbolReport.FetchFailureReason
}

func (syncRunDomain *KCandleContractHistorySyncRunDomain) NotePositionStatistics(
	progress contractmarketdata.ContractPositionStatisticSyncProgressDto,
) {
	syncRunDomain.syncRun.PositionStatisticCompletedDays = progress.CompletedDays
	syncRunDomain.syncRun.PositionStatisticStoredCount = progress.StoredCount
	syncRunDomain.syncRun.PositionStatisticSkippedCount = progress.SkippedCount
	syncRunDomain.syncRun.PositionStatisticFetchFailureReason = progress.FetchFailureReason
}

func (syncRunDomain *KCandleContractHistorySyncRunDomain) InProgress() KCandleContractHistorySyncRun {
	return syncRunDomain.syncRun
}

func (syncRunDomain *KCandleContractHistorySyncRunDomain) Ended(
	ending kcandle.KCandleHistorySyncEndingVo,
) KCandleContractHistorySyncRun {
	endedRun := syncRunDomain.syncRun
	endedRun.FailureReason = ending.FailureReason
	endedRun.FinishedAt = &ending.FinishedAt
	endedRun.Status = string(ending.Status())

	return endedRun
}
