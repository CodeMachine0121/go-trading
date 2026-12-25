package entities

import (
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/user"
)

type TradeTag struct {
	ID      uint   `gorm:"column:id;primaryKey"`
	OwnerID uint   `gorm:"column:owner_id;not null;uniqueIndex:idx_trade_tags_owner_kind_name,priority:1"`
	Kind    string `gorm:"column:kind;size:16;not null;uniqueIndex:idx_trade_tags_owner_kind_name,priority:2"`
	Name    string `gorm:"column:name;size:64;not null;uniqueIndex:idx_trade_tags_owner_kind_name,priority:3"`

	Owner user.User `gorm:"foreignKey:OwnerID;constraint:fk_TradeTags_owner,OnDelete:CASCADE"`
}

func (tradeTag TradeTag) TableName() string {
	return "TradeTags"
}

func (tradeTag TradeTag) ToDto() dto.TradeTagDto {
	return dto.TradeTagDto{ID: tradeTag.ID, Kind: tradeTag.Kind, Name: tradeTag.Name}
}
