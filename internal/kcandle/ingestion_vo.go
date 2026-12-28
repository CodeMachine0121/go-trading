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

func (m MarketKCandleVo) OpenedAt() time.Time {
	return m.OpenTime
}

// ToStoredCandle applies the ordinary K candle rules, so a fetched candle is held to what a hand-saved one is.
func (m MarketKCandleVo) ToStoredCandle(currentTime time.Time) (KCandle, error) {
	kCandleDomain, validationError := NewKCandleDomain(m.ToWriteDto(), currentTime)
	if validationError != nil {
		return KCandle{}, validationError
	}

	return kCandleDomain.ToEntity(), nil
}

// ToWriteDto converts the candle for validation and storage; all rules are applied downstream.
func (m MarketKCandleVo) ToWriteDto() KCandleWriteDto {
	return KCandleWriteDto{
		Symbol:              m.Symbol,
		OpenTime:            m.OpenTime.UTC(),
		Open:                m.Open,
		High:                m.High,
		Low:                 m.Low,
		Close:               m.Close,
		Volume:              m.Volume,
		QuoteVolume:         m.QuoteVolume,
		TakerBuyBaseVolume:  m.TakerBuyBaseVolume,
		TakerBuyQuoteVolume: m.TakerBuyQuoteVolume,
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
