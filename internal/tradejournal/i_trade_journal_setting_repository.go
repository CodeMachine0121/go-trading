package tradejournal

import (
	"context"
	"time"
)

//go:generate go tool mockgen -source=i_trade_journal_setting_repository.go -destination=i_trade_journal_setting_repository_mock.go -package=tradejournal -self_package=github.com/CodeMachine0121/go-trading/internal/tradejournal -mock_names=ITradeJournalSettingRepository=MockTradeJournalSettingRepository

// ITradeJournalSettingRepository keys every method by user, since each person has at most one setting.
type ITradeJournalSettingRepository interface {
	FindOneByUser(
		executionContext context.Context, userID uint,
	) (TradeJournalSetting, bool, error)
	// SaveFeeRates writes only the rates, so it never undoes the default-tag marker.
	SaveFeeRates(
		executionContext context.Context, setting TradeJournalSetting,
	) (TradeJournalSetting, error)
	MarkDefaultMistakeTagsSeeded(executionContext context.Context, userID uint, seededAt time.Time) error
}
