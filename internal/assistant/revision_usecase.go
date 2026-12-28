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
	executionContext context.Context,
	origin AssistantQueryOriginVo,
	subjectKind AssistantRevisionSubjectKindVo,
	content string,
) (string, error) {
	applier, applierError := u.applierFor(string(subjectKind))
	if applierError != nil {
		return "", applierError
	}

	target, inspectError := applier.Inspect(executionContext, origin.ViewerID, content)
	if inspectError != nil {
		return "", inspectError
	}

	createdInConversation, existsError := u.createdSubjectRepository.Exists(
		executionContext, origin.ConversationID, string(subjectKind), target.ID)
	if existsError != nil {
		return "", existsError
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
		return applier.Apply(executionContext, origin.ViewerID, content)
	}

	savedRevision, saveError := u.pendingRevisionRepository.Save(
		executionContext, proposalDomain.ToEntity())
	if saveError != nil {
		return "", saveError
	}

	return renderedOutcome("pending revision", AssistantPendingRevisionReportDto{
		PendingRevisionID: savedRevision.ID,
		Status:            savedRevision.Status,
		Notice:            AssistantRevisionProposedNotice,
	})
}

func (u *AssistantRevisionUseCase) RecordCreatedSubject(
	executionContext context.Context,
	origin AssistantQueryOriginVo,
	subjectKind AssistantRevisionSubjectKindVo,
	subjectID uint,
) error {
	return u.createdSubjectRepository.Save(executionContext, AssistantCreatedSubject{
		ConversationID: origin.ConversationID,
		SubjectKind:    string(subjectKind),
		SubjectID:      subjectID,
		CreatedAt:      u.now().UTC(),
	})
}

// RecordCreation never fails the creation it follows: the thing is already stored, and reporting a failure would
// only make the assistant create it again. Forgetting it just means rewriting it later needs confirming.
func (u *AssistantRevisionUseCase) RecordCreation(
	executionContext context.Context,
	origin AssistantQueryOriginVo,
	subjectKind AssistantRevisionSubjectKindVo,
	subjectID uint,
) {
	if recordError := u.RecordCreatedSubject(
		executionContext, origin, subjectKind, subjectID); recordError != nil {
		log.Printf("remember %s %d created in conversation %d: %v",
			subjectKind, subjectID, origin.ConversationID, recordError)
	}
}

// Confirm claims the proposal before writing, so it is written at most once, and hands it back to
// pending when the ordinary rewrite refuses it, so the owner can deal with the reason and confirm again.
func (u *AssistantRevisionUseCase) Confirm(
	executionContext context.Context, viewerID uint, id uint,
) (AssistantPendingRevisionDto, error) {
	revisionDomain, findError := u.findActionable(executionContext, viewerID, id)
	if findError != nil {
		return AssistantPendingRevisionDto{}, findError
	}

	pendingRevision := revisionDomain.ToDto()
	content := string(pendingRevision.Content)

	applier, applierError := u.applierFor(pendingRevision.SubjectKind)
	if applierError != nil {
		return AssistantPendingRevisionDto{}, applierError
	}

	target, inspectError := applier.Inspect(executionContext, viewerID, content)
	if inspectError != nil {
		return AssistantPendingRevisionDto{}, inspectError
	}

	if staleError := revisionDomain.CheckUnchangedSince(target.UpdatedAt); staleError != nil {
		return AssistantPendingRevisionDto{}, staleError
	}

	confirmedRevision, claimError := u.transition(
		executionContext, pendingRevision, AssistantPendingRevisionPending, AssistantPendingRevisionConfirmed)
	if claimError != nil {
		return AssistantPendingRevisionDto{}, claimError
	}

	if _, applyError := applier.Apply(executionContext, viewerID, content); applyError != nil {
		// Detached from the request, since a press that timed out or was abandoned must still hand the revision back.
		_, reopenError := u.transition(
			context.WithoutCancel(executionContext), confirmedRevision,
			AssistantPendingRevisionConfirmed, AssistantPendingRevisionPending)

		return AssistantPendingRevisionDto{}, errors.Join(applyError, reopenError)
	}

	return confirmedRevision, nil
}

func (u *AssistantRevisionUseCase) Reject(
	executionContext context.Context, viewerID uint, id uint,
) (AssistantPendingRevisionDto, error) {
	revisionDomain, findError := u.findActionable(executionContext, viewerID, id)
	if findError != nil {
		return AssistantPendingRevisionDto{}, findError
	}

	return u.transition(
		executionContext, revisionDomain.ToDto(),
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
	executionContext context.Context, viewerID uint, id uint,
) (AssistantPendingRevisionDomain, error) {
	assistantPendingRevision, findError := u.pendingRevisionRepository.FindByID(
		executionContext, id)
	if findError != nil {
		return AssistantPendingRevisionDomain{}, findError
	}

	revisionDomain := assistantPendingRevision.ToDomain()

	return revisionDomain, revisionDomain.CheckActionableBy(viewerID)
}

// transition loses a race to a simultaneous press as "already handled", the same answer the press would get a moment later.
func (u *AssistantRevisionUseCase) transition(
	executionContext context.Context,
	revision AssistantPendingRevisionDto,
	from AssistantPendingRevisionStatusVo,
	to AssistantPendingRevisionStatusVo,
) (AssistantPendingRevisionDto, error) {
	transitioned, transitionError := u.pendingRevisionRepository.TransitionStatus(
		executionContext, revision.ID, string(from), string(to))
	if transitionError != nil {
		return AssistantPendingRevisionDto{}, transitionError
	}
	if !transitioned {
		return AssistantPendingRevisionDto{}, AssistantPendingRevisionResolved()
	}

	revision.Status = string(to)

	return revision, nil
}
