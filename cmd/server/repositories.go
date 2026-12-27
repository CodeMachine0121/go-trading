package main

import (
	"gorm.io/gorm"

	"github.com/CodeMachine0121/go-trading/internal/infrastructure/postgres"
)

// repositories holds one repository per stored thing; none of them keeps anything but the database.
type repositories struct {
	assistantCreatedSubject              *postgres.AssistantCreatedSubjectRepository
	assistantPendingRevision             *postgres.AssistantPendingRevisionRepository
	backtestRun                          *postgres.BacktestRunRepository
	backtestRunResult                    *postgres.BacktestRunResultRepository
	binanceTradingKey                    *postgres.BinanceTradingKeyRepository
	chartDrawingBoard                    *postgres.ChartDrawingBoardRepository
	connectorAuthorizationCode           *postgres.ConnectorAuthorizationCodeRepository
	connectorAuthorizationRequest        *postgres.ConnectorAuthorizationRequestRepository
	connectorClient                      *postgres.ConnectorClientRepository
	contractAutoOrder                    *postgres.ContractAutoOrderRepository
	contractFundingRateSettlement        *postgres.ContractFundingRateSettlementRepository
	contractMaintenanceMarginTier        *postgres.ContractMaintenanceMarginTierRepository
	contractPositionStatistic            *postgres.ContractPositionStatisticRepository
	contractTradeRecord                  *postgres.ContractTradeRecordRepository
	contractTradingSymbol                *postgres.ContractTradingSymbolRepository
	conversation                         *postgres.ConversationRepository
	jobLeadershipLease                   *postgres.JobLeadershipLeaseRepository
	kCandle                              *postgres.KCandleRepository
	kCandleContract                      *postgres.KCandleContractRepository
	kCandleContractHistorySyncRun        *postgres.KCandleContractHistorySyncRunRepository
	kCandleContractSummaryDay            *postgres.KCandleContractSummaryDayRepository
	kCandleHistorySyncRun                *postgres.KCandleHistorySyncRunRepository
	kCandleSummaryDay                    *postgres.KCandleSummaryDayRepository
	liveKCandleSnapshot                  *postgres.LiveKCandleSnapshotRepository
	pendingMessage                       *postgres.PendingMessageRepository
	publishedStrategyScript              *postgres.PublishedStrategyScriptRepository
	replicaHeartbeat                     *postgres.ReplicaHeartbeatRepository
	session                              *postgres.SessionRepository
	spotTradeRecord                      *postgres.SpotTradeRecordRepository
	strategyBot                          *postgres.StrategyBotRepository
	strategyBotRunRecord                 *postgres.StrategyBotRunRecordRepository
	strategyScript                       *postgres.StrategyScriptRepository
	symbolScreeningCandidate             *postgres.SymbolScreeningCandidateRepository
	symbolScreeningFundingRateSettlement *postgres.SymbolScreeningFundingRateSettlementRepository
	symbolScreeningKCandle               *postgres.SymbolScreeningKCandleRepository
	symbolScreeningProfile               *postgres.SymbolScreeningProfileRepository
	symbolScreeningRun                   *postgres.SymbolScreeningRunRepository
	telegramDelivery                     *postgres.TelegramDeliveryRepository
	tradeJournalSetting                  *postgres.TradeJournalSettingRepository
	tradeTag                             *postgres.TradeTagRepository
	tradingStrategy                      *postgres.TradingStrategyRepository
	tradingSymbol                        *postgres.TradingSymbolRepository
	transaction                          *postgres.TransactionRepository
	user                                 *postgres.UserRepository
}

func newRepositories(database *gorm.DB) repositories {
	return repositories{
		assistantCreatedSubject:              postgres.NewAssistantCreatedSubjectRepository(database),
		assistantPendingRevision:             postgres.NewAssistantPendingRevisionRepository(database),
		backtestRun:                          postgres.NewBacktestRunRepository(database),
		backtestRunResult:                    postgres.NewBacktestRunResultRepository(database),
		binanceTradingKey:                    postgres.NewBinanceTradingKeyRepository(database),
		chartDrawingBoard:                    postgres.NewChartDrawingBoardRepository(database),
		connectorAuthorizationCode:           postgres.NewConnectorAuthorizationCodeRepository(database),
		connectorAuthorizationRequest:        postgres.NewConnectorAuthorizationRequestRepository(database),
		connectorClient:                      postgres.NewConnectorClientRepository(database),
		contractAutoOrder:                    postgres.NewContractAutoOrderRepository(database),
		contractFundingRateSettlement:        postgres.NewContractFundingRateSettlementRepository(database),
		contractMaintenanceMarginTier:        postgres.NewContractMaintenanceMarginTierRepository(database),
		contractPositionStatistic:            postgres.NewContractPositionStatisticRepository(database),
		contractTradeRecord:                  postgres.NewContractTradeRecordRepository(database),
		contractTradingSymbol:                postgres.NewContractTradingSymbolRepository(database),
		conversation:                         postgres.NewConversationRepository(database),
		jobLeadershipLease:                   postgres.NewJobLeadershipLeaseRepository(database),
		kCandle:                              postgres.NewKCandleRepository(database),
		kCandleContract:                      postgres.NewKCandleContractRepository(database),
		kCandleContractHistorySyncRun:        postgres.NewKCandleContractHistorySyncRunRepository(database),
		kCandleContractSummaryDay:            postgres.NewKCandleContractSummaryDayRepository(database),
		kCandleHistorySyncRun:                postgres.NewKCandleHistorySyncRunRepository(database),
		kCandleSummaryDay:                    postgres.NewKCandleSummaryDayRepository(database),
		liveKCandleSnapshot:                  postgres.NewLiveKCandleSnapshotRepository(database),
		pendingMessage:                       postgres.NewPendingMessageRepository(database),
		publishedStrategyScript:              postgres.NewPublishedStrategyScriptRepository(database),
		replicaHeartbeat:                     postgres.NewReplicaHeartbeatRepository(database),
		session:                              postgres.NewSessionRepository(database),
		spotTradeRecord:                      postgres.NewSpotTradeRecordRepository(database),
		strategyBot:                          postgres.NewStrategyBotRepository(database),
		strategyBotRunRecord:                 postgres.NewStrategyBotRunRecordRepository(database),
		strategyScript:                       postgres.NewStrategyScriptRepository(database),
		symbolScreeningCandidate:             postgres.NewSymbolScreeningCandidateRepository(database),
		symbolScreeningFundingRateSettlement: postgres.NewSymbolScreeningFundingRateSettlementRepository(database),
		symbolScreeningKCandle:               postgres.NewSymbolScreeningKCandleRepository(database),
		symbolScreeningProfile:               postgres.NewSymbolScreeningProfileRepository(database),
		symbolScreeningRun:                   postgres.NewSymbolScreeningRunRepository(database),
		telegramDelivery:                     postgres.NewTelegramDeliveryRepository(database),
		tradeJournalSetting:                  postgres.NewTradeJournalSettingRepository(database),
		tradeTag:                             postgres.NewTradeTagRepository(database),
		tradingStrategy:                      postgres.NewTradingStrategyRepository(database),
		tradingSymbol:                        postgres.NewTradingSymbolRepository(database),
		transaction:                          postgres.NewTransactionRepository(database),
		user:                                 postgres.NewUserRepository(database),
	}
}
