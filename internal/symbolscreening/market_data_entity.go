package symbolscreening

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
)

type SymbolScreeningFundingRateSettlement struct {
	ID             uint                `gorm:"column:id;primaryKey"`
	Symbol         string              `gorm:"column:symbol;size:64;not null;uniqueIndex:idx_symbol_screening_funding_rate_settlements_symbol_time,priority:1"`
	SettlementTime time.Time           `gorm:"column:settlement_time;type:timestamptz;not null;uniqueIndex:idx_symbol_screening_funding_rate_settlements_symbol_time,priority:2"`
	FundingRate    decimal.Decimal     `gorm:"column:funding_rate;type:numeric(38,18);not null"`
	MarkPrice      decimal.NullDecimal `gorm:"column:mark_price;type:numeric(38,18)"`
	FetchedAt      time.Time           `gorm:"column:fetched_at;type:timestamptz;not null;index:idx_SymbolScreeningFundingRateSettlements_fetched_at"`
}

func (symbolScreeningFundingRateSettlement SymbolScreeningFundingRateSettlement) TableName() string {
	return "SymbolScreeningFundingRateSettlements"
}

func (symbolScreeningFundingRateSettlement SymbolScreeningFundingRateSettlement) ToContractFundingRateSettlement() contractmarketdata.ContractFundingRateSettlement {
	return contractmarketdata.ContractFundingRateSettlement{
		Symbol:         symbolScreeningFundingRateSettlement.Symbol,
		SettlementTime: symbolScreeningFundingRateSettlement.SettlementTime.UTC(),
		FundingRate:    symbolScreeningFundingRateSettlement.FundingRate,
		MarkPrice:      symbolScreeningFundingRateSettlement.MarkPrice,
	}
}

// SymbolScreeningKCandle is a venue-aggregated candle kept apart from the followed minute candles, stamped with when it was fetched so it can expire.
type SymbolScreeningKCandle struct {
	ID       uint      `gorm:"column:id;primaryKey"`
	Symbol   string    `gorm:"column:symbol;size:64;not null;uniqueIndex:idx_symbol_screening_k_candles_symbol_interval_open_time,priority:1"`
	Interval string    `gorm:"column:interval;size:8;not null;uniqueIndex:idx_symbol_screening_k_candles_symbol_interval_open_time,priority:2"`
	OpenTime time.Time `gorm:"column:open_time;type:timestamptz;not null;uniqueIndex:idx_symbol_screening_k_candles_symbol_interval_open_time,priority:3"`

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

	FetchedAt time.Time `gorm:"column:fetched_at;type:timestamptz;not null;index:idx_SymbolScreeningKCandles_fetched_at"`
}

func (symbolScreeningKCandle SymbolScreeningKCandle) TableName() string {
	return "SymbolScreeningKCandles"
}

func (symbolScreeningKCandle SymbolScreeningKCandle) ToKCandleContract() contractkcandle.KCandleContract {
	return contractkcandle.KCandleContract{
		Symbol:              symbolScreeningKCandle.Symbol,
		OpenTime:            symbolScreeningKCandle.OpenTime.UTC(),
		Open:                symbolScreeningKCandle.Open,
		High:                symbolScreeningKCandle.High,
		Low:                 symbolScreeningKCandle.Low,
		Close:               symbolScreeningKCandle.Close,
		Volume:              symbolScreeningKCandle.Volume,
		QuoteVolume:         symbolScreeningKCandle.QuoteVolume,
		TakerBuyBaseVolume:  symbolScreeningKCandle.TakerBuyBaseVolume,
		TakerBuyQuoteVolume: symbolScreeningKCandle.TakerBuyQuoteVolume,
		TradeCount:          symbolScreeningKCandle.TradeCount,
		MarkOpen:            symbolScreeningKCandle.MarkOpen,
		MarkHigh:            symbolScreeningKCandle.MarkHigh,
		MarkLow:             symbolScreeningKCandle.MarkLow,
		MarkClose:           symbolScreeningKCandle.MarkClose,
	}
}
