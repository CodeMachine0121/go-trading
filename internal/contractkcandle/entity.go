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

func (contractKCandle ContractKCandle) TableName() string {
	return "KCandleContracts"
}

func (contractKCandle ContractKCandle) OpenedAt() time.Time {
	return contractKCandle.OpenTime
}

// ToDto returns the open time in UTC regardless of the zone it was read back in.
func (contractKCandle ContractKCandle) ToDto() ContractKCandleDto {
	return ContractKCandleDto{
		Symbol:              contractKCandle.Symbol,
		OpenTime:            contractKCandle.OpenTime.UTC(),
		Open:                contractKCandle.Open,
		High:                contractKCandle.High,
		Low:                 contractKCandle.Low,
		Close:               contractKCandle.Close,
		Volume:              contractKCandle.Volume,
		QuoteVolume:         contractKCandle.QuoteVolume,
		TakerBuyBaseVolume:  contractKCandle.TakerBuyBaseVolume,
		TakerBuyQuoteVolume: contractKCandle.TakerBuyQuoteVolume,
		TradeCount:          contractKCandle.TradeCount,
		MarkOpen:            contractKCandle.MarkOpen,
		MarkHigh:            contractKCandle.MarkHigh,
		MarkLow:             contractKCandle.MarkLow,
		MarkClose:           contractKCandle.MarkClose,
		IndexOpen:           contractKCandle.IndexOpen,
		IndexHigh:           contractKCandle.IndexHigh,
		IndexLow:            contractKCandle.IndexLow,
		IndexClose:          contractKCandle.IndexClose,
		PremiumIndexOpen:    contractKCandle.PremiumIndexOpen,
		PremiumIndexHigh:    contractKCandle.PremiumIndexHigh,
		PremiumIndexLow:     contractKCandle.PremiumIndexLow,
		PremiumIndexClose:   contractKCandle.PremiumIndexClose,
	}
}
