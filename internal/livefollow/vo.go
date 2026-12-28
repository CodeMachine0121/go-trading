package livefollow

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

// LiveKCandleVo is one normalized K candle as the source reports it right now; Closed says whether its interval has
// finished.
type LiveKCandleVo struct {
	Symbol              string
	OpenTime            time.Time
	Open                decimal.Decimal
	High                decimal.Decimal
	Low                 decimal.Decimal
	Close               decimal.Decimal
	Volume              decimal.Decimal
	QuoteVolume         decimal.NullDecimal
	TakerBuyBaseVolume  decimal.NullDecimal
	TakerBuyQuoteVolume decimal.NullDecimal
	Closed              bool
}

// ToWriteDto converts to the same shape a fetched candle does, so a closing candle goes through the existing rules.
func (l LiveKCandleVo) ToWriteDto() kcandle.KCandleWriteDto {
	return kcandle.KCandleWriteDto{
		Symbol:              l.Symbol,
		OpenTime:            l.OpenTime.UTC(),
		Open:                l.Open,
		High:                l.High,
		Low:                 l.Low,
		Close:               l.Close,
		Volume:              l.Volume,
		QuoteVolume:         l.QuoteVolume,
		TakerBuyBaseVolume:  l.TakerBuyBaseVolume,
		TakerBuyQuoteVolume: l.TakerBuyQuoteVolume,
	}
}

// ToDto is the unvalidated view for display, deliberately separate from ToWriteDto.
func (l LiveKCandleVo) ToDto() kcandle.KCandleDto {
	return kcandle.KCandleDto{
		Symbol:              l.Symbol,
		OpenTime:            l.OpenTime.UTC(),
		Open:                l.Open,
		High:                l.High,
		Low:                 l.Low,
		Close:               l.Close,
		Volume:              l.Volume,
		QuoteVolume:         l.QuoteVolume,
		TakerBuyBaseVolume:  l.TakerBuyBaseVolume,
		TakerBuyQuoteVolume: l.TakerBuyQuoteVolume,
	}
}
