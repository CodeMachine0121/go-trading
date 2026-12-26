package persistence_test

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/CodeMachine0121/go-trading/internal/autoorder"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/persistence"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradejournal"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/user"
)

var retiredStrategyScriptColumns = []string{"aggregation_interval", "candle_count"}

func TestSchemaMigratorDropsColumnsNoEntityClaimsAnyMore(t *testing.T) {
	// Schema sync only adds and widens, so removed fields' columns must be dropped explicitly.
	database := newTestDatabase(t)
	migrator := database.Migrator()

	// Raw SQL restores the old columns because the entity no longer names them.
	for _, retiredColumn := range retiredStrategyScriptColumns {
		require.NoError(t, database.Exec(
			`ALTER TABLE "Strategies" ADD COLUMN IF NOT EXISTS "`+retiredColumn+`" text`).Error,
			"這個測試得先把欄位種回去，才有東西可以被刪掉")
		require.True(t, migrator.HasColumn(&strategyscript.StrategyScript{}, retiredColumn))
	}

	_, migrateError := persistence.NewSchemaMigrator(database).Migrate()

	require.NoError(t, migrateError)
	for _, retiredColumn := range retiredStrategyScriptColumns {
		assert.False(t, migrator.HasColumn(&strategyscript.StrategyScript{}, retiredColumn),
			"%s 應該已經被刪掉", retiredColumn)
	}
}

// The contract-replay columns (account kind, suggested borrowing) describe a capability the system no longer has.
func TestSchemaMigratorDropsTheColumnsThatOutlivedContractReplays(t *testing.T) {
	testCases := []struct {
		name        string
		table       string
		column      string
		columnType  string
		hasColumnOf func() (any, string)
	}{
		{
			name:       "which kind of account a set of rules was written for",
			table:      "TradingStrategies",
			column:     "trading_mode",
			columnType: "text",
			hasColumnOf: func() (any, string) {
				return &tradingstrategy.TradingStrategy{}, "trading_mode"
			},
		},
		{
			name:       "how much a bot suggested borrowing",
			table:      "StrategyBots",
			column:     "position_plan_leverage",
			columnType: "numeric",
			hasColumnOf: func() (any, string) {
				return &strategybot.StrategyBot{}, "position_plan_leverage"
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			database := newTestDatabase(t)
			migrator := database.Migrator()

			// Raw SQL restores the old column because the entity no longer names it.
			require.NoError(t, database.Exec(
				`ALTER TABLE "`+testCase.table+`" ADD COLUMN IF NOT EXISTS "`+
					testCase.column+`" `+testCase.columnType).Error)
			entity, column := testCase.hasColumnOf()
			require.True(t, migrator.HasColumn(entity, column))

			_, migrateError := persistence.NewSchemaMigrator(database).Migrate()

			require.NoError(t, migrateError)
			assert.False(t, migrator.HasColumn(entity, column),
				"%s 應該已經被刪掉", testCase.column)
		})
	}
}

func TestSchemaMigratorRunsTwiceWithTheSameResult(t *testing.T) {
	// Dropping already-dropped columns must succeed so a second startup passes migration.
	database := newTestDatabase(t)

	firstTables, firstError := persistence.NewSchemaMigrator(database).Migrate()
	require.NoError(t, firstError)

	secondTables, secondError := persistence.NewSchemaMigrator(database).Migrate()

	require.NoError(t, secondError)
	assert.Equal(t, firstTables, secondTables)
	assert.Contains(t, secondTables, "Strategies")
}

func TestSchemaMigratorLeavesTheAlgorithmAloneWhileDroppingThePlan(t *testing.T) {
	// Only the two retired columns are dropped; the strategy script's real data must survive.
	database := newStrategyScriptTestDatabase(t)
	strategyScriptRepository := persistence.NewStrategyScriptRepository(database)
	savedStrategyScript, saveError := strategyScriptRepository.Save(t.Context(), strategyscript.StrategyScript{
		OwnerID:    strategyScriptRowOwnerID,
		Name:       "二十根均線",
		Script:     "func Calculate(candles []vo.KCandleVo) map[string][]float64 { return nil }",
		ResultType: "floatList",
	})
	require.NoError(t, saveError)

	for _, retiredColumn := range retiredStrategyScriptColumns {
		require.NoError(t, database.Exec(
			`ALTER TABLE "Strategies" ADD COLUMN IF NOT EXISTS "`+retiredColumn+`" text`).Error)
	}

	_, migrateError := persistence.NewSchemaMigrator(database).Migrate()

	require.NoError(t, migrateError)
	readBack, findError := strategyScriptRepository.FindOne(t.Context(), savedStrategyScript.ID)
	require.NoError(t, findError)
	assert.Equal(t, savedStrategyScript.Name, readBack.Name)
	assert.Equal(t, savedStrategyScript.Script, readBack.Script)
	assert.Equal(t, savedStrategyScript.ResultType, readBack.ResultType)
	assert.WithinDuration(t, savedStrategyScript.CreatedAt, readBack.CreatedAt, time.Millisecond)
}

