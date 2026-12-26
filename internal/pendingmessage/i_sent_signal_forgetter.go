package pendingmessage

import (
	"context"
	"time"
)

//go:generate go tool mockgen -source=i_sent_signal_forgetter.go -destination=i_sent_signal_forgetter_mock.go -package=pendingmessage -self_package=github.com/CodeMachine0121/go-trading/internal/pendingmessage -mock_names=ISentSignalForgetter=MockSentSignalForgetter

// ISentSignalForgetter takes back what a bot believes it has said when the message carrying it is given up.
type ISentSignalForgetter interface {
	// ForgetSentSignal clears the symbol's last sent signal only while it still comes from the round due at roundDueAt.
	ForgetSentSignal(executionContext context.Context, strategyBotID uint, symbol string, roundDueAt time.Time) error
}
