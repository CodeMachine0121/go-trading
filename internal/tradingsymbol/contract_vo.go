package tradingsymbol

import "github.com/shopspring/decimal"

// ContractSymbolListingVo says whether a contract symbol can be followed and, if so, its trading specification.
type ContractSymbolListingVo struct {
	IsListed bool
	// IsKnownToVenue also holds for a perpetual the venue lists but no longer trades, which IsListed refuses.
	IsKnownToVenue bool
	Specification  ContractTradingSpecificationVo
}

// ContractTradingSpecificationVo is one contract's normalized specification, rates as proportions; an absent funding
// interval is interpreted by the domain.
type ContractTradingSpecificationVo struct {
	Symbol                string
	TickSize              decimal.Decimal
	QuantityStep          decimal.Decimal
	MinimumQuantity       decimal.Decimal
	MinimumNotional       decimal.Decimal
	MaintenanceMarginRate decimal.Decimal
	LiquidationFeeRate    decimal.Decimal
	FundingIntervalHours  *int
}
