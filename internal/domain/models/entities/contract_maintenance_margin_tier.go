package entities

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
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

func (contractMaintenanceMarginTier ContractMaintenanceMarginTier) TableName() string {
	return "ContractMaintenanceMarginTiers"
}

func (contractMaintenanceMarginTier ContractMaintenanceMarginTier) ToDto() dto.ContractMaintenanceMarginTierDto {
	return dto.ContractMaintenanceMarginTierDto{
		Symbol:                contractMaintenanceMarginTier.Symbol,
		Tier:                  contractMaintenanceMarginTier.Tier,
		NotionalFloor:         contractMaintenanceMarginTier.NotionalFloor,
		NotionalCap:           contractMaintenanceMarginTier.NotionalCap,
		MaintenanceMarginRate: contractMaintenanceMarginTier.MaintenanceMarginRate,
		MaintenanceAmount:     contractMaintenanceMarginTier.MaintenanceAmount,
		MaximumLeverage:       contractMaintenanceMarginTier.MaximumLeverage,
		ConfirmedAt:           contractMaintenanceMarginTier.ConfirmedAt.UTC(),
	}
}
