package persistence

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/CodeMachine0121/go-trading/internal/assistant"
	"github.com/CodeMachine0121/go-trading/internal/autoorder"
	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/binancetradingkey"
	"github.com/CodeMachine0121/go-trading/internal/chartdrawing"
	"github.com/CodeMachine0121/go-trading/internal/connectorauthorization"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/livefollow"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/position"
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

// retiredColumn names a column removed from an entity, since AutoMigrate never drops columns.
type retiredColumn struct {
	entity any
	name   string
}

// retiredColumns are dropped after the sync; already-gone columns are skipped, so entries may stay indefinitely.
var retiredColumns = []retiredColumn{
	// Moved onto the calculation request.
	{entity: &strategyscript.StrategyScript{}, name: "aggregation_interval"},
	{entity: &strategyscript.StrategyScript{}, name: "candle_count"},
	// Spot-only-era leftovers superseded by contract strategy mode and contract bot leverage columns.
	{entity: &tradingstrategy.TradingStrategy{}, name: "trading_mode"},
	{entity: &strategybot.StrategyBot{}, name: "position_plan_leverage"},
}

// retiredIndex names a replaced index, since AutoMigrate never drops indexes and a leftover unique index would refuse valid writes.
type retiredIndex struct {
	entity any
	name   string
}

// retiredIndexes are dropped after the sync; dropping is idempotent.
var retiredIndexes = []retiredIndex{
	// Script names are now unique per owner, not system-wide.
	{entity: &strategyscript.StrategyScript{}, name: "idx_strategies_name"},
	// Counted deleted trades as open, so deleting an open trade blocked recording it again.
	{entity: &tradejournal.ContractTradeRecord{}, name: "idx_contract_trade_records_one_open_per_symbol_direction"},
	{entity: &tradejournal.SpotTradeRecord{}, name: "idx_spot_trade_records_one_open_per_symbol"},
	// A round is now identified per watched symbol, and several symbols share one round.
	{entity: &pendingmessage.PendingMessage{}, name: "idx_pending_messages_bot_round"},
	{entity: &autoorder.ContractAutoOrder{}, name: "idx_contract_auto_orders_bot_round"},
	// Superseded by the owner-scoped composite indexes on the same table.
	{entity: &tradejournal.ContractTradeRecord{}, name: "idx_ContractTradeRecords_owner_id"},
	{entity: &tradejournal.ContractTradeRecord{}, name: "idx_ContractTradeRecords_closed_at"},
	{entity: &tradejournal.ContractTradeRecord{}, name: "idx_ContractTradeRecords_is_deleted"},
	{entity: &tradejournal.SpotTradeRecord{}, name: "idx_SpotTradeRecords_owner_id"},
	{entity: &tradejournal.SpotTradeRecord{}, name: "idx_SpotTradeRecords_closed_at"},
	{entity: &tradejournal.SpotTradeRecord{}, name: "idx_SpotTradeRecords_is_deleted"},
}

// ownerlessTable is a table that gained a required owner column; rows predating it belong to nobody and are deleted.
type ownerlessTable struct {
	entity      any
	ownerColumn string
	description string
}

