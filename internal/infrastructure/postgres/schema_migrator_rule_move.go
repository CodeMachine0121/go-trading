package postgres

import (
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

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

// The first two columns still hold bot IDs until the rows are moved and corrects them; renaming rather than adding avoids a leftover NOT NULL column that would fail every write.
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

// tradingStrategyRuleMove takes the rules off the bots that held them and gives each bot a trading strategy holding them instead. Its steps run in the order they are written, all before the sync.
type tradingStrategyRuleMove struct {
	database *gorm.DB
}

// renameTables renames tables, indexes and columns in place rather than copying rows, so there is no interruptible half-way state.
func (ruleMove tradingStrategyRuleMove) renameTables() error {
	migrator := ruleMove.database.Migrator()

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
		renamed := ruleMove.database.Exec("ALTER INDEX IF EXISTS ? RENAME TO ?",
			clause.Column{Name: index.oldName}, clause.Column{Name: index.newName})
		if renamed.Error != nil {
			return fmt.Errorf("rename moved rule index %s: %w", index.oldName, renamed.Error)
		}
	}

	return nil
}

// prepare creates the trading strategy table and the bot's reference column without the child foreign keys that cannot hold until the move has run.
func (ruleMove tradingStrategyRuleMove) prepare() error {
	// Only the table's own owner key is declared here; child-table keys come with the later sync.
	migrator := ruleMove.database.Migrator()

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
	return retiredConstraints.dropFrom(ruleMove.database)
}

// moveRows gives each unmigrated bot a same-named trading strategy with its rules, repointing child rows by their own IDs (gathered up front) because bot and strategy ID ranges overlap; already-migrated bots are skipped.
func (ruleMove tradingStrategyRuleMove) moveRows() error {
	if !ruleMove.database.Migrator().HasTable(&strategybot.StrategyBot{}) {
		return nil
	}

	return ruleMove.database.Transaction(func(transaction *gorm.DB) error {
		unmovedBots := []strategybot.StrategyBot{}
		// Select only three columns: the table was just altered, and a cached plan whose result type changed is refused.
		if findError := transaction.Model(&strategybot.StrategyBot{}).
			Select("id", "owner_id", "name").
			Where(clause.Eq{Column: "trading_strategy_id", Value: 0}).
			Order("id ASC").
			Find(&unmovedBots).Error; findError != nil {
			return fmt.Errorf("find bots without a trading strategy: %w", findError)
		}

		highestBotID := uint(0)
		if readError := transaction.Model(&strategybot.StrategyBot{}).
			Select("COALESCE(MAX(id), 0)").Scan(&highestBotID).Error; readError != nil {
			return fmt.Errorf("read the highest bot identifier: %w", readError)
		}

		// Push strategy IDs past every bot ID first, or a new strategy could collide with an unmoved bot's rows on the unique (trading_strategy_id, label), which the default label makes common. No bots means nothing to move, so no ID is burnt.
		if highestBotID > 0 {
			// Raw SQL because GORM cannot set a sequence; the value is bound.
			pushed := transaction.Exec(
				`SELECT setval(
			pg_get_serial_sequence('"TradingStrategies"', 'id'),
			GREATEST(?, (SELECT COALESCE(MAX(id), 0) FROM "TradingStrategies")),
			true)`, highestBotID)
			if pushed.Error != nil {
				return fmt.Errorf("push trading strategy identifiers past every bot: %w", pushed.Error)
			}
		}

		// Gather every bot's rows before creating any strategy, so later reads are not disturbed by earlier writes.
		signalSourceIDsByBot := map[uint][]uint{}
		conditionNodeIDsByBot := map[uint][]uint{}

		for _, bot := range unmovedBots {
			signalSourceIDs, readError := ruleMove.ruleRowIDsOf(
				transaction, &tradingstrategy.TradingStrategySignalSource{}, bot.ID)
			if readError != nil {
				return readError
			}

			conditionNodeIDs, readError := ruleMove.ruleRowIDsOf(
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

			if repointError := ruleMove.repointRuleRows(
				transaction, &tradingstrategy.TradingStrategySignalSource{},
				signalSourceIDsByBot[bot.ID], tradingStrategy.ID); repointError != nil {
				return repointError
			}

			if repointError := ruleMove.repointRuleRows(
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

// ruleRowIDsOf reads a bot's rule row IDs before any write.
func (ruleMove tradingStrategyRuleMove) ruleRowIDsOf(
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
func (ruleMove tradingStrategyRuleMove) repointRuleRows(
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
