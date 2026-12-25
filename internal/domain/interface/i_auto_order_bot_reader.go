package _interface

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
)

//go:generate go tool mockgen -source=i_auto_order_bot_reader.go -destination=mocks/mock_i_auto_order_bot_reader.go -package=mocks

// IAutoOrderBotReader reads the bot an auto order belongs to, together with what it holds on the order's symbol.
type IAutoOrderBotReader interface {
	// ReadAutoOrderBot fails for a bot that no longer exists.
	ReadAutoOrderBot(executionContext context.Context, strategyBotID uint, symbol string) (vo.AutoOrderBotVo, error)
}
