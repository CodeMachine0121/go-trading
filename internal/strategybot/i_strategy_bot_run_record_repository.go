package strategybot

import (
	"context"
)

//go:generate go tool mockgen -source=i_strategy_bot_run_record_repository.go -destination=i_strategy_bot_run_record_repository_mock.go -package=strategybot -self_package=github.com/CodeMachine0121/go-trading/internal/strategybot -mock_names=IStrategyBotRunRecordRepository=MockStrategyBotRunRecordRepository

// IStrategyBotRunRecordRepository has its own repository because run history is read independently of the bot.
type IStrategyBotRunRecordRepository interface {
	// Append numbers the record across all the bot's symbols, trims the record's symbol beyond its retention window in one operation, and returns the record's number.
	Append(executionContext context.Context, writeDto StrategyBotRunRecordWriteDto) (int, error)

	// FindLatestByBot returns newest first, only the given symbol's when one is given.
	FindLatestByBot(
		executionContext context.Context, strategyBotID uint, symbol string,
	) ([]StrategyBotRunRecord, error)

	// FindByJournalLinkIdentifier answers false for a blank identifier or a round no longer remembered.
	FindByJournalLinkIdentifier(
		executionContext context.Context, journalLinkIdentifier string,
	) (StrategyBotRunRecord, bool, error)
}
