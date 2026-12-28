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

func (c *ContractKCandleHistorySyncRunDomain) ID() uint {
	return c.syncRun.ID
}

func (c *ContractKCandleHistorySyncRunDomain) NoteCandles(
	completedChunks int, symbolReport kcandle.KCandleSymbolIngestionReportDto,
) {
	c.syncRun.CompletedChunks = completedChunks
	c.syncRun.StoredCount = symbolReport.StoredCount
	c.syncRun.SkippedCount = symbolReport.SkippedCount
	c.syncRun.FetchFailureReason = symbolReport.FetchFailureReason
}

func (c *ContractKCandleHistorySyncRunDomain) NotePositionStatistics(
	progress contractmarketdata.ContractPositionStatisticSyncProgressDto,
) {
	c.syncRun.PositionStatisticCompletedDays = progress.CompletedDays
	c.syncRun.PositionStatisticStoredCount = progress.StoredCount
	c.syncRun.PositionStatisticSkippedCount = progress.SkippedCount
	c.syncRun.PositionStatisticFetchFailureReason = progress.FetchFailureReason
}

func (c *ContractKCandleHistorySyncRunDomain) InProgress() ContractKCandleHistorySyncRun {
	return c.syncRun
}

func (c *ContractKCandleHistorySyncRunDomain) Ended(
	ending kcandle.KCandleHistorySyncEndingVo,
) ContractKCandleHistorySyncRun {
	endedRun := c.syncRun
	endedRun.FailureReason = ending.FailureReason
	endedRun.FinishedAt = &ending.FinishedAt
	endedRun.Status = string(ending.Status())

	return endedRun
}
