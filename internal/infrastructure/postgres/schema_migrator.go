package postgres

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/CodeMachine0121/go-trading/internal/assistant"
	"github.com/CodeMachine0121/go-trading/internal/autoorder"
	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/binancetradingkey"
	"github.com/CodeMachine0121/go-trading/internal/chartdrawing"
	"github.com/CodeMachine0121/go-trading/internal/connectorauthorization"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/livefollow"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/replica"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/symbolscreening"
	"github.com/CodeMachine0121/go-trading/internal/telegramdelivery"
	"github.com/CodeMachine0121/go-trading/internal/tradejournal"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
	"github.com/CodeMachine0121/go-trading/internal/user"
)

// SchemaMigrator syncs the schema from the entities; the loose element type is required by GORM's AutoMigrate.
type SchemaMigrator struct {
	database *gorm.DB
}

func NewSchemaMigrator(database *gorm.DB) *SchemaMigrator {
	return &SchemaMigrator{database: database}
}

// Migrate syncs every registered entity, drops retired columns, and returns the table names; register new entities in the slice below.
func (schemaMigrator *SchemaMigrator) Migrate() ([]string, error) {
	migratedEntities := []any{
		&kcandle.KCandle{},
		&kcandle.KCandleSummaryDay{},
		&kcandle.KCandleSummary{},
		&tradingsymbol.TradingSymbol{},
		&strategyscript.StrategyScript{},
		&strategyscript.StrategyScriptParameter{},
		&assistant.Conversation{},
		&assistant.AssistantTurn{},
		&assistant.AssistantQueryRecord{},
		&assistant.AssistantPendingRevision{},
		&assistant.AssistantCreatedSubject{},
		&user.User{},
		&user.Session{},
		&connectorauthorization.ConnectorClient{},
		&connectorauthorization.ConnectorAuthorizationRequest{},
		&connectorauthorization.ConnectorAuthorizationCode{},
		&strategyscript.PublishedStrategyScript{},
		&telegramdelivery.TelegramDelivery{},
		&binancetradingkey.BinanceTradingKey{},
		&tradingstrategy.TradingStrategy{},
		&strategybot.StrategyBot{},
		&strategybot.StrategyBotWatchedSymbol{},
		&tradingstrategy.TradingStrategySignalSource{},
		&tradingstrategy.TradingStrategySignalSourceParameterValue{},
		&tradingstrategy.TradingStrategyConditionNode{},
		&strategybot.StrategyBotRunRecord{},
		&kcandle.KCandleHistorySyncRun{},
		&contractkcandle.ContractKCandle{},
		&contractkcandle.ContractKCandleSummaryDay{},
		&contractkcandle.ContractKCandleSummary{},
		&tradingsymbol.ContractTradingSymbol{},
		&contractkcandle.ContractKCandleHistorySyncRun{},
		&contractmarketdata.ContractFundingRateSettlement{},
		&contractmarketdata.ContractPositionStatistic{},
		&contractmarketdata.ContractMaintenanceMarginTier{},
		&tradejournal.TradeJournalSetting{},
		&tradejournal.TradeTag{},
		&chartdrawing.ChartDrawingBoard{},
		&tradejournal.ContractTradeRecord{},
		&tradejournal.ContractTradeFill{},
		&tradejournal.ContractTradeNote{},
		&tradejournal.SpotTradeRecord{},
		&tradejournal.SpotTradeFill{},
		&tradejournal.SpotTradeNote{},
		&replica.JobLeadershipLease{},
		&pendingmessage.PendingMessage{},
		&autoorder.ContractAutoOrder{},
		&replica.ReplicaHeartbeat{},
		&livefollow.LiveKCandleSnapshot{},
		&backtest.BacktestRun{},
		&backtest.BacktestRunResult{},
		&symbolscreening.SymbolScreeningProfile{},
		&symbolscreening.SymbolScreeningRun{},
		&symbolscreening.SymbolScreeningCandidate{},
		&symbolscreening.SymbolScreeningKCandle{},
		&symbolscreening.SymbolScreeningFundingRateSettlement{},
	}

	ruleMove := tradingStrategyRuleMove{database: schemaMigrator.database}
	// Rename before syncing, or AutoMigrate would create empty new tables beside the old ones.
	if renameError := ruleMove.renameTables(); renameError != nil {
		return nil, renameError
	}

	// Move the rules before syncing, because the sync adds foreign keys to trading strategies that rows still carrying bot IDs would violate.
	if prepareError := ruleMove.prepare(); prepareError != nil {
		return nil, prepareError
	}

	if moveError := ruleMove.moveRows(); moveError != nil {
		return nil, moveError
	}

	// Clear before syncing, since a NOT NULL owner column cannot be added to a table with rows.
	if clearError := ownerlessTables.clearIn(schemaMigrator.database); clearError != nil {
		return nil, clearError
	}

	migrateError := schemaMigrator.database.AutoMigrate(migratedEntities...)
	if migrateError != nil {
		return nil, fmt.Errorf("auto migrate schema: %w", migrateError)
	}

	symbolMove := watchedSymbolMove{database: schemaMigrator.database}
	// After the sync, so the watched symbols table and the new symbol columns exist to move into.
	if moveError := symbolMove.moveSymbols(); moveError != nil {
		return nil, moveError
	}

	// After the move, so bots that watched one symbol on themselves are shared out too.
	if allocateError := symbolMove.allocateCapital(); allocateError != nil {
		return nil, allocateError
	}

	// After the sync, so copies can be marked as adopted.
	copyError := schemaMigrator.database.Transaction(func(transaction *gorm.DB) error {
		return newMarketplaceCopyMove(transaction).run()
	})
	if copyError != nil {
		return nil, copyError
	}

	// After the sync, so bots have the column to move into.
	if moveError := (tradingModeMove{database: schemaMigrator.database}).run(); moveError != nil {
		return nil, moveError
	}

	if dropError := retiredColumns.dropFrom(schemaMigrator.database); dropError != nil {
		return nil, dropError
	}

	if dropError := retiredIndexes.dropFrom(schemaMigrator.database); dropError != nil {
		return nil, dropError
	}

	// After dropping retired indexes, so a reused name does not collide with the index it replaces.
	if createError := partialUniqueIndexes.createIn(schemaMigrator.database); createError != nil {
		return nil, createError
	}

	if dropError := retiredConstraints.dropFrom(schemaMigrator.database); dropError != nil {
		return nil, dropError
	}

	migratedTables := make([]string, 0, len(migratedEntities))
	for _, migratedEntity := range migratedEntities {
		statement := &gorm.Statement{DB: schemaMigrator.database}
		if parseError := statement.Parse(migratedEntity); parseError != nil {
			return nil, fmt.Errorf("resolve migrated table name: %w", parseError)
		}
		migratedTables = append(migratedTables, statement.Schema.Table)
	}

	return migratedTables, nil
}

// schemaMigrationLockKey names the one Postgres advisory lock every migration takes; any fixed number works as long as it never changes.
const schemaMigrationLockKey = 7_301_002

// Exclusively runs work while holding a database-wide lock, so replicas starting together migrate one after another instead of colliding.
// It is the one statement here written by hand: GORM has no API for advisory locks. The key is passed as a parameter, never spliced in.
// The lock belongs to one connection, held for the whole of work, and is let go when that connection is returned.
func (schemaMigrator *SchemaMigrator) Exclusively(executionContext context.Context, work func() error) error {
	return schemaMigrator.database.WithContext(executionContext).Connection(func(lockHolder *gorm.DB) error {
		if lockError := lockHolder.Exec("SELECT pg_advisory_lock(?)", schemaMigrationLockKey).Error; lockError != nil {
			return fmt.Errorf("wait for other migrations: %w", lockError)
		}
		defer lockHolder.Exec("SELECT pg_advisory_unlock(?)", schemaMigrationLockKey)

		return work()
	})
}