func TestSchemaMigratorClearsStrategyScriptsSavedBeforeAnybodyOwnedThem(t *testing.T) {
	// Pre-ownership rows are cleared (assigning an owner would be a guess) when the table exists without an owner column; restoring the column recreates that state.
	database := newStrategyScriptTestDatabase(t)
	strategyScriptRepository := persistence.NewStrategyScriptRepository(database)
	_, saveError := strategyScriptRepository.Save(t.Context(), strategyScriptNamed("存在既有資料裡的"))
	require.NoError(t, saveError)
	require.NoError(t, database.Exec(`ALTER TABLE "Strategies" DROP COLUMN "owner_id"`).Error)

	_, migrateError := persistence.NewSchemaMigrator(database).Migrate()

	require.NoError(t, migrateError)
	strategyScripts, findError := strategyScriptRepository.FindAllOwnedBy(t.Context(), strategyScriptRowOwnerID)
	require.NoError(t, findError)
	assert.Empty(t, strategyScripts)
}

func TestSchemaMigratorRunTwiceLeavesOwnedStrategyScriptsAlone(t *testing.T) {
	// Once the owner column exists the clearing must not run again, or every restart would wipe data.
	database := newStrategyScriptTestDatabase(t)
	strategyScriptRepository := persistence.NewStrategyScriptRepository(database)
	_, saveError := strategyScriptRepository.Save(t.Context(), strategyScriptNamed("留下來的"))
	require.NoError(t, saveError)

	_, migrateError := persistence.NewSchemaMigrator(database).Migrate()

	require.NoError(t, migrateError)
	strategyScripts, findError := strategyScriptRepository.FindAllOwnedBy(t.Context(), strategyScriptRowOwnerID)
	require.NoError(t, findError)
	require.Len(t, strategyScripts, 1)
	assert.Equal(t, "留下來的", strategyScripts[0].Name)
}

func TestSchemaMigratorDropsTheIndexThatMadeANameUniqueEverywhere(t *testing.T) {
	// AutoMigrate never drops indexes, so the obsolete global unique name index must be dropped explicitly.
	database := newStrategyScriptTestDatabase(t)
	strategyScriptRepository := persistence.NewStrategyScriptRepository(database)
	secondOwnerID := aSecondOwner(t, database)
	require.NoError(t, database.Exec(
		`CREATE UNIQUE INDEX "idx_strategies_name" ON "Strategies" ("name")`).Error)

	_, migrateError := persistence.NewSchemaMigrator(database).Migrate()

	require.NoError(t, migrateError)
	_, firstError := strategyScriptRepository.Save(t.Context(), strategyScriptNamed("二十根均線"))
	require.NoError(t, firstError)
	secondPersons := strategyScriptNamed("二十根均線")
	secondPersons.OwnerID = secondOwnerID
	_, secondError := strategyScriptRepository.Save(t.Context(), secondPersons)
	require.NoError(t, secondError, "the two of them may hold the same name")
}

func TestSchemaMigratorBuildsAStrategyScriptTableThatIsNotThereYet(t *testing.T) {
	// The first migration must not fail on a missing StrategyScripts table.
	database := newStrategyScriptTestDatabase(t)
	require.NoError(t, database.Exec(`DROP TABLE "Strategies" CASCADE`).Error)

	migratedTables, migrateError := persistence.NewSchemaMigrator(database).Migrate()

	require.NoError(t, migrateError)
	assert.Contains(t, migratedTables, "Strategies")
	strategyScripts, findError := persistence.NewStrategyScriptRepository(database).
		FindAllOwnedBy(t.Context(), strategyScriptRowOwnerID)
	require.NoError(t, findError)
	assert.Empty(t, strategyScripts)
}

