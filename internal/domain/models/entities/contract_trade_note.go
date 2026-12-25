package entities

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
)

type ContractTradeNote struct {
	ID                    uint      `gorm:"column:id;primaryKey"`
	ContractTradeRecordID uint      `gorm:"column:contract_trade_record_id;not null;index:idx_ContractTradeNotes_contract_trade_record_id"`
	Content               string    `gorm:"column:content;type:text;not null"`
	CreatedAt             time.Time `gorm:"column:created_at;type:timestamptz;not null"`
}

func (contractTradeNote ContractTradeNote) TableName() string {
	return "ContractTradeNotes"
}

func (contractTradeNote ContractTradeNote) ToDto() dto.ContractTradeNoteDto {
	return dto.ContractTradeNoteDto{
		ID:        contractTradeNote.ID,
		Content:   contractTradeNote.Content,
		CreatedAt: contractTradeNote.CreatedAt.UTC(),
	}
}
