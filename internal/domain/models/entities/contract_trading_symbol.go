package entities

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
)

// ContractTradingSymbol is separate from TradingSymbol because TradingSymbol keys on name
// alone, and it has no display name or market since it serves one venue whose pairs name
// themselves.
type ContractTradingSymbol struct {
	Symbol    string `gorm:"column:symbol;primaryKey;size:64;not null"`
	IsWatched bool   `gorm:"column:is_watched;not null;default:false"`

	// Specification figures are nullable because contracts registered before specifications
	// were recorded have none until the first refresh; SpecificationUpdatedAt marks them as
	// set.
	TickSize               decimal.NullDecimal `gorm:"column:tick_size;type:numeric(38,18)"`
	QuantityStep           decimal.NullDecimal `gorm:"column:quantity_step;type:numeric(38,18)"`
	MinimumQuantity        decimal.NullDecimal `gorm:"column:minimum_quantity;type:numeric(38,18)"`
	MinimumNotional        decimal.NullDecimal `gorm:"column:minimum_notional;type:numeric(38,18)"`
	MaintenanceMarginRate  decimal.NullDecimal `gorm:"column:maintenance_margin_rate;type:numeric(38,18)"`
	LiquidationFeeRate     decimal.NullDecimal `gorm:"column:liquidation_fee_rate;type:numeric(38,18)"`
	FundingIntervalHours   *int                `gorm:"column:funding_interval_hours"`
	SpecificationUpdatedAt *time.Time          `gorm:"column:specification_updated_at;type:timestamptz"`
}

func (contractTradingSymbol ContractTradingSymbol) TableName() string {
	return "ContractTradingSymbols"
}

func (contractTradingSymbol ContractTradingSymbol) ToDto() dto.ContractTradingSymbolDto {
	contractTradingSymbolDto := dto.ContractTradingSymbolDto{
		Symbol:    contractTradingSymbol.Symbol,
		IsWatched: contractTradingSymbol.IsWatched,
	}

	if contractTradingSymbol.SpecificationUpdatedAt != nil && contractTradingSymbol.FundingIntervalHours != nil {
		contractTradingSymbolDto.TradingSpecification = &dto.ContractTradingSpecificationDto{
			TickSize:               contractTradingSymbol.TickSize.Decimal,
			QuantityStep:           contractTradingSymbol.QuantityStep.Decimal,
			MinimumQuantity:        contractTradingSymbol.MinimumQuantity.Decimal,
			MinimumNotional:        contractTradingSymbol.MinimumNotional.Decimal,
			MaintenanceMarginRate:  contractTradingSymbol.MaintenanceMarginRate.Decimal,
			LiquidationFeeRate:     contractTradingSymbol.LiquidationFeeRate.Decimal,
			FundingIntervalHours:   *contractTradingSymbol.FundingIntervalHours,
			SpecificationUpdatedAt: contractTradingSymbol.SpecificationUpdatedAt.UTC(),
		}
	}

	return contractTradingSymbolDto
}
