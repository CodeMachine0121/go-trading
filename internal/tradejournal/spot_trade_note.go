package tradejournal

import (
	"time"
)

type SpotTradeNote struct {
	ID                uint      `gorm:"column:id;primaryKey"`
	SpotTradeRecordID uint      `gorm:"column:spot_trade_record_id;not null;index:idx_SpotTradeNotes_spot_trade_record_id"`
	Content           string    `gorm:"column:content;type:text;not null"`
	CreatedAt         time.Time `gorm:"column:created_at;type:timestamptz;not null"`
}

func (spotTradeNote SpotTradeNote) TableName() string {
	return "SpotTradeNotes"
}

func (spotTradeNote SpotTradeNote) ToDto() SpotTradeNoteDto {
	return SpotTradeNoteDto{
		ID:        spotTradeNote.ID,
		Content:   spotTradeNote.Content,
		CreatedAt: spotTradeNote.CreatedAt.UTC(),
	}
}
