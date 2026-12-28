package strategyscript

import (
	"context"
	"errors"
)

// StrategyScriptAccessUseCase answers what a viewer may read and run of the stored scripts. Everything that runs a script
// goes through it, so it needs nothing but storage and can be built before the features that use it.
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

// GetStrategyScript returns the viewer's own script with its source; others' published scripts are read from the marketplace, which returns a shape without the source.
func (accessUseCase *StrategyScriptAccessUseCase) GetStrategyScript(
	executionContext context.Context, viewerID uint, id uint,
) (StrategyScriptDto, error) {
	strategyScript, findError := accessUseCase.strategyScriptRepository.FindByID(executionContext, id)
	if findError != nil {
		return StrategyScriptDto{}, findError
	}

	return NewStrategyScriptAccessDomain(strategyScript, viewerID, false).ToOwnerDto()
}

// ResolveRunnableStrategyScript lets a one-off run use the viewer's own script or someone else's published one, so a marketplace script can be tried before it is adopted.
func (accessUseCase *StrategyScriptAccessUseCase) ResolveRunnableStrategyScript(
	executionContext context.Context, viewerID uint, id uint,
) (RunnableStrategyScriptDto, error) {
	strategyScript, findError := accessUseCase.strategyScriptRepository.FindByID(executionContext, id)
	if findError != nil {
		return RunnableStrategyScriptDto{}, findError
	}

	// Owners skip the publication read: bots resolve their own scripts every round, so it would be a wasted query (and a spurious "record not found" log) per source per round.
	access := NewStrategyScriptAccessDomain(strategyScript, viewerID, false)
	if access.IsOwnedByViewer() {
		return access.ToRunnableDto()
	}

	_, publicationError := accessUseCase.publishedStrategyScriptRepository.FindByStrategyScript(executionContext, id)
	isUnpublished := errors.Is(publicationError, ErrStrategyScriptNotPublished)
	if publicationError != nil && !isUnpublished {
		return RunnableStrategyScriptDto{}, publicationError
	}

	return NewStrategyScriptAccessDomain(strategyScript, viewerID, !isUnpublished).ToRunnableDto()
}

// ResolveOwnedStrategyScript is the gate for anything a bot can depend on: only the viewer's own scripts, copies
// included, so no author can change another person's rules.
func (accessUseCase *StrategyScriptAccessUseCase) ResolveOwnedStrategyScript(
	executionContext context.Context, viewerID uint, id uint,
) (RunnableStrategyScriptDto, error) {
	strategyScript, findError := accessUseCase.strategyScriptRepository.FindByID(executionContext, id)
	if findError != nil {
		return RunnableStrategyScriptDto{}, findError
	}

	return NewStrategyScriptAccessDomain(
		strategyScript, viewerID, strategyScript.Publication != nil).ToOwnedRunnableDto()
}

// ResolveOwnedCalculationScript is ResolveOwnedStrategyScript for a signal source: every path reading a trading strategy's rules goes through it, so a script switched to the chart after the strategy was saved is refused there too.
func (accessUseCase *StrategyScriptAccessUseCase) ResolveOwnedCalculationScript(
	executionContext context.Context, viewerID uint, id uint,
) (RunnableStrategyScriptDto, error) {
	runnableStrategyScript, resolveError := accessUseCase.ResolveOwnedStrategyScript(executionContext, viewerID, id)
	if resolveError != nil {
		return RunnableStrategyScriptDto{}, resolveError
	}

	usage, usageError := NewStrategyScriptUsageDomain(runnableStrategyScript.Usage)
	if usageError != nil {
		return RunnableStrategyScriptDto{}, usageError
	}
	if calculationError := usage.RequireCalculation("當信號來源"); calculationError != nil {
		return RunnableStrategyScriptDto{}, calculationError
	}

	return runnableStrategyScript, nil
}
