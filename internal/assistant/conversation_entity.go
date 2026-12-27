package assistant

import "time"

// Conversation stores LastActiveAt rather than deriving it, since it is the list's only sort key.
type Conversation struct {
	ID uint `gorm:"column:id;primaryKey"`
	// OwnerID is not nullable because transcripts can contain the owner's private strategy scripts.
	OwnerID uint `gorm:"column:owner_id;not null;index:idx_conversations_owner"`
	// LastActiveAt has a descending index because it is the only order conversations are listed in.
	LastActiveAt time.Time `gorm:"column:last_active_at;type:timestamptz;not null;index:idx_conversations_last_active_at,sort:desc"`
	CreatedAt    time.Time `gorm:"column:created_at;type:timestamptz;not null"`
	// Turns have no repository of their own; they are only ever read, created and deleted
	// with their conversation.
	Turns []AssistantTurn `gorm:"foreignKey:ConversationID;constraint:fk_Conversations_turns,OnDelete:CASCADE"`
}

func (conversation Conversation) TableName() string {
	return "Conversations"
}

func (conversation Conversation) ToDomain() ConversationDomain {
	return ConversationDomain{conversation: conversation}
}

// AssistantTurn is written when the question is accepted, so the row itself is the
// in-progress work that a refresh can find and a restart can sweep up.
type AssistantTurn struct {
	ID             uint   `gorm:"column:id;primaryKey"`
	ConversationID uint   `gorm:"column:conversation_id;not null;index:idx_assistant_turns_conversation_id"`
	Ask            string `gorm:"column:ask;type:text;not null"`
	// Answer is empty until answered; Status says why.
	Answer string `gorm:"column:answer;type:text;not null"`
	// Status is running, answered or failed; rows predating it default to answered.
	Status string `gorm:"column:status;type:text;not null;default:answered;index:idx_assistant_turns_status"`
	// ReplicaName is the replica writing a running answer, so only that replica vanishing marks it interrupted.
	ReplicaName string `gorm:"column:replica_name;size:255;not null;default:''"`
	// FailureReason is not classified because every failure leaves the reader the same
	// remedy: ask again.
	FailureReason string `gorm:"column:failure_reason;type:text;not null;default:''"`
	// Usage is summed to settle the daily allowance and stays zero on failed or running exchanges.
	Usage int `gorm:"column:usage;not null"`
	// QueryCount is stored rather than counted so it survives pruning of the query records.
	QueryCount int `gorm:"column:query_count;not null"`
	// StoppedAtQueryLimit marks a half answer as cut short rather than poor.
	StoppedAtQueryLimit bool `gorm:"column:stopped_at_query_limit;not null"`
	// CreatedAt is indexed because the daily allowance sums usage over a time range.
	CreatedAt time.Time              `gorm:"column:created_at;type:timestamptz;not null;index:idx_assistant_turns_created_at"`
	Queries   []AssistantQueryRecord `gorm:"foreignKey:AssistantTurnID;constraint:fk_AssistantTurns_queries,OnDelete:CASCADE"`
	// PendingRevisions are written as they are proposed and only ever read with the conversation.
	PendingRevisions []AssistantPendingRevision `gorm:"foreignKey:AssistantTurnID;constraint:fk_AssistantTurns_pending_revisions,OnDelete:CASCADE"`
}

func (assistantTurn AssistantTurn) TableName() string {
	return "AssistantTurns"
}
