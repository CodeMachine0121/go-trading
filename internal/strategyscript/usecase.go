package strategyscript

import (
	"context"
	"fmt"
	"strings"
)

// StrategyScriptUseCase keeps the viewer's own scripts, which nothing that computes with them may be surprised by; it
// deliberately cannot reach K candles.
type StrategyScriptUseCase struct {
	strategyScriptRepository         IStrategyScriptRepository
	strategyBotReferenceReader       IStrategyBotReferenceReader
	tradingStrategyNameReader        ITradingStrategyNameReader
	symbolScreeningProfileNameReader ISymbolScreeningProfileNameReader
}

func NewStrategyScriptUseCase(
	strategyScriptRepository IStrategyScriptRepository,
	strategyBotReferenceReader IStrategyBotReferenceReader,
	tradingStrategyNameReader ITradingStrategyNameReader,
	symbolScreeningProfileNameReader ISymbolScreeningProfileNameReader,
) *StrategyScriptUseCase {
	return &StrategyScriptUseCase{
		strategyScriptRepository:         strategyScriptRepository,
		strategyBotReferenceReader:       strategyBotReferenceReader,
		tradingStrategyNameReader:        tradingStrategyNameReader,
		symbolScreeningProfileNameReader: symbolScreeningProfileNameReader,
	}
}

// Create saves a new script, refusing one that breaks a rule (including having no owner) before anything is written.
func (u *StrategyScriptUseCase) Create(
	ctx context.Context, writeDto StrategyScriptWriteDto,
) (StrategyScriptDto, error) {
	strategyScriptDomain, err := NewStrategyScriptDomain(writeDto)
	if err != nil {
		return StrategyScriptDto{}, err
	}

	savedStrategyScript, err := u.strategyScriptRepository.Save(ctx, strategyScriptDomain.ToEntity())
	if err != nil {
		return StrategyScriptDto{}, err
	}

	return savedStrategyScript.ToDto(), nil
}

// ListAvailable splits the viewer's scripts into their own work and their marketplace copies.
func (u *StrategyScriptUseCase) ListAvailable(
	ctx context.Context, viewerID uint,
) (AvailableStrategyScriptsDto, error) {
	ownStrategyScripts, err := u.strategyScriptRepository.ListByOwner(ctx, viewerID)
	if err != nil {
		return AvailableStrategyScriptsDto{}, err
	}

	mine := make([]StrategyScriptDto, 0, len(ownStrategyScripts))
	adopted := make([]StrategyScriptDto, 0)
	for _, strategyScript := range ownStrategyScripts {
		if NewStrategyScriptAccessDomain(strategyScript, viewerID, false).IsAdoptedFromMarketplace() {
			adopted = append(adopted, strategyScript.ToDto())
			continue
		}

		mine = append(mine, strategyScript.ToDto())
	}

	return AvailableStrategyScriptsDto{Mine: mine, Adopted: adopted}, nil
}

// Update rewrites a script under the create rules; a published script is rewritten too, since publishing
// shares the algorithm rather than a frozen copy. It refuses while any of the owner's running bots uses the script,
// naming them, for the same reason a followed trading strategy is refused; stopped bots pick up the new version on next
// start.
func (u *StrategyScriptUseCase) Update(
	ctx context.Context, writeDto StrategyScriptWriteDto,
) (StrategyScriptDto, error) {
	// Refuse an ID-less rewrite here instead of relying on what the ORM does with a write that names no row.
	if writeDto.ID == 0 {
		return StrategyScriptDto{}, StrategyScriptNotFound(writeDto.ID)
	}

	// Checked first so a stranger's script is refused with the usual not-found sentence, and a running bot
	// is reported before validation errors.
	if _, err := u.requireOwnership(
		ctx, writeDto.OwnerID, writeDto.ID); err != nil {
		return StrategyScriptDto{}, err
	}

	references, err := u.strategyBotReferenceReader.GetReferencesToStrategyScript(
		ctx, writeDto.OwnerID, writeDto.ID)
	if err != nil {
		return StrategyScriptDto{}, err
	}
	if len(references.RunningBotNames) > 0 {
		return StrategyScriptDto{}, StrategyScriptBotRunning(references.RunningBotNames)
	}

	_, rewrittenStrategyScript, err := u.preparedRewrite(ctx, writeDto)
	if err != nil {
		return StrategyScriptDto{}, err
	}

	updatedStrategyScript, err := u.strategyScriptRepository.Update(
		ctx, rewrittenStrategyScript.ToEntity())
	if err != nil {
		return StrategyScriptDto{}, err
	}

	return updatedStrategyScript.ToDto(), nil
}

