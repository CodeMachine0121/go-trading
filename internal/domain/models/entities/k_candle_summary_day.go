package entities

import "time"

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
