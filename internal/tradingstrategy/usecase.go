package tradingstrategy

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// TradingStrategyUseCase keeps the viewer's trading strategies, checked against the scripts they name and the bots that follow them.
type TradingStrategyUseCase struct {
	tradingStrategyRepository   ITradingStrategyRepository
	strategyScriptAccessUseCase *strategyscript.StrategyScriptAccessUseCase
	strategyBotReferenceReader  IStrategyBotReferenceReader
}

func NewTradingStrategyUseCase(
	tradingStrategyRepository ITradingStrategyRepository,
	strategyScriptAccessUseCase *strategyscript.StrategyScriptAccessUseCase,
	strategyBotReferenceReader IStrategyBotReferenceReader,
) *TradingStrategyUseCase {
	return &TradingStrategyUseCase{
		tradingStrategyRepository:   tradingStrategyRepository,
		strategyScriptAccessUseCase: strategyScriptAccessUseCase,
		strategyBotReferenceReader:  strategyBotReferenceReader,
	}
}

// CreateTradingStrategy saves a new trading strategy, refusing one that breaks a rule before anything is written.
func (tradingStrategyUseCase *TradingStrategyUseCase) CreateTradingStrategy(
	executionContext context.Context, viewerID uint, writeDto TradingStrategyWriteDto,
) (TradingStrategyDto, error) {
	writeDto.OwnerID = viewerID
	// Clearing the ID stops a create from overwriting an existing (possibly foreign) strategy.
	writeDto.ID = 0

	resolvedWriteDto, resolveError := tradingStrategyUseCase.withResolvedStrategyScripts(
		executionContext, viewerID, writeDto)
	if resolveError != nil {
		return TradingStrategyDto{}, resolveError
	}

	tradingStrategyDomain, validationError := NewTradingStrategyDomain(resolvedWriteDto)
	if validationError != nil {
		return TradingStrategyDto{}, validationError
	}

	savedTradingStrategy, saveError := tradingStrategyUseCase.tradingStrategyRepository.Save(
		executionContext, tradingStrategyDomain.ToEntity())
	if saveError != nil {
		return TradingStrategyDto{}, saveError
	}

	return savedTradingStrategy.ToDto(), nil
}

// ListTradingStrategies returns the owner's trading strategies by name; having none is an empty list.
func (tradingStrategyUseCase *TradingStrategyUseCase) ListTradingStrategies(
	executionContext context.Context, ownerID uint,
) ([]TradingStrategyDto, error) {
	tradingStrategies, findError := tradingStrategyUseCase.tradingStrategyRepository.FindAllByOwner(
		executionContext, ownerID)
	if findError != nil {
		return nil, findError
	}

	tradingStrategyDtos := make([]TradingStrategyDto, 0, len(tradingStrategies))
	for _, tradingStrategy := range tradingStrategies {
		tradingStrategyDtos = append(tradingStrategyDtos, tradingStrategy.ToDto())
	}

	return tradingStrategyDtos, nil
}

// GetTradingStrategy returns the viewer's own trading strategy; bot rounds read it as the bot's owner, so a round runs exactly what the owner sees.
func (tradingStrategyUseCase *TradingStrategyUseCase) GetTradingStrategy(
	executionContext context.Context, viewerID uint, id uint,
) (TradingStrategyDto, error) {
	tradingStrategy, findError := tradingStrategyUseCase.findOwnedTradingStrategy(
		executionContext, viewerID, id)
	if findError != nil {
		return TradingStrategyDto{}, findError
	}

	return tradingStrategy.ToDto(), nil
}

