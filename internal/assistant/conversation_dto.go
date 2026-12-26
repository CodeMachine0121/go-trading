package assistant

import "time"

// ConversationDto holds every message, earliest first, even though only the most recent few
// are sent to the assistant.
type ConversationDto struct {
	ID           uint                     `json:"id"`
	LastActiveAt time.Time                `json:"lastActiveAt"`
	Messages     []ConversationMessageDto `json:"messages"`
}

type ConversationSummaryDto struct {
	ID           uint      `json:"id"`
	LastActiveAt time.Time `json:"lastActiveAt"`
	MessageCount int       `json:"messageCount"`
}

type ConversationMessageDto struct {
	Role      string    `json:"role"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"createdAt"`
	// Status is running, answered or failed; a running question is the last message and has
	// no reply yet.
	Status        string `json:"status"`
	FailureReason string `json:"failureReason,omitempty"`
	// QueryCount and StoppedAtQueryLimit appear only on answers and are persisted so a
	// reader can tell an answer that ran out of queries from a poor one.
	QueryCount          int  `json:"queryCount,omitempty"`
	StoppedAtQueryLimit bool `json:"stoppedAtQueryLimit,omitempty"`
	Usage               int  `json:"usage,omitempty"`
	// PendingRevisions are the rewrites proposed during this exchange, on its last message only.
	PendingRevisions []AssistantPendingRevisionDto `json:"pendingRevisions,omitempty"`
}

// AssistantAnswerStartedDto is the immediate reply to a question: the identifiers to watch
// for the answer, not the answer itself.
type AssistantAnswerStartedDto struct {
	ConversationID uint `json:"conversationId"`
	TurnID         uint `json:"turnId"`
	// Status is always running at this point.
	Status string `json:"status"`
}
