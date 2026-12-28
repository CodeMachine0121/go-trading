package strategyscript

import (
	"context"
	"errors"
)

// StrategyScriptAccessUseCase answers what a viewer may read and run of the stored scripts. Everything that runs a
// script goes through it, so it needs nothing but storage and can be built before the features that use it.
type StrategyScriptAccessUseCase struct {
	strategyScriptRepository          IStrategyScriptRepository
	publishedStrategyScriptRepository IPublishedStrategyScriptRepository
}

func NewStrategyScriptAccessUseCase(
	strategyScriptRepository IStrategyScriptRepository,
	publishedStrategyScriptRepository IPublishedStrategyScriptRepository,
) *StrategyScriptAccessUseCase {
	return &StrategyScriptAccessUseCase{
		strategyScriptRepository:          strategyScriptRepository,
		publishedStrategyScriptRepository: publishedStrategyScriptRepository,
	}
}

// Get returns the viewer's own script with its source; others' published scripts are read from the marketplace, which
// returns a shape without the source.
func (u *StrategyScriptAccessUseCase) Get(
	ctx context.Context, viewerID uint, id uint,
) (StrategyScriptDto, error) {
	strategyScript, err := u.strategyScriptRepository.FindByID(ctx, id)
	if err != nil {
		return StrategyScriptDto{}, err
	}

	return NewStrategyScriptAccessDomain(strategyScript, viewerID, false).ToOwnerDto()
}

// ResolveRunnable lets a one-off run use the viewer's own script or someone else's published one, so a marketplace
// script can be tried before it is adopted.
func (u *StrategyScriptAccessUseCase) ResolveRunnable(
	ctx context.Context, viewerID uint, id uint,
) (RunnableStrategyScriptDto, error) {
	strategyScript, err := u.strategyScriptRepository.FindByID(ctx, id)
	if err != nil {
		return RunnableStrategyScriptDto{}, err
	}

	// Owners skip the publication read: bots resolve their own scripts every round, so it would be a wasted query (and
	// a spurious "record not found" log) per source per round.
	access := NewStrategyScriptAccessDomain(strategyScript, viewerID, false)
	if access.IsOwnedByViewer() {
		return access.ToRunnableDto()
	}

	_, err = u.publishedStrategyScriptRepository.FindByStrategyScript(ctx, id)
	isUnpublished := errors.Is(err, ErrStrategyScriptNotPublished)
	if err != nil && !isUnpublished {
		return RunnableStrategyScriptDto{}, err
	}

	return NewStrategyScriptAccessDomain(strategyScript, viewerID, !isUnpublished).ToRunnableDto()
}

// ResolveOwned is the gate for anything a bot can depend on: only the viewer's own scripts, copies
// included, so no author can change another person's rules.
func (u *StrategyScriptAccessUseCase) ResolveOwned(
	ctx context.Context, viewerID uint, id uint,
) (RunnableStrategyScriptDto, error) {
	strategyScript, err := u.strategyScriptRepository.FindByID(ctx, id)
	if err != nil {
		return RunnableStrategyScriptDto{}, err
	}

	return NewStrategyScriptAccessDomain(
		strategyScript, viewerID, strategyScript.Publication != nil).ToOwnedRunnableDto()
}

// ResolveOwnedCalculationScript is ResolveOwned for a signal source: every path reading a trading strategy's rules goes
// through it, so a script switched to the chart after the strategy was saved is refused there too.
func (u *StrategyScriptAccessUseCase) ResolveOwnedCalculationScript(
	ctx context.Context, viewerID uint, id uint,
) (RunnableStrategyScriptDto, error) {
	runnableStrategyScript, err := u.ResolveOwned(ctx, viewerID, id)
	if err != nil {
		return RunnableStrategyScriptDto{}, err
	}

	usage, err := NewStrategyScriptUsageDomain(runnableStrategyScript.Usage)
	if err != nil {
		return RunnableStrategyScriptDto{}, err
	}
	if calculationError := usage.CheckCalculation("當信號來源"); calculationError != nil {
		return RunnableStrategyScriptDto{}, calculationError
	}

	return runnableStrategyScript, nil
}
