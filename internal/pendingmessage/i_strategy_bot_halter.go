package pendingmessage

import (
	"context"
	"time"
)

//go:generate go tool mockgen -source=i_strategy_bot_halter.go -destination=i_strategy_bot_halter_mock.go -package=pendingmessage -self_package=github.com/CodeMachine0121/go-trading/internal/pendingmessage -mock_names=IStrategyBotHalter=MockStrategyBotHalter

// IStrategyBotHalter stops the bot whose queued message can never be delivered.
type IStrategyBotHalter interface {
	// HaltForRefusedMessage halts the bot wholly or not at all; a bot already stopped or gone is left as it is and is no failure.
	// A reason that halts no bot is refused and leaves the bot running.
	HaltForRefusedMessage(
		executionContext context.Context, strategyBotID uint, refusal PendingMessageAbandonReasonVo, refusedAt time.Time,
	) error
}