// UpdateTradingStrategy refuses while any bot following the strategy is running, naming those bots,
// since a round must not straddle two versions of the rules; stopped bots simply pick up the new
// rules on next start.
func (tradingStrategyUseCase *TradingStrategyUseCase) UpdateTradingStrategy(
	executionContext context.Context, viewerID uint, writeDto TradingStrategyWriteDto,
) (TradingStrategyDto, error) {
	// Checked first so a running bot is reported before validation errors, and so a stranger's
	// strategy is refused with the usual not-found sentence.
	if _, findError := tradingStrategyUseCase.findOwnedTradingStrategy(
		executionContext, viewerID, writeDto.ID); findError != nil {
		return TradingStrategyDto{}, findError
	}

	references, referencesError := tradingStrategyUseCase.strategyBotReferenceReader.ReadReferencesTo(
		executionContext, writeDto.ID)
	if referencesError != nil {
		return TradingStrategyDto{}, referencesError
	}

	if len(references.RunningBotNames) > 0 {
		return TradingStrategyDto{}, TradingStrategyBotRunning(references.RunningBotNames)
	}

	resolvedWriteDto, resolveError := tradingStrategyUseCase.withResolvedStrategyScripts(
		executionContext, viewerID, writeDto)
	if resolveError != nil {
		return TradingStrategyDto{}, resolveError
	}

	_, tradingStrategyDomain, rewriteError := tradingStrategyUseCase.preparedRewrite(
		executionContext, viewerID, resolvedWriteDto)
	if rewriteError != nil {
		return TradingStrategyDto{}, rewriteError
	}

	savedTradingStrategy, saveError := tradingStrategyUseCase.tradingStrategyRepository.Save(
		executionContext, tradingStrategyDomain.ToEntity())
	if saveError != nil {
		return TradingStrategyDto{}, saveError
	}

	return savedTradingStrategy.ToDto(), nil
}

// InspectTradingStrategyRewrite applies the rewrite's rules without writing and says how many bots follow the
// strategy; running bots are not refused here, since the owner can stop them before the rewrite is carried out.
func (tradingStrategyUseCase *TradingStrategyUseCase) InspectTradingStrategyRewrite(
	executionContext context.Context, viewerID uint, writeDto TradingStrategyWriteDto,
) (strategyscript.RewriteTargetDto, error) {
	// Checked first so a stranger's strategy is refused with the usual not-found sentence.
	if _, findError := tradingStrategyUseCase.findOwnedTradingStrategy(
		executionContext, viewerID, writeDto.ID); findError != nil {
		return strategyscript.RewriteTargetDto{}, findError
	}

	resolvedWriteDto, resolveError := tradingStrategyUseCase.withResolvedStrategyScripts(
		executionContext, viewerID, writeDto)
	if resolveError != nil {
		return strategyscript.RewriteTargetDto{}, resolveError
	}

	storedTradingStrategy, _, rewriteError := tradingStrategyUseCase.preparedRewrite(
		executionContext, viewerID, resolvedWriteDto)
	if rewriteError != nil {
		return strategyscript.RewriteTargetDto{}, rewriteError
	}

	references, referencesError := tradingStrategyUseCase.strategyBotReferenceReader.ReadReferencesTo(
		executionContext, writeDto.ID)
	if referencesError != nil {
		return strategyscript.RewriteTargetDto{}, referencesError
	}

	return strategyscript.RewriteTargetDto{
		ID:                storedTradingStrategy.ID,
		Name:              storedTradingStrategy.Name,
		UpdatedAt:         storedTradingStrategy.UpdatedAt.UTC(),
		BotReferenceCount: references.TotalCount,
	}, nil
}

