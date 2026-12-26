package strategyscript

import (
	"context"
)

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

func (strategyScriptApplication *StrategyScriptApplication) GetStrategyScript(
	executionContext context.Context, viewerID uint, id uint,
) (StrategyScriptDto, error) {
	return strategyScriptApplication.strategyScriptService.GetStrategyScript(executionContext, viewerID, id)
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
	if _, findError := strategyScriptApplication.strategyScriptService.GetStrategyScript(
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
