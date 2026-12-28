package assistant

// AssistantQueryRoundsDomain counts queries (not round trips, since one trip may request several) against an answer's
// limit; Record returns a new value.
type AssistantQueryRoundsDomain struct {
	limit int
	used  int
}

func NewAssistantQueryRoundsDomain(limit int) AssistantQueryRoundsDomain {
	return AssistantQueryRoundsDomain{limit: limit, used: 0}
}

func (a AssistantQueryRoundsDomain) Allows() bool {
	return a.used < a.limit
}

// ReachedLimit means the assistant must be told to answer now.
func (a AssistantQueryRoundsDomain) ReachedLimit() bool {
	return a.used >= a.limit
}

// Remaining lets callers allow a prefix of several requested lookups.
func (a AssistantQueryRoundsDomain) Remaining() int {
	remaining := a.limit - a.used
	if remaining < 0 {
		return 0
	}

	return remaining
}

func (a AssistantQueryRoundsDomain) Used() int {
	return a.used
}

func (a AssistantQueryRoundsDomain) Record(count int) AssistantQueryRoundsDomain {
	return AssistantQueryRoundsDomain{
		limit: a.limit,
		used:  a.used + count,
	}
}
