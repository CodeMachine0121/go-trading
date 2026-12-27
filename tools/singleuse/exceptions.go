package main

// exceptionVo is a function or method that may stand although it is used in one place only.
type exceptionVo struct {
	// function is its folder, its type if it is a method, and its name, as the findings write them.
	function string
	reason   string
}

// baseline marks a function that was there before the check. The number of these may only go down, which CI compares
// with the base branch.
const baseline = "stood here on 2026-12-25"

// agreedExceptions are the baseline and those the owner agreed to. A new one needs the owner's word and a reason of its
// own; one that is no longer needed fails the check.
var agreedExceptions = []exceptionVo{
	{function: "cmd/server.backgroundJobsFor", reason: baseline},
	{function: "cmd/server.jobLeadershipUseCaseFor", reason: baseline},
	{function: "cmd/server.registerFeatures", reason: "the composition root: main calls it once, the tests call it to mount the whole program"},
	{function: "cmd/server.releaseLeadership", reason: baseline},
	{function: "cmd/server.serve", reason: baseline},
	{function: "internal/assistant.AssistantConversationHandler.readID", reason: baseline},
	{function: "internal/assistant.AssistantConversationService.recentMessagesOf", reason: baseline},
	{function: "internal/assistant.AssistantConversationService.runAssistantQueries", reason: baseline},
	{function: "internal/assistant.AssistantConversationService.runAssistantQuery", reason: baseline},
	{function: "internal/assistant.AssistantConversationService.start", reason: baseline},
	{function: "internal/assistant.AssistantPendingRevisionHandler.respondWithError", reason: baseline},
	{function: "internal/assistant.IndicatorCalculationAssistantQuery.requestFor", reason: baseline},
	{function: "internal/assistant.mostRecentClosedTrades", reason: baseline},
	{function: "internal/config.boolWithDefault", reason: baseline},
	{function: "internal/config.hostnameOrRandomName", reason: baseline},
	{function: "internal/config.loadAsWritten", reason: baseline},
	{function: "internal/config.loadTaiwanStockConfig", reason: baseline},
	{function: "internal/config.marketRules", reason: baseline},
	{function: "internal/config.nonNegativeIntWithDefault", reason: baseline},
	{function: "internal/config.nonNegativeSecondsWithDefault", reason: baseline},
	{function: "internal/config.timeZoneWithDefault", reason: baseline},
	{function: "internal/infrastructure/claude.ClaudeAssistantProxy.messagesFor", reason: baseline},
	{function: "internal/infrastructure/claude.ClaudeAssistantProxy.replyOf", reason: baseline},
	{function: "internal/infrastructure/claude.ClaudeAssistantProxy.toolsFor", reason: baseline},
	{function: "internal/infrastructure/binance.BinanceContractOrderProxy.failureOf", reason: baseline},
	{function: "internal/infrastructure/binance.BinanceContractFundingRateProxy.fetchPage", reason: baseline},
	{function: "internal/infrastructure/binance.BinanceContractMarketDataProxy.fetchPage", reason: baseline},
	{function: "internal/infrastructure/binance.BinanceContractSymbolLookupProxy.storeCatalogue", reason: baseline},
	{function: "internal/infrastructure/binance.BinanceContractSymbolLookupProxy.storeFundingIntervals", reason: baseline},
	{function: "internal/infrastructure/binance.BinanceLiveMarketDataProxy.connectionWithRoom", reason: baseline},
	{function: "internal/infrastructure/binance.BinanceMarketDataProxy.fetchPage", reason: baseline},
	{function: "internal/infrastructure/fugle.FugleIntradayLiveMarketDataProxy.ask", reason: baseline},
	{function: "internal/infrastructure/fugle.FugleIntradayLiveMarketDataProxy.effectiveInterval", reason: baseline},
	{function: "internal/infrastructure/fugle.FugleIntradayLiveMarketDataProxy.poll", reason: baseline},
	{function: "internal/infrastructure/fugle.FugleIntradayLiveMarketDataProxy.publish", reason: baseline},
	{function: "internal/infrastructure/fugle.FugleMarketDataProxy.ask", reason: baseline},
	{function: "internal/infrastructure/fugle.FugleMarketDataProxy.fetchDay", reason: baseline},
	{function: "internal/infrastructure/fugle.FugleMarketDataProxy.isSameLocalDay", reason: baseline},
	{function: "internal/infrastructure/binance.binanceKLine.tradeCount", reason: baseline},
	{function: "internal/infrastructure/binance.binanceLiveKLine.figures", reason: baseline},
	{function: "internal/infrastructure/binance.binanceLiveStreamConnection.unsubscribe", reason: baseline},
	{function: "internal/infrastructure/telegram.TelegramMessageDeliveryProxy.reasonFrom", reason: baseline},
	{function: "internal/infrastructure/telegram.TelegramMessageDeliveryProxy.sendMessageAddress", reason: baseline},
	{function: "internal/infrastructure/postgres.ConversationRepository.appendFailureOf", reason: baseline},
	{function: "internal/infrastructure/postgres.KCandleContractHistorySyncRunRepository.writeFailureOf", reason: baseline},
	{function: "internal/infrastructure/postgres.KCandleHistorySyncRunRepository.writeFailureOf", reason: baseline},
	{function: "internal/infrastructure/postgres.SchemaMigrator.allocateWatchedSymbolCapital", reason: baseline},
	{function: "internal/infrastructure/postgres.SchemaMigrator.clearOwnerlessRows", reason: baseline},
	{function: "internal/infrastructure/postgres.SchemaMigrator.copyMarketplaceDependencies", reason: baseline},
	{function: "internal/infrastructure/postgres.SchemaMigrator.createPartialIndexes", reason: baseline},
	{function: "internal/infrastructure/postgres.SchemaMigrator.dropRetiredColumns", reason: baseline},
	{function: "internal/infrastructure/postgres.SchemaMigrator.dropRetiredIndexes", reason: baseline},
	{function: "internal/infrastructure/postgres.SchemaMigrator.moveBotSymbolsOntoWatchedSymbols", reason: baseline},
	{function: "internal/infrastructure/postgres.SchemaMigrator.moveRulesOntoTradingStrategies", reason: baseline},
	{function: "internal/infrastructure/postgres.SchemaMigrator.moveTradingModesOntoBots", reason: baseline},
	{function: "internal/infrastructure/postgres.SchemaMigrator.prepareForTheMove", reason: baseline},
	{function: "internal/infrastructure/postgres.SchemaMigrator.pushIdentifiersPastEveryBot", reason: baseline},
	{function: "internal/infrastructure/postgres.SchemaMigrator.renameMovedRuleTables", reason: baseline},
	{function: "internal/infrastructure/postgres.StrategyBotRepository.writeFailureOf", reason: baseline},
	{function: "internal/infrastructure/postgres.StrategyScriptRepository.isNameAlreadyHeld", reason: baseline},
	{function: "internal/infrastructure/postgres.StrategyScriptRepository.replaceParameters", reason: baseline},
	{function: "internal/infrastructure/postgres.TradingStrategyRepository.writeFailureOf", reason: baseline},
	{function: "internal/infrastructure/postgres.UserRepository.isEmailAlreadyHeld", reason: baseline},
	{function: "internal/infrastructure/postgres.orderedQueryRecords", reason: baseline},
	{function: "internal/infrastructure/postgres.readConversation", reason: baseline},
	{function: "internal/infrastructure/yaegi.indicatorScriptRunner.execute", reason: baseline},
	{function: "internal/infrastructure/yaegi.indicatorScriptRunner.executeForEachElement", reason: baseline},
	{function: "internal/infrastructure/yaegi.indicatorScriptShape.readSignal", reason: baseline},
	{function: "internal/infrastructure/yaegi.indicatorScriptShape.valueOf", reason: baseline},
	{function: "internal/infrastructure/security.CachingAccessTokenProxy.recall", reason: baseline},
	{function: "internal/infrastructure/security.CachingAccessTokenProxy.remember", reason: baseline},
}
