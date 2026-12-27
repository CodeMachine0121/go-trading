package postgres

import (
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// retiredTradingStrategyModeRow reads the contract trading mode a trading strategy held before the mode moved onto the bots following it.
type retiredTradingStrategyModeRow struct {
	ID                  uint
	ContractTradingMode string `gorm:"column:contract_trading_mode"`
}

func (retiredTradingStrategyModeRow) TableName() string {
	return tradingstrategy.TradingStrategy{}.TableName()
}

// tradingModeMove takes the trading direction off the trading strategies and gives it to the bots following them.
type tradingModeMove struct {
	database *gorm.DB
}

// run gives every contract bot not yet holding a trading direction the mode its trading strategy held, so it trades exactly as before; a blank or unreadable mode is long-short, as it always read.
// Bots already holding one are left alone, so running it again writes nothing.
// The strategies' column stays for this release: an instance of the previous release still running rounds during a rolling deploy reads it, and a dropped column would read as long-short and could open the wrong side with real money. Retire it once no such instance can be running.
func (modeMove tradingModeMove) run() error {
	if !modeMove.database.Migrator().HasColumn(&tradingstrategy.TradingStrategy{}, "contract_trading_mode") {
		return nil
	}

	return modeMove.database.Transaction(func(transaction *gorm.DB) error {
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
