package tradingstrategy

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// TradingStrategyUseCase keeps the viewer's trading strategies, checked against the scripts they name and the bots that
// follow them.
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

// Create saves a new trading strategy, refusing one that breaks a rule before anything is written.
func (u *TradingStrategyUseCase) Create(
	ctx context.Context, viewerID uint, writeDto TradingStrategyWriteDto,
) (TradingStrategyDto, error) {
	writeDto.OwnerID = viewerID
	// Clearing the ID stops a create from overwriting an existing (possibly foreign) strategy.
	writeDto.ID = 0

	resolvedWriteDto, err := u.withResolvedStrategyScripts(
		ctx, viewerID, writeDto)
	if err != nil {
		return TradingStrategyDto{}, err
	}

	tradingStrategyDomain, err := NewTradingStrategyDomain(resolvedWriteDto)
	if err != nil {
		return TradingStrategyDto{}, err
	}

	savedTradingStrategy, err := u.tradingStrategyRepository.Save(
		ctx, tradingStrategyDomain.ToEntity())
	if err != nil {
		return TradingStrategyDto{}, err
	}

	return savedTradingStrategy.ToDto(), nil
}

// List returns the owner's trading strategies by name; having none is an empty list.
func (u *TradingStrategyUseCase) List(
	ctx context.Context, ownerID uint,
) ([]TradingStrategyDto, error) {
	tradingStrategies, err := u.tradingStrategyRepository.ListByOwner(
		ctx, ownerID)
	if err != nil {
		return nil, err
	}

	tradingStrategyDtos := make([]TradingStrategyDto, 0, len(tradingStrategies))
	for _, tradingStrategy := range tradingStrategies {
		tradingStrategyDtos = append(tradingStrategyDtos, tradingStrategy.ToDto())
	}

	return tradingStrategyDtos, nil
}

// Get returns the viewer's own trading strategy; bot rounds read it as the bot's owner, so a round runs exactly what
// the owner sees.
func (u *TradingStrategyUseCase) Get(
	ctx context.Context, viewerID uint, id uint,
) (TradingStrategyDto, error) {
	tradingStrategy, err := u.findOwnedTradingStrategy(
		ctx, viewerID, id)
	if err != nil {
		return TradingStrategyDto{}, err
	}

	return tradingStrategy.ToDto(), nil
}

// Update refuses while any bot following the strategy is running, naming those bots,
// since a round must not straddle two versions of the rules; stopped bots simply pick up the new
// rules on next start.
func (u *TradingStrategyUseCase) Update(
	ctx context.Context, viewerID uint, writeDto TradingStrategyWriteDto,
) (TradingStrategyDto, error) {
	// Checked first so a running bot is reported before validation errors, and so a stranger's
	// strategy is refused with the usual not-found sentence.
	if _, err := u.findOwnedTradingStrategy(
		ctx, viewerID, writeDto.ID); err != nil {
		return TradingStrategyDto{}, err
	}

	references, err := u.strategyBotReferenceReader.GetReferencesTo(
		ctx, writeDto.ID)
	if err != nil {
		return TradingStrategyDto{}, err
	}

	if len(references.RunningBotNames) > 0 {
		return TradingStrategyDto{}, TradingStrategyBotRunning(references.RunningBotNames)
	}

	resolvedWriteDto, err := u.withResolvedStrategyScripts(
		ctx, viewerID, writeDto)
	if err != nil {
		return TradingStrategyDto{}, err
	}

	_, tradingStrategyDomain, err := u.preparedRewrite(
		ctx, viewerID, resolvedWriteDto)
	if err != nil {
		return TradingStrategyDto{}, err
	}

	savedTradingStrategy, err := u.tradingStrategyRepository.Save(
		ctx, tradingStrategyDomain.ToEntity())
	if err != nil {
		return TradingStrategyDto{}, err
	}

	return savedTradingStrategy.ToDto(), nil
}

// InspectRewrite applies the rewrite's rules without writing and says how many bots follow the
// strategy; running bots are not refused here, since the owner can stop them before the rewrite is carried out.
func (u *TradingStrategyUseCase) InspectRewrite(
	ctx context.Context, viewerID uint, writeDto TradingStrategyWriteDto,
) (strategyscript.RewriteTargetDto, error) {
	// Checked first so a stranger's strategy is refused with the usual not-found sentence.
	if _, err := u.findOwnedTradingStrategy(
		ctx, viewerID, writeDto.ID); err != nil {
		return strategyscript.RewriteTargetDto{}, err
	}

	resolvedWriteDto, err := u.withResolvedStrategyScripts(
		ctx, viewerID, writeDto)
	if err != nil {
		return strategyscript.RewriteTargetDto{}, err
	}

	storedTradingStrategy, _, err := u.preparedRewrite(
		ctx, viewerID, resolvedWriteDto)
	if err != nil {
		return strategyscript.RewriteTargetDto{}, err
	}

	references, err := u.strategyBotReferenceReader.GetReferencesTo(
		ctx, writeDto.ID)
	if err != nil {
		return strategyscript.RewriteTargetDto{}, err
	}

	return strategyscript.RewriteTargetDto{
		ID:                storedTradingStrategy.ID,
		Name:              storedTradingStrategy.Name,
		UpdatedAt:         storedTradingStrategy.UpdatedAt.UTC(),
		BotReferenceCount: references.TotalCount,
	}, nil
}

