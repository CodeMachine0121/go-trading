package _interface

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
)

//go:generate go tool mockgen -source=i_strategy_bot_halter.go -destination=mocks/mock_i_strategy_bot_halter.go -package=mocks

// IStrategyBotHalter stops the bot whose queued message can never be delivered.
type IStrategyBotHalter interface {
	// HaltForRefusedMessage halts the bot wholly or not at all; a bot already stopped or gone is left as it is and is no failure.
	// A reason that halts no bot is refused and leaves the bot running.
	HaltForRefusedMessage(
		executionContext context.Context, strategyBotID uint, refusal vo.PendingMessageAbandonReasonVo, refusedAt time.Time,
	) error
}
