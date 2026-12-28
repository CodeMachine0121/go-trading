package backtest

import (
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
)

// SpotReplayCandlesVo is what a spot replay reads: the symbol's market, its price-adjusted candles and the bars merged
// from them.
type SpotReplayCandlesVo struct {
	Market        market.MarketDomain
	KCandles      []kcandle.KCandle
	InputKCandles []kcandle.KCandleVo
}
