package tradejournal

import (
	"time"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// Deps is what the trade journal feature needs of the rest of the program.
type Deps struct {
	ContractTradeRecords IContractTradeRecordRepository
	SpotTradeRecords     ISpotTradeRecordRepository
	TradeTags            ITradeTagRepository
	Settings             ITradeJournalSettingRepository
	// JournalLinks is built before the features: a strategy bot's round offers its links through it.
	JournalLinks *TradeJournalLinkService

	// TradingStrategies names the strategies trades follow; Strategies reads the one that is replayed.
	TradingStrategies tradingstrategy.ITradingStrategyRepository
	Strategies        *tradingstrategy.TradingStrategyUseCase

	TradingSymbols ITradingSymbolReader
	KCandles       kcandle.IKCandleRepository

	ContractTradingSymbols         IContractTradingSymbolReader
	ContractKCandles               contractkcandle.IKCandleContractRepository
	ContractMaintenanceMarginTiers contractmarketdata.IContractMaintenanceMarginTierRepository
	ContractFundingRateSettlements contractmarketdata.IContractFundingRateSettlementRepository

	SignalSources     *backtest.BacktestSignalSourceUseCase
	Backtests         *backtest.BacktestUseCase
	ContractBacktests *backtest.ContractBacktestUseCase
	// BacktestTimeAllowance bounds each replay a comparison waits for.
	BacktestTimeAllowance time.Duration

	Now            func() time.Time
	RequiresSignIn gin.HandlerFunc
}

// Register builds the feature once and registers its routes.
func Register(router gin.IRouter, deps Deps) {
	followedStrategyUseCase := NewFollowedStrategyUseCase(deps.TradingStrategies)
	ownedTradeTagUseCase := NewOwnedTradeTagUseCase(deps.TradeTags)

	contractTradeJournalService := NewContractTradeJournalService(
		deps.ContractTradeRecords,
		NewContractTradeOpeningUseCase(
			deps.ContractTradingSymbols, followedStrategyUseCase, ownedTradeTagUseCase, deps.Settings, deps.JournalLinks, deps.Now),
		NewContractTradeFiguresUseCase(
			deps.ContractTradingSymbols, deps.ContractMaintenanceMarginTiers, deps.ContractKCandles,
			NewContractTradeMarketFactsUseCase(deps.ContractFundingRateSettlements, deps.ContractKCandles, deps.Now),
			followedStrategyUseCase, deps.Now),
		deps.Settings, followedStrategyUseCase, ownedTradeTagUseCase, deps.JournalLinks, deps.Now,
	)
	contractTradeRecordHandler := NewContractTradeRecordHandler(
		contractTradeJournalService,
		NewContractTradeLiveComparisonApplication(
			contractTradeJournalService, deps.Strategies, deps.SignalSources, deps.ContractBacktests,
			deps.BacktestTimeAllowance),
	)
	router.POST("/contract-trade-records", deps.RequiresSignIn, contractTradeRecordHandler.RecordTrade)
	router.GET("/contract-trade-records", deps.RequiresSignIn, contractTradeRecordHandler.ListTrades)
	router.GET("/contract-trade-records/statistics", deps.RequiresSignIn, contractTradeRecordHandler.GetStatistics)
	router.GET("/contract-trade-records/journal-links/:identifier", deps.RequiresSignIn,
		contractTradeRecordHandler.PrepareJournalLink)
	router.GET("/contract-trade-records/:id", deps.RequiresSignIn, contractTradeRecordHandler.GetTrade)
	router.DELETE("/contract-trade-records/:id", deps.RequiresSignIn, contractTradeRecordHandler.DeleteTrade)
	router.POST("/contract-trade-records/:id/fills", deps.RequiresSignIn, contractTradeRecordHandler.AddFill)
	router.POST("/contract-trade-records/:id/fills/batch", deps.RequiresSignIn, contractTradeRecordHandler.AddFills)
	router.PUT("/contract-trade-records/:id/fills/:fillId", deps.RequiresSignIn, contractTradeRecordHandler.AmendFill)
	router.DELETE("/contract-trade-records/:id/fills/:fillId", deps.RequiresSignIn, contractTradeRecordHandler.RemoveFill)
	router.PUT("/contract-trade-records/:id/plan", deps.RequiresSignIn, contractTradeRecordHandler.AmendPlan)
	router.POST("/contract-trade-records/:id/notes", deps.RequiresSignIn, contractTradeRecordHandler.AddNote)
	router.PUT("/contract-trade-records/:id/review", deps.RequiresSignIn, contractTradeRecordHandler.WriteReview)
	router.PUT("/contract-trade-records/:id/setup-tags", deps.RequiresSignIn, contractTradeRecordHandler.AssignSetupTags)
	router.GET("/trading-strategies/:id/contract-trade-comparison", deps.RequiresSignIn,
		contractTradeRecordHandler.CompareWithBacktest)

	spotTradeJournalService := NewSpotTradeJournalService(
		deps.SpotTradeRecords,
		NewSpotTradeOpeningUseCase(
			deps.TradingSymbols, followedStrategyUseCase, ownedTradeTagUseCase, deps.JournalLinks, deps.Now),
		NewSpotTradeFiguresUseCase(deps.KCandles, followedStrategyUseCase, deps.Now),
		deps.TradingSymbols, followedStrategyUseCase, ownedTradeTagUseCase, deps.JournalLinks, deps.Now,
	)
	spotTradeRecordHandler := NewSpotTradeRecordHandler(
		spotTradeJournalService,
		NewSpotTradeLiveComparisonApplication(
			spotTradeJournalService, deps.Strategies, deps.SignalSources, deps.Backtests,
			deps.BacktestTimeAllowance),
	)
	router.POST("/spot-trade-records", deps.RequiresSignIn, spotTradeRecordHandler.RecordTrade)
	router.GET("/spot-trade-records", deps.RequiresSignIn, spotTradeRecordHandler.ListTrades)
	router.GET("/spot-trade-records/statistics", deps.RequiresSignIn, spotTradeRecordHandler.GetStatistics)
	router.GET("/spot-trade-records/journal-links/:identifier", deps.RequiresSignIn,
		spotTradeRecordHandler.PrepareJournalLink)
	router.GET("/spot-trade-records/:id", deps.RequiresSignIn, spotTradeRecordHandler.GetTrade)
	router.DELETE("/spot-trade-records/:id", deps.RequiresSignIn, spotTradeRecordHandler.DeleteTrade)
	router.POST("/spot-trade-records/:id/fills", deps.RequiresSignIn, spotTradeRecordHandler.AddFill)
	router.POST("/spot-trade-records/:id/fills/batch", deps.RequiresSignIn, spotTradeRecordHandler.AddFills)
	router.PUT("/spot-trade-records/:id/fills/:fillId", deps.RequiresSignIn, spotTradeRecordHandler.AmendFill)
	router.DELETE("/spot-trade-records/:id/fills/:fillId", deps.RequiresSignIn, spotTradeRecordHandler.RemoveFill)
	router.PUT("/spot-trade-records/:id/plan", deps.RequiresSignIn, spotTradeRecordHandler.AmendPlan)
	router.POST("/spot-trade-records/:id/notes", deps.RequiresSignIn, spotTradeRecordHandler.AddNote)
	router.PUT("/spot-trade-records/:id/review", deps.RequiresSignIn, spotTradeRecordHandler.WriteReview)
	router.PUT("/spot-trade-records/:id/setup-tags", deps.RequiresSignIn, spotTradeRecordHandler.AssignSetupTags)
	router.GET("/trading-strategies/:id/spot-trade-comparison", deps.RequiresSignIn,
		spotTradeRecordHandler.CompareWithBacktest)

	tradeJournalSettingHandler := NewTradeJournalSettingHandler(
		NewTradeJournalSettingService(
			deps.Settings, deps.TradeTags, deps.ContractTradeRecords, deps.SpotTradeRecords,
			deps.Now))
	router.GET("/users/me/trade-journal-settings", deps.RequiresSignIn, tradeJournalSettingHandler.GetSetting)
	router.PUT("/users/me/trade-journal-settings", deps.RequiresSignIn, tradeJournalSettingHandler.SaveFeeRates)
	router.GET("/users/me/trade-tags", deps.RequiresSignIn, tradeJournalSettingHandler.ListTags)
	router.POST("/users/me/trade-tags", deps.RequiresSignIn, tradeJournalSettingHandler.CreateTag)
	router.PUT("/users/me/trade-tags/:id", deps.RequiresSignIn, tradeJournalSettingHandler.RenameTag)
	router.DELETE("/users/me/trade-tags/:id", deps.RequiresSignIn, tradeJournalSettingHandler.DeleteTag)
}
