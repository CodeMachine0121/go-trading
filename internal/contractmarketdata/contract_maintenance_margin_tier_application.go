package contractmarketdata

import (
	"context"
)

type ContractMaintenanceMarginTierApplication struct {
	tierService *ContractMaintenanceMarginTierService
}

func NewContractMaintenanceMarginTierApplication(
	tierService *ContractMaintenanceMarginTierService,
) *ContractMaintenanceMarginTierApplication {
	return &ContractMaintenanceMarginTierApplication{tierService: tierService}
}

func (tierApplication *ContractMaintenanceMarginTierApplication) RefreshLadders(
	executionContext context.Context,
) (ContractMaintenanceMarginRefreshReportDto, error) {
	return tierApplication.tierService.RefreshLadders(executionContext)
}

// GetTiers returns one contract's ladder, first tier first.
func (tierApplication *ContractMaintenanceMarginTierApplication) GetTiers(
	executionContext context.Context, symbol string,
) ([]ContractMaintenanceMarginTierDto, error) {
	return tierApplication.tierService.FindTiers(executionContext, symbol)
}
