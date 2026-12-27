package postgres

import (
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/CodeMachine0121/go-trading/internal/assistant"
	"github.com/CodeMachine0121/go-trading/internal/autoorder"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradejournal"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// retiredColumn names a column removed from an entity, since AutoMigrate never drops columns.
type retiredColumn struct {
	entity any
	name   string
}

type retiredColumnList []retiredColumn

// retiredColumns are dropped after the sync; already-gone columns are skipped, so entries may stay indefinitely.
var retiredColumns = retiredColumnList{
	// Moved onto the calculation request.
	{entity: &strategyscript.StrategyScript{}, name: "aggregation_interval"},
	{entity: &strategyscript.StrategyScript{}, name: "candle_count"},
	// Spot-only-era leftovers superseded by contract strategy mode and contract bot leverage columns.
	{entity: &tradingstrategy.TradingStrategy{}, name: "trading_mode"},
	{entity: &strategybot.StrategyBot{}, name: "position_plan_leverage"},
}

// dropFrom is idempotent, skipping columns already gone.
func (columns retiredColumnList) dropFrom(database *gorm.DB) error {
	migrator := database.Migrator()

	for _, column := range columns {
		if !migrator.HasColumn(column.entity, column.name) {
			continue
		}

		if dropError := migrator.DropColumn(column.entity, column.name); dropError != nil {
			return fmt.Errorf("drop retired column %s: %w", column.name, dropError)
		}
	}

	return nil
}

// retiredIndex names a replaced index, since AutoMigrate never drops indexes and a leftover unique index would refuse valid writes.
type retiredIndex struct {
	entity any
	name   string
}

type retiredIndexList []retiredIndex

// retiredIndexes are dropped after the sync; dropping is idempotent.
var retiredIndexes = retiredIndexList{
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

// dropFrom is idempotent, skipping indexes already gone.
func (indexes retiredIndexList) dropFrom(database *gorm.DB) error {
	migrator := database.Migrator()

	for _, index := range indexes {
		if !migrator.HasIndex(index.entity, index.name) {
			continue
		}

		// Raw SQL because GORM's DropIndex emits an invalid schema-qualified name on this driver; the name is a constant passed through identifier quoting.
		dropped := database.Exec("DROP INDEX IF EXISTS ?", clause.Column{Name: index.name})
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

type retiredConstraintList []retiredConstraint

// retiredConstraints are dropped before the rules move and again after the sync; dropping is idempotent.
var retiredConstraints = retiredConstraintList{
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

// dropFrom is idempotent, skipping constraints already gone.
func (constraints retiredConstraintList) dropFrom(database *gorm.DB) error {
	migrator := database.Migrator()

	for _, constraint := range constraints {
		if !migrator.HasTable(constraint.entity) || !migrator.HasConstraint(constraint.entity, constraint.name) {
			continue
		}

		if dropError := migrator.DropConstraint(constraint.entity, constraint.name); dropError != nil {
			return fmt.Errorf("drop retired constraint %s: %w", constraint.name, dropError)
		}
	}

	return nil
}

// ownerlessTable is a table that gained a required owner column; rows predating it belong to nobody and are deleted.
type ownerlessTable struct {
	entity      any
	ownerColumn string
	description string
}

type ownerlessTableList []ownerlessTable

// ownerlessTables are emptied only while they still lack their owner column, so the condition fires once.
var ownerlessTables = ownerlessTableList{
	{entity: &strategyscript.StrategyScript{}, ownerColumn: "owner_id", description: "strategy scripts"},
	// Conversations can contain the asker's own algorithms, so an ownerless one must not survive.
	{entity: &assistant.Conversation{}, ownerColumn: "owner_id", description: "conversations"},
}

// clearIn deletes rows (cascading) from tables that still lack their owner column, a condition that is true exactly once; assigning an owner instead would be a guess.
func (tables ownerlessTableList) clearIn(database *gorm.DB) error {
	migrator := database.Migrator()

	for _, table := range tables {
		if !migrator.HasTable(table.entity) {
			continue
		}

		if migrator.HasColumn(table.entity, table.ownerColumn) {
			continue
		}

		if deleteError := database.
			Where("1 = 1").
			Delete(table.entity).Error; deleteError != nil {
			return fmt.Errorf("clear ownerless %s: %w", table.description, deleteError)
		}
	}

	return nil
}
