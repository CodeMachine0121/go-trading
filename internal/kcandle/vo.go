package kcandle

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// KCandleVo is a K candle as an indicator script sees it; the open time is Unix seconds so a script can never reach the
// clock through it.
type KCandleVo struct {
	Symbol              string
	OpenTimeUnixSeconds int64
	Open                float64
	High                float64
	Low                 float64
	Close               float64
	Volume              float64
	QuoteVolume         float64
	TakerBuyBaseVolume  float64
	TakerBuyQuoteVolume float64
}

// PriceExtremesVo is the highest and lowest traded price over a stretch; Has is false when no candle fell inside it.
type PriceExtremesVo struct {
	HighestPrice decimal.Decimal
	LowestPrice  decimal.Decimal
	HasPrices    bool
}

// SymbolTimeWindowVo is one symbol's time window, both ends included.
type SymbolTimeWindowVo struct {
	Symbol    string
	StartTime time.Time
	EndTime   time.Time
}

// SummarizedCandleVo is one summary of a day, as a candle in the shape of a stored minute.
type SummarizedCandleVo[Candle IOpenedCandle] struct {
	Interval market.AggregationIntervalVo
	Candle   Candle
}

// KCandleIngestionTargetVo is one symbol to fetch K candles for, with the market whose sessions bound the fetching.
type KCandleIngestionTargetVo struct {
	Symbol string
	Market market.MarketDomain
}
