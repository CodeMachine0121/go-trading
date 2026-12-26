// Package contractkcandletest holds what the tests of several features set up the same way about contract K candles.
package contractkcandletest

import (
	"context"
	"slices"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

// HoldingCandles answers every read of the symbol's contract candles, by count or by range, from these stored minutes, with no day summarized yet.
func HoldingCandles(
	kCandleContractRepository *contractkcandle.MockKCandleContractRepository,
	summaryDayRepository *contractkcandle.MockKCandleContractSummaryDayRepository,
	symbol string,
	kCandleContracts []contractkcandle.KCandleContract,
) {
	kCandleContractRepository.EXPECT().FindLatestBefore(gomock.Any(), symbol, gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, _ string, cutoffTime time.Time, limit int) ([]contractkcandle.KCandleContract, error) {
			newestFirst := []contractkcandle.KCandleContract{}
			for _, kCandleContract := range kCandleContracts {
				if kCandleContract.OpenTime.Before(cutoffTime) {
					newestFirst = append(newestFirst, kCandleContract)
				}
			}
			slices.SortFunc(newestFirst, func(former, latter contractkcandle.KCandleContract) int {
				return latter.OpenTime.Compare(former.OpenTime)
			})
			return newestFirst[:min(limit, len(newestFirst))], nil
		}).AnyTimes()
	// Only range reads of that symbol.
	kCandleContractRepository.EXPECT().FindInRange(gomock.Any(), gomock.Cond(func(query kcandle.KCandleQueryDomain) bool { return query.Symbol() == symbol }),
		gomock.Any()).
		DoAndReturn(func(_ context.Context, query kcandle.KCandleQueryDomain, limit int) ([]contractkcandle.KCandleContract, error) {
			earliestFirst := []contractkcandle.KCandleContract{}
			for _, kCandleContract := range kCandleContracts {
				if !kCandleContract.OpenTime.Before(query.StartTime()) && !kCandleContract.OpenTime.After(query.EndTime()) {
					earliestFirst = append(earliestFirst, kCandleContract)
				}
			}
			slices.SortFunc(earliestFirst, func(former, latter contractkcandle.KCandleContract) int {
				return former.OpenTime.Compare(latter.OpenTime)
			})
			return earliestFirst[:min(limit, len(earliestFirst))], nil
		}).AnyTimes()
	summaryDayRepository.EXPECT().FindDaysInRange(gomock.Any(), symbol, gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, nil).AnyTimes()
	summaryDayRepository.EXPECT().SaveSummarized(gomock.Any(), gomock.Any()).Return(true, nil).AnyTimes()
}

// StoredAt are complete contract K candles at those moments.
func StoredAt(openTimes ...time.Time) []contractkcandle.KCandleContract {
	kCandleContracts := make([]contractkcandle.KCandleContract, 0, len(openTimes))
	for _, openTime := range openTimes {
		figure := decimal.RequireFromString("100")
		kCandleContracts = append(kCandleContracts, contractkcandle.KCandleContract{
			Symbol: "BTCUSDT", OpenTime: openTime, Open: figure, High: figure, Low: figure, Close: figure,
			MarkOpen: figure, MarkHigh: figure, MarkLow: figure, MarkClose: figure,
		})
	}

	return kCandleContracts
}
