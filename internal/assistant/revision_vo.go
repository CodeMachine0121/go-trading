package assistant

// AssistantPendingRevisionStatusVo is where a proposed rewrite stands; only a pending one can be confirmed or rejected.
type AssistantPendingRevisionStatusVo string

const (
	AssistantPendingRevisionPending   AssistantPendingRevisionStatusVo = "pending"
	AssistantPendingRevisionConfirmed AssistantPendingRevisionStatusVo = "confirmed"
	AssistantPendingRevisionRejected  AssistantPendingRevisionStatusVo = "rejected"
)

// AssistantRevisionSubjectKindVo is what kind of thing an assistant's rewrite is about.
type AssistantRevisionSubjectKindVo string

const (
	AssistantRevisionSubjectStrategyScript  AssistantRevisionSubjectKindVo = "strategyScript"
	AssistantRevisionSubjectTradingStrategy AssistantRevisionSubjectKindVo = "tradingStrategy"
)
