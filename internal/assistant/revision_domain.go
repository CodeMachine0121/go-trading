package assistant

import (
	"errors"
	"fmt"
	"time"
)

// AssistantPendingRevisionDomain holds the rules for acting on a proposal: only its owner may, only while pending,
// and only while its subject is still the version it was proposed against.
type AssistantPendingRevisionDomain struct {
	assistantPendingRevision AssistantPendingRevision
}

func NewAssistantPendingRevisionDomain(
	assistantPendingRevision AssistantPendingRevision,
) AssistantPendingRevisionDomain {
	return AssistantPendingRevisionDomain{assistantPendingRevision: assistantPendingRevision}
}

// RequireActionableBy checks ownership before state, so probing someone else's proposal reads as not found rather than handled.
func (assistantPendingRevisionDomain AssistantPendingRevisionDomain) RequireActionableBy(viewerID uint) error {
	if viewerID == 0 || assistantPendingRevisionDomain.assistantPendingRevision.OwnerID != viewerID {
		return AssistantPendingRevisionNotFound(assistantPendingRevisionDomain.assistantPendingRevision.ID)
	}

	if AssistantPendingRevisionStatusVo(assistantPendingRevisionDomain.assistantPendingRevision.Status) !=
		AssistantPendingRevisionPending {
		return AssistantPendingRevisionResolved()
	}

	return nil
}

// RequireUnchangedSince compares instants, not representations, since the store may hand back another location.
func (assistantPendingRevisionDomain AssistantPendingRevisionDomain) RequireUnchangedSince(
	subjectUpdatedAt time.Time,
) error {
	if !assistantPendingRevisionDomain.assistantPendingRevision.SubjectUpdatedAt.Equal(subjectUpdatedAt) {
		return AssistantPendingRevisionStale()
	}

	return nil
}

func (assistantPendingRevisionDomain AssistantPendingRevisionDomain) ToDto() AssistantPendingRevisionDto {
	return assistantPendingRevisionDomain.assistantPendingRevision.ToDto()
}

var ErrAssistantPendingRevisionNotFound = errors.New("assistant pending revision not found")

// ErrAssistantPendingRevisionResolved marks a proposal already confirmed or rejected.
var ErrAssistantPendingRevisionResolved = errors.New("assistant pending revision already resolved")

// ErrAssistantPendingRevisionStale marks a proposal made against a version of its subject that has since changed.
var ErrAssistantPendingRevisionStale = errors.New("assistant pending revision is stale")

// AssistantRevisionProposedNotice is what the assistant reads instead of the rewritten subject, so it cannot
// mistake a proposal for a change.
const AssistantRevisionProposedNotice = "已提出修改，等使用者確認，尚未生效。在使用者確認之前，它維持原本的內容；" +
	"請明白告訴使用者這一筆修改要他確認，不要說已經改好了。"

// AssistantPendingRevisionNotFound is also the answer for someone else's, so identifiers reveal no owners.
func AssistantPendingRevisionNotFound(id uint) error {
	return fmt.Errorf("%w: 找不到識別碼為 %d 的待確認修改", ErrAssistantPendingRevisionNotFound, id)
}

func AssistantPendingRevisionResolved() error {
	return fmt.Errorf("%w: 這筆修改已經處理過了", ErrAssistantPendingRevisionResolved)
}

func AssistantPendingRevisionStale() error {
	return fmt.Errorf("%w: 提出這筆修改之後，它已經被改過了，請請助手重新提出", ErrAssistantPendingRevisionStale)
}

// AssistantRevisionProposalDomain decides whether the assistant's rewrite is written now or left for the owner:
// only what the assistant created in this very conversation, and no bot uses, is written now. Anything else could
// be the owner's own work or feed a bot's signals, and an assistant misled by text it read must not change those.
type AssistantRevisionProposalDomain struct {
	proposal              AssistantRevisionProposalDto
	createdInConversation bool
	proposedAt            time.Time
}

func NewAssistantRevisionProposalDomain(
	proposal AssistantRevisionProposalDto, createdInConversation bool, proposedAt time.Time,
) AssistantRevisionProposalDomain {
	return AssistantRevisionProposalDomain{
		proposal:              proposal,
		createdInConversation: createdInConversation,
		proposedAt:            proposedAt,
	}
}

func (assistantRevisionProposalDomain AssistantRevisionProposalDomain) AppliesDirectly() bool {
	return assistantRevisionProposalDomain.createdInConversation &&
		assistantRevisionProposalDomain.proposal.Target.BotReferenceCount == 0
}

func (assistantRevisionProposalDomain AssistantRevisionProposalDomain) ToEntity() AssistantPendingRevision {
	proposal := assistantRevisionProposalDomain.proposal

	return AssistantPendingRevision{
		OwnerID:          proposal.ViewerID,
		ConversationID:   proposal.ConversationID,
		AssistantTurnID:  proposal.TurnID,
		SubjectKind:      proposal.SubjectKind,
		SubjectID:        proposal.Target.ID,
		SubjectName:      proposal.Target.Name,
		Content:          proposal.Content,
		SubjectUpdatedAt: proposal.Target.UpdatedAt.UTC(),
		Status:           string(AssistantPendingRevisionPending),
		ProposedAt:       assistantRevisionProposalDomain.proposedAt.UTC(),
	}
}
