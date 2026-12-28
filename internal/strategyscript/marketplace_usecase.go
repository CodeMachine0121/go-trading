package strategyscript

import (
	"context"
	"time"
)

type StrategyScriptMarketplaceUseCase struct {
	strategyScriptRepository          IStrategyScriptRepository
	publishedStrategyScriptRepository IPublishedStrategyScriptRepository
	now                               func() time.Time
}

func NewStrategyScriptMarketplaceUseCase(
	strategyScriptRepository IStrategyScriptRepository,
	publishedStrategyScriptRepository IPublishedStrategyScriptRepository,
	now func() time.Time,
) *StrategyScriptMarketplaceUseCase {
	return &StrategyScriptMarketplaceUseCase{
		strategyScriptRepository:          strategyScriptRepository,
		publishedStrategyScriptRepository: publishedStrategyScriptRepository,
		now:                               now,
	}
}

// Publish puts the owner's script on the marketplace; republishing keeps its original publish time, and non-owners are told it does not exist.
func (strategyScriptMarketplaceUseCase *StrategyScriptMarketplaceUseCase) Publish(
	executionContext context.Context, ownerID uint, strategyScriptID uint,
) error {
	strategyScript, findError := strategyScriptMarketplaceUseCase.strategyScriptRepository.FindByID(
		executionContext, strategyScriptID)
	if findError != nil {
		return findError
	}

	if rewritableError := NewStrategyScriptAccessDomain(strategyScript, ownerID, false).
		CheckRewritable(StrategyScriptFromMarketplaceNotRepublishable()); rewritableError != nil {
		return rewritableError
	}

	return strategyScriptMarketplaceUseCase.publishedStrategyScriptRepository.Publish(
		executionContext, strategyScriptID, strategyScriptMarketplaceUseCase.now())
}

// Withdraw takes the owner's script off the marketplace; copies already adopted are untouched.
func (strategyScriptMarketplaceUseCase *StrategyScriptMarketplaceUseCase) Withdraw(
	executionContext context.Context, ownerID uint, strategyScriptID uint,
) error {
	strategyScript, findError := strategyScriptMarketplaceUseCase.strategyScriptRepository.FindByID(
		executionContext, strategyScriptID)
	if findError != nil {
		return findError
	}
	if ownershipError := NewStrategyScriptAccessDomain(strategyScript, ownerID, false).RequireOwnership(); ownershipError != nil {
		return ownershipError
	}

	return strategyScriptMarketplaceUseCase.publishedStrategyScriptRepository.Withdraw(executionContext, strategyScriptID)
}

// Browse returns every published script without its source, newest first, including the viewer's own.
func (strategyScriptMarketplaceUseCase *StrategyScriptMarketplaceUseCase) Browse(
	executionContext context.Context,
) ([]PublishedStrategyScriptDto, error) {
	publications, findError := strategyScriptMarketplaceUseCase.strategyScriptRepository.ListPublished(executionContext)
	if findError != nil {
		return nil, findError
	}

	publishedStrategyScriptDtos := make([]PublishedStrategyScriptDto, 0, len(publications))
	for _, publication := range publications {
		publishedStrategyScriptDtos = append(publishedStrategyScriptDtos, publication.ToDto())
	}

	return publishedStrategyScriptDtos, nil
}

// Adopt gives the adopter a snapshot copy of their own, so the author can no longer change what the
// adopter's bots run; adopting one's own script does nothing, and a name the adopter already holds is refused.
func (strategyScriptMarketplaceUseCase *StrategyScriptMarketplaceUseCase) Adopt(
	executionContext context.Context, userID uint, strategyScriptID uint,
) error {
	original, findError := strategyScriptMarketplaceUseCase.strategyScriptRepository.FindByID(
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

	_, saveError := strategyScriptMarketplaceUseCase.strategyScriptRepository.Save(
		executionContext,
		NewStrategyScriptMarketplaceCopyDomain(
			original, userID, strategyScriptMarketplaceUseCase.now()).ToEntity())

	return saveError
}
