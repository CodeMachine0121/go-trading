package contractmarketdata

import "github.com/shopspring/decimal"

// ContractMaintenanceMarginLadderVo is one contract's maintenance margin tiers as the venue reported them.
type ContractMaintenanceMarginLadderVo struct {
	Symbol string
	Tiers  []ContractMaintenanceMarginTierVo
}

// ContractMaintenanceMarginTierVo is one step of the ladder: within its notional bounds, what margin the venue keeps
// back and how much leverage it allows.
type ContractMaintenanceMarginTierVo struct {
	Tier                  int
	NotionalFloor         decimal.Decimal
	NotionalCap           decimal.Decimal
	MaintenanceMarginRate decimal.Decimal
	MaintenanceAmount     decimal.Decimal
	MaximumLeverage       int
}
