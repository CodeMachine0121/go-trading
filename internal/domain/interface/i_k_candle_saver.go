package _interface

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

//go:generate go tool mockgen -source=i_k_candle_saver.go -destination=mocks/mock_i_k_candle_saver.go -package=mocks

// IKCandleSaver stores the closed K candles the live follow saw.
type IKCandleSaver interface {
	// Save overwrites any candle with the same symbol and open time.
	Save(executionContext context.Context, kCandle kcandle.KCandle) (kcandle.KCandle, error)
}
