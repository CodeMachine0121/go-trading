package contractkcandle

import (
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

// ContractKCandleHistorySyncRunDomain is a contract sync under way: the row it was started with and the progress of
// both its walks, so neither write rolls back the other. It changes in place, hence the pointer.
type ContractKCandleHistorySyncRunDomain struct {
	syncRun ContractKCandleHistorySyncRun
}

func NewContractKCandleHistorySyncRunDomain(
	syncRun ContractKCandleHistorySyncRun,
) *ContractKCandleHistorySyncRunDomain {
	return &ContractKCandleHistorySyncRunDomain{syncRun: syncRun}
}

func (syncRunDomain *ContractKCandleHistorySyncRunDomain) ID() uint {
	return syncRunDomain.syncRun.ID
}

func (syncRunDomain *ContractKCandleHistorySyncRunDomain) NoteCandles(
	completedChunks int, symbolReport kcandle.KCandleSymbolIngestionReportDto,
) {
	syncRunDomain.syncRun.CompletedChunks = completedChunks
	syncRunDomain.syncRun.StoredCount = symbolReport.StoredCount
	syncRunDomain.syncRun.SkippedCount = symbolReport.SkippedCount
	syncRunDomain.syncRun.FetchFailureReason = symbolReport.FetchFailureReason
}

func (syncRunDomain *ContractKCandleHistorySyncRunDomain) NotePositionStatistics(
	progress contractmarketdata.ContractPositionStatisticSyncProgressDto,
) {
	syncRunDomain.syncRun.PositionStatisticCompletedDays = progress.CompletedDays
	syncRunDomain.syncRun.PositionStatisticStoredCount = progress.StoredCount
	syncRunDomain.syncRun.PositionStatisticSkippedCount = progress.SkippedCount
	syncRunDomain.syncRun.PositionStatisticFetchFailureReason = progress.FetchFailureReason
}

func (syncRunDomain *ContractKCandleHistorySyncRunDomain) InProgress() ContractKCandleHistorySyncRun {
	return syncRunDomain.syncRun
}

func (syncRunDomain *ContractKCandleHistorySyncRunDomain) Ended(
	ending kcandle.KCandleHistorySyncEndingVo,
) ContractKCandleHistorySyncRun {
	endedRun := syncRunDomain.syncRun
	endedRun.FailureReason = ending.FailureReason
	endedRun.FinishedAt = &ending.FinishedAt
	endedRun.Status = string(ending.Status())

	return endedRun
}