// asTheShapeBeforeTheRulesMoved restores, via raw SQL, the schema where a bot carried its own signal sources and condition trees.
func asTheShapeBeforeTheRulesMoved(t *testing.T, database *gorm.DB) {
	t.Helper()

	asTheShapeBeforeBotsWatchedSeveralSymbols(t, database)

	for _, statement := range []string{
		// The foreign keys point back at the bot, as in the old shape.
		`ALTER TABLE "TradingStrategySignalSources"
		   DROP CONSTRAINT IF EXISTS "fk_TradingStrategies_signal_sources"`,
		`ALTER TABLE "TradingStrategyConditionNodes"
		   DROP CONSTRAINT IF EXISTS "fk_TradingStrategies_condition_nodes"`,
		`ALTER TABLE "TradingStrategySignalSources" RENAME TO "StrategyBotSignalSources"`,
		`ALTER TABLE "TradingStrategyConditionNodes" RENAME TO "StrategyBotConditionNodes"`,
		`ALTER TABLE "TradingStrategySignalSourceParameterValues"
		   RENAME TO "StrategyBotSignalSourceParameterValues"`,
		`ALTER TABLE "StrategyBotSignalSources" RENAME COLUMN "trading_strategy_id" TO "strategy_bot_id"`,
		`ALTER TABLE "StrategyBotConditionNodes" RENAME COLUMN "trading_strategy_id" TO "strategy_bot_id"`,
		`ALTER TABLE "StrategyBotSignalSourceParameterValues"
		   RENAME COLUMN "trading_strategy_signal_source_id" TO "strategy_bot_signal_source_id"`,
		`ALTER INDEX "idx_trading_strategy_signal_sources_strategy"
		   RENAME TO "idx_strategy_bot_signal_sources_bot"`,
		`ALTER INDEX "idx_trading_strategy_signal_sources_strategy_label"
		   RENAME TO "idx_strategy_bot_signal_sources_bot_label"`,
		`ALTER INDEX "idx_trading_strategy_signal_sources_script"
		   RENAME TO "idx_strategy_bot_signal_sources_strategy"`,
		`ALTER INDEX "idx_trading_strategy_condition_nodes_strategy"
		   RENAME TO "idx_strategy_bot_condition_nodes_bot"`,
		`ALTER INDEX "idx_trading_strategy_condition_nodes_parent"
		   RENAME TO "idx_strategy_bot_condition_nodes_parent"`,
		`ALTER INDEX "idx_trading_strategy_source_parameter_values_source"
		   RENAME TO "idx_strategy_bot_source_parameter_values_source"`,
		`ALTER TABLE "StrategyBots" DROP COLUMN "trading_strategy_id"`,
		`ALTER TABLE "StrategyBotSignalSources"
		   ADD CONSTRAINT "fk_StrategyBots_signal_sources"
		   FOREIGN KEY ("strategy_bot_id") REFERENCES "StrategyBots"("id") ON DELETE CASCADE`,
		`ALTER TABLE "StrategyBotConditionNodes"
		   ADD CONSTRAINT "fk_StrategyBots_condition_nodes"
		   FOREIGN KEY ("strategy_bot_id") REFERENCES "StrategyBots"("id") ON DELETE CASCADE`,
	} {
		require.NoError(t, database.Exec(statement).Error,
			"這個測試得先把資料庫變回搬家以前的樣子，才有東西可以被搬")
	}
}

// asAStranger also drops the trading strategies table; kept separate because one test depends on that table's identifier sequence.
func asAStranger(t *testing.T, database *gorm.DB) {
	t.Helper()

	asTheShapeBeforeTheRulesMoved(t, database)
	require.NoError(t, database.Exec(`DROP TABLE "TradingStrategies" CASCADE`).Error)
}

func aBotOfTheOldShape(t *testing.T, database *gorm.DB, ownerID uint, name string) uint {
	t.Helper()

	botID := uint(0)
	require.NoError(t, database.Raw(
		`INSERT INTO "StrategyBots"
		   ("owner_id","name","symbol","trigger_interval_minutes","run_state","next_run_at",
		    "last_sent_signal","halt_reason","conflicting","created_at","updated_at")
		 VALUES (?,?,'BTCUSDT',5,'running',now(),'','',false,now(),now()) RETURNING id`,
		ownerID, name).Scan(&botID).Error)
	require.NotZero(t, botID)

	require.NoError(t, database.Exec(
		`INSERT INTO "StrategyBotSignalSources"
		   ("strategy_bot_id","label","strategy_id","aggregation_interval")
		 VALUES (?,'A',9,'1h')`, botID).Error)
	require.NoError(t, database.Exec(
		`INSERT INTO "StrategyBotConditionNodes"
		   ("strategy_bot_id","side","position","operator","source_label","expected_signal")
		 VALUES (?,'buy',0,'','A','buy'), (?,'sell',0,'','A','sell')`, botID, botID).Error)

	return botID
}

