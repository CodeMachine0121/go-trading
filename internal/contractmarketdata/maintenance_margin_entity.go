package contractmarketdata

import (
	"time"

	"github.com/shopspring/decimal"
)

// ContractMaintenanceMarginTier ladders are replaced whole, so all tiers of one contract
// share a confirmation time.
type ContractMaintenanceMarginTier struct {
	ID     uint   `gorm:"column:id;primaryKey"`
	Symbol string `gorm:"column:symbol;size:64;not null;uniqueIndex:idx_contract_maintenance_margin_tiers_symbol_tier,priority:1"`
	Tier   int    `gorm:"column:tier;not null;uniqueIndex:idx_contract_maintenance_margin_tiers_symbol_tier,priority:2"`

	NotionalFloor         decimal.Decimal `gorm:"column:notional_floor;type:numeric(38,18);not null"`
	NotionalCap           decimal.Decimal `gorm:"column:notional_cap;type:numeric(38,18);not null"`
	MaintenanceMarginRate decimal.Decimal `gorm:"column:maintenance_margin_rate;type:numeric(38,18);not null"`
	MaintenanceAmount     decimal.Decimal `gorm:"column:maintenance_amount;type:numeric(38,18);not null"`
	MaximumLeverage       int             `gorm:"column:maximum_leverage;not null"`
	ConfirmedAt           time.Time       `gorm:"column:confirmed_at;type:timestamptz;not null"`
}

func (c ContractMaintenanceMarginTier) TableName() string {
	return "ContractMaintenanceMarginTiers"
}

func (c ContractMaintenanceMarginTier) ToDto() ContractMaintenanceMarginTierDto {
	return ContractMaintenanceMarginTierDto{
		Symbol:                c.Symbol,
		Tier:                  c.Tier,
		NotionalFloor:         c.NotionalFloor,
		NotionalCap:           c.NotionalCap,
		MaintenanceMarginRate: c.MaintenanceMarginRate,
		MaintenanceAmount:     c.MaintenanceAmount,
		MaximumLeverage:       c.MaximumLeverage,
		ConfirmedAt:           c.ConfirmedAt.UTC(),
	}
}
