// Package kcandletest holds what the tests of several features set up the same way about spot K candles.
package kcandletest

import (
	"context"
	"slices"
	"time"

	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

// HoldingCandles answers every read of the symbol's spot candles, by count or by range, from these stored minutes, with no day summarized yet.
func HoldingCandles(
	kCandleRepository *kcandle.MockKCandleRepository,
	summaryDayRepository *kcandle.MockKCandleSummaryDayRepository,
	symbol string,
	kCandles []kcandle.KCandle,
) {
	kCandleRepository.EXPECT().FindLatestBefore(gomock.Any(), symbol, gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, _ string, cutoffTime time.Time, limit int) ([]kcandle.KCandle, error) {
			newestFirst := []kcandle.KCandle{}
			for _, kCandle := range kCandles {
				if kCandle.OpenTime.Before(cutoffTime) {
					newestFirst = append(newestFirst, kCandle)
				}
			}
			slices.SortFunc(newestFirst, func(former, latter kcandle.KCandle) int {
				return latter.OpenTime.Compare(former.OpenTime)
			})
			return newestFirst[:min(limit, len(newestFirst))], nil
		}).AnyTimes()
	// Only range reads of that symbol.
	kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Cond(func(query kcandle.KCandleQueryDomain) bool { return query.Symbol() == symbol }),
		gomock.Any()).
		DoAndReturn(func(_ context.Context, query kcandle.KCandleQueryDomain, limit int) ([]kcandle.KCandle, error) {
			earliestFirst := []kcandle.KCandle{}
			for _, kCandle := range kCandles {
				if !kCandle.OpenTime.Before(query.StartTime()) && !kCandle.OpenTime.After(query.EndTime()) {
					earliestFirst = append(earliestFirst, kCandle)
				}
			}
			slices.SortFunc(earliestFirst, func(former, latter kcandle.KCandle) int {
				return former.OpenTime.Compare(latter.OpenTime)
			})
			return earliestFirst[:min(limit, len(earliestFirst))], nil
		}).AnyTimes()
	summaryDayRepository.EXPECT().FindDaysInRange(gomock.Any(), symbol, gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, nil).AnyTimes()
	summaryDayRepository.EXPECT().SaveSummarized(gomock.Any(), gomock.Any()).Return(true, nil).AnyTimes()
}
