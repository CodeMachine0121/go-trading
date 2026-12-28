package tradingsymbol

import (
	"time"

	"github.com/shopspring/decimal"
)

// ContractTradingSymbolDto omits trading-session fields because perpetual contracts never close.
type ContractTradingSymbolDto struct {
	Symbol    string `json:"symbol"`
	IsWatched bool   `json:"isWatched"`
	// TradingSpecification is nil until recorded, including for contracts known only through
	// stored candles.
	TradingSpecification *ContractTradingSpecificationDto `json:"tradingSpecification"`
}

// ContractTradingSpecificationDto rates are proportions (0.025 is 2.5%).
type ContractTradingSpecificationDto struct {
	TickSize               decimal.Decimal `json:"tickSize"`
	QuantityStep           decimal.Decimal `json:"quantityStep"`
	MinimumQuantity        decimal.Decimal `json:"minimumQuantity"`
	MinimumNotional        decimal.Decimal `json:"minimumNotional"`
	MaintenanceMarginRate  decimal.Decimal `json:"maintenanceMarginRate"`
	LiquidationFeeRate     decimal.Decimal `json:"liquidationFeeRate"`
	FundingIntervalHours   int             `json:"fundingIntervalHours"`
	SpecificationUpdatedAt time.Time       `json:"specificationUpdatedAt"`
}
