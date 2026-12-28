package tradejournal

func contractTradeJournalOver(deps Deps) *ContractTradeJournalUseCase {
	followedStrategyUseCase := NewFollowedStrategyUseCase(deps.TradingStrategies)
	ownedTradeTagUseCase := NewOwnedTradeTagUseCase(deps.TradeTags)

	return NewContractTradeJournalUseCase(
		deps.ContractTradeRecords,
		NewContractTradeOpeningUseCase(
			deps.ContractTradingSymbols, followedStrategyUseCase, ownedTradeTagUseCase, deps.Settings, deps.JournalLinks, deps.Now),
		NewContractTradeFiguresUseCase(
			deps.ContractTradingSymbols, deps.ContractMaintenanceMarginTiers, deps.ContractKCandles,
			NewContractTradeMarketFactsUseCase(deps.ContractFundingRateSettlements, deps.ContractKCandles, deps.Now),
			followedStrategyUseCase, deps.Now),
		deps.Settings, followedStrategyUseCase, ownedTradeTagUseCase, deps.JournalLinks, deps.Now,
	)
}

func spotTradeJournalOver(deps Deps) *SpotTradeJournalUseCase {
	followedStrategyUseCase := NewFollowedStrategyUseCase(deps.TradingStrategies)
	ownedTradeTagUseCase := NewOwnedTradeTagUseCase(deps.TradeTags)

	return NewSpotTradeJournalUseCase(
		deps.SpotTradeRecords,
		NewSpotTradeOpeningUseCase(
			deps.TradingSymbols, followedStrategyUseCase, ownedTradeTagUseCase, deps.JournalLinks, deps.Now),
		NewSpotTradeFiguresUseCase(deps.KCandles, followedStrategyUseCase, deps.Now),
		deps.TradingSymbols, followedStrategyUseCase, ownedTradeTagUseCase, deps.JournalLinks, deps.Now,
	)
}
