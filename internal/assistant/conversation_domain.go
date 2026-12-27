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

// AssistantExchangeDomain tracks one in-progress exchange (context, lookups so far, remaining queries, cost) so its cost rules are testable without an assistant.
// Recording returns a new value rather than mutating, since the same value is queried several times between round trips.
type AssistantExchangeDomain struct {
	ask               string
	recentMessages    []AssistantMessageVo
	declarations      []AssistantQueryDeclarationVo
	rounds            []AssistantQueryRoundVo
	records           []AssistantQueryRecord
	queryRounds       AssistantQueryRoundsDomain
	usage             int
	answerLengthLimit int
}

func NewAssistantExchangeDomain(
	ask string,
	recentMessages []AssistantMessageVo,
	declarations []AssistantQueryDeclarationVo,
	queryLimit int,
	answerLengthLimit int,
) AssistantExchangeDomain {
	return AssistantExchangeDomain{
		ask:               ask,
		recentMessages:    recentMessages,
		declarations:      declarations,
		rounds:            make([]AssistantQueryRoundVo, 0),
		records:           make([]AssistantQueryRecord, 0),
		queryRounds:       NewAssistantQueryRoundsDomain(queryLimit),
		usage:             0,
		answerLengthLimit: answerLengthLimit,
	}
}

// Request builds the next round trip: recent messages with this question last, allowed queries, previous rounds and whether the query limit is reached.
func (assistantExchangeDomain AssistantExchangeDomain) Request() AssistantTurnRequestVo {
	messages := make([]AssistantMessageVo, 0, len(assistantExchangeDomain.recentMessages)+1)
	messages = append(messages, assistantExchangeDomain.recentMessages...)
	messages = append(messages, AssistantMessageVo{
		Role:    AssistantMessageRoleAsk,
		Content: assistantExchangeDomain.ask,
	})

	return AssistantTurnRequestVo{
		Messages:          messages,
		Declarations:      assistantExchangeDomain.declarations,
		Rounds:            assistantExchangeDomain.rounds,
		QueryLimitReached: assistantExchangeDomain.queryRounds.ReachedLimit(),
		AnswerLengthLimit: assistantExchangeDomain.answerLengthLimit,
	}
}

// AllowedCalls returns the first calls that fit the remaining allowance, since the assistant may request several at once.
func (assistantExchangeDomain AssistantExchangeDomain) AllowedCalls(
	calls []AssistantQueryCallVo,
) []AssistantQueryCallVo {
	remaining := assistantExchangeDomain.queryRounds.Remaining()
	if len(calls) <= remaining {
		return calls
	}

	return calls[:remaining]
}

// RecordUsage adds every round trip's cost, including lookup-only trips, so long exchanges cannot bypass the allowance.
func (assistantExchangeDomain AssistantExchangeDomain) RecordUsage(usage int) AssistantExchangeDomain {
	recorded := assistantExchangeDomain
	recorded.usage = assistantExchangeDomain.usage + usage

	return recorded
}

// RecordRound keeps the round whole (narration plus all lookups) because that is how it is replayed to the assistant; see AssistantQueryRoundVo.
func (assistantExchangeDomain AssistantExchangeDomain) RecordRound(
	narration string, exchanges []AssistantQueryExchangeVo,
) AssistantExchangeDomain {
	if len(exchanges) == 0 {
		return assistantExchangeDomain
	}

	recorded := assistantExchangeDomain
	recorded.queryRounds = assistantExchangeDomain.queryRounds.Record(len(exchanges))

	recorded.rounds = append(
		append(make([]AssistantQueryRoundVo, 0, len(assistantExchangeDomain.rounds)+1),
			assistantExchangeDomain.rounds...),
		AssistantQueryRoundVo{Narration: narration, Exchanges: exchanges})

	records := make([]AssistantQueryRecord, 0,
		len(assistantExchangeDomain.records)+len(exchanges))
	records = append(records, assistantExchangeDomain.records...)

	// Numbered on from the first lookup of the whole exchange, not afresh in every round.
	sequence := len(assistantExchangeDomain.records)
	for _, exchange := range exchanges {
		sequence++
		records = append(records, AssistantQueryRecord{
			Sequence:  sequence,
			QueryName: exchange.Call.Name,
			Arguments: exchange.Call.Arguments,
			Outcome:   exchange.Outcome,
			Rejected:  exchange.Rejected,
		})
	}

	recorded.records = records

	return recorded
}

