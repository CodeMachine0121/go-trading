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

// CreateStrategyScript saves a new script, refusing one that breaks a rule (including having no owner) before anything is written.
func (strategyScriptUseCase *StrategyScriptUseCase) CreateStrategyScript(
	executionContext context.Context, writeDto StrategyScriptWriteDto,
) (StrategyScriptDto, error) {
	strategyScriptDomain, validationError := NewStrategyScriptDomain(writeDto)
	if validationError != nil {
		return StrategyScriptDto{}, validationError
	}

	savedStrategyScript, saveError := strategyScriptUseCase.strategyScriptRepository.Save(executionContext, strategyScriptDomain.ToEntity())
	if saveError != nil {
		return StrategyScriptDto{}, saveError
	}

	return savedStrategyScript.ToDto(), nil
}

// ListAvailableStrategyScripts splits the viewer's scripts into their own work and their marketplace copies.
func (strategyScriptUseCase *StrategyScriptUseCase) ListAvailableStrategyScripts(
	executionContext context.Context, viewerID uint,
) (AvailableStrategyScriptsDto, error) {
	ownStrategyScripts, ownError := strategyScriptUseCase.strategyScriptRepository.FindAllOwnedBy(executionContext, viewerID)
	if ownError != nil {
		return AvailableStrategyScriptsDto{}, ownError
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

// UpdateStrategyScript rewrites a script under the create rules; a published script is rewritten too, since publishing
// shares the algorithm rather than a frozen copy. It refuses while any of the owner's running bots uses the script, naming
// them, for the same reason a followed trading strategy is refused; stopped bots pick up the new version on next start.
func (strategyScriptUseCase *StrategyScriptUseCase) UpdateStrategyScript(
	executionContext context.Context, writeDto StrategyScriptWriteDto,
) (StrategyScriptDto, error) {
	// Refuse an ID-less rewrite here instead of relying on what the ORM does with a write that names no row.
	if writeDto.ID == 0 {
		return StrategyScriptDto{}, StrategyScriptNotFound(writeDto.ID)
	}

	// Checked first so a stranger's script is refused with the usual not-found sentence, and a running bot
	// is reported before validation errors.
	if _, ownershipError := strategyScriptUseCase.requireOwnership(
		executionContext, writeDto.OwnerID, writeDto.ID); ownershipError != nil {
		return StrategyScriptDto{}, ownershipError
	}

	references, referencesError := strategyScriptUseCase.strategyBotReferenceReader.ReadReferencesToStrategyScript(
		executionContext, writeDto.OwnerID, writeDto.ID)
	if referencesError != nil {
		return StrategyScriptDto{}, referencesError
	}
	if len(references.RunningBotNames) > 0 {
		return StrategyScriptDto{}, StrategyScriptBotRunning(references.RunningBotNames)
	}

	_, rewrittenStrategyScript, rewriteError := strategyScriptUseCase.preparedRewrite(executionContext, writeDto)
	if rewriteError != nil {
		return StrategyScriptDto{}, rewriteError
	}

	updatedStrategyScript, updateError := strategyScriptUseCase.strategyScriptRepository.Update(
		executionContext, rewrittenStrategyScript.ToEntity())
	if updateError != nil {
		return StrategyScriptDto{}, updateError
	}

	return updatedStrategyScript.ToDto(), nil
}

// InspectStrategyScriptRewrite applies the rewrite's rules without writing and says how many bots use the script;
// running bots are not refused here, since the owner can stop them before the rewrite is carried out.
func (strategyScriptUseCase *StrategyScriptUseCase) InspectStrategyScriptRewrite(
	executionContext context.Context, writeDto StrategyScriptWriteDto,
) (RewriteTargetDto, error) {
	if writeDto.ID == 0 {
		return RewriteTargetDto{}, StrategyScriptNotFound(writeDto.ID)
	}

	existingStrategyScript, _, rewriteError := strategyScriptUseCase.preparedRewrite(executionContext, writeDto)
	if rewriteError != nil {
		return RewriteTargetDto{}, rewriteError
	}

	references, referencesError := strategyScriptUseCase.strategyBotReferenceReader.ReadReferencesToStrategyScript(
		executionContext, writeDto.OwnerID, writeDto.ID)
	if referencesError != nil {
		return RewriteTargetDto{}, referencesError
	}

	return RewriteTargetDto{
		ID:                existingStrategyScript.ID,
		Name:              existingStrategyScript.Name,
		UpdatedAt:         existingStrategyScript.UpdatedAt.UTC(),
		BotReferenceCount: references.TotalCount,
	}, nil
}

// preparedRewrite reads the script as it stands and settles what the rewrite would make of it.
func (strategyScriptUseCase *StrategyScriptUseCase) preparedRewrite(
	executionContext context.Context, writeDto StrategyScriptWriteDto,
) (StrategyScript, StrategyScriptDomain, error) {
	existingStrategyScript, findError := strategyScriptUseCase.strategyScriptRepository.FindOne(
		executionContext, writeDto.ID)
	if findError != nil {
		return StrategyScript{}, StrategyScriptDomain{}, findError
	}

	rewrittenStrategyScript, rewriteError := NewStrategyScriptAccessDomain(existingStrategyScript, writeDto.OwnerID, false).
		RewrittenAs(writeDto)

	return existingStrategyScript, rewrittenStrategyScript, rewriteError
}

// SwitchStrategyScriptUsage moves the viewer's script, marketplace copies included, to the other usage; switching to the
// usage it has changes nothing, and a switch to the chart is refused while anything computes with the script.
func (strategyScriptUseCase *StrategyScriptUseCase) SwitchStrategyScriptUsage(
	executionContext context.Context, viewerID uint, id uint, requestedUsage string,
) (StrategyScriptDto, error) {
	tradingStrategyNames, tradingStrategyError := strategyScriptUseCase.tradingStrategyNameReader.
		ReadNamesUsingStrategyScript(executionContext, id)
	if tradingStrategyError != nil {
		return StrategyScriptDto{}, tradingStrategyError
	}

	screeningProfileNames, screeningProfileError := strategyScriptUseCase.symbolScreeningProfileNameReader.
		ReadNamesUsingStrategyScript(executionContext, id)
	if screeningProfileError != nil {
		return StrategyScriptDto{}, screeningProfileError
	}

	strategyScript, ownershipError := strategyScriptUseCase.requireOwnership(executionContext, viewerID, id)
	if ownershipError != nil {
		return StrategyScriptDto{}, ownershipError
	}

	// A switch must say where to: blank means calculation only when a script is created.
	if strings.TrimSpace(requestedUsage) == "" {
		return StrategyScriptDto{}, fmt.Errorf("%w: 切換用途時必須說要切成 %s 或 %s",
			ErrStrategyScriptValidation, StrategyScriptUsageChart, StrategyScriptUsageCalculation)
	}

	usage, usageError := NewStrategyScriptUsageDomain(requestedUsage)
	if usageError != nil {
		return StrategyScriptDto{}, usageError
	}
	if string(usage.Value()) == strategyScript.Usage {
		return strategyScript.ToDto(), nil
	}
	if usage.IsChart() && len(tradingStrategyNames)+len(screeningProfileNames) > 0 {
		return StrategyScriptDto{}, StrategyScriptUsageInUse(tradingStrategyNames, screeningProfileNames)
	}

	switchedStrategyScript, updateError := strategyScriptUseCase.strategyScriptRepository.UpdateUsage(
		executionContext, id, string(usage.Value()))
	if updateError != nil {
		return StrategyScriptDto{}, updateError
	}

	return switchedStrategyScript.ToDto(), nil
}

// DeleteStrategyScript removes the viewer's script along with its marketplace listing; copies others adopted stay.
func (strategyScriptUseCase *StrategyScriptUseCase) DeleteStrategyScript(
	executionContext context.Context, viewerID uint, id uint,
) error {
	if _, ownershipError := strategyScriptUseCase.requireOwnership(
		executionContext, viewerID, id); ownershipError != nil {
		return ownershipError
	}

	return strategyScriptUseCase.strategyScriptRepository.Delete(executionContext, id)
}

// requireOwnership answers a stranger exactly as for a missing script and skips the publication gate, since publishing never grants the right to alter.
// It returns the script so a switch can check the usage it has.
func (strategyScriptUseCase *StrategyScriptUseCase) requireOwnership(
	executionContext context.Context, viewerID uint, id uint,
) (StrategyScript, error) {
	strategyScript, findError := strategyScriptUseCase.strategyScriptRepository.FindOne(executionContext, id)
	if findError != nil {
		return StrategyScript{}, findError
	}

	return strategyScript, NewStrategyScriptAccessDomain(strategyScript, viewerID, false).RequireOwnership()
}
