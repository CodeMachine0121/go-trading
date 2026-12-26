package symbolscreening

import (
	"context"
	"time"
)

//go:generate go tool mockgen -source=i_symbol_screening_k_candle_repository.go -destination=i_symbol_screening_k_candle_repository_mock.go -package=symbolscreening -self_package=github.com/CodeMachine0121/go-trading/internal/symbolscreening -mock_names=ISymbolScreeningKCandleRepository=MockSymbolScreeningKCandleRepository

type ISymbolScreeningKCandleRepository interface {
	// FindInRange includes the start and excludes the end, oldest first.
	FindInRange(
		executionContext context.Context, symbol string, interval string, startTime time.Time, endTime time.Time,
	) ([]SymbolScreeningKCandle, error)
	// SaveAll replaces candles already kept for the same symbol, interval and open time.
	SaveAll(executionContext context.Context, kCandles []SymbolScreeningKCandle) error
	DeleteFetchedBefore(executionContext context.Context, cutoff time.Time) (int, error)
}
