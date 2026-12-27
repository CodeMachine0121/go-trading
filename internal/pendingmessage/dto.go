package pendingmessage

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/position"
)

// RoundMessageDto is what one watched symbol's round has to say, and to whom.
type RoundMessageDto struct {
	StrategyBotID   uint
	RecipientUserID uint
	Symbol          string
	RoundDueAt      time.Time
	// Signal is what the round decided to tell; the bot forgets it when the message is given up.
	Signal position.SignalVo
	Text   string
	// TriggerInterval is the bot's own, which sets how long the message stays worth sending.
	TriggerInterval time.Duration
}

// LifecycleMessageDto is what a bot says about itself, and to whom.
type LifecycleMessageDto struct {
	StrategyBotID   uint
	RecipientUserID uint
	Text            string
}