// Running bots keep their rules and keep running after migration.
func TestSchemaMigratorGivesEveryExistingBotItsOwnTradingStrategy(t *testing.T) {
	database := newTestDatabase(t)
	require.NoError(t, database.Create(&user.User{
		ID: 1, Email: "moved-rules@example.com", PasswordProof: "a-proof",
	}).Error)

	asAStranger(t, database)
	botID := aBotOfTheOldShape(t, database, 1, "我的機器人")

	_, migrateError := persistence.NewSchemaMigrator(database).Migrate()
	require.NoError(t, migrateError)

	movedBot := strategybot.StrategyBot{}
	require.NoError(t, database.Preload("TradingStrategy").First(&movedBot, botID).Error)

	// The rules become a trading strategy named after the bot and owned by the same person.
	require.NotZero(t, movedBot.TradingStrategyID)
	assert.Equal(t, "我的機器人", movedBot.TradingStrategy.Name)
	assert.Equal(t, uint(1), movedBot.TradingStrategy.OwnerID)
	assert.Equal(t, "running", movedBot.RunState)
	assert.Equal(t, "我的機器人", movedBot.Name)

	movedTradingStrategy := tradingstrategy.TradingStrategy{}
	require.NoError(t, database.
		Preload("SignalSources").Preload("ConditionNodes").
		First(&movedTradingStrategy, movedBot.TradingStrategyID).Error)

	// The original rule rows are moved, not copied.
	require.Len(t, movedTradingStrategy.SignalSources, 1)
	assert.Equal(t, "A", movedTradingStrategy.SignalSources[0].Label)
	assert.Equal(t, uint(9), movedTradingStrategy.SignalSources[0].StrategyScriptID)
	require.Len(t, movedTradingStrategy.ConditionNodes, 2)
}

// A fresh sequence's identifiers overlap old bot identifiers still on the rule rows, which is where a mix-up would show.
func TestSchemaMigratorKeepsEachBotsRulesToItself(t *testing.T) {
	database := newTestDatabase(t)
	require.NoError(t, database.Create(&user.User{
		ID: 1, Email: "two-bots@example.com", PasswordProof: "a-proof",
	}).Error)

	asAStranger(t, database)
	firstBotID := aBotOfTheOldShape(t, database, 1, "第一台")
	secondBotID := aBotOfTheOldShape(t, database, 1, "第二台")

	_, migrateError := persistence.NewSchemaMigrator(database).Migrate()
	require.NoError(t, migrateError)

	firstBot := strategybot.StrategyBot{}
	require.NoError(t, database.Preload("TradingStrategy").First(&firstBot, firstBotID).Error)
	secondBot := strategybot.StrategyBot{}
	require.NoError(t, database.Preload("TradingStrategy").First(&secondBot, secondBotID).Error)

	assert.Equal(t, "第一台", firstBot.TradingStrategy.Name)
	assert.Equal(t, "第二台", secondBot.TradingStrategy.Name)
	assert.NotEqual(t, firstBot.TradingStrategyID, secondBot.TradingStrategyID)

	for _, bot := range []strategybot.StrategyBot{firstBot, secondBot} {
		sourceCount := int64(0)
		require.NoError(t, database.Model(&tradingstrategy.TradingStrategySignalSource{}).
			Where(clause.Eq{Column: "trading_strategy_id", Value: bot.TradingStrategyID}).
			Count(&sourceCount).Error)
		assert.Equal(t, int64(1), sourceCount, "%s 的信號來源應該還在它自己身上", bot.Name)
	}
}

// The migration must be safe to repeat on restart.
func TestSchemaMigratorMovesTheRulesOnlyOnce(t *testing.T) {
	database := newTestDatabase(t)
	require.NoError(t, database.Create(&user.User{
		ID: 1, Email: "twice@example.com", PasswordProof: "a-proof",
	}).Error)

	asAStranger(t, database)
	botID := aBotOfTheOldShape(t, database, 1, "我的機器人")

	_, firstError := persistence.NewSchemaMigrator(database).Migrate()
	require.NoError(t, firstError)

	firstBot := strategybot.StrategyBot{}
	require.NoError(t, database.First(&firstBot, botID).Error)

	_, secondError := persistence.NewSchemaMigrator(database).Migrate()
	require.NoError(t, secondError)

	secondBot := strategybot.StrategyBot{}
	require.NoError(t, database.First(&secondBot, botID).Error)
	assert.Equal(t, firstBot.TradingStrategyID, secondBot.TradingStrategyID)

	tradingStrategyCount := int64(0)
	require.NoError(t, database.Model(&tradingstrategy.TradingStrategy{}).Count(&tradingStrategyCount).Error)
	assert.Equal(t, int64(1), tradingStrategyCount)
}

