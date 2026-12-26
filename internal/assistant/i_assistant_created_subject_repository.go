package assistant

import (
	"context"
)

//go:generate go tool mockgen -source=i_assistant_created_subject_repository.go -destination=i_assistant_created_subject_repository_mock.go -package=assistant -self_package=github.com/CodeMachine0121/go-trading/internal/assistant -mock_names=IAssistantCreatedSubjectRepository=MockAssistantCreatedSubjectRepository

// IAssistantCreatedSubjectRepository remembers what the assistant created in which conversation.
type IAssistantCreatedSubjectRepository interface {
	// Save ignores a subject already remembered for the conversation.
	Save(executionContext context.Context, assistantCreatedSubject AssistantCreatedSubject) error
	Exists(executionContext context.Context, conversationID uint, subjectKind string, subjectID uint) (bool, error)
}
