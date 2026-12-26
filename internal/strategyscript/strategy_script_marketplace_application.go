package strategyscript

import (
	"context"
)

type StrategyScriptMarketplaceApplication struct {
	strategyScriptMarketplaceService *StrategyScriptMarketplaceService
}

func NewStrategyScriptMarketplaceApplication(
	strategyScriptMarketplaceService *StrategyScriptMarketplaceService,
) *StrategyScriptMarketplaceApplication {
	return &StrategyScriptMarketplaceApplication{strategyScriptMarketplaceService: strategyScriptMarketplaceService}
}

func (strategyScriptMarketplaceApplication *StrategyScriptMarketplaceApplication) PublishStrategyScript(
	executionContext context.Context, ownerID uint, strategyScriptID uint,
) error {
	return strategyScriptMarketplaceApplication.strategyScriptMarketplaceService.PublishStrategyScript(
		executionContext, ownerID, strategyScriptID)
}

func (strategyScriptMarketplaceApplication *StrategyScriptMarketplaceApplication) WithdrawStrategyScript(
	executionContext context.Context, ownerID uint, strategyScriptID uint,
) error {
	return strategyScriptMarketplaceApplication.strategyScriptMarketplaceService.WithdrawStrategyScript(
		executionContext, ownerID, strategyScriptID)
}

func (strategyScriptMarketplaceApplication *StrategyScriptMarketplaceApplication) BrowseMarketplace(
	executionContext context.Context,
) ([]PublishedStrategyScriptDto, error) {
	return strategyScriptMarketplaceApplication.strategyScriptMarketplaceService.BrowseMarketplace(executionContext)
}

func (strategyScriptMarketplaceApplication *StrategyScriptMarketplaceApplication) AdoptStrategyScript(
	executionContext context.Context, userID uint, strategyScriptID uint,
) error {
	return strategyScriptMarketplaceApplication.strategyScriptMarketplaceService.AdoptStrategyScript(
		executionContext, userID, strategyScriptID)
}