// A failed attempt advances the sequence (Postgres sequences do not roll back), so a new identifier can equal a later bot's and must not let that bot sweep up an earlier one's rules.
func TestSchemaMigratorKeepsEachBotsRulesToItselfAfterAFailedAttempt(t *testing.T) {
	database := newTestDatabase(t)
	require.NoError(t, database.Create(&user.User{
		ID: 1, Email: "retry@example.com", PasswordProof: "a-proof",
	}).Error)

	asTheShapeBeforeTheRulesMoved(t, database)
	firstBotID := aBotOfTheOldShape(t, database, 1, "第一台")
	secondBotID := aBotOfTheOldShape(t, database, 1, "第二台")
	require.Less(t, firstBotID, secondBotID)

	// Simulates the sequence position a rolled-back first attempt can leave.
	withTheNextIdentifierBeing(t, database, secondBotID)

	_, migrateError := persistence.NewSchemaMigrator(database).Migrate()
	require.NoError(t, migrateError)

	for _, botID := range []uint{firstBotID, secondBotID} {
		bot := strategybot.StrategyBot{}
		require.NoError(t, database.First(&bot, botID).Error)

		sourceCount := int64(0)
		require.NoError(t, database.Model(&tradingstrategy.TradingStrategySignalSource{}).
			Where(clause.Eq{Column: "trading_strategy_id", Value: bot.TradingStrategyID}).
			Count(&sourceCount).Error)
		assert.Equal(t, int64(1), sourceCount, "%s 的信號來源應該還在它自己身上", bot.Name)

		nodeCount := int64(0)
		require.NoError(t, database.Model(&tradingstrategy.TradingStrategyConditionNode{}).
			Where(clause.Eq{Column: "trading_strategy_id", Value: bot.TradingStrategyID}).
			Count(&nodeCount).Error)
		assert.Equal(t, int64(2), nodeCount, "%s 的兩棵條件樹應該還在它自己身上", bot.Name)
		assert.Greater(t, bot.TradingStrategyID, secondBotID)
	}
}

// withTheNextIdentifierBeing moves the table's sequence onto an unmoved bot's identifier, via raw SQL since the ORM cannot.
func withTheNextIdentifierBeing(t *testing.T, database *gorm.DB, nextIdentifier uint) {
	t.Helper()

	require.NoError(t, database.Exec(
		`SELECT setval(pg_get_serial_sequence('"TradingStrategies"', 'id'), ?, false)`,
		nextIdentifier).Error)
}

// asTheShapeBeforeBotsWatchedSeveralSymbols restores, via raw SQL, the schema where a bot stored its one symbol, what it last said and what auto orders opened on itself, and a round was identified without its symbol.
func asTheShapeBeforeBotsWatchedSeveralSymbols(t *testing.T, database *gorm.DB) {
	t.Helper()

	for _, statement := range []string{
		`DROP TABLE "StrategyBotWatchedSymbols" CASCADE`,
		`ALTER TABLE "StrategyBots" ADD COLUMN "symbol" varchar(64) NOT NULL DEFAULT ''`,
		`ALTER TABLE "StrategyBots" ALTER COLUMN "symbol" DROP DEFAULT`,
		`ALTER TABLE "StrategyBots" ADD COLUMN "last_sent_signal" varchar(16) NOT NULL DEFAULT ''`,
		`ALTER TABLE "StrategyBots" ADD COLUMN "last_sent_round_due_at" timestamptz`,
		`ALTER TABLE "StrategyBots" ADD COLUMN "conflicting" boolean NOT NULL DEFAULT false`,
		`ALTER TABLE "StrategyBots" ADD COLUMN "auto_order_position_direction" varchar(8) NOT NULL DEFAULT ''`,
		`ALTER TABLE "StrategyBots" ADD COLUMN "auto_order_position_quantity" numeric(38,18) NOT NULL DEFAULT 0`,
		`ALTER TABLE "StrategyBots" ADD COLUMN "auto_order_stop_loss_client_id" varchar(64) NOT NULL DEFAULT ''`,
		`ALTER TABLE "StrategyBots" ADD COLUMN "auto_order_take_profit_client_id" varchar(64) NOT NULL DEFAULT ''`,
		`ALTER TABLE "StrategyBotRunRecords" DROP COLUMN "symbol"`,
		`ALTER TABLE "PendingMessages" DROP COLUMN "symbol"`,
		`CREATE UNIQUE INDEX "idx_pending_messages_bot_round" ON "PendingMessages" ("strategy_bot_id", "round_due_at")`,
		`DROP INDEX "idx_contract_auto_orders_bot_symbol_round"`,
		`CREATE UNIQUE INDEX "idx_contract_auto_orders_bot_round" ON "ContractAutoOrders" ("strategy_bot_id", "round_due_at")`,
	} {
		require.NoError(t, database.Exec(statement).Error,
			"這個測試得先把資料庫變回一台機器人只盯一個標的的樣子，才有東西可以被搬")
	}
}

