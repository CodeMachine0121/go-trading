package job

import (
	"log"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
)

// contractSeriesRoundReporter logs only a round's failures.
type contractSeriesRoundReporter struct {
	seriesName string
}

func (c contractSeriesRoundReporter) report(
	roundReport contractmarketdata.ContractSeriesIngestionReportDto, roundError error,
) {
	if roundError != nil {
		log.Printf("contract %s round did not run: %v", c.seriesName, roundError)

		return
	}

	for _, symbolReport := range roundReport.SymbolReports {
		if symbolReport.FetchFailureReason != "" {
			log.Printf("contract %s round got no answer for %s: %s",
				c.seriesName, symbolReport.Symbol, symbolReport.FetchFailureReason)
		}

		for _, skippedRecord := range symbolReport.SkippedRecords {
			log.Printf("contract %s round skipped %s at %s: %s",
				c.seriesName, symbolReport.Symbol,
				skippedRecord.RecordTime.Format(time.RFC3339Nano), skippedRecord.Reason)
		}
	}
}
