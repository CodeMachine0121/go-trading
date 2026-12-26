package assistant

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

//go:generate go tool mockgen -source=repository.go -destination=repository_mock.go -package=assistant -self_package=github.com/CodeMachine0121/go-trading/internal/assistant -mock_names=IAssistantCreatedSubjectRepository=MockAssistantCreatedSubjectRepository,IAssistantPendingRevisionRepository=MockAssistantPendingRevisionRepository,IAssistantProxy=MockAssistantProxy,IAssistantQuery=MockAssistantQuery,IAssistantRevisionApplier=MockAssistantRevisionApplier,IConversationRepository=MockConversationRepository

// IAssistantCreatedSubjectRepository remembers what the assistant created in which conversation.
type IAssistantCreatedSubjectRepository interface {
	// Save ignores a subject already remembered for the conversation.
	Save(executionContext context.Context, assistantCreatedSubject AssistantCreatedSubject) error
	Exists(executionContext context.Context, conversationID uint, subjectKind string, subjectID uint) (bool, error)
}

// IAssistantPendingRevisionRepository stores proposals as they are made; conversations read them back with their turns.
type IAssistantPendingRevisionRepository interface {
	Save(
		executionContext context.Context, assistantPendingRevision AssistantPendingRevision,
	) (AssistantPendingRevision, error)
	// FindOne maps storage not-found to ErrAssistantPendingRevisionNotFound.
	FindOne(executionContext context.Context, id uint) (AssistantPendingRevision, error)
	// TransitionStatus moves the proposal only if it is still in the from status, and reports whether it did,
	// so two presses at once can never both act.
	TransitionStatus(executionContext context.Context, id uint, from string, to string) (bool, error)
}

// IAssistantProxy makes one stateless round trip to the assistant; the tool loop and budgets stay in the domain so they are testable without a real assistant.
type IAssistantProxy interface {
	// Reply answers or asks for capabilities to run first; unreachable, timed-out or empty replies are errors.
	Reply(executionContext context.Context, request AssistantTurnRequestVo) (AssistantReplyVo, error)
}

// IAssistantQuery is one capability the assistant is given; it can do nothing without an implementation, and a refusal from the underlying use case is returned to the assistant as a reason rather than a failure.
type IAssistantQuery interface {
	// Name must be unique among the capabilities offered.
	Name() string
	Description() string
	// ArgumentSchema is schema text handed to the assistant untouched, so the domain keeps it as an opaque string.
	ArgumentSchema() string
	// Run returns what the assistant should read; an error is a refusal reason the assistant may act on, not the end of the answer.
	// The origin is an explicit parameter so forgetting the asker is a compile error; market-only capabilities ignore it.
	Run(executionContext context.Context, origin AssistantQueryOriginVo, arguments string) (string, error)
}

// IAssistantRevisionApplier is one kind of thing the assistant can rewrite; offering it another kind means adding an
// applier, not changing how proposals are made, confirmed or rejected.
type IAssistantRevisionApplier interface {
	SubjectKind() AssistantRevisionSubjectKindVo
	// Inspect checks the content under the ordinary rewrite rules as the viewer, writing nothing, and returns the
	// subject as it stands now.
	Inspect(executionContext context.Context, viewerID uint, content string) (strategyscript.RewriteTargetDto, error)
	// Apply performs the ordinary rewrite and returns what the assistant should read of the result.
	Apply(executionContext context.Context, viewerID uint, content string) (string, error)
}

// IConversationRepository writes an exchange twice (on acceptance and on completion) so in-progress answers are visible and restart-sweepable.
type IConversationRepository interface {
	Save(executionContext context.Context, conversation Conversation) (Conversation, error)
	// AppendTurn returns the stored exchange itself (not the conversation) so concurrent questions each get their own row; ErrConversationNotFound if absent.
	AppendTurn(
		executionContext context.Context, conversationId uint, turn AssistantTurn,
	) (AssistantTurn, error)
	// FindOne returns exchanges earliest first, or ErrConversationNotFound.
	FindOne(executionContext context.Context, id uint) (Conversation, error)
	// FindAllOwnedBy filters by owner in the query itself, most recently active first.
	FindAllOwnedBy(executionContext context.Context, ownerID uint) ([]Conversation, error)
	// CompleteTurn writes only the ending fields (answer, cost, lookups, failure), never the question; ErrConversationNotFound means the conversation was deleted mid-answer.
	CompleteTurn(executionContext context.Context, turn AssistantTurn) error
	// FailRunningTurnsOutside fails running turns whose replica is not among liveReplicaNames: in-flight answers live only in that replica's memory and die with it.
	FailRunningTurnsOutside(
		executionContext context.Context, liveReplicaNames []string, reason string,
	) (int, error)
	// SumUsageBetween sums [from, to); failed exchanges record no usage.
	SumUsageBetween(executionContext context.Context, from time.Time, to time.Time) (int, error)
}
