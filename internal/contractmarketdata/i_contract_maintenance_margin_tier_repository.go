package contractmarketdata

import (
	"context"
)

//go:generate go tool mockgen -source=i_contract_maintenance_margin_tier_repository.go -destination=i_contract_maintenance_margin_tier_repository_mock.go -package=contractmarketdata -self_package=github.com/CodeMachine0121/go-trading/internal/contractmarketdata -mock_names=IContractMaintenanceMarginTierRepository=MockContractMaintenanceMarginTierRepository

type IContractMaintenanceMarginTierRepository interface {
	// ReplaceLadders atomically replaces each named contract's whole ladder; contracts not named keep theirs.
	ReplaceLadders(
		executionContext context.Context, laddersBySymbol map[string][]ContractMaintenanceMarginTier,
	) error
	// FindBySymbol returns the ladder first tier first, empty when none is held.
	FindBySymbol(executionContext context.Context, symbol string) ([]ContractMaintenanceMarginTier, error)
}