// aRunningContractBotHoldingAPosition is a bot of the one-symbol shape mid-trade: it last said buy, auto orders opened a long guarded by two protective orders, a round message is still unsent and its history has a round.
func aRunningContractBotHoldingAPosition(t *testing.T, database *gorm.DB, lastSentRoundDueAt time.Time) uint {
	t.Helper()

	botID := uint(0)
	require.NoError(t, database.Raw(
		`INSERT INTO "StrategyBots"
		   ("owner_id","name","symbol","market_data_kind","trading_strategy_id","trigger_interval_minutes",
		    "run_state","next_run_at","last_sent_signal","last_sent_round_due_at","halt_reason","conflicting",
		    "auto_order_enabled","auto_order_position_direction","auto_order_position_quantity",
		    "auto_order_stop_loss_client_id","auto_order_take_profit_client_id","created_at","updated_at")
		 VALUES (1,'合約突破','BTCUSDT','contractKCandle',?,5,'running',now(),'buy',?,'',true,
		         true,'long',0.01,'gt-ao-5-sl','gt-ao-5-tp',now(),now()) RETURNING id`,
		botRowTradingStrategyID, lastSentRoundDueAt).Scan(&botID).Error)
	require.NotZero(t, botID)

	require.NoError(t, database.Exec(
		`INSERT INTO "StrategyBotRunRecords" ("strategy_bot_id","run_number","ran_at","result")
		 VALUES (?,50,?,'buy')`, botID, lastSentRoundDueAt).Error)
	require.NoError(t, database.Exec(
		`INSERT INTO "PendingMessages"
		   ("strategy_bot_id","round_due_at","recipient_user_id","kind","signal","text","status",
		    "next_attempt_at","expires_at","created_at")
		 VALUES (?,?,1,'round','buy','【做多】','ready',now(),now() + interval '5 minutes',now()),
		        (?,NULL,1,'lifecycle','','【已啟動】','ready',now(),now() + interval '1 hour',now())`,
		botID, lastSentRoundDueAt, botID).Error)
	require.NoError(t, database.Exec(
		`INSERT INTO "ContractAutoOrders"
		   ("strategy_bot_id","round_due_at","run_number","owner_user_id","symbol","target_position",
		    "status","next_attempt_at","expires_at","created_at")
		 VALUES (?,?,50,1,'BTCUSDT','long','settled',now(),now(),now())`,
		botID, lastSentRoundDueAt).Error)

	return botID
}

