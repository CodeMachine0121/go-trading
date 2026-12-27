package kcandle

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// KCandleSummaryDay is one spot symbol's UTC day of summaries; Revision moves on every minute write so a merge read before that write is never stored.
type KCandleSummaryDay struct {
	ID         uint      `gorm:"column:id;primaryKey"`
	Symbol     string    `gorm:"column:symbol;size:64;not null;uniqueIndex:idx_k_candle_summary_days_symbol_day,priority:1"`
	Day        time.Time `gorm:"column:day;type:timestamptz;not null;uniqueIndex:idx_k_candle_summary_days_symbol_day,priority:2"`
	Revision   int64     `gorm:"column:revision;not null"`
	Summarized bool      `gorm:"column:summarized;not null"`

	Summaries []KCandleSummary `gorm:"-"`
}

func (kCandleSummaryDay KCandleSummaryDay) TableName() string {
	return "KCandleSummaryDays"
}

func (kCandleSummaryDay KCandleSummaryDay) ToDomain() SummarizedDayDomain[KCandle] {
	summaries := make([]SummarizedCandleVo[KCandle], 0, len(kCandleSummaryDay.Summaries))
	for _, summary := range kCandleSummaryDay.Summaries {
		summaries = append(summaries, SummarizedCandleVo[KCandle]{
			Interval: market.AggregationIntervalVo(summary.Interval), Candle: summary.ToKCandle(),
		})
	}

	return NewSummarizedDayDomain(
		kCandleSummaryDay.Day, kCandleSummaryDay.Revision, kCandleSummaryDay.Summarized, summaries)
}

// KCandleSummary is one finished hour or day of spot candles merged ahead of time, in the same shape as a stored minute so the series merge reads both alike.
type KCandleSummary struct {
	ID                  uint                `gorm:"column:id;primaryKey"`
	Symbol              string              `gorm:"column:symbol;size:64;not null;uniqueIndex:idx_k_candle_summaries_symbol_interval_open_time,priority:1"`
	Interval            string              `gorm:"column:interval;size:8;not null;uniqueIndex:idx_k_candle_summaries_symbol_interval_open_time,priority:2"`
	OpenTime            time.Time           `gorm:"column:open_time;type:timestamptz;not null;uniqueIndex:idx_k_candle_summaries_symbol_interval_open_time,priority:3"`
	Open                decimal.Decimal     `gorm:"column:open;type:numeric(38,18);not null"`
	High                decimal.Decimal     `gorm:"column:high;type:numeric(38,18);not null"`
	Low                 decimal.Decimal     `gorm:"column:low;type:numeric(38,18);not null"`
	Close               decimal.Decimal     `gorm:"column:close;type:numeric(38,18);not null"`
	Volume              decimal.Decimal     `gorm:"column:volume;type:numeric(38,18);not null"`
	QuoteVolume         decimal.NullDecimal `gorm:"column:quote_volume;type:numeric(38,18)"`
	TakerBuyBaseVolume  decimal.NullDecimal `gorm:"column:taker_buy_base_volume;type:numeric(38,18)"`
	TakerBuyQuoteVolume decimal.NullDecimal `gorm:"column:taker_buy_quote_volume;type:numeric(38,18)"`
}

func (kCandleSummary KCandleSummary) TableName() string {
	return "KCandleSummaries"
}

func (kCandleSummary KCandleSummary) ToKCandle() KCandle {
	return KCandle{
		Symbol:              kCandleSummary.Symbol,
		OpenTime:            kCandleSummary.OpenTime.UTC(),
		Open:                kCandleSummary.Open,
		High:                kCandleSummary.High,
		Low:                 kCandleSummary.Low,
		Close:               kCandleSummary.Close,
		Volume:              kCandleSummary.Volume,
		QuoteVolume:         kCandleSummary.QuoteVolume,
		TakerBuyBaseVolume:  kCandleSummary.TakerBuyBaseVolume,
		TakerBuyQuoteVolume: kCandleSummary.TakerBuyQuoteVolume,
	}
}
