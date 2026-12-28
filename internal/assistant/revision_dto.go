package assistant

import (
	"encoding/json"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// AssistantPendingRevisionDto is a proposed rewrite as its owner reviews it.
type AssistantPendingRevisionDto struct {
	ID          uint   `json:"id"`
	SubjectKind string `json:"subjectKind"`
	SubjectID   uint   `json:"subjectId"`
	SubjectName string `json:"subjectName"`
	// Content is the whole rewrite as the assistant sent it, in the same shape its capability takes.
	Content    json.RawMessage `json:"content"`
	Status     string          `json:"status"`
	ProposedAt time.Time       `json:"proposedAt"`
	// SubjectUpdatedAt is kept off the response; it only decides whether the proposal went stale.
	SubjectUpdatedAt time.Time `json:"-"`
}

// AssistantPendingRevisionReportDto is what the assistant reads when its rewrite waits for the owner.
type AssistantPendingRevisionReportDto struct {
	PendingRevisionID uint   `json:"pendingRevisionId"`
	Status            string `json:"status"`
	Notice            string `json:"notice"`
}

// AssistantRevisionProposalDto is one rewrite the assistant wants to make, already checked under the rewrite rules.
type AssistantRevisionProposalDto struct {
	ViewerID       uint
	ConversationID uint
	TurnID         uint
	SubjectKind    string
	Target         strategyscript.RewriteTargetDto
	Content        string
}
