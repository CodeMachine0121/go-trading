package assistant

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"
)

// AssistantRevisionUseCase turns the assistant's rewrites of what a person already has into proposals the person
// confirms, and carries a confirmed one out through the applier of its kind; each kind's rewrite rules stay with it.
type AssistantRevisionUseCase struct {
	pendingRevisionRepository IAssistantPendingRevisionRepository
	createdSubjectRepository  IAssistantCreatedSubjectRepository
	appliers                  []IAssistantRevisionApplier
	now                       func() time.Time
}

func NewAssistantRevisionUseCase(
	pendingRevisionRepository IAssistantPendingRevisionRepository,
	createdSubjectRepository IAssistantCreatedSubjectRepository,
	appliers []IAssistantRevisionApplier,
	now func() time.Time,
) *AssistantRevisionUseCase {
	return &AssistantRevisionUseCase{
		pendingRevisionRepository: pendingRevisionRepository,
		createdSubjectRepository:  createdSubjectRepository,
		appliers:                  appliers,
		now:                       now,
	}
}

// Revise checks the rewrite first, so one that could never be carried out is refused to the assistant rather than
// left for the owner; it then writes it now or leaves it pending, and returns what the assistant should read.
func (u *AssistantRevisionUseCase) Revise(
	ctx context.Context,
	origin AssistantQueryOriginVo,
	subjectKind AssistantRevisionSubjectKindVo,
	content string,
) (string, error) {
	applier, err := u.applierFor(string(subjectKind))
	if err != nil {
		return "", err
	}

	target, err := applier.Inspect(ctx, origin.ViewerID, content)
	if err != nil {
		return "", err
	}

	createdInConversation, err := u.createdSubjectRepository.Exists(
		ctx, origin.ConversationID, string(subjectKind), target.ID)
	if err != nil {
		return "", err
	}

	proposalDomain := NewAssistantRevisionProposalDomain(AssistantRevisionProposalDto{
		ViewerID:       origin.ViewerID,
		ConversationID: origin.ConversationID,
		TurnID:         origin.TurnID,
		SubjectKind:    string(subjectKind),
		Target:         target,
		Content:        content,
	}, createdInConversation, u.now())
	if proposalDomain.AppliesDirectly() {
		return applier.Apply(ctx, origin.ViewerID, content)
	}

	savedRevision, err := u.pendingRevisionRepository.Save(
		ctx, proposalDomain.ToEntity())
	if err != nil {
		return "", err
	}

	return renderedOutcome("pending revision", AssistantPendingRevisionReportDto{
		PendingRevisionID: savedRevision.ID,
		Status:            savedRevision.Status,
		Notice:            AssistantRevisionProposedNotice,
	})
}

func (u *AssistantRevisionUseCase) RecordCreatedSubject(
	ctx context.Context,
	origin AssistantQueryOriginVo,
	subjectKind AssistantRevisionSubjectKindVo,
	subjectID uint,
) error {
	return u.createdSubjectRepository.Save(ctx, AssistantCreatedSubject{
		ConversationID: origin.ConversationID,
		SubjectKind:    string(subjectKind),
		SubjectID:      subjectID,
		CreatedAt:      u.now().UTC(),
	})
}

// RecordCreation never fails the creation it follows: the thing is already stored, and reporting a failure would
// only make the assistant create it again. Forgetting it just means rewriting it later needs confirming.
func (u *AssistantRevisionUseCase) RecordCreation(
	ctx context.Context,
	origin AssistantQueryOriginVo,
	subjectKind AssistantRevisionSubjectKindVo,
	subjectID uint,
) {
	if err := u.RecordCreatedSubject(
		ctx, origin, subjectKind, subjectID); err != nil {
		log.Printf("remember %s %d created in conversation %d: %v",
			subjectKind, subjectID, origin.ConversationID, err)
	}
}

// Confirm claims the proposal before writing, so it is written at most once, and hands it back to
// pending when the ordinary rewrite refuses it, so the owner can deal with the reason and confirm again.
func (u *AssistantRevisionUseCase) Confirm(
	ctx context.Context, viewerID uint, id uint,
) (AssistantPendingRevisionDto, error) {
	revisionDomain, err := u.findActionable(ctx, viewerID, id)
	if err != nil {
		return AssistantPendingRevisionDto{}, err
	}

	pendingRevision := revisionDomain.ToDto()
	content := string(pendingRevision.Content)

	applier, err := u.applierFor(pendingRevision.SubjectKind)
	if err != nil {
		return AssistantPendingRevisionDto{}, err
	}

	target, err := applier.Inspect(ctx, viewerID, content)
	if err != nil {
		return AssistantPendingRevisionDto{}, err
	}

	if staleError := revisionDomain.CheckUnchangedSince(target.UpdatedAt); staleError != nil {
		return AssistantPendingRevisionDto{}, staleError
	}

	confirmedRevision, err := u.transition(
		ctx, pendingRevision, AssistantPendingRevisionPending, AssistantPendingRevisionConfirmed)
	if err != nil {
		return AssistantPendingRevisionDto{}, err
	}

	if _, applyError := applier.Apply(ctx, viewerID, content); applyError != nil {
		// Detached from the request, since a press that timed out or was abandoned must still hand the revision back.
		_, reopenError := u.transition(
			context.WithoutCancel(ctx), confirmedRevision,
			AssistantPendingRevisionConfirmed, AssistantPendingRevisionPending)

		return AssistantPendingRevisionDto{}, errors.Join(applyError, reopenError)
	}

	return confirmedRevision, nil
}

func (u *AssistantRevisionUseCase) Reject(
	ctx context.Context, viewerID uint, id uint,
) (AssistantPendingRevisionDto, error) {
	revisionDomain, err := u.findActionable(ctx, viewerID, id)
	if err != nil {
		return AssistantPendingRevisionDto{}, err
	}

	return u.transition(
		ctx, revisionDomain.ToDto(),
		AssistantPendingRevisionPending, AssistantPendingRevisionRejected)
}

func (u *AssistantRevisionUseCase) applierFor(
	subjectKind string,
) (IAssistantRevisionApplier, error) {
	for _, applier := range u.appliers {
		if string(applier.SubjectKind()) == subjectKind {
			return applier, nil
		}
	}

	return nil, fmt.Errorf("no assistant revision applier for %q", subjectKind)
}

func (u *AssistantRevisionUseCase) findActionable(
	ctx context.Context, viewerID uint, id uint,
) (AssistantPendingRevisionDomain, error) {
	assistantPendingRevision, err := u.pendingRevisionRepository.FindByID(
		ctx, id)
	if err != nil {
		return AssistantPendingRevisionDomain{}, err
	}

	revisionDomain := assistantPendingRevision.ToDomain()

	return revisionDomain, revisionDomain.CheckActionableBy(viewerID)
}

// transition loses a race to a simultaneous press as "already handled", the same answer the press would get a moment
// later.
func (u *AssistantRevisionUseCase) transition(
	ctx context.Context,
	revision AssistantPendingRevisionDto,
	from AssistantPendingRevisionStatusVo,
	to AssistantPendingRevisionStatusVo,
) (AssistantPendingRevisionDto, error) {
	transitioned, err := u.pendingRevisionRepository.TransitionStatus(
		ctx, revision.ID, string(from), string(to))
	if err != nil {
		return AssistantPendingRevisionDto{}, err
	}
	if !transitioned {
		return AssistantPendingRevisionDto{}, AssistantPendingRevisionResolved()
	}

	revision.Status = string(to)

	return revision, nil
}
