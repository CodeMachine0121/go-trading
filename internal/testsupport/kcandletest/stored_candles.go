// Package kcandletest holds what the tests of several features set up the same way about spot K candles.
package kcandletest

import (
	"context"
	"slices"
	"time"

	"github.com/stretchr/testify/mock"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

// HoldingCandles answers every read of the symbol's spot candles, by count or by range, from these stored minutes, with
// no day summarized yet.
func HoldingCandles(
	kCandleRepository *kcandle.MockKCandleRepository,
	summaryDayRepository *kcandle.MockKCandleSummaryDayRepository,
	symbol string,
	kCandles []kcandle.KCandle,
) {
	kCandleRepository.EXPECT().ListLatestBefore(mock.Anything, symbol, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _ string, cutoffTime time.Time, limit int) ([]kcandle.KCandle, error) {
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
		}).Maybe()
	// Only range reads of that symbol.
	kCandleRepository.EXPECT().ListInRange(mock.Anything, mock.MatchedBy(func(query kcandle.KCandleQueryDomain) bool { return query.Symbol() == symbol }),
		mock.Anything).
		RunAndReturn(func(_ context.Context, query kcandle.KCandleQueryDomain, limit int) ([]kcandle.KCandle, error) {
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
		}).Maybe()
	summaryDayRepository.EXPECT().ListDaysInRange(mock.Anything, symbol, mock.Anything, mock.Anything, mock.Anything).
		Return(nil, nil).Maybe()
	summaryDayRepository.EXPECT().SaveSummarized(mock.Anything, mock.Anything).Return(true, nil).Maybe()
}
