package strategybot

import (
	"fmt"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// StrategyBotRewriteDomain is a stored bot about to be rewritten: what it keeps, and what stands in the way.
type StrategyBotRewriteDomain struct {
	storedBot StrategyBot
	runState  StrategyBotRunStateDomain
}

func NewStrategyBotRewriteDomain(storedBot StrategyBot) StrategyBotRewriteDomain {
	return StrategyBotRewriteDomain{storedBot: storedBot, runState: NewStrategyBotRunStateDomain(storedBot)}
}

// Retaining fills in what a rewrite may not change or leaves out, so renaming a bot never turns it around or silences it; it refuses a running bot and a switch of market data kind.
func (rewriteDomain StrategyBotRewriteDomain) Retaining(writeDto StrategyBotWriteDto) (StrategyBotWriteDto, error) {
	if editableError := rewriteDomain.runState.RequireEditable(); editableError != nil {
		return StrategyBotWriteDto{}, editableError
	}

	// Read through the kind domain so bots stored before the choice existed keep their original kind.
	storedKind, storedKindError := market.NewMarketDataKindDomain(rewriteDomain.storedBot.MarketDataKind)
	if storedKindError != nil {
		return StrategyBotWriteDto{}, fmt.Errorf("%w: %w", ErrStrategyBotValidation, storedKindError)
	}

	retainedKind, retainError := NewStrategyBotMarketDataKindDomain(storedKind).Retaining(writeDto.MarketDataKind)
	if retainError != nil {
		return StrategyBotWriteDto{}, retainError
	}

	retainedNotifications := rewriteDomain.storedBot.NotificationsDto()
	// The owner always comes from storage, so a bot cannot change hands.
	writeDto.OwnerID = rewriteDomain.storedBot.OwnerID
	writeDto.MarketDataKind = string(retainedKind.Value())
	writeDto.RetainedCapitalAllocations = rewriteDomain.storedBot.CapitalAllocationDtos()
	writeDto.RetainedContractTradingMode = rewriteDomain.storedBot.ContractTradingMode
	writeDto.RetainedNotifications = &retainedNotifications
	if !writeDto.AutoOrderEntrySlippageTolerancePercentage.Valid {
		writeDto.AutoOrderEntrySlippageTolerancePercentage = decimal.NewNullDecimal(
			rewriteDomain.storedBot.AutoOrderEntrySlippageTolerancePercentage)
	}

	return writeDto, nil
}

// RequireAllowing refuses to rewrite a running bot, or to turn one around while its auto orders are on. Asked on the locked bot, since either may have been switched on meanwhile.
func (rewriteDomain StrategyBotRewriteDomain) RequireAllowing(rewrittenBot StrategyBotDomain) error {
	if editableError := rewriteDomain.runState.RequireEditable(); editableError != nil {
		return editableError
	}

	if rewriteDomain.storedBot.AutoOrderEnabled && rewrittenBot.ChangesTradingDirectionOf(rewriteDomain.storedBot) {
		return fmt.Errorf("%w: 自動下單開著時不能改交易方向——請先到網頁上這台機器人的詳細頁關掉自動下單",
			ErrStrategyBotTradingDirectionAutoOrderOn)
	}

	return nil
}

// WatchedSymbolRewrites are the watched symbols the rewrite could leave with something nobody closes: every one when the bot turns around, then those it drops.
func (rewriteDomain StrategyBotRewriteDomain) WatchedSymbolRewrites(
	rewrittenBot StrategyBotDomain,
) []StrategyBotWatchedSymbolRewriteDomain {
	watchedSymbolRewrites := []StrategyBotWatchedSymbolRewriteDomain{}
	if rewrittenBot.ChangesTradingDirectionOf(rewriteDomain.storedBot) {
		for _, watchedSymbol := range rewriteDomain.storedBot.WatchedSymbols {
			watchedSymbolRewrites = append(watchedSymbolRewrites, StrategyBotWatchedSymbolRewriteDomain{
				watchedSymbol: NewStrategyBotWatchedSymbolDomain(watchedSymbol)})
		}
	}

	for _, droppedSymbol := range rewrittenBot.WatchedSymbolsDroppedFrom(rewriteDomain.storedBot) {
		watchedSymbolRewrites = append(watchedSymbolRewrites, StrategyBotWatchedSymbolRewriteDomain{
			watchedSymbol: droppedSymbol, isDropped: true})
	}

	return watchedSymbolRewrites
}

// StrategyBotWatchedSymbolRewriteDomain is one watched symbol a rewrite either turns around or drops.
type StrategyBotWatchedSymbolRewriteDomain struct {
	watchedSymbol StrategyBotWatchedSymbolDomain
	isDropped     bool
}

func (rewriteDomain StrategyBotWatchedSymbolRewriteDomain) Symbol() string {
	return rewriteDomain.watchedSymbol.Symbol()
}

func (rewriteDomain StrategyBotWatchedSymbolRewriteDomain) RequireAllowed(hasUnsettledAutoOrder bool) error {
	if rewriteDomain.isDropped {
		return rewriteDomain.watchedSymbol.RequireRemovable(hasUnsettledAutoOrder)
	}

	return rewriteDomain.watchedSymbol.RequireFlatForDirectionChange(hasUnsettledAutoOrder)
}
