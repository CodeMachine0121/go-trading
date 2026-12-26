package strategyscript

import (
	"context"
	"time"
)

type StrategyScriptMarketplaceService struct {
	strategyScriptRepository          IStrategyScriptRepository
	publishedStrategyScriptRepository IPublishedStrategyScriptRepository
	now                               func() time.Time
}

func NewStrategyScriptMarketplaceService(
	strategyScriptRepository IStrategyScriptRepository,
	publishedStrategyScriptRepository IPublishedStrategyScriptRepository,
	now func() time.Time,
) *StrategyScriptMarketplaceService {
	return &StrategyScriptMarketplaceService{
		strategyScriptRepository:          strategyScriptRepository,
		publishedStrategyScriptRepository: publishedStrategyScriptRepository,
		now:                               now,
	}
}

// PublishStrategyScript puts the owner's script on the marketplace; republishing keeps its original publish time, and non-owners are told it does not exist.
func (strategyScriptMarketplaceService *StrategyScriptMarketplaceService) PublishStrategyScript(
	executionContext context.Context, ownerID uint, strategyScriptID uint,
) error {
	strategyScript, findError := strategyScriptMarketplaceService.strategyScriptRepository.FindOne(
		executionContext, strategyScriptID)
	if findError != nil {
		return findError
	}

	if rewritableError := NewStrategyScriptAccessDomain(strategyScript, ownerID, false).
		RequireRewritable(StrategyScriptFromMarketplaceNotRepublishable()); rewritableError != nil {
		return rewritableError
	}

	return strategyScriptMarketplaceService.publishedStrategyScriptRepository.Publish(
		executionContext, strategyScriptID, strategyScriptMarketplaceService.now())
}

// WithdrawStrategyScript takes the owner's script off the marketplace; copies already adopted are untouched.
func (strategyScriptMarketplaceService *StrategyScriptMarketplaceService) WithdrawStrategyScript(
	executionContext context.Context, ownerID uint, strategyScriptID uint,
) error {
	if ownershipError := strategyScriptMarketplaceService.requireOwnership(
		executionContext, ownerID, strategyScriptID); ownershipError != nil {
		return ownershipError
	}

	return strategyScriptMarketplaceService.publishedStrategyScriptRepository.Withdraw(executionContext, strategyScriptID)
}

// BrowseMarketplace returns every published script without its source, newest first, including the viewer's own.
func (strategyScriptMarketplaceService *StrategyScriptMarketplaceService) BrowseMarketplace(
	executionContext context.Context,
) ([]PublishedStrategyScriptDto, error) {
	publications, findError := strategyScriptMarketplaceService.strategyScriptRepository.FindAllPublished(executionContext)
	if findError != nil {
		return nil, findError
	}

	publishedStrategyScriptDtos := make([]PublishedStrategyScriptDto, 0, len(publications))
	for _, publication := range publications {
		publishedStrategyScriptDtos = append(publishedStrategyScriptDtos, publication.ToDto())
	}

	return publishedStrategyScriptDtos, nil
}

// AdoptStrategyScript gives the adopter a snapshot copy of their own, so the author can no longer change what the
// adopter's bots run; adopting one's own script does nothing, and a name the adopter already holds is refused.
func (strategyScriptMarketplaceService *StrategyScriptMarketplaceService) AdoptStrategyScript(
	executionContext context.Context, userID uint, strategyScriptID uint,
) error {
	original, findError := strategyScriptMarketplaceService.strategyScriptRepository.FindOne(
		executionContext, strategyScriptID)
	if findError != nil {
		return findError
	}

	access := NewStrategyScriptAccessDomain(original, userID, original.Publication != nil)
	if access.IsOwnedByViewer() {
		return nil
	}
	if !access.IsRunnable() {
		return StrategyScriptNotFound(strategyScriptID)
	}

	_, saveError := strategyScriptMarketplaceService.strategyScriptRepository.Save(
		executionContext,
		NewStrategyScriptMarketplaceCopyDomain(
			original, userID, strategyScriptMarketplaceService.now()).ToEntity())

	return saveError
}

// requireOwnership answers a stranger exactly as for a missing script.
func (strategyScriptMarketplaceService *StrategyScriptMarketplaceService) requireOwnership(
	executionContext context.Context, ownerID uint, strategyScriptID uint,
) error {
	strategyScript, findError := strategyScriptMarketplaceService.strategyScriptRepository.FindOne(executionContext, strategyScriptID)
	if findError != nil {
		return findError
	}

	return NewStrategyScriptAccessDomain(strategyScript, ownerID, false).RequireOwnership()
}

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
