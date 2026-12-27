package assistant

import "time"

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
