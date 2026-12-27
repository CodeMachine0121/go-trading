package config

import "time"

// AssistantConfig ceilings reject zero or negatives and fall back to defaults, since a zero ceiling
// would make the assistant unusable.
type AssistantConfig struct {
	ApiKey string
	Model  string
	Effort string
	// BaseUrl empty means the provider's default; set it to route through a gateway or a test
	// stand-in.
	BaseUrl string
	// RecentMessageLimit bounds how many messages the assistant sees, keeping per-exchange cost
	// flat.
	RecentMessageLimit int
	// QueryLimit is high because one answer may iterate build-replay-adjust loops of about five
	// queries each.
	QueryLimit int
	// CandleLimit bounds per-query cost and is deliberately far below KCandleQueryMaxResults.
	CandleLimit int
	// DailyUsageAllowance is the hard daily cap that bounds the bill.
	DailyUsageAllowance int
	AnswerLengthLimit   int
	ResponseTimeout     time.Duration
}

func newAssistantConfig() AssistantConfig {
	return AssistantConfig{
		ApiKey: stringWithDefault("ANTHROPIC_API_KEY", ""),
		Model:  stringWithDefault("ASSISTANT_MODEL", "claude-opus-5"),
		// Low effort suits conversational questions, while the model stays the capable one
		// since wrong capability costs more round trips.
		Effort:              stringWithDefault("ASSISTANT_EFFORT", "low"),
		BaseUrl:             stringWithDefault("ASSISTANT_BASE_URL", ""),
		RecentMessageLimit:  positiveIntWithDefault("ASSISTANT_RECENT_MESSAGE_LIMIT", 20),
		QueryLimit:          positiveIntWithDefault("ASSISTANT_QUERY_LIMIT", 40),
		CandleLimit:         positiveIntWithDefault("ASSISTANT_CANDLE_LIMIT", 200),
		DailyUsageAllowance: positiveIntWithDefault("ASSISTANT_DAILY_USAGE_ALLOWANCE", 300000),
		AnswerLengthLimit:   positiveIntWithDefault("ASSISTANT_ANSWER_LENGTH_LIMIT", 2000),
		ResponseTimeout:     positiveDurationWithDefault("ASSISTANT_RESPONSE_TIMEOUT_SECONDS", 120, time.Second),
	}
}
