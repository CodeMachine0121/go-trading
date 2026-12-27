package kcandle

import (
	"time"

	"github.com/shopspring/decimal"
)

type KCandle struct {
	ID                  uint                `gorm:"column:id;primaryKey"`
	Symbol              string              `gorm:"column:symbol;size:64;not null;uniqueIndex:idx_k_candles_symbol_open_time,priority:1"`
	OpenTime            time.Time           `gorm:"column:open_time;type:timestamptz;not null;uniqueIndex:idx_k_candles_symbol_open_time,priority:2"`
	Open                decimal.Decimal     `gorm:"column:open;type:numeric(38,18);not null"`
	High                decimal.Decimal     `gorm:"column:high;type:numeric(38,18);not null"`
	Low                 decimal.Decimal     `gorm:"column:low;type:numeric(38,18);not null"`
	Close               decimal.Decimal     `gorm:"column:close;type:numeric(38,18);not null"`
	Volume              decimal.Decimal     `gorm:"column:volume;type:numeric(38,18);not null"`
	QuoteVolume         decimal.NullDecimal `gorm:"column:quote_volume;type:numeric(38,18)"`
	TakerBuyBaseVolume  decimal.NullDecimal `gorm:"column:taker_buy_base_volume;type:numeric(38,18)"`
	TakerBuyQuoteVolume decimal.NullDecimal `gorm:"column:taker_buy_quote_volume;type:numeric(38,18)"`
}

func (kCandle KCandle) TableName() string {
	return "KCandles"
}

func (kCandle KCandle) OpenedAt() time.Time {
	return kCandle.OpenTime
}

// ToDto returns the open time in UTC regardless of the zone it was read back in.
func (kCandle KCandle) ToDto() KCandleDto {
	return KCandleDto{
		Symbol:              kCandle.Symbol,
		OpenTime:            kCandle.OpenTime.UTC(),
		Open:                kCandle.Open,
		High:                kCandle.High,
		Low:                 kCandle.Low,
		Close:               kCandle.Close,
		Volume:              kCandle.Volume,
		QuoteVolume:         kCandle.QuoteVolume,
		TakerBuyBaseVolume:  kCandle.TakerBuyBaseVolume,
		TakerBuyQuoteVolume: kCandle.TakerBuyQuoteVolume,
	}
}
