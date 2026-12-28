package contractkcandle

import (
	"time"

	"github.com/shopspring/decimal"
)

// ContractKCandle is separate from KCandle and fully NOT NULL because its single source
// reports every figure; only the index price and premium index lines are nullable, for rows
// stored before those lines existed.
type ContractKCandle struct {
	ID       uint      `gorm:"column:id;primaryKey"`
	Symbol   string    `gorm:"column:symbol;size:64;not null;uniqueIndex:idx_k_candle_contracts_symbol_open_time,priority:1"`
	OpenTime time.Time `gorm:"column:open_time;type:timestamptz;not null;uniqueIndex:idx_k_candle_contracts_symbol_open_time,priority:2"`

	Open                decimal.Decimal `gorm:"column:open;type:numeric(38,18);not null"`
	High                decimal.Decimal `gorm:"column:high;type:numeric(38,18);not null"`
	Low                 decimal.Decimal `gorm:"column:low;type:numeric(38,18);not null"`
	Close               decimal.Decimal `gorm:"column:close;type:numeric(38,18);not null"`
	Volume              decimal.Decimal `gorm:"column:volume;type:numeric(38,18);not null"`
	QuoteVolume         decimal.Decimal `gorm:"column:quote_volume;type:numeric(38,18);not null"`
	TakerBuyBaseVolume  decimal.Decimal `gorm:"column:taker_buy_base_volume;type:numeric(38,18);not null"`
	TakerBuyQuoteVolume decimal.Decimal `gorm:"column:taker_buy_quote_volume;type:numeric(38,18);not null"`
	TradeCount          int64           `gorm:"column:trade_count;not null"`

	MarkOpen  decimal.Decimal `gorm:"column:mark_open;type:numeric(38,18);not null"`
	MarkHigh  decimal.Decimal `gorm:"column:mark_high;type:numeric(38,18);not null"`
	MarkLow   decimal.Decimal `gorm:"column:mark_low;type:numeric(38,18);not null"`
	MarkClose decimal.Decimal `gorm:"column:mark_close;type:numeric(38,18);not null"`

	IndexOpen  decimal.NullDecimal `gorm:"column:index_open;type:numeric(38,18)"`
	IndexHigh  decimal.NullDecimal `gorm:"column:index_high;type:numeric(38,18)"`
	IndexLow   decimal.NullDecimal `gorm:"column:index_low;type:numeric(38,18)"`
	IndexClose decimal.NullDecimal `gorm:"column:index_close;type:numeric(38,18)"`

	PremiumIndexOpen  decimal.NullDecimal `gorm:"column:premium_index_open;type:numeric(38,18)"`
	PremiumIndexHigh  decimal.NullDecimal `gorm:"column:premium_index_high;type:numeric(38,18)"`
	PremiumIndexLow   decimal.NullDecimal `gorm:"column:premium_index_low;type:numeric(38,18)"`
	PremiumIndexClose decimal.NullDecimal `gorm:"column:premium_index_close;type:numeric(38,18)"`
}

func (c ContractKCandle) TableName() string {
	return "KCandleContracts"
}

func (c ContractKCandle) OpenedAt() time.Time {
	return c.OpenTime
}

// ToDto returns the open time in UTC regardless of the zone it was read back in.
func (c ContractKCandle) ToDto() ContractKCandleDto {
	return ContractKCandleDto{
		Symbol:              c.Symbol,
		OpenTime:            c.OpenTime.UTC(),
		Open:                c.Open,
		High:                c.High,
		Low:                 c.Low,
		Close:               c.Close,
		Volume:              c.Volume,
		QuoteVolume:         c.QuoteVolume,
		TakerBuyBaseVolume:  c.TakerBuyBaseVolume,
		TakerBuyQuoteVolume: c.TakerBuyQuoteVolume,
		TradeCount:          c.TradeCount,
		MarkOpen:            c.MarkOpen,
		MarkHigh:            c.MarkHigh,
		MarkLow:             c.MarkLow,
		MarkClose:           c.MarkClose,
		IndexOpen:           c.IndexOpen,
		IndexHigh:           c.IndexHigh,
		IndexLow:            c.IndexLow,
		IndexClose:          c.IndexClose,
		PremiumIndexOpen:    c.PremiumIndexOpen,
		PremiumIndexHigh:    c.PremiumIndexHigh,
		PremiumIndexLow:     c.PremiumIndexLow,
		PremiumIndexClose:   c.PremiumIndexClose,
	}
}
