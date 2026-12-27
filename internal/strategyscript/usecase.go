package strategyscript

import (
	"context"
	"fmt"
	"strings"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// StrategyScriptService keeps the viewer's own scripts; it deliberately cannot reach K candles.
type StrategyScriptService struct {
	strategyScriptRepository IStrategyScriptRepository
}

func NewStrategyScriptService(strategyScriptRepository IStrategyScriptRepository) *StrategyScriptService {
	return &StrategyScriptService{strategyScriptRepository: strategyScriptRepository}
}

// CreateStrategyScript saves a new script, refusing one that breaks a rule (including having no owner) before anything is written.
func (strategyScriptService *StrategyScriptService) CreateStrategyScript(
	executionContext context.Context, writeDto StrategyScriptWriteDto,
) (StrategyScriptDto, error) {
	strategyScriptDomain, validationError := NewStrategyScriptDomain(writeDto)
	if validationError != nil {
		return StrategyScriptDto{}, validationError
	}

	savedStrategyScript, saveError := strategyScriptService.strategyScriptRepository.Save(executionContext, strategyScriptDomain.ToEntity())
	if saveError != nil {
		return StrategyScriptDto{}, saveError
	}

	return savedStrategyScript.ToDto(), nil
}

// ListAvailableStrategyScripts splits the viewer's scripts into their own work and their marketplace copies.
func (strategyScriptService *StrategyScriptService) ListAvailableStrategyScripts(
	executionContext context.Context, viewerID uint,
) (AvailableStrategyScriptsDto, error) {
	ownStrategyScripts, ownError := strategyScriptService.strategyScriptRepository.FindAllOwnedBy(executionContext, viewerID)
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

// UpdateStrategyScript rewrites a script under the create rules; a published script is rewritten too, since publishing shares the algorithm rather than a frozen copy.
func (strategyScriptService *StrategyScriptService) UpdateStrategyScript(
	executionContext context.Context, writeDto StrategyScriptWriteDto,
) (StrategyScriptDto, error) {
	_, strategyScriptDomain, rewriteError := strategyScriptService.preparedRewrite(executionContext, writeDto)
	if rewriteError != nil {
		return StrategyScriptDto{}, rewriteError
	}

	updatedStrategyScript, updateError := strategyScriptService.strategyScriptRepository.Update(
		executionContext, strategyScriptDomain.ToEntity())
	if updateError != nil {
		return StrategyScriptDto{}, updateError
	}

	return updatedStrategyScript.ToDto(), nil
}

// InspectStrategyScriptRewrite applies every rule a rewrite would, writes nothing, and returns the script as it stands.
func (strategyScriptService *StrategyScriptService) InspectStrategyScriptRewrite(
	executionContext context.Context, writeDto StrategyScriptWriteDto,
) (StrategyScriptDto, error) {
	existingStrategyScript, _, rewriteError := strategyScriptService.preparedRewrite(executionContext, writeDto)
	if rewriteError != nil {
		return StrategyScriptDto{}, rewriteError
	}

	return existingStrategyScript.ToDto(), nil
}

// preparedRewrite checks a rewrite in the order that reveals nothing to a stranger: identifier, ownership, then content.
func (strategyScriptService *StrategyScriptService) preparedRewrite(
	executionContext context.Context, writeDto StrategyScriptWriteDto,
) (StrategyScript, StrategyScriptDomain, error) {
	// Refuse an ID-less rewrite here instead of relying on what the ORM does with a write that names no row.
	if writeDto.ID == 0 {
		return StrategyScript{}, StrategyScriptDomain{}, StrategyScriptNotFound(writeDto.ID)
	}

	existingStrategyScript, findError := strategyScriptService.strategyScriptRepository.FindOne(
		executionContext, writeDto.ID)
	if findError != nil {
		return StrategyScript{}, StrategyScriptDomain{}, findError
	}

	if rewritableError := NewStrategyScriptAccessDomain(existingStrategyScript, writeDto.OwnerID, false).
		RequireRewritable(StrategyScriptFromMarketplaceNotRewritable()); rewritableError != nil {
		return StrategyScript{}, StrategyScriptDomain{}, rewritableError
	}

	// Usage is switched on its own; a rewrite keeps the stored one.
	if strings.TrimSpace(writeDto.Usage) != "" {
		return StrategyScript{}, StrategyScriptDomain{}, StrategyScriptUsageNotRewritable()
	}
	writeDto.Usage = existingStrategyScript.Usage

	// The market data kind is judged against the stored one: omitting it keeps it, changing it is refused.
	existingMarketDataKind, existingKindError := market.NewMarketDataKindDomain(
		existingStrategyScript.MarketDataKind)
	if existingKindError != nil {
		return StrategyScript{}, StrategyScriptDomain{}, existingKindError
	}

	marketDataKind, retainingError := NewStrategyScriptMarketDataKindDomain(existingMarketDataKind).
		Retaining(writeDto.MarketDataKind)
	if retainingError != nil {
		return StrategyScript{}, StrategyScriptDomain{}, retainingError
	}
	writeDto.MarketDataKind = string(marketDataKind.Value())

	strategyScriptDomain, validationError := NewStrategyScriptDomain(writeDto)
	if validationError != nil {
		return StrategyScript{}, StrategyScriptDomain{}, validationError
	}

	return existingStrategyScript, strategyScriptDomain, nil
}

// SwitchStrategyScriptUsage moves the viewer's script, marketplace copies included, to the other usage; switching to the usage it has changes nothing.
func (strategyScriptService *StrategyScriptService) SwitchStrategyScriptUsage(
	executionContext context.Context, switchDto StrategyScriptUsageSwitchDto,
) (StrategyScriptDto, error) {
	strategyScript, ownershipError := strategyScriptService.requireOwnership(
		executionContext, switchDto.ViewerID, switchDto.StrategyScriptID)
	if ownershipError != nil {
		return StrategyScriptDto{}, ownershipError
	}

	// A switch must say where to: blank means calculation only when a script is created.
	if strings.TrimSpace(switchDto.Usage) == "" {
		return StrategyScriptDto{}, fmt.Errorf("%w: 切換用途時必須說要切成 %s 或 %s",
			ErrStrategyScriptValidation, StrategyScriptUsageChart, StrategyScriptUsageCalculation)
	}

	usage, usageError := NewStrategyScriptUsageDomain(switchDto.Usage)
	if usageError != nil {
		return StrategyScriptDto{}, usageError
	}

	if string(usage.Value()) == strategyScript.Usage {
		return strategyScript.ToDto(), nil
	}

	if usage.IsChart() && len(switchDto.TradingStrategyNames)+len(switchDto.ScreeningProfileNames) > 0 {
		return StrategyScriptDto{}, StrategyScriptUsageInUse(
			switchDto.TradingStrategyNames, switchDto.ScreeningProfileNames)
	}

	switchedStrategyScript, updateError := strategyScriptService.strategyScriptRepository.UpdateUsage(
		executionContext, switchDto.StrategyScriptID, string(usage.Value()))
	if updateError != nil {
		return StrategyScriptDto{}, updateError
	}

	return switchedStrategyScript.ToDto(), nil
}

// DeleteStrategyScript removes the viewer's script along with its marketplace listing; copies others adopted stay.
func (strategyScriptService *StrategyScriptService) DeleteStrategyScript(
	executionContext context.Context, viewerID uint, id uint,
) error {
	if _, ownershipError := strategyScriptService.requireOwnership(
		executionContext, viewerID, id); ownershipError != nil {
		return ownershipError
	}

	return strategyScriptService.strategyScriptRepository.Delete(executionContext, id)
}

// requireOwnership answers a stranger exactly as for a missing script and skips the publication gate, since publishing never grants the right to alter.
// It returns the script so a rewrite can check the stored market data kind.
func (strategyScriptService *StrategyScriptService) requireOwnership(
	executionContext context.Context, viewerID uint, id uint,
) (StrategyScript, error) {
	strategyScript, findError := strategyScriptService.strategyScriptRepository.FindOne(executionContext, id)
	if findError != nil {
		return StrategyScript{}, findError
	}

	return strategyScript, NewStrategyScriptAccessDomain(strategyScript, viewerID, false).RequireOwnership()
}

// StrategyScriptApplication joins the strategy script service with what uses scripts, which do not know about each other.
type StrategyScriptApplication struct {
	strategyScriptService            *StrategyScriptService
	strategyBotReferenceReader       IStrategyBotReferenceReader
	tradingStrategyNameReader        ITradingStrategyNameReader
	symbolScreeningProfileNameReader ISymbolScreeningProfileNameReader
}

func NewStrategyScriptApplication(
	strategyScriptService *StrategyScriptService,
	strategyBotReferenceReader IStrategyBotReferenceReader,
	tradingStrategyNameReader ITradingStrategyNameReader,
	symbolScreeningProfileNameReader ISymbolScreeningProfileNameReader,
) *StrategyScriptApplication {
	return &StrategyScriptApplication{
		strategyScriptService:            strategyScriptService,
		strategyBotReferenceReader:       strategyBotReferenceReader,
		tradingStrategyNameReader:        tradingStrategyNameReader,
		symbolScreeningProfileNameReader: symbolScreeningProfileNameReader,
	}
}

// SwitchStrategyScriptUsage hands the service what computes with the script, so a switch to the chart is refused while anything does.
func (strategyScriptApplication *StrategyScriptApplication) SwitchStrategyScriptUsage(
	executionContext context.Context, viewerID uint, id uint, usage string,
) (StrategyScriptDto, error) {
	tradingStrategyNames, tradingStrategyError := strategyScriptApplication.tradingStrategyNameReader.
		ReadNamesUsingStrategyScript(executionContext, id)
	if tradingStrategyError != nil {
		return StrategyScriptDto{}, tradingStrategyError
	}

	screeningProfileNames, screeningProfileError := strategyScriptApplication.symbolScreeningProfileNameReader.
		ReadNamesUsingStrategyScript(executionContext, id)
	if screeningProfileError != nil {
		return StrategyScriptDto{}, screeningProfileError
	}

	return strategyScriptApplication.strategyScriptService.SwitchStrategyScriptUsage(executionContext,
		StrategyScriptUsageSwitchDto{
			ViewerID:              viewerID,
			StrategyScriptID:      id,
			Usage:                 usage,
			TradingStrategyNames:  tradingStrategyNames,
			ScreeningProfileNames: screeningProfileNames,
		})
}

func (strategyScriptApplication *StrategyScriptApplication) CreateStrategyScript(
	executionContext context.Context, writeDto StrategyScriptWriteDto,
) (StrategyScriptDto, error) {
	return strategyScriptApplication.strategyScriptService.CreateStrategyScript(executionContext, writeDto)
}

func (strategyScriptApplication *StrategyScriptApplication) ListAvailableStrategyScripts(
	executionContext context.Context, viewerID uint,
) (AvailableStrategyScriptsDto, error) {
	return strategyScriptApplication.strategyScriptService.ListAvailableStrategyScripts(executionContext, viewerID)
}

// UpdateStrategyScript refuses while any of the owner's running bots uses the script, naming them, for the
// same reason a followed trading strategy is refused; stopped bots pick up the new version on next start.
func (strategyScriptApplication *StrategyScriptApplication) UpdateStrategyScript(
	executionContext context.Context, writeDto StrategyScriptWriteDto,
) (StrategyScriptDto, error) {
	// An ID-less rewrite goes straight to the service, which refuses it before any read.
	if writeDto.ID == 0 {
		return strategyScriptApplication.strategyScriptService.UpdateStrategyScript(executionContext, writeDto)
	}

	// Checked first so a stranger's script is refused with the usual not-found sentence, and a running bot
	// is reported before validation errors.
	if _, findError := strategyScriptApplication.strategyScriptService.requireOwnership(
		executionContext, writeDto.OwnerID, writeDto.ID); findError != nil {
		return StrategyScriptDto{}, findError
	}

	references, referencesError := strategyScriptApplication.strategyBotReferenceReader.ReadReferencesToStrategyScript(
		executionContext, writeDto.OwnerID, writeDto.ID)
	if referencesError != nil {
		return StrategyScriptDto{}, referencesError
	}

	if len(references.RunningBotNames) > 0 {
		return StrategyScriptDto{}, StrategyScriptBotRunning(references.RunningBotNames)
	}

	return strategyScriptApplication.strategyScriptService.UpdateStrategyScript(executionContext, writeDto)
}

// InspectStrategyScriptRewrite applies the rewrite's rules without writing and says how many bots use the script;
// running bots are not refused here, since the owner can stop them before the rewrite is carried out.
func (strategyScriptApplication *StrategyScriptApplication) InspectStrategyScriptRewrite(
	executionContext context.Context, writeDto StrategyScriptWriteDto,
) (RewriteTargetDto, error) {
	strategyScriptDto, inspectError := strategyScriptApplication.strategyScriptService.InspectStrategyScriptRewrite(
		executionContext, writeDto)
	if inspectError != nil {
		return RewriteTargetDto{}, inspectError
	}

	references, referencesError := strategyScriptApplication.strategyBotReferenceReader.ReadReferencesToStrategyScript(
		executionContext, writeDto.OwnerID, writeDto.ID)
	if referencesError != nil {
		return RewriteTargetDto{}, referencesError
	}

	return RewriteTargetDto{
		ID:                strategyScriptDto.ID,
		Name:              strategyScriptDto.Name,
		UpdatedAt:         strategyScriptDto.UpdatedAt,
		BotReferenceCount: references.TotalCount,
	}, nil
}

func (strategyScriptApplication *StrategyScriptApplication) DeleteStrategyScript(
	executionContext context.Context, viewerID uint, id uint,
) error {
	return strategyScriptApplication.strategyScriptService.DeleteStrategyScript(executionContext, viewerID, id)
}
