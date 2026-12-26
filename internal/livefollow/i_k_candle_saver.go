package livefollow

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

//go:generate go tool mockgen -source=i_k_candle_saver.go -destination=i_k_candle_saver_mock.go -package=livefollow -self_package=github.com/CodeMachine0121/go-trading/internal/livefollow -mock_names=IKCandleSaver=MockKCandleSaver

// IKCandleSaver stores the closed K candles the live follow saw.
type IKCandleSaver interface {
	// Save overwrites any candle with the same symbol and open time.
	Save(executionContext context.Context, kCandle kcandle.KCandle) (kcandle.KCandle, error)
}
