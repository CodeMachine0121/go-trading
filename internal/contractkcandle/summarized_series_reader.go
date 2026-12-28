package contractkcandle

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

// ContractKCandleSummarizedSeriesReader is the reader of the contract K candles.
type ContractKCandleSummarizedSeriesReader = kcandle.SummarizedSeriesReader[ContractKCandle, ContractKCandleSummaryDay]

func NewContractKCandleSummarizedSeriesReader(
	contractKCandleRepository IContractKCandleRepository,
	summaryDayRepository IContractKCandleSummaryDayRepository,
	summaryFlight *kcandle.KCandleSummaryFlight[ContractKCandleSummaryDay],
) ContractKCandleSummarizedSeriesReader {
	return kcandle.NewSummarizedSeriesReader(contractKCandleRepository, summaryDayRepository,
		func(symbol string, day time.Time, revision int64, minutes []ContractKCandle) ContractKCandleSummaryDay {
			return NewContractKCandleSummaryDayDomain(symbol, day, revision, minutes).ToEntity()
		}, summaryFlight)
}
