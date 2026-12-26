package autoorder

import (
	"context"
)

//go:generate go tool mockgen -source=i_auto_order_bot_reader.go -destination=i_auto_order_bot_reader_mock.go -package=autoorder -self_package=github.com/CodeMachine0121/go-trading/internal/autoorder -mock_names=IAutoOrderBotReader=MockAutoOrderBotReader

// IAutoOrderBotReader reads the bot an auto order belongs to, together with what it holds on the order's symbol.
type IAutoOrderBotReader interface {
	// ReadAutoOrderBot fails for a bot that no longer exists.
	ReadAutoOrderBot(executionContext context.Context, strategyBotID uint, symbol string) (AutoOrderBotVo, error)
}
