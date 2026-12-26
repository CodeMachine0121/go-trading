package assistant

import "time"

// AssistantCreatedSubject remembers that the assistant created a strategy script or trading strategy in a
// conversation, since only those may be rewritten there without the owner's confirmation.
type AssistantCreatedSubject struct {
	ID             uint      `gorm:"column:id;primaryKey"`
	ConversationID uint      `gorm:"column:conversation_id;not null;uniqueIndex:idx_assistant_created_subjects_subject"`
	SubjectKind    string    `gorm:"column:subject_kind;size:32;not null;uniqueIndex:idx_assistant_created_subjects_subject"`
	SubjectID      uint      `gorm:"column:subject_id;not null;uniqueIndex:idx_assistant_created_subjects_subject"`
	CreatedAt      time.Time `gorm:"column:created_at;type:timestamptz;not null"`

	Conversation Conversation `gorm:"foreignKey:ConversationID;constraint:fk_AssistantCreatedSubjects_conversation,OnDelete:CASCADE"`
}

func (assistantCreatedSubject AssistantCreatedSubject) TableName() string {
	return "AssistantCreatedSubjects"
}
