package main

import (
	"gorm.io/gorm"

	"github.com/CodeMachine0121/go-trading/internal/infrastructure/persistence"
)

// repositories holds one repository per stored thing; none of them keeps anything but the database.
type repositories struct {
	assistantCreatedSubject              *persistence.AssistantCreatedSubjectRepository
	assistantPendingRevision             *persistence.AssistantPendingRevisionRepository
	backtestRun                          *persistence.BacktestRunRepository
	backtestRunResult                    *persistence.BacktestRunResultRepository
	binanceTradingKey                    *persistence.BinanceTradingKeyRepository
	chartDrawingBoard                    *persistence.ChartDrawingBoardRepository
	connectorAuthorizationCode           *persistence.ConnectorAuthorizationCodeRepository
	connectorAuthorizationRequest        *persistence.ConnectorAuthorizationRequestRepository
	connectorClient                      *persistence.ConnectorClientRepository
	contractAutoOrder                    *persistence.ContractAutoOrderRepository
	contractFundingRateSettlement        *persistence.ContractFundingRateSettlementRepository
	contractMaintenanceMarginTier        *persistence.ContractMaintenanceMarginTierRepository
	contractPositionStatistic            *persistence.ContractPositionStatisticRepository
	contractTradeRecord                  *persistence.ContractTradeRecordRepository
	contractTradingSymbol                *persistence.ContractTradingSymbolRepository
	conversation                         *persistence.ConversationRepository
	kCandle                              *persistence.KCandleRepository
	kCandleContract                      *persistence.KCandleContractRepository
	kCandleContractHistorySyncRun        *persistence.KCandleContractHistorySyncRunRepository
	kCandleContractSummaryDay            *persistence.KCandleContractSummaryDayRepository
	kCandleHistorySyncRun                *persistence.KCandleHistorySyncRunRepository
	kCandleSummaryDay                    *persistence.KCandleSummaryDayRepository
	liveKCandleSnapshot                  *persistence.LiveKCandleSnapshotRepository
	pendingMessage                       *persistence.PendingMessageRepository
	publishedStrategyScript              *persistence.PublishedStrategyScriptRepository
	replicaHeartbeat                     *persistence.ReplicaHeartbeatRepository
	session                              *persistence.SessionRepository
	spotTradeRecord                      *persistence.SpotTradeRecordRepository
	strategyBot                          *persistence.StrategyBotRepository
	strategyBotRunRecord                 *persistence.StrategyBotRunRecordRepository
	strategyScript                       *persistence.StrategyScriptRepository
	symbolScreeningCandidate             *persistence.SymbolScreeningCandidateRepository
	symbolScreeningFundingRateSettlement *persistence.SymbolScreeningFundingRateSettlementRepository
	symbolScreeningKCandle               *persistence.SymbolScreeningKCandleRepository
	symbolScreeningProfile               *persistence.SymbolScreeningProfileRepository
	symbolScreeningRun                   *persistence.SymbolScreeningRunRepository
	telegramDelivery                     *persistence.TelegramDeliveryRepository
	tradeJournalSetting                  *persistence.TradeJournalSettingRepository
	tradeTag                             *persistence.TradeTagRepository
	tradingStrategy                      *persistence.TradingStrategyRepository
	tradingSymbol                        *persistence.TradingSymbolRepository
	transaction                          *persistence.TransactionRepository
	user                                 *persistence.UserRepository
}

func newRepositories(database *gorm.DB) repositories {
	return repositories{
		assistantCreatedSubject:              persistence.NewAssistantCreatedSubjectRepository(database),
		assistantPendingRevision:             persistence.NewAssistantPendingRevisionRepository(database),
		backtestRun:                          persistence.NewBacktestRunRepository(database),
		backtestRunResult:                    persistence.NewBacktestRunResultRepository(database),
		binanceTradingKey:                    persistence.NewBinanceTradingKeyRepository(database),
		chartDrawingBoard:                    persistence.NewChartDrawingBoardRepository(database),
		connectorAuthorizationCode:           persistence.NewConnectorAuthorizationCodeRepository(database),
		connectorAuthorizationRequest:        persistence.NewConnectorAuthorizationRequestRepository(database),
		connectorClient:                      persistence.NewConnectorClientRepository(database),
		contractAutoOrder:                    persistence.NewContractAutoOrderRepository(database),
		contractFundingRateSettlement:        persistence.NewContractFundingRateSettlementRepository(database),
		contractMaintenanceMarginTier:        persistence.NewContractMaintenanceMarginTierRepository(database),
		contractPositionStatistic:            persistence.NewContractPositionStatisticRepository(database),
		contractTradeRecord:                  persistence.NewContractTradeRecordRepository(database),
		contractTradingSymbol:                persistence.NewContractTradingSymbolRepository(database),
		conversation:                         persistence.NewConversationRepository(database),
		kCandle:                              persistence.NewKCandleRepository(database),
		kCandleContract:                      persistence.NewKCandleContractRepository(database),
		kCandleContractHistorySyncRun:        persistence.NewKCandleContractHistorySyncRunRepository(database),
		kCandleContractSummaryDay:            persistence.NewKCandleContractSummaryDayRepository(database),
		kCandleHistorySyncRun:                persistence.NewKCandleHistorySyncRunRepository(database),
		kCandleSummaryDay:                    persistence.NewKCandleSummaryDayRepository(database),
		liveKCandleSnapshot:                  persistence.NewLiveKCandleSnapshotRepository(database),
		pendingMessage:                       persistence.NewPendingMessageRepository(database),
		publishedStrategyScript:              persistence.NewPublishedStrategyScriptRepository(database),
		replicaHeartbeat:                     persistence.NewReplicaHeartbeatRepository(database),
		session:                              persistence.NewSessionRepository(database),
		spotTradeRecord:                      persistence.NewSpotTradeRecordRepository(database),
		strategyBot:                          persistence.NewStrategyBotRepository(database),
		strategyBotRunRecord:                 persistence.NewStrategyBotRunRecordRepository(database),
		strategyScript:                       persistence.NewStrategyScriptRepository(database),
		symbolScreeningCandidate:             persistence.NewSymbolScreeningCandidateRepository(database),
		symbolScreeningFundingRateSettlement: persistence.NewSymbolScreeningFundingRateSettlementRepository(database),
		symbolScreeningKCandle:               persistence.NewSymbolScreeningKCandleRepository(database),
		symbolScreeningProfile:               persistence.NewSymbolScreeningProfileRepository(database),
		symbolScreeningRun:                   persistence.NewSymbolScreeningRunRepository(database),
		telegramDelivery:                     persistence.NewTelegramDeliveryRepository(database),
		tradeJournalSetting:                  persistence.NewTradeJournalSettingRepository(database),
		tradeTag:                             persistence.NewTradeTagRepository(database),
		tradingStrategy:                      persistence.NewTradingStrategyRepository(database),
		tradingSymbol:                        persistence.NewTradingSymbolRepository(database),
		transaction:                          persistence.NewTransactionRepository(database),
		user:                                 persistence.NewUserRepository(database),
	}
}
