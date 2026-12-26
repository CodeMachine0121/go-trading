package pendingmessage

import "time"

// PendingMessage is one message a bot has to say, written in the same transaction as what caused it and sent afterwards by whichever replica takes it.
type PendingMessage struct {
	ID uint `gorm:"column:id;primaryKey"`
	// StrategyBotID, Symbol and RoundDueAt identify one watched symbol's round, so it can never queue two messages; messages that speak for no round leave RoundDueAt empty, and empties never collide.
	StrategyBotID uint `gorm:"column:strategy_bot_id;not null;uniqueIndex:idx_pending_messages_bot_symbol_round,priority:1"`
	// Symbol is empty on a bot's messages about itself as a whole.
	Symbol          string     `gorm:"column:symbol;size:64;not null;default:'';uniqueIndex:idx_pending_messages_bot_symbol_round,priority:2"`
	RoundDueAt      *time.Time `gorm:"column:round_due_at;type:timestamptz;uniqueIndex:idx_pending_messages_bot_symbol_round,priority:3"`
	RecipientUserID uint       `gorm:"column:recipient_user_id;not null;index:idx_pending_messages_unsettled,priority:2"`
	Kind            string     `gorm:"column:kind;size:16;not null"`
	// Signal is the round's sent signal, forgotten by the bot if this message is never delivered.
	Signal string `gorm:"column:signal;size:16;not null;default:''"`
	Text   string `gorm:"column:text;type:text;not null"`
	Status string `gorm:"column:status;size:16;not null;index:idx_pending_messages_unsettled,priority:1"`
	// AttemptCount counts failed attempts and sets how long the next wait is.
	AttemptCount  int       `gorm:"column:attempt_count;not null;default:0"`
	NextAttemptAt time.Time `gorm:"column:next_attempt_at;type:timestamptz;not null"`
	// ClaimedBy and ClaimedUntil say which replica is sending it; a claim past its time means that replica died mid-send and anyone may send it again.
	ClaimedBy     string     `gorm:"column:claimed_by;size:255;not null;default:''"`
	ClaimedUntil  *time.Time `gorm:"column:claimed_until;type:timestamptz"`
	ExpiresAt     time.Time  `gorm:"column:expires_at;type:timestamptz;not null"`
	SettledAt     *time.Time `gorm:"column:settled_at;type:timestamptz;index:idx_pending_messages_settled_at"`
	AbandonReason string     `gorm:"column:abandon_reason;size:32;not null;default:''"`
	CreatedAt     time.Time  `gorm:"column:created_at;type:timestamptz;not null"`
}

func (pendingMessage PendingMessage) TableName() string {
	return "PendingMessages"
}
