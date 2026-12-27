package assistant

import "time"

// ConversationDomain decides what the assistant remembers (only recent messages, to bound cost) versus what a person can read (everything), unfolding each stored exchange row into messages.
type ConversationDomain struct {
	conversation Conversation
}

// NewConversationDomain starts a conversation for its owner, with nothing asked in it and nothing stored yet.
func NewConversationDomain(ownerID uint) ConversationDomain {
	return ConversationDomain{conversation: Conversation{OwnerID: ownerID}}
}

// ID is zero until the conversation is stored.
func (conversationDomain ConversationDomain) ID() uint {
	return conversationDomain.conversation.ID
}

// StartedWith is what is stored of a new conversation: its owner, and its first exchange.
func (conversationDomain ConversationDomain) StartedWith(turn AssistantTurn) Conversation {
	return Conversation{
		OwnerID:      conversationDomain.conversation.OwnerID,
		LastActiveAt: turn.CreatedAt,
		Turns:        []AssistantTurn{turn},
	}
}

// RequireOwnership returns the same not-found error for non-owners so identifiers cannot be probed; a zero viewer owns nothing.
func (conversationDomain ConversationDomain) RequireOwnership(viewerID uint) error {
	if viewerID == 0 || conversationDomain.conversation.OwnerID != viewerID {
		return ConversationNotFound(conversationDomain.conversation.ID)
	}

	return nil
}

// HasAnswerInFlight reports whether an answer is still being written, which refuses a new question; failed exchanges do not block.
func (conversationDomain ConversationDomain) HasAnswerInFlight() bool {
	for _, turn := range conversationDomain.conversation.Turns {
		if NewAssistantTurnStatusVo(turn.Status) == AssistantTurnRunning {
			return true
		}
	}

	return false
}

// RecentMessages returns the last limit answered messages, earliest first, excluding tool lookups and unanswered exchanges so the assistant does not think it declined them.
func (conversationDomain ConversationDomain) RecentMessages(limit int) []AssistantMessageVo {
	answeredMessages := make([]conversationMessage, 0, len(conversationDomain.conversation.Turns)*2)
	for _, message := range conversationDomain.messages() {
		if message.Status != AssistantTurnAnswered {
			continue
		}

		answeredMessages = append(answeredMessages, message)
	}

	firstIncluded := 0
	if len(answeredMessages) > limit {
		firstIncluded = len(answeredMessages) - limit
	}

	recentMessages := make([]AssistantMessageVo, 0, len(answeredMessages)-firstIncluded)
	for _, message := range answeredMessages[firstIncluded:] {
		recentMessages = append(recentMessages, AssistantMessageVo{
			Role:    message.Role,
			Content: message.Content,
		})
	}

	return recentMessages
}

// ToDto includes running and failed exchanges with their status so a returning reader can tell "still going" from "broke" instead of re-asking.
func (conversationDomain ConversationDomain) ToDto() ConversationDto {
	messages := conversationDomain.messages()

	messageDtos := make([]ConversationMessageDto, 0, len(messages))
	for _, message := range messages {
		messageDtos = append(messageDtos, ConversationMessageDto{
			Role:                string(message.Role),
			Content:             message.Content,
			CreatedAt:           message.CreatedAt.UTC(),
			Status:              string(message.Status),
			FailureReason:       message.FailureReason,
			QueryCount:          message.QueryCount,
			StoppedAtQueryLimit: message.StoppedAtQueryLimit,
			Usage:               message.Usage,
			PendingRevisions:    message.PendingRevisions,
		})
	}

	return ConversationDto{
		ID:           conversationDomain.conversation.ID,
		LastActiveAt: conversationDomain.conversation.LastActiveAt.UTC(),
		Messages:     messageDtos,
	}
}

// ToSummaryDto includes the message count, which distinguishes unnamed conversations at a glance.
func (conversationDomain ConversationDomain) ToSummaryDto() ConversationSummaryDto {
	return ConversationSummaryDto{
		ID:           conversationDomain.conversation.ID,
		LastActiveAt: conversationDomain.conversation.LastActiveAt.UTC(),
		MessageCount: len(conversationDomain.messages()),
	}
}

// conversationMessage is one unfolded message, shared by every view so the assistant's memory and the readable record never diverge.
type conversationMessage struct {
	Role          AssistantMessageRole
	Content       string
	CreatedAt     time.Time
	Status        AssistantTurnStatusVo
	FailureReason string
	// QueryCount, StoppedAtQueryLimit and Usage are filled only on answers.
	QueryCount          int
	StoppedAtQueryLimit bool
	Usage               int
	// PendingRevisions ride on the last message of their exchange: the answer, or the question while there is none.
	PendingRevisions []AssistantPendingRevisionDto
}

// messages unfolds exchanges earliest first; an unanswered exchange yields only its question, carrying the status instead of a blank reply.
func (conversationDomain ConversationDomain) messages() []conversationMessage {
	messages := make([]conversationMessage, 0, len(conversationDomain.conversation.Turns)*2)
	for _, turn := range conversationDomain.conversation.Turns {
		status := NewAssistantTurnStatusVo(turn.Status)
		pendingRevisions := make([]AssistantPendingRevisionDto, 0, len(turn.PendingRevisions))
		for _, pendingRevision := range turn.PendingRevisions {
			pendingRevisions = append(pendingRevisions, pendingRevision.ToDto())
		}

		if status != AssistantTurnAnswered {
			messages = append(messages, conversationMessage{
				Role:             AssistantMessageRoleAsk,
				Content:          turn.Ask,
				CreatedAt:        turn.CreatedAt,
				Status:           status,
				FailureReason:    turn.FailureReason,
				PendingRevisions: pendingRevisions,
			})

			continue
		}

		messages = append(messages,
			conversationMessage{
				Role:      AssistantMessageRoleAsk,
				Content:   turn.Ask,
				CreatedAt: turn.CreatedAt,
				Status:    status,
			},
			conversationMessage{
				Role:                AssistantMessageRoleAnswer,
				Content:             turn.Answer,
				CreatedAt:           turn.CreatedAt,
				Status:              status,
				QueryCount:          turn.QueryCount,
				StoppedAtQueryLimit: turn.StoppedAtQueryLimit,
				Usage:               turn.Usage,
				PendingRevisions:    pendingRevisions,
			})
	}

	return messages
}
