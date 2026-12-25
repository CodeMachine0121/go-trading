package _interface

import (
	"context"
	"time"
)

//go:generate go tool mockgen -source=i_sent_signal_forgetter.go -destination=mocks/mock_i_sent_signal_forgetter.go -package=mocks

// ISentSignalForgetter takes back what a bot believes it has said when the message carrying it is given up.
type ISentSignalForgetter interface {
	// ForgetSentSignal clears the symbol's last sent signal only while it still comes from the round due at roundDueAt.
	ForgetSentSignal(executionContext context.Context, strategyBotID uint, symbol string, roundDueAt time.Time) error
}