// preparedRewrite checks ownership before content, so a stranger's strategy reads as missing.
func (u *TradingStrategyUseCase) preparedRewrite(
	ctx context.Context, viewerID uint, writeDto TradingStrategyWriteDto,
) (TradingStrategy, TradingStrategyDomain, error) {
	storedTradingStrategy, err := u.findOwnedTradingStrategy(
		ctx, viewerID, writeDto.ID)
	if err != nil {
		return TradingStrategy{}, TradingStrategyDomain{}, err
	}

	// The owner always comes from storage, so a strategy cannot change hands.
	writeDto.OwnerID = storedTradingStrategy.OwnerID

	// Omitting the market data kind keeps the stored one; naming the other kind is refused.
	storedMarketDataKind, err := market.NewMarketDataKindDomain(
		storedTradingStrategy.MarketDataKind)
	if err != nil {
		return TradingStrategy{}, TradingStrategyDomain{}, err
	}

	retainedMarketDataKind, err := NewTradingStrategyMarketDataKindDomain(storedMarketDataKind).
		Retaining(writeDto.MarketDataKind)
	if err != nil {
		return TradingStrategy{}, TradingStrategyDomain{}, err
	}
	writeDto.MarketDataKind = string(retainedMarketDataKind.Value())

	tradingStrategyDomain, err := NewTradingStrategyDomain(writeDto)
	if err != nil {
		return TradingStrategy{}, TradingStrategyDomain{}, err
	}

	return storedTradingStrategy, tradingStrategyDomain, nil
}

// Delete refuses while any bot, running or not, still follows the strategy, since it
// would be left pointing at nothing.
func (u *TradingStrategyUseCase) Delete(
	ctx context.Context, viewerID uint, id uint,
) error {
	if _, err := u.findOwnedTradingStrategy(
		ctx, viewerID, id); err != nil {
		return err
	}

	references, err := u.strategyBotReferenceReader.GetReferencesTo(
		ctx, id)
	if err != nil {
		return err
	}

	if references.TotalCount > 0 {
		return TradingStrategyInUse(references.TotalCount)
	}

	// Read again after asking the bots: a strategy deleted meanwhile is refused as missing.
	if _, findError := u.findOwnedTradingStrategy(
		ctx, viewerID, id); findError != nil {
		return findError
	}

	return u.tradingStrategyRepository.Delete(ctx, id)
}

// withResolvedStrategyScripts copies each script's declared knobs into its source and doubles as
// the access gate: an unreadable script fails like a missing one, so sources cannot probe for
// scripts.
func (u *TradingStrategyUseCase) withResolvedStrategyScripts(
	ctx context.Context, viewerID uint, writeDto TradingStrategyWriteDto,
) (TradingStrategyWriteDto, error) {
	resolvedSources := make(
		[]TradingStrategySignalSourceWriteDto, 0, len(writeDto.SignalSources))

	for _, signalSource := range writeDto.SignalSources {
		runnableStrategyScript, err := u.strategyScriptAccessUseCase.
			ResolveOwned(ctx, viewerID, signalSource.StrategyScriptID)
		if err != nil {
			return TradingStrategyWriteDto{}, err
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

// findOwnedTradingStrategy answers a stranger exactly as for a missing strategy, so identifiers cannot be probed for
// existence.
func (u *TradingStrategyUseCase) findOwnedTradingStrategy(
	ctx context.Context, viewerID uint, id uint,
) (TradingStrategy, error) {
	tradingStrategy, err := u.tradingStrategyRepository.FindByID(
		ctx, id)
	if err != nil {
		return TradingStrategy{}, err
	}

	if tradingStrategy.OwnerID != viewerID {
		return TradingStrategy{}, TradingStrategyNotFound(id)
	}

	return tradingStrategy, nil
}

// ListNamesUsingStrategyScript names the trading strategies with a signal source naming the script.
func (u *TradingStrategyUseCase) ListNamesUsingStrategyScript(
	ctx context.Context, strategyScriptID uint,
) ([]string, error) {
	return u.tradingStrategyRepository.ListNamesByStrategyScript(ctx, strategyScriptID)
}
