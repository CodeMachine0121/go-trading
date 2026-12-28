package strategybot

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
)

// positionSuggester works out the position a round suggests, and invites its reader to record the trade.
type positionSuggester struct {
	contractTradingSymbolReader             IContractTradingSymbolReader
	contractMaintenanceMarginTierRepository contractmarketdata.IContractMaintenanceMarginTierRepository
	contractFundingRateSettlementRepository contractmarketdata.IContractFundingRateSettlementRepository
	journalLinkOfferer                      IJournalLinkOfferer
}

// suggest leaves a round whose settings no one can read without a position. The venue is read only when there is something to suggest, and a failed read counts as not known.
func (suggester positionSuggester) suggest(executionContext context.Context, round StrategyBotRoundDto) StrategyBotRoundDto {
	suggestion, settingsError := NewStrategyBotPositionSuggestionDomain(round)
	if settingsError != nil {
		return suggester.journalLinkOfferer.OfferJournalLink(round)
	}
	if !suggestion.NeedsVenue() {
		return suggester.journalLinkOfferer.OfferJournalLink(suggestion.ToRoundDto())
	}

	contractTradingSymbol, isRegistered, findSymbolError := suggester.contractTradingSymbolReader.
		FindBySymbol(executionContext, round.Symbol)
	maintenanceMarginTiers, findTiersError := suggester.contractMaintenanceMarginTierRepository.
		ListBySymbol(executionContext, round.Symbol)
	if findTiersError != nil {
		maintenanceMarginTiers = nil
	}
	latestSettlement, hasSettlement, findSettlementError := suggester.contractFundingRateSettlementRepository.
		FindLatest(executionContext, round.Symbol)

	return suggester.journalLinkOfferer.OfferJournalLink(suggestion.ToRoundDtoOn(NewContractStrategyBotVenueDomain(
		contractTradingSymbol, isRegistered && findSymbolError == nil, maintenanceMarginTiers,
		latestSettlement, hasSettlement && findSettlementError == nil)))
}
