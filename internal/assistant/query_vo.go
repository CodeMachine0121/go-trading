package assistant

// AssistantQueryCallVo is the assistant requesting one capability; CallID is echoed back so parallel requests can be
// matched to results.
type AssistantQueryCallVo struct {
	CallID    string
	Name      string
	Arguments string
}

// AssistantQueryDeclarationVo describes one capability; ArgumentSchema stays raw text because the domain only passes it
// through.
type AssistantQueryDeclarationVo struct {
	Name           string
	Description    string
	ArgumentSchema string
}

// AssistantQueryExchangeVo is one request/result pair, resent on every round of the current exchange and dropped once
// it ends.
type AssistantQueryExchangeVo struct {
	Call     AssistantQueryCallVo
	Outcome  string
	Rejected bool
}

// AssistantQueryOriginVo says where a lookup was asked from, so capabilities act as the asker and can tie
// what they create or propose to the conversation and answer it came out of.
type AssistantQueryOriginVo struct {
	ViewerID       uint
	ConversationID uint
	TurnID         uint
}

// AssistantQueryRoundVo is one lookup round kept whole: its narration must come back with its lookups or the assistant
// loses its train of thought, and parallel lookups must return as one reply.
type AssistantQueryRoundVo struct {
	// Narration is what the assistant said alongside the requests; it is not the answer.
	Narration string
	Exchanges []AssistantQueryExchangeVo
}

// AssistantReplyVo is either an answer or a request for capabilities; usage is reported either way.
type AssistantReplyVo struct {
	Answer     string
	QueryCalls []AssistantQueryCallVo
	Usage      int
}

// AssistantTurnRequestVo is everything the assistant sees in one round trip, which bounds its cost.
type AssistantTurnRequestVo struct {
	// Messages are the recent messages, earliest first, with the current question last.
	Messages []AssistantMessageVo
	// Declarations are the only capabilities the assistant can reach.
	Declarations []AssistantQueryDeclarationVo
	// Rounds are this exchange's earlier lookup rounds, in order.
	Rounds []AssistantQueryRoundVo
	// QueryLimitReached asks the assistant to answer with what it already has.
	QueryLimitReached bool
	AnswerLengthLimit int
}
