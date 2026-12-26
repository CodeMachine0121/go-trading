package assistant

import "github.com/CodeMachine0121/go-trading/internal/strategyscript"

// AssistantRevisionProposalDto is one rewrite the assistant wants to make, already checked under the rewrite rules.
type AssistantRevisionProposalDto struct {
	ViewerID       uint
	ConversationID uint
	TurnID         uint
	SubjectKind    string
	Target         strategyscript.RewriteTargetDto
	Content        string
}
