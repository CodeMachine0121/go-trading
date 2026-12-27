package kcandle

import (
	"time"

	"github.com/shopspring/decimal"
)

// MarketKCandleVo is one normalized K candle as a market source reported it.
type MarketKCandleVo struct {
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
}

func (marketKCandleVo MarketKCandleVo) OpenedAt() time.Time {
	return marketKCandleVo.OpenTime
}

// ToStoredCandle applies the ordinary K candle rules, so a fetched candle is held to what a hand-saved one is.
func (marketKCandleVo MarketKCandleVo) ToStoredCandle(currentTime time.Time) (KCandle, error) {
	kCandleDomain, validationError := NewKCandleDomain(marketKCandleVo.ToWriteDto(), currentTime)
	if validationError != nil {
		return KCandle{}, validationError
	}

	return kCandleDomain.ToEntity(), nil
}

// ToWriteDto converts the candle for validation and storage; all rules are applied downstream.
func (marketKCandleVo MarketKCandleVo) ToWriteDto() KCandleWriteDto {
	return KCandleWriteDto{
		Symbol:              marketKCandleVo.Symbol,
		OpenTime:            marketKCandleVo.OpenTime.UTC(),
		Open:                marketKCandleVo.Open,
		High:                marketKCandleVo.High,
		Low:                 marketKCandleVo.Low,
		Close:               marketKCandleVo.Close,
		Volume:              marketKCandleVo.Volume,
		QuoteVolume:         marketKCandleVo.QuoteVolume,
		TakerBuyBaseVolume:  marketKCandleVo.TakerBuyBaseVolume,
		TakerBuyQuoteVolume: marketKCandleVo.TakerBuyQuoteVolume,
	}
}

// AggregatedKCandleFetchWindowVo asks a venue for its own coarse candles; Step is the interval's length so paging can move past the last bar.
type AggregatedKCandleFetchWindowVo struct {
	Symbol    string
	Interval  string
	Step      time.Duration
	StartTime time.Time
	EndTime   time.Time
}
