package postgres

import (
	"fmt"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
)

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

// watchedSymbolMove takes the one symbol a bot used to watch off the bot and shares each bot's capital out over what it watches. Its steps run in the order they are written, after the sync.
type watchedSymbolMove struct {
	database *gorm.DB
}

// moveSymbols gives every bot still storing its one symbol on itself a watched symbol carrying everything it remembered (last sent signal, conflict, auto-order position and protective orders), hands its history and unsent round messages to that symbol, and drops the old columns.
// It is one transaction, so a failure leaves the old columns and data untouched for the next start; once the columns are gone it does nothing, and a watched symbol already there is never overwritten.
func (symbolMove watchedSymbolMove) moveSymbols() error {
	if !symbolMove.database.Migrator().HasColumn(&retiredStrategyBotSymbolRow{}, "symbol") {
		return nil
	}

	return symbolMove.database.Transaction(func(transaction *gorm.DB) error {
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

// allocateCapital gives every bot whose watched symbols' shares are not a valid allocation an equal split; before shares existed every symbol read as 100%, so this splits bots watching several symbols and leaves single-symbol bots and owners' own valid shares alone.
// Only rows whose share changes are written, so running it again writes nothing.
func (symbolMove watchedSymbolMove) allocateCapital() error {
	return symbolMove.database.Transaction(func(transaction *gorm.DB) error {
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
