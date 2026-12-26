package contractkcandle

import "time"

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
