package contractkcandle

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
)

// KCandleContractSummary is one finished hour or day of contract candles merged ahead of time, in the same shape as a stored contract minute.
type KCandleContractSummary struct {
	ID       uint      `gorm:"column:id;primaryKey"`
	Symbol   string    `gorm:"column:symbol;size:64;not null;uniqueIndex:idx_k_candle_contract_summaries_symbol_interval_open_time,priority:1"`
	Interval string    `gorm:"column:interval;size:8;not null;uniqueIndex:idx_k_candle_contract_summaries_symbol_interval_open_time,priority:2"`
	OpenTime time.Time `gorm:"column:open_time;type:timestamptz;not null;uniqueIndex:idx_k_candle_contract_summaries_symbol_interval_open_time,priority:3"`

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

func (kCandleContractSummary KCandleContractSummary) TableName() string {
	return "KCandleContractSummaries"
}

func (kCandleContractSummary KCandleContractSummary) ToKCandleContract() KCandleContract {
	return KCandleContract{
		Symbol:              kCandleContractSummary.Symbol,
		OpenTime:            kCandleContractSummary.OpenTime.UTC(),
		Open:                kCandleContractSummary.Open,
		High:                kCandleContractSummary.High,
		Low:                 kCandleContractSummary.Low,
		Close:               kCandleContractSummary.Close,
		Volume:              kCandleContractSummary.Volume,
		QuoteVolume:         kCandleContractSummary.QuoteVolume,
		TakerBuyBaseVolume:  kCandleContractSummary.TakerBuyBaseVolume,
		TakerBuyQuoteVolume: kCandleContractSummary.TakerBuyQuoteVolume,
		TradeCount:          kCandleContractSummary.TradeCount,
		MarkOpen:            kCandleContractSummary.MarkOpen,
		MarkHigh:            kCandleContractSummary.MarkHigh,
		MarkLow:             kCandleContractSummary.MarkLow,
		MarkClose:           kCandleContractSummary.MarkClose,
		IndexOpen:           kCandleContractSummary.IndexOpen,
		IndexHigh:           kCandleContractSummary.IndexHigh,
		IndexLow:            kCandleContractSummary.IndexLow,
		IndexClose:          kCandleContractSummary.IndexClose,
		PremiumIndexOpen:    kCandleContractSummary.PremiumIndexOpen,
		PremiumIndexHigh:    kCandleContractSummary.PremiumIndexHigh,
		PremiumIndexLow:     kCandleContractSummary.PremiumIndexLow,
		PremiumIndexClose:   kCandleContractSummary.PremiumIndexClose,
	}
}

// KCandleContractSummaryDay is KCandleSummaryDay for contracts, kept apart because a contract and a spot market can share a symbol.
type KCandleContractSummaryDay struct {
	ID         uint      `gorm:"column:id;primaryKey"`
	Symbol     string    `gorm:"column:symbol;size:64;not null;uniqueIndex:idx_k_candle_contract_summary_days_symbol_day,priority:1"`
	Day        time.Time `gorm:"column:day;type:timestamptz;not null;uniqueIndex:idx_k_candle_contract_summary_days_symbol_day,priority:2"`
	Revision   int64     `gorm:"column:revision;not null"`
	Summarized bool      `gorm:"column:summarized;not null"`

	Summaries []KCandleContractSummary `gorm:"-"`
}

func (kCandleContractSummaryDay KCandleContractSummaryDay) TableName() string {
	return "KCandleContractSummaryDays"
}

func (kCandleContractSummaryDay KCandleContractSummaryDay) ToDomain() kcandle.SummarizedDayDomain[KCandleContract] {
	summaries := make([]kcandle.SummarizedCandleVo[KCandleContract], 0, len(kCandleContractSummaryDay.Summaries))
	for _, summary := range kCandleContractSummaryDay.Summaries {
		summaries = append(summaries, kcandle.SummarizedCandleVo[KCandleContract]{
			Interval: market.AggregationIntervalVo(summary.Interval), Candle: summary.ToKCandleContract(),
		})
	}

	return kcandle.NewSummarizedDayDomain(
		kCandleContractSummaryDay.Day, kCandleContractSummaryDay.Revision, kCandleContractSummaryDay.Summarized, summaries)
}
