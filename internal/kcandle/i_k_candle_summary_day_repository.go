package kcandle

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

//go:generate go tool mockgen -source=i_k_candle_summary_day_repository.go -destination=i_k_candle_summary_day_repository_mock.go -package=kcandle -self_package=github.com/CodeMachine0121/go-trading/internal/kcandle -mock_names=IKCandleSummaryDayRepository=MockKCandleSummaryDayRepository

// IKCandleSummaryDayRepository keeps spot summaries a whole UTC day at a time; minute writes invalidate a day on their own, inside the same transaction.
type IKCandleSummaryDayRepository interface {
	// FindDaysInRange reads day states and their summaries from one snapshot, so an invalidation cannot strip a summarized day of its summaries mid-read.
	FindDaysInRange(
		executionContext context.Context,
		symbol string,
		interval market.AggregationIntervalVo,
		startTime time.Time,
		endTime time.Time,
	) ([]KCandleSummaryDay, error)
	// SaveSummarized stores nothing and reports false once the day's revision moved past the one it was merged at.
	SaveSummarized(executionContext context.Context, summaryDay KCandleSummaryDay) (bool, error)
}
