package contractkcandle

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

// KCandleContractSummarizedSeriesReader is the reader of the contract K candles.
type KCandleContractSummarizedSeriesReader = kcandle.SummarizedSeriesReader[KCandleContract, KCandleContractSummaryDay]

func NewKCandleContractSummarizedSeriesReader(
	kCandleContractRepository IKCandleContractRepository,
	summaryDayRepository IKCandleContractSummaryDayRepository,
	summaryFlight *kcandle.KCandleSummaryFlight[KCandleContractSummaryDay],
) KCandleContractSummarizedSeriesReader {
	return kcandle.NewSummarizedSeriesReader(kCandleContractRepository, summaryDayRepository,
		func(symbol string, day time.Time, revision int64, minutes []KCandleContract) KCandleContractSummaryDay {
			return NewKCandleContractSummaryDayDomain(symbol, day, revision, minutes).ToEntity()
		}, summaryFlight)
}