// ToStartedTurn is stored before the assistant is asked, so the answer is visible while being written.
// It names the replica writing the answer, which is the only one that can finish it.
func (assistantExchangeDomain AssistantExchangeDomain) ToStartedTurn(
	at time.Time, replicaName string,
) AssistantTurn {
	return AssistantTurn{
		Ask:         assistantExchangeDomain.ask,
		Status:      string(AssistantTurnRunning),
		ReplicaName: replicaName,
		CreatedAt:   at.UTC(),
	}
}

// ToAnsweredTurn omits the question, which was fixed when the exchange began.
func (assistantExchangeDomain AssistantExchangeDomain) ToAnsweredTurn(
	turnID uint, answer string,
) AssistantTurn {
	return AssistantTurn{
		ID:                  turnID,
		Answer:              answer,
		Status:              string(AssistantTurnAnswered),
		Usage:               assistantExchangeDomain.usage,
		QueryCount:          assistantExchangeDomain.queryRounds.Used(),
		StoppedAtQueryLimit: assistantExchangeDomain.queryRounds.ReachedLimit(),
		Queries:             assistantExchangeDomain.records,
	}
}

// ToEndedTurn closes the exchange with the assistant's last words; saying nothing counts as no answer.
func (assistantExchangeDomain AssistantExchangeDomain) ToEndedTurn(turnID uint, answer string) AssistantTurn {
	if answer == "" {
		return assistantExchangeDomain.ToFailedTurn(turnID, AssistantAnsweredNothing().Error())
	}

	return assistantExchangeDomain.ToAnsweredTurn(turnID, answer)
}

// ToFailedTurn deliberately records zero usage so failed attempts never consume the person's daily allowance, and drops the lookups since there is no answer to explain.
func (assistantExchangeDomain AssistantExchangeDomain) ToFailedTurn(
	turnID uint, reason string,
) AssistantTurn {
	return AssistantTurn{
		ID:            turnID,
		Status:        string(AssistantTurnFailed),
		FailureReason: reason,
		QueryCount:    assistantExchangeDomain.queryRounds.Used(),
	}
}

// DailyUsageAllowanceDomain is the assistant's per-UTC-day usage ceiling; usage is passed in because the day it is summed over is named here.
type DailyUsageAllowanceDomain struct {
	allowance int
	now       time.Time
}

func NewDailyUsageAllowanceDomain(allowance int, now time.Time) DailyUsageAllowanceDomain {
	return DailyUsageAllowanceDomain{allowance: allowance, now: now.UTC()}
}

// StartOfDay is the UTC midnight usage is summed from.
func (dailyUsageAllowanceDomain DailyUsageAllowanceDomain) StartOfDay() time.Time {
	universalNow := dailyUsageAllowanceDomain.now

	return time.Date(
		universalNow.Year(), universalNow.Month(), universalNow.Day(),
		0, 0, 0, 0, time.UTC)
}

// ResetsAt is when the allowance comes back.
func (dailyUsageAllowanceDomain DailyUsageAllowanceDomain) ResetsAt() time.Time {
	return dailyUsageAllowanceDomain.StartOfDay().AddDate(0, 0, 1)
}

// Exhausted treats reaching the allowance exactly as spent.
func (dailyUsageAllowanceDomain DailyUsageAllowanceDomain) Exhausted(usageToday int) bool {
	return usageToday >= dailyUsageAllowanceDomain.allowance
}

func (dailyUsageAllowanceDomain DailyUsageAllowanceDomain) Allowance() int {
	return dailyUsageAllowanceDomain.allowance
}

// CheckRemaining refuses a question once the day's allowance is spent, naming when it comes back.
func (dailyUsageAllowanceDomain DailyUsageAllowanceDomain) CheckRemaining(usageToday int) error {
	if dailyUsageAllowanceDomain.Exhausted(usageToday) {
		return DailyUsageAllowanceExhausted(dailyUsageAllowanceDomain.Allowance(), dailyUsageAllowanceDomain.ResetsAt())
	}

	return nil
}
