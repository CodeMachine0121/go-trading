package contractkcandle

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
)

// ContractKCandleSummary is one finished hour or day of contract candles merged ahead of time, in the same shape as a stored contract minute.
type ContractKCandleSummary struct {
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

func (contractKCandleSummary ContractKCandleSummary) TableName() string {
	return "KCandleContractSummaries"
}

func (contractKCandleSummary ContractKCandleSummary) ToContractKCandle() ContractKCandle {
	return ContractKCandle{
		Symbol:              contractKCandleSummary.Symbol,
		OpenTime:            contractKCandleSummary.OpenTime.UTC(),
		Open:                contractKCandleSummary.Open,
		High:                contractKCandleSummary.High,
		Low:                 contractKCandleSummary.Low,
		Close:               contractKCandleSummary.Close,
		Volume:              contractKCandleSummary.Volume,
		QuoteVolume:         contractKCandleSummary.QuoteVolume,
		TakerBuyBaseVolume:  contractKCandleSummary.TakerBuyBaseVolume,
		TakerBuyQuoteVolume: contractKCandleSummary.TakerBuyQuoteVolume,
		TradeCount:          contractKCandleSummary.TradeCount,
		MarkOpen:            contractKCandleSummary.MarkOpen,
		MarkHigh:            contractKCandleSummary.MarkHigh,
		MarkLow:             contractKCandleSummary.MarkLow,
		MarkClose:           contractKCandleSummary.MarkClose,
		IndexOpen:           contractKCandleSummary.IndexOpen,
		IndexHigh:           contractKCandleSummary.IndexHigh,
		IndexLow:            contractKCandleSummary.IndexLow,
		IndexClose:          contractKCandleSummary.IndexClose,
		PremiumIndexOpen:    contractKCandleSummary.PremiumIndexOpen,
		PremiumIndexHigh:    contractKCandleSummary.PremiumIndexHigh,
		PremiumIndexLow:     contractKCandleSummary.PremiumIndexLow,
		PremiumIndexClose:   contractKCandleSummary.PremiumIndexClose,
	}
}

// ContractKCandleSummaryDay is KCandleSummaryDay for contracts, kept apart because a contract and a spot market can share a symbol.
type ContractKCandleSummaryDay struct {
	ID         uint      `gorm:"column:id;primaryKey"`
	Symbol     string    `gorm:"column:symbol;size:64;not null;uniqueIndex:idx_k_candle_contract_summary_days_symbol_day,priority:1"`
	Day        time.Time `gorm:"column:day;type:timestamptz;not null;uniqueIndex:idx_k_candle_contract_summary_days_symbol_day,priority:2"`
	Revision   int64     `gorm:"column:revision;not null"`
	Summarized bool      `gorm:"column:summarized;not null"`

	Summaries []ContractKCandleSummary `gorm:"-"`
}

func (contractKCandleSummaryDay ContractKCandleSummaryDay) TableName() string {
	return "KCandleContractSummaryDays"
}

func (contractKCandleSummaryDay ContractKCandleSummaryDay) ToDomain() kcandle.SummarizedDayDomain[ContractKCandle] {
	summaries := make([]kcandle.SummarizedCandleVo[ContractKCandle], 0, len(contractKCandleSummaryDay.Summaries))
	for _, summary := range contractKCandleSummaryDay.Summaries {
		summaries = append(summaries, kcandle.SummarizedCandleVo[ContractKCandle]{
			Interval: market.AggregationIntervalVo(summary.Interval), Candle: summary.ToContractKCandle(),
		})
	}

	return kcandle.NewSummarizedDayDomain(
		contractKCandleSummaryDay.Day, contractKCandleSummaryDay.Revision, contractKCandleSummaryDay.Summarized, summaries)
}
