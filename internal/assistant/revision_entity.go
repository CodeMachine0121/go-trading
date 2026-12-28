package assistant

import (
	"encoding/json"
	"time"
)

// AssistantPendingRevision is written the moment the assistant proposes a rewrite, not when its answer ends, so a
// proposal survives an answer that later fails.
type AssistantPendingRevision struct {
	ID uint `gorm:"column:id;primaryKey"`
	// OwnerID is the asker, copied so confirming needs no read of the conversation.
	OwnerID         uint   `gorm:"column:owner_id;not null;index:idx_assistant_pending_revisions_owner"`
	ConversationID  uint   `gorm:"column:conversation_id;not null"`
	AssistantTurnID uint   `gorm:"column:assistant_turn_id;not null;index:idx_assistant_pending_revisions_turn"`
	SubjectKind     string `gorm:"column:subject_kind;size:32;not null"`
	SubjectID       uint   `gorm:"column:subject_id;not null"`
	// SubjectName is the name when proposed, so the proposal still reads sensibly after a rename.
	SubjectName string `gorm:"column:subject_name;size:128;not null"`
	// Content is the assistant's arguments verbatim: what the owner reviews is exactly what would be written.
	Content string `gorm:"column:content;type:text;not null"`
	// SubjectUpdatedAt is when the subject was last changed as of the proposal; any later change voids it.
	SubjectUpdatedAt time.Time `gorm:"column:subject_updated_at;type:timestamptz;not null"`
	Status           string    `gorm:"column:status;size:16;not null"`
	ProposedAt       time.Time `gorm:"column:proposed_at;type:timestamptz;not null"`
}

func (a AssistantPendingRevision) TableName() string {
	return "AssistantPendingRevisions"
}

func (a AssistantPendingRevision) ToDomain() AssistantPendingRevisionDomain {
	return AssistantPendingRevisionDomain{assistantPendingRevision: a}
}

func (a AssistantPendingRevision) ToDto() AssistantPendingRevisionDto {
	return AssistantPendingRevisionDto{
		ID:               a.ID,
		SubjectKind:      a.SubjectKind,
		SubjectID:        a.SubjectID,
		SubjectName:      a.SubjectName,
		Content:          json.RawMessage(a.Content),
		Status:           a.Status,
		ProposedAt:       a.ProposedAt.UTC(),
		SubjectUpdatedAt: a.SubjectUpdatedAt.UTC(),
	}
}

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

func (a AssistantCreatedSubject) TableName() string {
	return "AssistantCreatedSubjects"
}