// A bot running on live money keeps behaving identically: its one symbol becomes its one watched symbol, carrying everything it remembered.
func TestSchemaMigratorMovesEachBotsSymbolOntoItsWatchedSymbol(t *testing.T) {
	database := newStrategyBotTestDatabase(t)
	asTheShapeBeforeBotsWatchedSeveralSymbols(t, database)
	lastSentRoundDueAt := time.Date(2026, 10, 20, 6, 0, 0, 0, time.UTC)
	botID := aRunningContractBotHoldingAPosition(t, database, lastSentRoundDueAt)

	// Twice, because every replica's start runs it again.
	for range 2 {
		_, migrateError := persistence.NewSchemaMigrator(database).Migrate()
		require.NoError(t, migrateError)

		movedBot, findError := persistence.NewStrategyBotRepository(database).FindOne(t.Context(), botID)
		require.NoError(t, findError)

		assert.Equal(t, string(strategybot.StrategyBotRunning), movedBot.RunState)
		assert.True(t, movedBot.AutoOrderEnabled)
		require.Len(t, movedBot.WatchedSymbols, 1)
		watchedSymbol := movedBot.WatchedSymbols[0]
		assert.Equal(t, "BTCUSDT", watchedSymbol.Symbol)
		assert.Equal(t, "100", watchedSymbol.AllocationPercentage.String(), "a bot watching one symbol keeps using the whole capital")
		assert.Equal(t, string(position.SignalBuy), watchedSymbol.LastSentSignal)
		require.NotNil(t, watchedSymbol.LastSentRoundDueAt)
		assert.True(t, lastSentRoundDueAt.Equal(*watchedSymbol.LastSentRoundDueAt))
		assert.True(t, watchedSymbol.Conflicting)
		assert.Equal(t, "long", watchedSymbol.AutoOrderPositionDirection)
		assert.True(t, decimal.RequireFromString("0.01").Equal(watchedSymbol.AutoOrderPositionQuantity))
		assert.Equal(t, "gt-ao-5-sl", watchedSymbol.AutoOrderStopLossClientID)
		assert.Equal(t, "gt-ao-5-tp", watchedSymbol.AutoOrderTakeProfitClientID)

		runRecords, listError := persistence.NewStrategyBotRunRecordRepository(database).
			FindLatestByBot(t.Context(), botID, "BTCUSDT")
		require.NoError(t, listError)
		require.Len(t, runRecords, 1)
		assert.Equal(t, 50, runRecords[0].RunNumber)

		pendingMessages := []pendingmessage.PendingMessage{}
		require.NoError(t, database.Order("id ASC").Find(&pendingMessages).Error)
		require.Len(t, pendingMessages, 2)
		assert.Equal(t, "BTCUSDT", pendingMessages[0].Symbol, "the unsent round message speaks for the moved symbol")
		assert.Empty(t, pendingMessages[1].Symbol, "a message about the bot itself speaks for no symbol")
	}

	migrator := database.Migrator()
	for _, retiredColumn := range []string{
		"symbol", "last_sent_signal", "last_sent_round_due_at", "conflicting", "auto_order_position_direction",
		"auto_order_position_quantity", "auto_order_stop_loss_client_id", "auto_order_take_profit_client_id",
	} {
		assert.False(t, migrator.HasColumn(&strategybot.StrategyBot{}, retiredColumn), retiredColumn)
	}
	assert.False(t, migrator.HasIndex(&pendingmessage.PendingMessage{}, "idx_pending_messages_bot_round"))
	assert.False(t, migrator.HasIndex(&autoorder.ContractAutoOrder{}, "idx_contract_auto_orders_bot_round"))
}

// Once moved, several symbols of one bot can each speak and trade in the same round.
func TestSchemaMigratorLetsEverySymbolOfARoundQueueItsOwnMessageAndOrder(t *testing.T) {
	database := newStrategyBotTestDatabase(t)
	asTheShapeBeforeBotsWatchedSeveralSymbols(t, database)
	roundDueAt := time.Date(2026, 10, 20, 6, 5, 0, 0, time.UTC)
	botID := aRunningContractBotHoldingAPosition(t, database, roundDueAt.Add(-5*time.Minute))

	_, migrateError := persistence.NewSchemaMigrator(database).Migrate()
	require.NoError(t, migrateError)

	pendingMessageRepository := persistence.NewPendingMessageRepository(database)
	contractAutoOrderRepository := persistence.NewContractAutoOrderRepository(database)
	for _, symbol := range []string{"BTCUSDT", "ETHUSDT", "BTCUSDT"} {
		require.NoError(t, pendingMessageRepository.Enqueue(t.Context(), pendingmessage.PendingMessage{
			StrategyBotID: botID, Symbol: symbol, RoundDueAt: &roundDueAt, RecipientUserID: 1,
			Kind: string(pendingmessage.PendingMessageRound), Text: symbol, Status: string(pendingmessage.PendingMessageReady),
			NextAttemptAt: roundDueAt, ExpiresAt: roundDueAt.Add(5 * time.Minute), CreatedAt: roundDueAt,
		}))
		require.NoError(t, contractAutoOrderRepository.Enqueue(t.Context(), autoorder.ContractAutoOrder{
			StrategyBotID: botID, Symbol: symbol, RoundDueAt: roundDueAt, RunNumber: 51, OwnerUserID: 1,
			TargetPosition: "long", Status: string(autoorder.ContractAutoOrderReady),
			NextAttemptAt: roundDueAt, ExpiresAt: roundDueAt.Add(2 * time.Minute), CreatedAt: roundDueAt,
		}))
	}

	roundMessageCount := int64(0)
	require.NoError(t, database.Model(&pendingmessage.PendingMessage{}).
		Where(clause.Eq{Column: "round_due_at", Value: roundDueAt}).Count(&roundMessageCount).Error)
	assert.Equal(t, int64(2), roundMessageCount, "one message per symbol; a round booked twice still queues one")
	orderCount := int64(0)
	require.NoError(t, database.Model(&autoorder.ContractAutoOrder{}).
		Where(clause.Eq{Column: "round_due_at", Value: roundDueAt}).Count(&orderCount).Error)
	assert.Equal(t, int64(2), orderCount)
}

