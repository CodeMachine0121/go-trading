package kcandle

import (
	"context"
	"time"
)

//go:generate go tool mockgen -source=i_k_candle_repository.go -destination=i_k_candle_repository_mock.go -package=kcandle -self_package=github.com/CodeMachine0121/go-trading/internal/kcandle -mock_names=IKCandleRepository=MockKCandleRepository

// IKCandleRepository stores K candles; Save overwrites any candle with the same symbol and open time.
type IKCandleRepository interface {
	Save(executionContext context.Context, kCandle KCandle) (KCandle, error)
	// SaveAllIfAbsent batch-inserts only missing candles and returns how many were stored, never touching held ones (unlike Save, which replaces forming candles).
	// Batching exists because history is fetched a day (1000+ candles) at a time; an empty batch is a valid no-op.
	SaveAllIfAbsent(executionContext context.Context, kCandles []KCandle) (int, error)
	// CountInRange includes both ends; a sync compares it with the expected count to skip already-complete days.
	CountInRange(
		executionContext context.Context, symbol string, startTime time.Time, endTime time.Time,
	) (int, error)
	Update(executionContext context.Context, kCandle KCandle) (KCandle, error)
	FindOne(executionContext context.Context, symbol string, openTime time.Time) (KCandle, error)
	FindInRange(
		executionContext context.Context, query KCandleQueryDomain, limit int,
	) ([]KCandle, error)
	// FindDistinctSymbols returns each symbol with stored candles once, ordered by name.
	FindDistinctSymbols(executionContext context.Context) ([]string, error)
	// FindLatest returns newest first, the opposite order to FindInRange.
	FindLatest(executionContext context.Context, symbol string, limit int) ([]KCandle, error)
	// FindPriceExtremesInRange is the highest high and lowest low in the range, Has false when no candle falls in it.
	FindPriceExtremesInRange(
		executionContext context.Context, symbol string, startTime time.Time, endTime time.Time,
	) (PriceExtremesVo, error)
	// FindLatestBefore returns candles strictly before cutoffTime, newest first.
	FindLatestBefore(
		executionContext context.Context, symbol string, cutoffTime time.Time, limit int,
	) ([]KCandle, error)
	Delete(executionContext context.Context, symbol string, openTime time.Time) error
	// FindLatestBySymbols returns the newest candle of each symbol that has any; symbols without candles are absent and duplicates count once.
	FindLatestBySymbols(executionContext context.Context, symbols []string) ([]KCandle, error)
}
