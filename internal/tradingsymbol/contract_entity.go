package tradingsymbol

import (
	"time"

	"github.com/shopspring/decimal"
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

func (c ContractTradingSymbol) TableName() string {
	return "ContractTradingSymbols"
}

func (c ContractTradingSymbol) ToDto() ContractTradingSymbolDto {
	contractTradingSymbolDto := ContractTradingSymbolDto{
		Symbol:    c.Symbol,
		IsWatched: c.IsWatched,
	}

	if c.SpecificationUpdatedAt != nil && c.FundingIntervalHours != nil {
		contractTradingSymbolDto.TradingSpecification = &ContractTradingSpecificationDto{
			TickSize:               c.TickSize.Decimal,
			QuantityStep:           c.QuantityStep.Decimal,
			MinimumQuantity:        c.MinimumQuantity.Decimal,
			MinimumNotional:        c.MinimumNotional.Decimal,
			MaintenanceMarginRate:  c.MaintenanceMarginRate.Decimal,
			LiquidationFeeRate:     c.LiquidationFeeRate.Decimal,
			FundingIntervalHours:   *c.FundingIntervalHours,
			SpecificationUpdatedAt: c.SpecificationUpdatedAt.UTC(),
		}
	}

	return contractTradingSymbolDto
}