// preparedRewrite checks ownership before content, so a stranger's strategy reads as missing.
func (tradingStrategyUseCase *TradingStrategyUseCase) preparedRewrite(
	executionContext context.Context, viewerID uint, writeDto TradingStrategyWriteDto,
) (TradingStrategy, TradingStrategyDomain, error) {
	storedTradingStrategy, findError := tradingStrategyUseCase.findOwnedTradingStrategy(
		executionContext, viewerID, writeDto.ID)
	if findError != nil {
		return TradingStrategy{}, TradingStrategyDomain{}, findError
	}

	// The owner always comes from storage, so a strategy cannot change hands.
	writeDto.OwnerID = storedTradingStrategy.OwnerID

	// Omitting the market data kind keeps the stored one; naming the other kind is refused.
	storedMarketDataKind, storedKindError := market.NewMarketDataKindDomain(
		storedTradingStrategy.MarketDataKind)
	if storedKindError != nil {
		return TradingStrategy{}, TradingStrategyDomain{}, storedKindError
	}

	retainedMarketDataKind, retainError := NewTradingStrategyMarketDataKindDomain(storedMarketDataKind).
		Retaining(writeDto.MarketDataKind)
	if retainError != nil {
		return TradingStrategy{}, TradingStrategyDomain{}, retainError
	}
	writeDto.MarketDataKind = string(retainedMarketDataKind.Value())

	tradingStrategyDomain, validationError := NewTradingStrategyDomain(writeDto)
	if validationError != nil {
		return TradingStrategy{}, TradingStrategyDomain{}, validationError
	}

	return storedTradingStrategy, tradingStrategyDomain, nil
}

// DeleteTradingStrategy refuses while any bot, running or not, still follows the strategy, since it
// would be left pointing at nothing.
func (tradingStrategyUseCase *TradingStrategyUseCase) DeleteTradingStrategy(
	executionContext context.Context, viewerID uint, id uint,
) error {
	if _, findError := tradingStrategyUseCase.findOwnedTradingStrategy(
		executionContext, viewerID, id); findError != nil {
		return findError
	}

	references, referencesError := tradingStrategyUseCase.strategyBotReferenceReader.ReadReferencesTo(
		executionContext, id)
	if referencesError != nil {
		return referencesError
	}

	if references.TotalCount > 0 {
		return TradingStrategyInUse(references.TotalCount)
	}

	// Read again after asking the bots: a strategy deleted meanwhile is refused as missing.
	if _, findError := tradingStrategyUseCase.findOwnedTradingStrategy(
		executionContext, viewerID, id); findError != nil {
		return findError
	}

	return tradingStrategyUseCase.tradingStrategyRepository.Delete(executionContext, id)
}

// withResolvedStrategyScripts copies each script's declared knobs into its source and doubles as
// the access gate: an unreadable script fails like a missing one, so sources cannot probe for
// scripts.
func (tradingStrategyUseCase *TradingStrategyUseCase) withResolvedStrategyScripts(
	executionContext context.Context, viewerID uint, writeDto TradingStrategyWriteDto,
) (TradingStrategyWriteDto, error) {
	resolvedSources := make(
		[]TradingStrategySignalSourceWriteDto, 0, len(writeDto.SignalSources))

	for _, signalSource := range writeDto.SignalSources {
		runnableStrategyScript, resolveError := tradingStrategyUseCase.strategyScriptAccessUseCase.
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

// findOwnedTradingStrategy answers a stranger exactly as for a missing strategy, so identifiers cannot be probed for existence.
func (tradingStrategyUseCase *TradingStrategyUseCase) findOwnedTradingStrategy(
	executionContext context.Context, viewerID uint, id uint,
) (TradingStrategy, error) {
	tradingStrategy, findError := tradingStrategyUseCase.tradingStrategyRepository.FindOne(
		executionContext, id)
	if findError != nil {
		return TradingStrategy{}, findError
	}

	if tradingStrategy.OwnerID != viewerID {
		return TradingStrategy{}, TradingStrategyNotFound(id)
	}

	return tradingStrategy, nil
}

// ReadNamesUsingStrategyScript names the trading strategies with a signal source naming the script.
func (tradingStrategyUseCase *TradingStrategyUseCase) ReadNamesUsingStrategyScript(
	executionContext context.Context, strategyScriptID uint,
) ([]string, error) {
	return tradingStrategyUseCase.tradingStrategyRepository.FindNamesByStrategyScript(executionContext, strategyScriptID)
}
