package contractmarketdata

import (
	"time"
)

// maxNamedSkippedRecords is generous on purpose; it only stops a broken source from producing an unreadable report.
const maxNamedSkippedRecords = 200

// ContractSeriesSymbolReportDomain accumulates one round's outcome for one contract's non-K-candle series; every skip
// is counted but only the first few hundred are named.
type ContractSeriesSymbolReportDomain struct {
	symbol                  string
	storedCount             int
	skippedCount            int
	skippedRecords          []SkippedRecordDto
	skippedRecordsTruncated bool
	fetchFailureReason      string
}

func NewContractSeriesSymbolReportDomain(symbol string) *ContractSeriesSymbolReportDomain {
	return &ContractSeriesSymbolReportDomain{
		symbol:         symbol,
		skippedRecords: make([]SkippedRecordDto, 0),
	}
}

func (c *ContractSeriesSymbolReportDomain) NoteStored(storedCount int) {
	c.storedCount += storedCount
}

func (c *ContractSeriesSymbolReportDomain) NoteSkipped(recordTime time.Time, reason string) {
	c.skippedCount++

	if len(c.skippedRecords) >= maxNamedSkippedRecords {
		c.skippedRecordsTruncated = true

		return
	}

	c.skippedRecords = append(c.skippedRecords,
		SkippedRecordDto{RecordTime: recordTime.UTC(), Reason: reason})
}

func (c *ContractSeriesSymbolReportDomain) NoteFetchFailure(reason string) {
	c.fetchFailureReason = reason
}

func (c *ContractSeriesSymbolReportDomain) ToDto() ContractSeriesSymbolReportDto {
	return ContractSeriesSymbolReportDto{
		Symbol:                  c.symbol,
		StoredCount:             c.storedCount,
		SkippedCount:            c.skippedCount,
		SkippedRecords:          c.skippedRecords,
		SkippedRecordsTruncated: c.skippedRecordsTruncated,
		FetchFailureReason:      c.fetchFailureReason,
	}
}
