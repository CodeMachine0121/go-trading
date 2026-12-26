package contractmarketdata

import (
	"context"
)

//go:generate go tool mockgen -source=i_contract_maintenance_margin_tier_proxy.go -destination=i_contract_maintenance_margin_tier_proxy_mock.go -package=contractmarketdata -self_package=github.com/CodeMachine0121/go-trading/internal/contractmarketdata -mock_names=IContractMaintenanceMarginTierProxy=MockContractMaintenanceMarginTierProxy

// IContractMaintenanceMarginTierProxy fetches every contract's ladder using account credentials: ErrContractAccountCredentialsMissing if none are configured, ErrContractAccountCredentialsRefused if the venue rejects them.
type IContractMaintenanceMarginTierProxy interface {
	FetchMaintenanceMarginLadders(executionContext context.Context) ([]ContractMaintenanceMarginLadderVo, error)
}
