package entities

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
)

type SpotTradeFill struct {
	ID                uint            `gorm:"column:id;primaryKey"`
	SpotTradeRecordID uint            `gorm:"column:spot_trade_record_id;not null;index:idx_SpotTradeFills_spot_trade_record_id"`
	Kind              string          `gorm:"column:kind;size:8;not null"`
	FilledAt          time.Time       `gorm:"column:filled_at;type:timestamptz;not null"`
	Price             decimal.Decimal `gorm:"column:price;type:numeric(38,18);not null"`
	Quantity          decimal.Decimal `gorm:"column:quantity;type:numeric(38,18);not null"`
	Fee               decimal.Decimal `gorm:"column:fee;type:numeric(38,18);not null"`
}

func (spotTradeFill SpotTradeFill) TableName() string {
	return "SpotTradeFills"
}

func (spotTradeFill SpotTradeFill) ToDto() dto.SpotTradeFillDto {
	return dto.SpotTradeFillDto{
		ID:       spotTradeFill.ID,
		Kind:     spotTradeFill.Kind,
		FilledAt: spotTradeFill.FilledAt.UTC(),
		Price:    spotTradeFill.Price,
		Quantity: spotTradeFill.Quantity,
		Fee:      spotTradeFill.Fee,
	}
}

// ToTradeLedgerFillVo reads a buy as the ledger's entry and a sell as its exit; any other kind, contract ones included, becomes a kind the ledger refuses.
func (spotTradeFill SpotTradeFill) ToTradeLedgerFillVo() vo.TradeLedgerFillVo {
	kind := vo.ContractTradeFillKindVo("")
	switch vo.SpotTradeFillKindVo(spotTradeFill.Kind) {
	case vo.SpotTradeFillKindBuy:
		kind = vo.ContractTradeFillKindEntry
	case vo.SpotTradeFillKindSell:
		kind = vo.ContractTradeFillKindExit
	}

	return vo.TradeLedgerFillVo{
		ID:       spotTradeFill.ID,
		Kind:     kind,
		FilledAt: spotTradeFill.FilledAt,
		Price:    spotTradeFill.Price,
		Quantity: spotTradeFill.Quantity,
		Fee:      spotTradeFill.Fee,
	}
}