// InspectRewrite applies the rewrite's rules without writing and says how many bots use the script;
// running bots are not refused here, since the owner can stop them before the rewrite is carried out.
func (u *StrategyScriptUseCase) InspectRewrite(
	ctx context.Context, writeDto StrategyScriptWriteDto,
) (RewriteTargetDto, error) {
	if writeDto.ID == 0 {
		return RewriteTargetDto{}, StrategyScriptNotFound(writeDto.ID)
	}

	existingStrategyScript, _, err := u.preparedRewrite(ctx, writeDto)
	if err != nil {
		return RewriteTargetDto{}, err
	}

	references, err := u.strategyBotReferenceReader.GetReferencesToStrategyScript(
		ctx, writeDto.OwnerID, writeDto.ID)
	if err != nil {
		return RewriteTargetDto{}, err
	}

	return RewriteTargetDto{
		ID:                existingStrategyScript.ID,
		Name:              existingStrategyScript.Name,
		UpdatedAt:         existingStrategyScript.UpdatedAt.UTC(),
		BotReferenceCount: references.TotalCount,
	}, nil
}

// preparedRewrite reads the script as it stands and settles what the rewrite would make of it.
func (u *StrategyScriptUseCase) preparedRewrite(
	ctx context.Context, writeDto StrategyScriptWriteDto,
) (StrategyScript, StrategyScriptDomain, error) {
	existingStrategyScript, err := u.strategyScriptRepository.FindByID(
		ctx, writeDto.ID)
	if err != nil {
		return StrategyScript{}, StrategyScriptDomain{}, err
	}

	rewrittenStrategyScript, err := NewStrategyScriptAccessDomain(existingStrategyScript, writeDto.OwnerID, false).
		RewrittenAs(writeDto)

	return existingStrategyScript, rewrittenStrategyScript, err
}

// SwitchUsage moves the viewer's script, marketplace copies included, to the other usage; switching to the
// usage it has changes nothing, and a switch to the chart is refused while anything computes with the script.
func (u *StrategyScriptUseCase) SwitchUsage(
	ctx context.Context, viewerID uint, id uint, requestedUsage string,
) (StrategyScriptDto, error) {
	tradingStrategyNames, err := u.tradingStrategyNameReader.
		ListNamesUsingStrategyScript(ctx, id)
	if err != nil {
		return StrategyScriptDto{}, err
	}

	screeningProfileNames, err := u.symbolScreeningProfileNameReader.
		ListNamesUsingStrategyScript(ctx, id)
	if err != nil {
		return StrategyScriptDto{}, err
	}

	strategyScript, err := u.requireOwnership(ctx, viewerID, id)
	if err != nil {
		return StrategyScriptDto{}, err
	}

	// A switch must say where to: blank means calculation only when a script is created.
	if strings.TrimSpace(requestedUsage) == "" {
		return StrategyScriptDto{}, fmt.Errorf("%w: 切換用途時必須說要切成 %s 或 %s",
			ErrStrategyScriptValidation, StrategyScriptUsageChart, StrategyScriptUsageCalculation)
	}

	usage, err := NewStrategyScriptUsageDomain(requestedUsage)
	if err != nil {
		return StrategyScriptDto{}, err
	}
	if string(usage.Value()) == strategyScript.Usage {
		return strategyScript.ToDto(), nil
	}
	if usage.IsChart() && len(tradingStrategyNames)+len(screeningProfileNames) > 0 {
		return StrategyScriptDto{}, StrategyScriptUsageInUse(tradingStrategyNames, screeningProfileNames)
	}

	switchedStrategyScript, err := u.strategyScriptRepository.UpdateUsage(
		ctx, id, string(usage.Value()))
	if err != nil {
		return StrategyScriptDto{}, err
	}

	return switchedStrategyScript.ToDto(), nil
}

// Delete removes the viewer's script along with its marketplace listing; copies others adopted stay.
func (u *StrategyScriptUseCase) Delete(
	ctx context.Context, viewerID uint, id uint,
) error {
	if _, err := u.requireOwnership(
		ctx, viewerID, id); err != nil {
		return err
	}

	return u.strategyScriptRepository.Delete(ctx, id)
}

// requireOwnership answers a stranger exactly as for a missing script and skips the publication gate, since publishing
// never grants the right to alter. It returns the script so a switch can check the usage it has.
func (u *StrategyScriptUseCase) requireOwnership(
	ctx context.Context, viewerID uint, id uint,
) (StrategyScript, error) {
	strategyScript, err := u.strategyScriptRepository.FindByID(ctx, id)
	if err != nil {
		return StrategyScript{}, err
	}

	return strategyScript, NewStrategyScriptAccessDomain(strategyScript, viewerID, false).RequireOwnership()
}
