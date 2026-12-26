package tradingstrategy

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// TradingStrategyApplication joins the trading strategy, strategy script and bot services, which do
// not know about each other.
type TradingStrategyApplication struct {
	tradingStrategyService     *TradingStrategyService
	strategyScriptService      *strategyscript.StrategyScriptService
	strategyBotReferenceReader IStrategyBotReferenceReader
}

func NewTradingStrategyApplication(
	tradingStrategyService *TradingStrategyService,
	strategyScriptService *strategyscript.StrategyScriptService,
	strategyBotReferenceReader IStrategyBotReferenceReader,
) *TradingStrategyApplication {
	return &TradingStrategyApplication{
		tradingStrategyService:     tradingStrategyService,
		strategyScriptService:      strategyScriptService,
		strategyBotReferenceReader: strategyBotReferenceReader,
	}
}

func (tradingStrategyApplication *TradingStrategyApplication) CreateTradingStrategy(
	executionContext context.Context, viewerID uint, writeDto TradingStrategyWriteDto,
) (TradingStrategyDto, error) {
	writeDto.OwnerID = viewerID

	resolvedWriteDto, resolveError := tradingStrategyApplication.withResolvedStrategyScripts(
		executionContext, viewerID, writeDto)
	if resolveError != nil {
		return TradingStrategyDto{}, resolveError
	}

	return tradingStrategyApplication.tradingStrategyService.CreateTradingStrategy(
		executionContext, resolvedWriteDto)
}

func (tradingStrategyApplication *TradingStrategyApplication) ListTradingStrategies(
	executionContext context.Context, viewerID uint,
) ([]TradingStrategyDto, error) {
	return tradingStrategyApplication.tradingStrategyService.ListTradingStrategies(
		executionContext, viewerID)
}

func (tradingStrategyApplication *TradingStrategyApplication) GetTradingStrategy(
	executionContext context.Context, viewerID uint, id uint,
) (TradingStrategyDto, error) {
	return tradingStrategyApplication.tradingStrategyService.GetTradingStrategy(
		executionContext, viewerID, id)
}

// UpdateTradingStrategy refuses while any bot following the strategy is running, naming those bots,
// since a round must not straddle two versions of the rules; stopped bots simply pick up the new
// rules on next start.
func (tradingStrategyApplication *TradingStrategyApplication) UpdateTradingStrategy(
	executionContext context.Context, viewerID uint, writeDto TradingStrategyWriteDto,
) (TradingStrategyDto, error) {
	// Checked first so a running bot is reported before validation errors, and so a stranger's
	// strategy is refused with the usual not-found sentence.
	if _, findError := tradingStrategyApplication.tradingStrategyService.GetTradingStrategy(
		executionContext, viewerID, writeDto.ID); findError != nil {
		return TradingStrategyDto{}, findError
	}

	references, referencesError := tradingStrategyApplication.strategyBotReferenceReader.ReadReferencesTo(
		executionContext, writeDto.ID)
	if referencesError != nil {
		return TradingStrategyDto{}, referencesError
	}

	if len(references.RunningBotNames) > 0 {
		return TradingStrategyDto{}, TradingStrategyBotRunning(references.RunningBotNames)
	}

	resolvedWriteDto, resolveError := tradingStrategyApplication.withResolvedStrategyScripts(
		executionContext, viewerID, writeDto)
	if resolveError != nil {
		return TradingStrategyDto{}, resolveError
	}

	return tradingStrategyApplication.tradingStrategyService.UpdateTradingStrategy(
		executionContext, viewerID, resolvedWriteDto)
}

// InspectTradingStrategyRewrite applies the rewrite's rules without writing and says how many bots follow the
// strategy; running bots are not refused here, since the owner can stop them before the rewrite is carried out.
func (tradingStrategyApplication *TradingStrategyApplication) InspectTradingStrategyRewrite(
	executionContext context.Context, viewerID uint, writeDto TradingStrategyWriteDto,
) (strategyscript.RewriteTargetDto, error) {
	// Checked first so a stranger's strategy is refused with the usual not-found sentence.
	if _, findError := tradingStrategyApplication.tradingStrategyService.GetTradingStrategy(
		executionContext, viewerID, writeDto.ID); findError != nil {
		return strategyscript.RewriteTargetDto{}, findError
	}

	resolvedWriteDto, resolveError := tradingStrategyApplication.withResolvedStrategyScripts(
		executionContext, viewerID, writeDto)
	if resolveError != nil {
		return strategyscript.RewriteTargetDto{}, resolveError
	}

	tradingStrategyDto, inspectError := tradingStrategyApplication.tradingStrategyService.
		InspectTradingStrategyRewrite(executionContext, viewerID, resolvedWriteDto)
	if inspectError != nil {
		return strategyscript.RewriteTargetDto{}, inspectError
	}

	references, referencesError := tradingStrategyApplication.strategyBotReferenceReader.ReadReferencesTo(
		executionContext, writeDto.ID)
	if referencesError != nil {
		return strategyscript.RewriteTargetDto{}, referencesError
	}

	return strategyscript.RewriteTargetDto{
		ID:                tradingStrategyDto.ID,
		Name:              tradingStrategyDto.Name,
		UpdatedAt:         tradingStrategyDto.UpdatedAt,
		BotReferenceCount: references.TotalCount,
	}, nil
}

// DeleteTradingStrategy refuses while any bot, running or not, still follows the strategy, since it
// would be left pointing at nothing.
func (tradingStrategyApplication *TradingStrategyApplication) DeleteTradingStrategy(
	executionContext context.Context, viewerID uint, id uint,
) error {
	if _, findError := tradingStrategyApplication.tradingStrategyService.GetTradingStrategy(
		executionContext, viewerID, id); findError != nil {
		return findError
	}

	references, referencesError := tradingStrategyApplication.strategyBotReferenceReader.ReadReferencesTo(
		executionContext, id)
	if referencesError != nil {
		return referencesError
	}

	if references.TotalCount > 0 {
		return TradingStrategyInUse(references.TotalCount)
	}

	return tradingStrategyApplication.tradingStrategyService.DeleteTradingStrategy(
		executionContext, viewerID, id)
}

// withResolvedStrategyScripts copies each script's declared knobs into its source and doubles as
// the access gate: an unreadable script fails like a missing one, so sources cannot probe for
// scripts.
func (tradingStrategyApplication *TradingStrategyApplication) withResolvedStrategyScripts(
	executionContext context.Context, viewerID uint, writeDto TradingStrategyWriteDto,
) (TradingStrategyWriteDto, error) {
	resolvedSources := make(
		[]TradingStrategySignalSourceWriteDto, 0, len(writeDto.SignalSources))

	for _, signalSource := range writeDto.SignalSources {
		runnableStrategyScript, resolveError := tradingStrategyApplication.strategyScriptService.
			ResolveOwnedStrategyScript(executionContext, viewerID, signalSource.StrategyScriptID)
		if resolveError != nil {
			return TradingStrategyWriteDto{}, resolveError
		}

		// Only the declarations are copied, never the script body, so an adopted marketplace script
		// stays unreadable to its adopter.
		signalSource.DeclaredParameters = runnableStrategyScript.Parameters
		signalSource.DeclaredResultType = runnableStrategyScript.ResultType
		signalSource.DeclaredMarketDataKind = runnableStrategyScript.MarketDataKind
		signalSource.DeclaredUsage = runnableStrategyScript.Usage
		resolvedSources = append(resolvedSources, signalSource)
	}

	writeDto.SignalSources = resolvedSources

	return writeDto, nil
}
