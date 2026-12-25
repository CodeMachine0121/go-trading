package entities

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/user"
)

// ChartDrawingBoard keeps a board's drawings whole in one row, so every write is a single conditional update on Revision.
type ChartDrawingBoard struct {
	ID      uint   `gorm:"column:id;primaryKey"`
	OwnerID uint   `gorm:"column:owner_id;not null;uniqueIndex:idx_chart_drawing_boards_owner_market_symbol,priority:1"`
	Market  string `gorm:"column:market;size:16;not null;uniqueIndex:idx_chart_drawing_boards_owner_market_symbol,priority:2"`
	Symbol  string `gorm:"column:symbol;size:64;not null;uniqueIndex:idx_chart_drawing_boards_owner_market_symbol,priority:3"`
	// Revision moves on with every write; a board never stored has revision zero.
	Revision int64 `gorm:"column:revision;not null"`
	// LastDrawingID numbers drawings within the board and never goes back, so a removed drawing's number is never reused.
	LastDrawingID uint                  `gorm:"column:last_drawing_id;not null"`
	Drawings      []dto.ChartDrawingDto `gorm:"column:drawings;serializer:json;type:jsonb;not null"`
	UpdatedAt     time.Time             `gorm:"column:updated_at;type:timestamptz;not null"`

	Owner user.User `gorm:"foreignKey:OwnerID;constraint:fk_ChartDrawingBoards_owner,OnDelete:CASCADE"`
}

func (chartDrawingBoard ChartDrawingBoard) TableName() string {
	return "ChartDrawingBoards"
}
