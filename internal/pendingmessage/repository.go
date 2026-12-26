package pendingmessage

import (
	"context"
	"time"
)

//go:generate go tool mockgen -source=repository.go -destination=repository_mock.go -package=pendingmessage -self_package=github.com/CodeMachine0121/go-trading/internal/pendingmessage -mock_names=IPendingMessageRepository=MockPendingMessageRepository,IStrategyBotHalter=MockStrategyBotHalter,ISentSignalForgetter=MockSentSignalForgetter

// IPendingMessageRepository holds messages waiting to be sent; every write after Enqueue is guarded by who holds the message, so two replicas can never both settle one.
type IPendingMessageRepository interface {
	// Enqueue takes part in a surrounding transaction; a second message for the same watched symbol's round is silently dropped.
	Enqueue(executionContext context.Context, pendingMessage PendingMessage) error

	// FindDispatchCandidates returns, oldest first and at most limit, each person's oldest unsettled message plus every unsettled one already expired at moment.
	// Reading only these keeps a person with a long backlog from crowding everyone else out of a look at the queue.
	FindDispatchCandidates(
		executionContext context.Context, moment time.Time, limit int,
	) ([]PendingMessage, error)

	// Claim takes the message for claimant when it is ready and due at moment, or its sender's claim ran out by moment; false means another replica has it.
	Claim(
		executionContext context.Context, id uint, claimant string, moment time.Time, claimedUntil time.Time,
	) (bool, error)

	MarkSent(executionContext context.Context, id uint, claimant string, settledAt time.Time) error

	// Reschedule hands the message back to wait until nextAttemptAt, having failed attemptCount times.
	Reschedule(
		executionContext context.Context, id uint, claimant string, attemptCount int, nextAttemptAt time.Time,
	) error

	Abandon(
		executionContext context.Context, id uint, claimant string, reason PendingMessageAbandonReasonVo,
		settledAt time.Time,
	) error

	// DeleteSettledBefore drops sent and abandoned messages settled before cutoff.
	DeleteSettledBefore(executionContext context.Context, cutoff time.Time) error
}

// IStrategyBotHalter stops the bot whose queued message can never be delivered.
type IStrategyBotHalter interface {
	// HaltForRefusedMessage halts the bot wholly or not at all; a bot already stopped or gone is left as it is and is no failure.
	// A reason that halts no bot is refused and leaves the bot running.
	HaltForRefusedMessage(
		executionContext context.Context, strategyBotID uint, refusal PendingMessageAbandonReasonVo, refusedAt time.Time,
	) error
}

// ISentSignalForgetter takes back what a bot believes it has said when the message carrying it is given up.
type ISentSignalForgetter interface {
	// ForgetSentSignal clears the symbol's last sent signal only while it still comes from the round due at roundDueAt.
	ForgetSentSignal(executionContext context.Context, strategyBotID uint, symbol string, roundDueAt time.Time) error
}