// ownerlessTables are emptied only while they still lack their owner column, so the condition fires once.
var ownerlessTables = []ownerlessTable{
	{entity: &strategyscript.StrategyScript{}, ownerColumn: "owner_id", description: "strategy scripts"},
	// Conversations can contain the asker's own algorithms, so an ownerless one must not survive.
	{entity: &assistant.Conversation{}, ownerColumn: "owner_id", description: "conversations"},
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
		&contractkcandle.KCandleContract{},
		&contractkcandle.KCandleContractSummaryDay{},
		&contractkcandle.KCandleContractSummary{},
		&tradingsymbol.ContractTradingSymbol{},
		&contractkcandle.KCandleContractHistorySyncRun{},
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
		&entities.JobLeadershipLease{},
		&pendingmessage.PendingMessage{},
		&autoorder.ContractAutoOrder{},
		&entities.ReplicaHeartbeat{},
		&livefollow.LiveKCandleSnapshot{},
		&backtest.BacktestRun{},
		&backtest.BacktestRunResult{},
		&symbolscreening.SymbolScreeningProfile{},
		&symbolscreening.SymbolScreeningRun{},
		&symbolscreening.SymbolScreeningCandidate{},
		&symbolscreening.SymbolScreeningKCandle{},
		&symbolscreening.SymbolScreeningFundingRateSettlement{},
	}

	// Rename before syncing, or AutoMigrate would create empty new tables beside the old ones.
	if renameError := schemaMigrator.renameMovedRuleTables(); renameError != nil {
		return nil, renameError
	}

	// Move the rules before syncing, because the sync adds foreign keys to trading strategies that rows still carrying bot IDs would violate.
	if prepareError := schemaMigrator.prepareForTheMove(); prepareError != nil {
		return nil, prepareError
	}

	if moveError := schemaMigrator.moveRulesOntoTradingStrategies(); moveError != nil {
		return nil, moveError
	}

	// Clear before syncing, since a NOT NULL owner column cannot be added to a table with rows.
	if clearError := schemaMigrator.clearOwnerlessRows(); clearError != nil {
		return nil, clearError
	}

	migrateError := schemaMigrator.database.AutoMigrate(migratedEntities...)
	if migrateError != nil {
		return nil, fmt.Errorf("auto migrate schema: %w", migrateError)
	}

	// After the sync, so the watched symbols table and the new symbol columns exist to move into.
	if moveError := schemaMigrator.moveBotSymbolsOntoWatchedSymbols(); moveError != nil {
		return nil, moveError
	}

	// After the move, so bots that watched one symbol on themselves are shared out too.
	if allocateError := schemaMigrator.allocateWatchedSymbolCapital(); allocateError != nil {
		return nil, allocateError
	}

	// After the sync, so copies can be marked as adopted.
	if copyError := schemaMigrator.copyMarketplaceDependencies(); copyError != nil {
		return nil, copyError
	}

	// After the sync, so bots have the column to move into.
	if moveError := schemaMigrator.moveTradingModesOntoBots(); moveError != nil {
		return nil, moveError
	}

	if dropError := schemaMigrator.dropRetiredColumns(); dropError != nil {
		return nil, dropError
	}

	if dropError := schemaMigrator.dropRetiredIndexes(); dropError != nil {
		return nil, dropError
	}

	// After dropping retired indexes, so a reused name does not collide with the index it replaces.
	if createError := schemaMigrator.createPartialIndexes(); createError != nil {
		return nil, createError
	}

	if dropError := schemaMigrator.dropRetiredConstraints(); dropError != nil {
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

// dropRetiredColumns is idempotent, skipping columns already gone.
func (schemaMigrator *SchemaMigrator) dropRetiredColumns() error {
	migrator := schemaMigrator.database.Migrator()

	for _, column := range retiredColumns {
		if !migrator.HasColumn(column.entity, column.name) {
			continue
		}

		if dropError := migrator.DropColumn(column.entity, column.name); dropError != nil {
			return fmt.Errorf("drop retired column %s: %w", column.name, dropError)
		}
	}

	return nil
}

// AssistantTurnOneRunningPerConversationIndex enforces one running turn per conversation in the database, since a check-then-append lets concurrent requests both pass; the write path recognises its violation as a double submit, not a fault.
const AssistantTurnOneRunningPerConversationIndex = "idx_assistant_turns_one_running_per_conversation"

// KCandleHistorySyncOneRunningPerSymbolIndex enforces one running history sync per symbol in the database, since a check-then-start lets concurrent requests both pass; its violation means a double submit, not a fault.
const KCandleHistorySyncOneRunningPerSymbolIndex = "idx_k_candle_history_sync_runs_one_running_per_symbol"

// KCandleContractHistorySyncOneRunningPerSymbolIndex is the contract-venue counterpart, separate so a spot sync does not block a contract sync of the same name.
const KCandleContractHistorySyncOneRunningPerSymbolIndex = "idx_k_candle_contract_history_sync_runs_one_running_per_symbol"

// ContractTradeOneOpenPerSymbolDirectionIndex keeps one open trade not deleted per owner, symbol and direction in the database, as the venue keeps one position; its violation means a second trade was started instead of adding a fill.
const ContractTradeOneOpenPerSymbolDirectionIndex = "idx_contract_trade_records_one_live_open_per_symbol_direction"

// SpotTradeOneOpenPerSymbolIndex keeps one open spot trade not deleted per owner and symbol; its violation means a second trade was started instead of buying more.
const SpotTradeOneOpenPerSymbolIndex = "idx_spot_trade_records_one_live_open_per_symbol"

// SymbolScreeningOneActiveRunPerOwnerIndex keeps each administrator to one queued or running screening, so two submissions at once cannot both be admitted.
const SymbolScreeningOneActiveRunPerOwnerIndex = "idx_symbol_screening_runs_one_active_per_owner"

// createPartialIndexes creates partial unique indexes GORM tags cannot express; the status is inlined from the shared constant because PostgreSQL does not accept parameters in an index predicate, and creation is idempotent.
// Creating it is idempotent, so running this twice is the same as running it once.
func (schemaMigrator *SchemaMigrator) createPartialIndexes() error {
	created := schemaMigrator.database.Exec(
		fmt.Sprintf(
			"CREATE UNIQUE INDEX IF NOT EXISTS ? ON ? (conversation_id) WHERE status = '%s'",
			assistant.AssistantTurnRunning),
		clause.Column{Name: AssistantTurnOneRunningPerConversationIndex},
		clause.Table{Name: assistant.AssistantTurn{}.TableName()},
	)
	if created.Error != nil {
		return fmt.Errorf("create index %s: %w",
			AssistantTurnOneRunningPerConversationIndex, created.Error)
	}

	createdHistorySyncIndex := schemaMigrator.database.Exec(
		fmt.Sprintf(
			"CREATE UNIQUE INDEX IF NOT EXISTS ? ON ? (symbol) WHERE status = '%s'",
			kcandle.KCandleHistorySyncRunning),
		clause.Column{Name: KCandleHistorySyncOneRunningPerSymbolIndex},
		clause.Table{Name: kcandle.KCandleHistorySyncRun{}.TableName()},
	)
	if createdHistorySyncIndex.Error != nil {
		return fmt.Errorf("create index %s: %w",
			KCandleHistorySyncOneRunningPerSymbolIndex, createdHistorySyncIndex.Error)
	}

	createdContractHistorySyncIndex := schemaMigrator.database.Exec(
		fmt.Sprintf(
			"CREATE UNIQUE INDEX IF NOT EXISTS ? ON ? (symbol) WHERE status = '%s'",
			kcandle.KCandleHistorySyncRunning),
		clause.Column{Name: KCandleContractHistorySyncOneRunningPerSymbolIndex},
		clause.Table{Name: contractkcandle.KCandleContractHistorySyncRun{}.TableName()},
	)
	if createdContractHistorySyncIndex.Error != nil {
		return fmt.Errorf("create index %s: %w",
			KCandleContractHistorySyncOneRunningPerSymbolIndex, createdContractHistorySyncIndex.Error)
	}

	createdOpenTradeIndex := schemaMigrator.database.Exec(
		fmt.Sprintf(
			"CREATE UNIQUE INDEX IF NOT EXISTS ? ON ? (owner_id, symbol, direction) WHERE status = '%s' AND is_deleted = false",
			tradejournal.ContractTradeStatusOpen),
		clause.Column{Name: ContractTradeOneOpenPerSymbolDirectionIndex},
		clause.Table{Name: tradejournal.ContractTradeRecord{}.TableName()},
	)
	if createdOpenTradeIndex.Error != nil {
		return fmt.Errorf("create index %s: %w",
			ContractTradeOneOpenPerSymbolDirectionIndex, createdOpenTradeIndex.Error)
	}

	createdOpenHoldingIndex := schemaMigrator.database.Exec(
		fmt.Sprintf(
			"CREATE UNIQUE INDEX IF NOT EXISTS ? ON ? (owner_id, symbol) WHERE status = '%s' AND is_deleted = false",
			tradejournal.SpotTradeStatusOpen),
		clause.Column{Name: SpotTradeOneOpenPerSymbolIndex},
		clause.Table{Name: tradejournal.SpotTradeRecord{}.TableName()},
	)
	if createdOpenHoldingIndex.Error != nil {
		return fmt.Errorf("create index %s: %w", SpotTradeOneOpenPerSymbolIndex, createdOpenHoldingIndex.Error)
	}

	createdActiveScreeningIndex := schemaMigrator.database.Exec(
		fmt.Sprintf(
			"CREATE UNIQUE INDEX IF NOT EXISTS ? ON ? (owner_id) WHERE status IN ('%s', '%s')",
			symbolscreening.SymbolScreeningRunQueued, symbolscreening.SymbolScreeningRunRunning),
		clause.Column{Name: SymbolScreeningOneActiveRunPerOwnerIndex},
		clause.Table{Name: symbolscreening.SymbolScreeningRun{}.TableName()},
	)
	if createdActiveScreeningIndex.Error != nil {
		return fmt.Errorf("create index %s: %w", SymbolScreeningOneActiveRunPerOwnerIndex, createdActiveScreeningIndex.Error)
	}

	return nil
}

// dropRetiredIndexes is idempotent, skipping indexes already gone.
func (schemaMigrator *SchemaMigrator) dropRetiredIndexes() error {
	migrator := schemaMigrator.database.Migrator()

	for _, index := range retiredIndexes {
		if !migrator.HasIndex(index.entity, index.name) {
			continue
		}

		// Raw SQL because GORM's DropIndex emits an invalid schema-qualified name on this driver; the name is a constant passed through identifier quoting.
		dropped := schemaMigrator.database.Exec("DROP INDEX IF EXISTS ?", clause.Column{Name: index.name})
		if dropped.Error != nil {
			return fmt.Errorf("drop retired index %s: %w", index.name, dropped.Error)
		}
	}

	return nil
}

// retiredConstraint is a foreign key left under an old name after the rules moved off the bot; two still point at StrategyBots and break almost every write.
type retiredConstraint struct {
	entity any
	name   string
}

// retiredConstraints are dropped after the sync; dropping is idempotent.
var retiredConstraints = []retiredConstraint{
	{entity: &tradingstrategy.TradingStrategySignalSource{}, name: "fk_StrategyBots_signal_sources"},
	{entity: &tradingstrategy.TradingStrategyConditionNode{}, name: "fk_StrategyBots_condition_nodes"},
	{
		entity: &tradingstrategy.TradingStrategySignalSourceParameterValue{},
		name:   "fk_StrategyBotSignalSources_parameter_values",
	},
	{
		entity: &tradingstrategy.TradingStrategyConditionNode{},
		name:   "fk_StrategyBotConditionNodes_children",
	},
	// Present on databases synced before the bot reference lost its constraint; it would block the rule move.
	{entity: &strategybot.StrategyBot{}, name: "fk_TradingStrategies_bots"},
	{entity: &strategybot.StrategyBot{}, name: "fk_StrategyBots_trading_strategy"},
}

// dropRetiredConstraints is idempotent, skipping constraints already gone.
func (schemaMigrator *SchemaMigrator) dropRetiredConstraints() error {
	migrator := schemaMigrator.database.Migrator()

	for _, constraint := range retiredConstraints {
		if !migrator.HasTable(constraint.entity) || !migrator.HasConstraint(constraint.entity, constraint.name) {
			continue
		}

		if dropError := migrator.DropConstraint(constraint.entity, constraint.name); dropError != nil {
			return fmt.Errorf("drop retired constraint %s: %w", constraint.name, dropError)
		}
	}

	return nil
}

// movedRuleTable is a table renamed when the rules moved from the bot onto the trading strategy.
type movedRuleTable struct {
	oldName string
	entity  any
}

// movedRuleTables renames are skipped once done.
var movedRuleTables = []movedRuleTable{
	{oldName: "StrategyBotSignalSources", entity: &tradingstrategy.TradingStrategySignalSource{}},
	{oldName: "StrategyBotConditionNodes", entity: &tradingstrategy.TradingStrategyConditionNode{}},
	{
		oldName: "StrategyBotSignalSourceParameterValues",
		entity:  &tradingstrategy.TradingStrategySignalSourceParameterValue{},
	},
}

type movedRuleIndex struct {
	entity  any
	oldName string
	newName string
}

// movedRuleIndexes are renamed rather than recreated so the table stays indexed throughout.
var movedRuleIndexes = []movedRuleIndex{
	{
		entity:  &tradingstrategy.TradingStrategySignalSource{},
		oldName: "idx_strategy_bot_signal_sources_bot",
		newName: "idx_trading_strategy_signal_sources_strategy",
	},
	{
		entity:  &tradingstrategy.TradingStrategySignalSource{},
		oldName: "idx_strategy_bot_signal_sources_bot_label",
		newName: "idx_trading_strategy_signal_sources_strategy_label",
	},
	{
		entity:  &tradingstrategy.TradingStrategySignalSource{},
		oldName: "idx_strategy_bot_signal_sources_strategy",
		newName: "idx_trading_strategy_signal_sources_script",
	},
	{
		entity:  &tradingstrategy.TradingStrategyConditionNode{},
		oldName: "idx_strategy_bot_condition_nodes_bot",
		newName: "idx_trading_strategy_condition_nodes_strategy",
	},
	{
		entity:  &tradingstrategy.TradingStrategyConditionNode{},
		oldName: "idx_strategy_bot_condition_nodes_parent",
		newName: "idx_trading_strategy_condition_nodes_parent",
	},
	{
		entity:  &tradingstrategy.TradingStrategySignalSourceParameterValue{},
		oldName: "idx_strategy_bot_source_parameter_values_source",
		newName: "idx_trading_strategy_source_parameter_values_source",
	},
}

type movedRuleColumn struct {
	entity  any
	oldName string
	newName string
}

// The first two columns still hold bot IDs until moveRulesOntoTradingStrategies corrects them; renaming rather than adding avoids a leftover NOT NULL column that would fail every write.
var movedRuleColumns = []movedRuleColumn{
	{
		entity:  &tradingstrategy.TradingStrategySignalSource{},
		oldName: "strategy_bot_id",
		newName: "trading_strategy_id",
	},
	{
		entity:  &tradingstrategy.TradingStrategyConditionNode{},
		oldName: "strategy_bot_id",
		newName: "trading_strategy_id",
	},
	{
		entity:  &tradingstrategy.TradingStrategySignalSourceParameterValue{},
		oldName: "strategy_bot_signal_source_id",
		newName: "trading_strategy_signal_source_id",
	},
}

// renameMovedRuleTables renames tables, indexes and columns in place rather than copying rows, so there is no interruptible half-way state.
func (schemaMigrator *SchemaMigrator) renameMovedRuleTables() error {
	migrator := schemaMigrator.database.Migrator()

	for _, table := range movedRuleTables {
		if !migrator.HasTable(table.oldName) || migrator.HasTable(table.entity) {
			continue
		}

		if renameError := migrator.RenameTable(table.oldName, table.entity); renameError != nil {
			return fmt.Errorf("rename moved rule table %s: %w", table.oldName, renameError)
		}
	}

	for _, column := range movedRuleColumns {
		if !migrator.HasColumn(column.entity, column.oldName) {
			continue
		}

		if renameError := migrator.RenameColumn(
			column.entity, column.oldName, column.newName); renameError != nil {
			return fmt.Errorf("rename moved rule column %s: %w", column.oldName, renameError)
		}
	}

	for _, index := range movedRuleIndexes {
		if !migrator.HasIndex(index.entity, index.oldName) || migrator.HasIndex(index.entity, index.newName) {
			continue
		}

		// Raw SQL because GORM's RenameIndex has the same invalid qualification as DropIndex; both names are constants passed through identifier quoting.
		renamed := schemaMigrator.database.Exec("ALTER INDEX IF EXISTS ? RENAME TO ?",
			clause.Column{Name: index.oldName}, clause.Column{Name: index.newName})
		if renamed.Error != nil {
			return fmt.Errorf("rename moved rule index %s: %w", index.oldName, renamed.Error)
		}
	}

	return nil
}

// prepareForTheMove creates the trading strategy table and the bot's reference column without the child foreign keys that cannot hold until the move has run.
func (schemaMigrator *SchemaMigrator) prepareForTheMove() error {
	// Only the table's own owner key is declared here; child-table keys come with the later sync.
	migrator := schemaMigrator.database.Migrator()

	// Nothing to move on a database that never had bots.
	if !migrator.HasTable(&strategybot.StrategyBot{}) {
		return nil
	}

	if !migrator.HasTable(&tradingstrategy.TradingStrategy{}) {
		if createError := migrator.CreateTable(&tradingstrategy.TradingStrategy{}); createError != nil {
			return fmt.Errorf("create the table the rules move into: %w", createError)
		}
	}

	if !migrator.HasColumn(&strategybot.StrategyBot{}, "trading_strategy_id") {
		if addError := migrator.AddColumn(
			&strategybot.StrategyBot{}, "TradingStrategyID"); addError != nil {
			return fmt.Errorf("add the column a bot names its rules with: %w", addError)
		}
	}

	// Two of these still point at StrategyBots and would refuse the move's writes, so they are dropped now.
	return schemaMigrator.dropRetiredConstraints()
}

// moveRulesOntoTradingStrategies gives each unmigrated bot a same-named trading strategy with its rules, repointing child rows by their own IDs (gathered up front) because bot and strategy ID ranges overlap; already-migrated bots are skipped.
func (schemaMigrator *SchemaMigrator) moveRulesOntoTradingStrategies() error {
	if !schemaMigrator.database.Migrator().HasTable(&strategybot.StrategyBot{}) {
		return nil
	}

	return schemaMigrator.database.Transaction(func(transaction *gorm.DB) error {
		unmovedBots := []strategybot.StrategyBot{}
		// Select only three columns: the table was just altered, and a cached plan whose result type changed is refused.
		if findError := transaction.Model(&strategybot.StrategyBot{}).
			Select("id", "owner_id", "name").
			Where(clause.Eq{Column: "trading_strategy_id", Value: 0}).
			Order("id ASC").
			Find(&unmovedBots).Error; findError != nil {
			return fmt.Errorf("find bots without a trading strategy: %w", findError)
		}

		// Push strategy IDs past every bot ID first, or a new strategy could collide with an unmoved bot's rows on the unique (trading_strategy_id, label), which the default label makes common.
		if pushError := schemaMigrator.pushIdentifiersPastEveryBot(transaction); pushError != nil {
			return pushError
		}

		// Gather every bot's rows before creating any strategy, so later reads are not disturbed by earlier writes.
		signalSourceIDsByBot := map[uint][]uint{}
		conditionNodeIDsByBot := map[uint][]uint{}

		for _, bot := range unmovedBots {
			signalSourceIDs, readError := schemaMigrator.ruleRowIDsOf(
				transaction, &tradingstrategy.TradingStrategySignalSource{}, bot.ID)
			if readError != nil {
				return readError
			}

			conditionNodeIDs, readError := schemaMigrator.ruleRowIDsOf(
				transaction, &tradingstrategy.TradingStrategyConditionNode{}, bot.ID)
			if readError != nil {
				return readError
			}

			signalSourceIDsByBot[bot.ID] = signalSourceIDs
			conditionNodeIDsByBot[bot.ID] = conditionNodeIDs
		}

		for _, bot := range unmovedBots {
			tradingStrategy := tradingstrategy.TradingStrategy{OwnerID: bot.OwnerID, Name: bot.Name}
			if createError := transaction.Omit(clause.Associations).
				Create(&tradingStrategy).Error; createError != nil {
				return fmt.Errorf("create trading strategy for bot %d: %w", bot.ID, createError)
			}

			if repointError := schemaMigrator.repointRuleRows(
				transaction, &tradingstrategy.TradingStrategySignalSource{},
				signalSourceIDsByBot[bot.ID], tradingStrategy.ID); repointError != nil {
				return repointError
			}

			if repointError := schemaMigrator.repointRuleRows(
				transaction, &tradingstrategy.TradingStrategyConditionNode{},
				conditionNodeIDsByBot[bot.ID], tradingStrategy.ID); repointError != nil {
				return repointError
			}

			if updateError := transaction.Model(&strategybot.StrategyBot{}).
				Where(clause.Eq{Column: "id", Value: bot.ID}).
				UpdateColumn("trading_strategy_id", tradingStrategy.ID).Error; updateError != nil {
				return fmt.Errorf("point bot %d at its trading strategy: %w", bot.ID, updateError)
			}
		}

		return nil
	})
}

// pushIdentifiersPastEveryBot advances the trading strategy sequence past every bot and strategy ID; raw SQL because GORM cannot set a sequence, with the value bound.
func (schemaMigrator *SchemaMigrator) pushIdentifiersPastEveryBot(transaction *gorm.DB) error {
	highestBotID := uint(0)
	if readError := transaction.Model(&strategybot.StrategyBot{}).
		Select("COALESCE(MAX(id), 0)").Scan(&highestBotID).Error; readError != nil {
		return fmt.Errorf("read the highest bot identifier: %w", readError)
	}

	// No bots means nothing to move, so do not burn an ID.
	if highestBotID == 0 {
		return nil
	}

	pushed := transaction.Exec(
		`SELECT setval(
			pg_get_serial_sequence('"TradingStrategies"', 'id'),
			GREATEST(?, (SELECT COALESCE(MAX(id), 0) FROM "TradingStrategies")),
			true)`, highestBotID)
	if pushed.Error != nil {
		return fmt.Errorf("push trading strategy identifiers past every bot: %w", pushed.Error)
	}

	return nil
}

// ruleRowIDsOf reads a bot's rule row IDs before any write.
func (schemaMigrator *SchemaMigrator) ruleRowIDsOf(
	transaction *gorm.DB, entity any, botID uint,
) ([]uint, error) {
	rowIDs := []uint{}

	if readError := transaction.Model(entity).
		Where(clause.Eq{Column: "trading_strategy_id", Value: botID}).
		Pluck("id", &rowIDs).Error; readError != nil {
		return nil, fmt.Errorf("read rule rows of bot %d: %w", botID, readError)
	}

	return rowIDs, nil
}

// repointRuleRows updates by explicit IDs so it can never match an unintended row.
func (schemaMigrator *SchemaMigrator) repointRuleRows(
	transaction *gorm.DB, entity any, rowIDs []uint, tradingStrategyID uint,
) error {
	for _, rowID := range rowIDs {
		if updateError := transaction.Model(entity).
			Where(clause.Eq{Column: "id", Value: rowID}).
			UpdateColumn("trading_strategy_id", tradingStrategyID).Error; updateError != nil {
			return fmt.Errorf("repoint rule row %d: %w", rowID, updateError)
		}
	}

	return nil
}

// clearOwnerlessRows deletes rows (cascading) from tables that still lack their owner column, a condition that is true exactly once; assigning an owner instead would be a guess.
func (schemaMigrator *SchemaMigrator) clearOwnerlessRows() error {
	migrator := schemaMigrator.database.Migrator()

	for _, table := range ownerlessTables {
		if !migrator.HasTable(table.entity) {
			continue
		}

		if migrator.HasColumn(table.entity, table.ownerColumn) {
			continue
		}

		if deleteError := schemaMigrator.database.
			Where("1 = 1").
			Delete(table.entity).Error; deleteError != nil {
			return fmt.Errorf("clear ownerless %s: %w", table.description, deleteError)
		}
	}

	return nil
}

// retiredStrategyScriptAdoptionRow is a row of the table that recorded adoptions before adopting made a copy; it is
// read once, while moving to copies, and the table is then dropped.
type retiredStrategyScriptAdoptionRow struct {
	UserID           uint
	StrategyScriptID uint `gorm:"column:strategy_id"`
}

func (retiredStrategyScriptAdoptionRow) TableName() string {
	return "StrategyAdoptions"
}

// marketplaceCopyKey is one owner depending on one script someone else wrote.
type marketplaceCopyKey struct {
	ownerID                  uint
	originalStrategyScriptID uint
}

// copyMarketplaceDependencies turns every old adoption, and every signal source naming someone else's script, into a
// copy the owner holds, so no bot depends on another person's script; it does nothing once there is nothing to move.
func (schemaMigrator *SchemaMigrator) copyMarketplaceDependencies() error {
	return schemaMigrator.database.Transaction(func(transaction *gorm.DB) error {
		copiedStrategyScriptIDs := map[marketplaceCopyKey]uint{}
		takenNamesByOwner := map[uint]map[string]bool{}

		copyFor := func(key marketplaceCopyKey) (uint, bool, error) {
			if copiedStrategyScriptID, alreadyCopied := copiedStrategyScriptIDs[key]; alreadyCopied {
				return copiedStrategyScriptID, true, nil
			}

			original := strategyscript.StrategyScript{}
			found := transaction.Preload("Parameters").Preload("Publication").
				First(&original, key.originalStrategyScriptID)
			if errors.Is(found.Error, gorm.ErrRecordNotFound) {
				return 0, false, nil
			}
			if found.Error != nil {
				return 0, false, fmt.Errorf("read script to copy: %w", found.Error)
			}
			// A script its author took off the marketplace is not handed out again; its bots already halted.
			if original.Publication == nil {
				return 0, false, nil
			}

			takenNameSet, namesKnown := takenNamesByOwner[key.ownerID]
			if !namesKnown {
				takenNames := []string{}
				if plucked := transaction.Model(&strategyscript.StrategyScript{}).
					Where(clause.Eq{Column: "owner_id", Value: key.ownerID}).
					Pluck("name", &takenNames); plucked.Error != nil {
					return 0, false, fmt.Errorf("read names to avoid: %w", plucked.Error)
				}
				takenNameSet = make(map[string]bool, len(takenNames))
				for _, takenName := range takenNames {
					takenNameSet[takenName] = true
				}
				takenNamesByOwner[key.ownerID] = takenNameSet
			}

			marketplaceCopy := strategyscript.NewStrategyScriptMarketplaceCopyDomain(original, key.ownerID, time.Now()).
				NamedAvoiding(takenNameSet).ToEntity()
			if created := transaction.Create(&marketplaceCopy); created.Error != nil {
				return 0, false, fmt.Errorf("create marketplace copy: %w", created.Error)
			}

			copiedStrategyScriptIDs[key] = marketplaceCopy.ID
			takenNameSet[marketplaceCopy.Name] = true

			return marketplaceCopy.ID, true, nil
		}

		// The adoptions table is the mark that this database was never moved; once dropped, nothing runs again, so a
		// script withdrawn at the time and republished later is never copied to someone who did not adopt it.
		migrator := transaction.Migrator()
		if !migrator.HasTable(&retiredStrategyScriptAdoptionRow{}) {
			return nil
		}

		adoptions := []retiredStrategyScriptAdoptionRow{}
		if read := transaction.Find(&adoptions); read.Error != nil {
			return fmt.Errorf("read adoptions: %w", read.Error)
		}

		for _, adoption := range adoptions {
			if _, _, copyError := copyFor(marketplaceCopyKey{
				ownerID: adoption.UserID, originalStrategyScriptID: adoption.StrategyScriptID,
			}); copyError != nil {
				return copyError
			}
		}

		scriptOwners, scriptOwnersError := schemaMigrator.ownersOf(transaction, &strategyscript.StrategyScript{})
		if scriptOwnersError != nil {
			return scriptOwnersError
		}
		strategyOwners, strategyOwnersError := schemaMigrator.ownersOf(transaction, &tradingstrategy.TradingStrategy{})
		if strategyOwnersError != nil {
			return strategyOwnersError
		}

		signalSources := []tradingstrategy.TradingStrategySignalSource{}
		if read := transaction.Find(&signalSources); read.Error != nil {
			return fmt.Errorf("read signal sources: %w", read.Error)
		}

		for _, signalSource := range signalSources {
			scriptOwnerID, scriptExists := scriptOwners[signalSource.StrategyScriptID]
			strategyOwnerID := strategyOwners[signalSource.TradingStrategyID]
			if !scriptExists || scriptOwnerID == strategyOwnerID {
				continue
			}

			copiedStrategyScriptID, copied, copyError := copyFor(marketplaceCopyKey{
				ownerID: strategyOwnerID, originalStrategyScriptID: signalSource.StrategyScriptID,
			})
			if copyError != nil {
				return copyError
			}
			if !copied {
				continue
			}

			if repointed := transaction.Model(&tradingstrategy.TradingStrategySignalSource{}).
				Where(clause.Eq{Column: "id", Value: signalSource.ID}).
				Update("strategy_id", copiedStrategyScriptID); repointed.Error != nil {
				return fmt.Errorf("point signal source at its copy: %w", repointed.Error)
			}
		}

		if dropError := migrator.DropTable(&retiredStrategyScriptAdoptionRow{}); dropError != nil {
			return fmt.Errorf("drop retired adoptions: %w", dropError)
		}

		return nil
	})
}

// ownerRow is an identifier and its owner, which is all the move needs to know about scripts and strategies.
type ownerRow struct {
	ID      uint
	OwnerID uint
}

// ownersOf maps every row of a table to its owner; used for both scripts and trading strategies.
func (schemaMigrator *SchemaMigrator) ownersOf(transaction *gorm.DB, model any) (map[uint]uint, error) {
	rows := []ownerRow{}
	if read := transaction.Model(model).Select("id", "owner_id").Find(&rows); read.Error != nil {
		return nil, fmt.Errorf("read owners: %w", read.Error)
	}

	owners := make(map[uint]uint, len(rows))
	for _, row := range rows {
		owners[row.ID] = row.OwnerID
	}

	return owners, nil
}

// retiredStrategyBotSymbolRow is a bot as stored when it watched exactly one symbol; read once, while moving that symbol and its state onto a watched symbol, after which these columns are dropped.
type retiredStrategyBotSymbolRow struct {
	ID                          uint
	Symbol                      string
	LastSentSignal              string
	LastSentRoundDueAt          *time.Time
	Conflicting                 bool
	AutoOrderPositionDirection  string
	AutoOrderPositionQuantity   decimal.Decimal
	AutoOrderStopLossClientID   string
	AutoOrderTakeProfitClientID string
}

func (retiredStrategyBotSymbolRow) TableName() string {
	return strategybot.StrategyBot{}.TableName()
}

// retiredStrategyBotSymbolColumns are the bot columns that now live on its watched symbol.
var retiredStrategyBotSymbolColumns = []string{
	"symbol", "last_sent_signal", "last_sent_round_due_at", "conflicting",
	"auto_order_position_direction", "auto_order_position_quantity",
	"auto_order_stop_loss_client_id", "auto_order_take_profit_client_id",
}

// moveBotSymbolsOntoWatchedSymbols gives every bot still storing its one symbol on itself a watched symbol carrying everything it remembered (last sent signal, conflict, auto-order position and protective orders), hands its history and unsent round messages to that symbol, and drops the old columns.
// It is one transaction, so a failure leaves the old columns and data untouched for the next start; once the columns are gone it does nothing, and a watched symbol already there is never overwritten.
func (schemaMigrator *SchemaMigrator) moveBotSymbolsOntoWatchedSymbols() error {
	if !schemaMigrator.database.Migrator().HasColumn(&retiredStrategyBotSymbolRow{}, "symbol") {
		return nil
	}

	return schemaMigrator.database.Transaction(func(transaction *gorm.DB) error {
		// Only the columns this database still has: one last synced before auto orders existed never had the position columns, which then read as flat.
		migrator := transaction.Migrator()
		presentColumns := []string{}
		for _, column := range retiredStrategyBotSymbolColumns {
			if migrator.HasColumn(&retiredStrategyBotSymbolRow{}, column) {
				presentColumns = append(presentColumns, column)
			}
		}

		retiredRows := []retiredStrategyBotSymbolRow{}
		// Named columns, because the table was just altered and a cached plan whose result type changed is refused.
		if readError := transaction.Model(&retiredStrategyBotSymbolRow{}).
			Select(append([]string{"id"}, presentColumns...)).
			Order("id ASC").
			Find(&retiredRows).Error; readError != nil {
			return fmt.Errorf("read bots watching one symbol: %w", readError)
		}

		for _, retiredRow := range retiredRows {
			watchedSymbol := strategybot.StrategyBotWatchedSymbol{
				StrategyBotID:               retiredRow.ID,
				Symbol:                      retiredRow.Symbol,
				LastSentSignal:              retiredRow.LastSentSignal,
				LastSentRoundDueAt:          retiredRow.LastSentRoundDueAt,
				Conflicting:                 retiredRow.Conflicting,
				AutoOrderPositionDirection:  retiredRow.AutoOrderPositionDirection,
				AutoOrderPositionQuantity:   retiredRow.AutoOrderPositionQuantity,
				AutoOrderStopLossClientID:   retiredRow.AutoOrderStopLossClientID,
				AutoOrderTakeProfitClientID: retiredRow.AutoOrderTakeProfitClientID,
			}
			if createError := transaction.
				Clauses(clause.OnConflict{
					Columns:   []clause.Column{{Name: "strategy_bot_id"}, {Name: "symbol"}},
					DoNothing: true,
				}).
				Create(&watchedSymbol).Error; createError != nil {
				return fmt.Errorf("move bot %d onto its watched symbol: %w", retiredRow.ID, createError)
			}

			if updateError := transaction.Model(&strategybot.StrategyBotRunRecord{}).
				Where(clause.Eq{Column: "strategy_bot_id", Value: retiredRow.ID}).
				Where(clause.Eq{Column: "symbol", Value: ""}).
				UpdateColumn("symbol", retiredRow.Symbol).Error; updateError != nil {
				return fmt.Errorf("hand bot %d history to its watched symbol: %w", retiredRow.ID, updateError)
			}

			if updateError := transaction.Model(&pendingmessage.PendingMessage{}).
				Where(clause.Eq{Column: "strategy_bot_id", Value: retiredRow.ID}).
				Where(clause.Eq{Column: "symbol", Value: ""}).
				Where(clause.Neq{Column: "round_due_at", Value: nil}).
				UpdateColumn("symbol", retiredRow.Symbol).Error; updateError != nil {
				return fmt.Errorf("hand bot %d round messages to its watched symbol: %w", retiredRow.ID, updateError)
			}
		}

		for _, column := range presentColumns {
			if dropError := migrator.DropColumn(&retiredStrategyBotSymbolRow{}, column); dropError != nil {
				return fmt.Errorf("drop moved bot column %s: %w", column, dropError)
			}
		}

		return nil
	})
}

// allocateWatchedSymbolCapital gives every bot whose watched symbols' shares are not a valid allocation an equal split; before shares existed every symbol read as 100%, so this splits bots watching several symbols and leaves single-symbol bots and owners' own valid shares alone.
// Only rows whose share changes are written, so running it again writes nothing.
func (schemaMigrator *SchemaMigrator) allocateWatchedSymbolCapital() error {
	return schemaMigrator.database.Transaction(func(transaction *gorm.DB) error {
		watchedSymbols := []strategybot.StrategyBotWatchedSymbol{}
		if readError := transaction.
			Select("id", "strategy_bot_id", "symbol", "allocation_percentage").
			Order("id ASC").
			Find(&watchedSymbols).Error; readError != nil {
			return fmt.Errorf("read watched symbol shares: %w", readError)
		}

		watchedSymbolsByBot := map[uint][]strategybot.StrategyBotWatchedSymbol{}
		for _, watchedSymbol := range watchedSymbols {
			watchedSymbolsByBot[watchedSymbol.StrategyBotID] = append(
				watchedSymbolsByBot[watchedSymbol.StrategyBotID], watchedSymbol)
		}

		for botID, botWatchedSymbols := range watchedSymbolsByBot {
			bot := strategybot.StrategyBot{ID: botID, WatchedSymbols: botWatchedSymbols}
			// Given no shares of its own it never refuses: invalid stored shares fall back to an equal split.
			capitalAllocation, _ := strategybot.NewStrategyBotCapitalAllocationDomain(
				bot.Symbols(), nil, bot.CapitalAllocationDtos())

			for _, watchedSymbol := range botWatchedSymbols {
				allocationPercentage := capitalAllocation.PercentageOf(watchedSymbol.Symbol)
				if watchedSymbol.AllocationPercentage.Equal(allocationPercentage) {
					continue
				}

				if updateError := transaction.Model(&strategybot.StrategyBotWatchedSymbol{}).
					Where(clause.Eq{Column: "id", Value: watchedSymbol.ID}).
					UpdateColumn("allocation_percentage", allocationPercentage).Error; updateError != nil {
					return fmt.Errorf("share out bot %d capital to %s: %w", botID, watchedSymbol.Symbol, updateError)
				}
			}
		}

		return nil
	})
}

// retiredTradingStrategyModeRow reads the contract trading mode a trading strategy held before the mode moved onto the bots following it.
type retiredTradingStrategyModeRow struct {
	ID                  uint
	ContractTradingMode string `gorm:"column:contract_trading_mode"`
}

func (retiredTradingStrategyModeRow) TableName() string {
	return tradingstrategy.TradingStrategy{}.TableName()
}

// moveTradingModesOntoBots gives every contract bot not yet holding a trading direction the mode its trading strategy held, so it trades exactly as before; a blank or unreadable mode is long-short, as it always read.
// Bots already holding one are left alone, so running it again writes nothing.
// The strategies' column stays for this release: an instance of the previous release still running rounds during a rolling deploy reads it, and a dropped column would read as long-short and could open the wrong side with real money. Retire it once no such instance can be running.
func (schemaMigrator *SchemaMigrator) moveTradingModesOntoBots() error {
	if !schemaMigrator.database.Migrator().HasColumn(&tradingstrategy.TradingStrategy{}, "contract_trading_mode") {
		return nil
	}

	return schemaMigrator.database.Transaction(func(transaction *gorm.DB) error {
		bots := []strategybot.StrategyBot{}
		if readError := transaction.
			Select("id", "trading_strategy_id").
			Where(clause.Eq{Column: "market_data_kind", Value: string(market.MarketDataKindContractKCandle)}).
			Where(clause.Eq{Column: "contract_trading_mode", Value: ""}).
			Find(&bots).Error; readError != nil {
			return fmt.Errorf("read contract bots without a trading direction: %w", readError)
		}
		if len(bots) == 0 {
			return nil
		}

		tradingStrategyModes := []retiredTradingStrategyModeRow{}
		if readError := transaction.Select("id", "contract_trading_mode").
			Find(&tradingStrategyModes).Error; readError != nil {
			return fmt.Errorf("read trading strategies' trading modes: %w", readError)
		}
		modeByTradingStrategy := map[uint]string{}
		for _, tradingStrategyMode := range tradingStrategyModes {
			modeByTradingStrategy[tradingStrategyMode.ID] = tradingStrategyMode.ContractTradingMode
		}

		for _, bot := range bots {
			tradingMode, modeError := position.NewContractTradingModeDomain(modeByTradingStrategy[bot.TradingStrategyID])
			if modeError != nil {
				tradingMode = position.NewContractTradingModeDomainFacing(true, true)
			}

			if updateError := transaction.Model(&strategybot.StrategyBot{}).
				Where(clause.Eq{Column: "id", Value: bot.ID}).
				UpdateColumn("contract_trading_mode", string(tradingMode.Value())).Error; updateError != nil {
				return fmt.Errorf("give bot %d its trading direction: %w", bot.ID, updateError)
			}
		}

		return nil
	})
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