// A database last synced before auto orders existed has no position columns; its bots move over flat.
func TestSchemaMigratorMovesABotFromBeforeAutoOrdersExisted(t *testing.T) {
	database := newStrategyBotTestDatabase(t)
	asTheShapeBeforeBotsWatchedSeveralSymbols(t, database)
	for _, column := range []string{
		"auto_order_position_direction", "auto_order_position_quantity",
		"auto_order_stop_loss_client_id", "auto_order_take_profit_client_id",
	} {
		require.NoError(t, database.Exec(`ALTER TABLE "StrategyBots" DROP COLUMN "`+column+`"`).Error)
	}
	botID := uint(0)
	require.NoError(t, database.Raw(
		`INSERT INTO "StrategyBots"
		   ("owner_id","name","symbol","trading_strategy_id","trigger_interval_minutes","run_state","next_run_at",
		    "last_sent_signal","halt_reason","conflicting","created_at","updated_at")
		 VALUES (1,'舊機器人','ETHUSDT',?,5,'running',now(),'sell','',false,now(),now()) RETURNING id`,
		botRowTradingStrategyID).Scan(&botID).Error)

	_, migrateError := persistence.NewSchemaMigrator(database).Migrate()
	require.NoError(t, migrateError)

	movedBot, findError := persistence.NewStrategyBotRepository(database).FindOne(t.Context(), botID)
	require.NoError(t, findError)
	require.Len(t, movedBot.WatchedSymbols, 1)
	assert.Equal(t, "ETHUSDT", movedBot.WatchedSymbols[0].Symbol)
	assert.Equal(t, string(position.SignalSell), movedBot.WatchedSymbols[0].LastSentSignal)
	assert.Empty(t, movedBot.WatchedSymbols[0].AutoOrderPositionDirection)
}

func TestSchemaMigratorReplacesTheTradeJournalSingleColumnIndexesWithCompositeOnes(t *testing.T) {
	// The composite indexes lead with owner and deleted flag, so they serve every lookup the single-column ones did.
	testCases := []struct {
		name            string
		entity          any
		table           string
		compositeNames  []string
		retiredByColumn map[string]string
	}{
		{
			name:   "contract trades",
			entity: &tradejournal.ContractTradeRecord{},
			table:  tradejournal.ContractTradeRecord{}.TableName(),
			compositeNames: []string{
				"idx_contract_trade_records_owner_live_opened",
				"idx_contract_trade_records_owner_live_closed",
				"idx_contract_trade_records_owner_live_strategy",
			},
			retiredByColumn: map[string]string{
				"owner_id":   "idx_ContractTradeRecords_owner_id",
				"closed_at":  "idx_ContractTradeRecords_closed_at",
				"is_deleted": "idx_ContractTradeRecords_is_deleted",
			},
		},
		{
			name:   "spot trades",
			entity: &tradejournal.SpotTradeRecord{},
			table:  tradejournal.SpotTradeRecord{}.TableName(),
			compositeNames: []string{
				"idx_spot_trade_records_owner_live_opened",
				"idx_spot_trade_records_owner_live_closed",
				"idx_spot_trade_records_owner_live_strategy",
			},
			retiredByColumn: map[string]string{
				"owner_id":   "idx_SpotTradeRecords_owner_id",
				"closed_at":  "idx_SpotTradeRecords_closed_at",
				"is_deleted": "idx_SpotTradeRecords_is_deleted",
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			database := newTestDatabase(t)
			// A database synced before this change still carries the single-column indexes under GORM's default names.
			for column, indexName := range testCase.retiredByColumn {
				require.NoError(t, database.Exec("CREATE INDEX IF NOT EXISTS ? ON ? (?)",
					clause.Column{Name: indexName}, clause.Table{Name: testCase.table}, clause.Column{Name: column}).Error)
			}

			_, firstError := persistence.NewSchemaMigrator(database).Migrate()
			_, secondError := persistence.NewSchemaMigrator(database).Migrate()

			require.NoError(t, firstError)
			require.NoError(t, secondError)
			migrator := database.Migrator()
			for _, compositeName := range testCase.compositeNames {
				assert.True(t, migrator.HasIndex(testCase.entity, compositeName), "%s 應該要存在", compositeName)
			}
			for _, retiredName := range testCase.retiredByColumn {
				assert.False(t, migrator.HasIndex(testCase.entity, retiredName), "%s 應該已經被刪掉", retiredName)
			}
		})
	}
}
