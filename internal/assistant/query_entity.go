package assistant

// AssistantQueryRecord exists for auditing, since what the assistant looked at is
// deliberately not replayed into later exchanges.
type AssistantQueryRecord struct {
	ID              uint `gorm:"column:id;primaryKey"`
	AssistantTurnID uint `gorm:"column:assistant_turn_id;not null;index:idx_assistant_query_records_turn_id"`
	// Sequence counts from one and preserves the order of the reasoning chain.
	Sequence  int    `gorm:"column:sequence;not null"`
	QueryName string `gorm:"column:query_name;size:64;not null"`
	Arguments string `gorm:"column:arguments;type:text;not null"`
	// Outcome is the result or refusal reason handed back to the assistant.
	Outcome string `gorm:"column:outcome;type:text;not null"`
	// Rejected distinguishes a refusal from a result, which the outcome text alone cannot be
	// trusted to do.
	Rejected bool `gorm:"column:rejected;not null"`
}

func (assistantQueryRecord AssistantQueryRecord) TableName() string {
	return "AssistantQueryRecords"
}
