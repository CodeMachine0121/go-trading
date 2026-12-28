package strategyscript

import (
	"context"
	"time"
)

// StrategyScriptMarketplaceUseCase publishes scripts and hands out copies of them; it never shows a published script's
// source.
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

// Publish puts the owner's script on the marketplace; republishing keeps its original publish time, and non-owners are
// told it does not exist.
func (u *StrategyScriptMarketplaceUseCase) Publish(
	ctx context.Context, ownerID uint, strategyScriptID uint,
) error {
	strategyScript, err := u.strategyScriptRepository.FindByID(
		ctx, strategyScriptID)
	if err != nil {
		return err
	}

	if rewritableError := NewStrategyScriptAccessDomain(strategyScript, ownerID, false).
		CheckRewritable(StrategyScriptFromMarketplaceNotRepublishable()); rewritableError != nil {
		return rewritableError
	}

	return u.publishedStrategyScriptRepository.Publish(
		ctx, strategyScriptID, u.now())
}

// Withdraw takes the owner's script off the marketplace; copies already adopted are untouched.
func (u *StrategyScriptMarketplaceUseCase) Withdraw(
	ctx context.Context, ownerID uint, strategyScriptID uint,
) error {
	strategyScript, err := u.strategyScriptRepository.FindByID(
		ctx, strategyScriptID)
	if err != nil {
		return err
	}
	if ownershipError := NewStrategyScriptAccessDomain(strategyScript, ownerID, false).RequireOwnership(); ownershipError != nil {
		return ownershipError
	}

	return u.publishedStrategyScriptRepository.Withdraw(ctx, strategyScriptID)
}

// Browse returns every published script without its source, newest first, including the viewer's own.
func (u *StrategyScriptMarketplaceUseCase) Browse(
	ctx context.Context,
) ([]PublishedStrategyScriptDto, error) {
	publications, err := u.strategyScriptRepository.ListPublished(ctx)
	if err != nil {
		return nil, err
	}

	publishedStrategyScriptDtos := make([]PublishedStrategyScriptDto, 0, len(publications))
	for _, publication := range publications {
		publishedStrategyScriptDtos = append(publishedStrategyScriptDtos, publication.ToDto())
	}

	return publishedStrategyScriptDtos, nil
}

// Adopt gives the adopter a snapshot copy of their own, so the author can no longer change what the
// adopter's bots run; adopting one's own script does nothing, and a name the adopter already holds is refused.
func (u *StrategyScriptMarketplaceUseCase) Adopt(
	ctx context.Context, userID uint, strategyScriptID uint,
) error {
	original, err := u.strategyScriptRepository.FindByID(
		ctx, strategyScriptID)
	if err != nil {
		return err
	}

	access := NewStrategyScriptAccessDomain(original, userID, original.Publication != nil)
	if access.IsOwnedByViewer() {
		return nil
	}
	if !access.IsRunnable() {
		return StrategyScriptNotFound(strategyScriptID)
	}

	_, err = u.strategyScriptRepository.Save(
		ctx,
		NewStrategyScriptMarketplaceCopyDomain(
			original, userID, u.now()).ToEntity())

	return err
}
