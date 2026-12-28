// Package contractkcandletest holds what the tests of several features set up the same way about contract K candles.
package contractkcandletest

import (
	"context"
	"slices"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/mock"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

// HoldingCandles answers every read of the symbol's contract candles, by count or by range, from these stored minutes,
// with no day summarized yet.
func HoldingCandles(
	contractKCandleRepository *contractkcandle.MockContractKCandleRepository,
	summaryDayRepository *contractkcandle.MockContractKCandleSummaryDayRepository,
	symbol string,
	contractKCandles []contractkcandle.ContractKCandle,
) {
	contractKCandleRepository.EXPECT().ListLatestBefore(mock.Anything, symbol, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _ string, cutoffTime time.Time, limit int) ([]contractkcandle.ContractKCandle, error) {
			newestFirst := []contractkcandle.ContractKCandle{}
			for _, contractKCandle := range contractKCandles {
				if contractKCandle.OpenTime.Before(cutoffTime) {
					newestFirst = append(newestFirst, contractKCandle)
				}
			}
			slices.SortFunc(newestFirst, func(former, latter contractkcandle.ContractKCandle) int {
				return latter.OpenTime.Compare(former.OpenTime)
			})
			return newestFirst[:min(limit, len(newestFirst))], nil
		}).Maybe()
	// Only range reads of that symbol.
	contractKCandleRepository.EXPECT().ListInRange(mock.Anything, mock.MatchedBy(func(query kcandle.KCandleQueryDomain) bool { return query.Symbol() == symbol }),
		mock.Anything).
		RunAndReturn(func(_ context.Context, query kcandle.KCandleQueryDomain, limit int) ([]contractkcandle.ContractKCandle, error) {
			earliestFirst := []contractkcandle.ContractKCandle{}
			for _, contractKCandle := range contractKCandles {
				if !contractKCandle.OpenTime.Before(query.StartTime()) && !contractKCandle.OpenTime.After(query.EndTime()) {
					earliestFirst = append(earliestFirst, contractKCandle)
				}
			}
			slices.SortFunc(earliestFirst, func(former, latter contractkcandle.ContractKCandle) int {
				return former.OpenTime.Compare(latter.OpenTime)
			})
			return earliestFirst[:min(limit, len(earliestFirst))], nil
		}).Maybe()
	summaryDayRepository.EXPECT().ListDaysInRange(mock.Anything, symbol, mock.Anything, mock.Anything, mock.Anything).
		Return(nil, nil).Maybe()
	summaryDayRepository.EXPECT().SaveSummarized(mock.Anything, mock.Anything).Return(true, nil).Maybe()
}

// StoredAt are complete contract K candles at those moments.
func StoredAt(openTimes ...time.Time) []contractkcandle.ContractKCandle {
	contractKCandles := make([]contractkcandle.ContractKCandle, 0, len(openTimes))
	for _, openTime := range openTimes {
		figure := decimal.RequireFromString("100")
		contractKCandles = append(contractKCandles, contractkcandle.ContractKCandle{
			Symbol: "BTCUSDT", OpenTime: openTime, Open: figure, High: figure, Low: figure, Close: figure,
			MarkOpen: figure, MarkHigh: figure, MarkLow: figure, MarkClose: figure,
		})
	}

	return contractKCandles
}
