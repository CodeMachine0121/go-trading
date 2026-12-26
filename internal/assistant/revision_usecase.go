package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"
)

// AssistantRevisionService turns the assistant's rewrites of what a person already has into proposals the person
// confirms, and carries a confirmed one out through the applier of its kind; each kind's rewrite rules stay with it.
type AssistantRevisionService struct {
	pendingRevisionRepository IAssistantPendingRevisionRepository
	createdSubjectRepository  IAssistantCreatedSubjectRepository
	appliers                  []IAssistantRevisionApplier
	now                       func() time.Time
}

func NewAssistantRevisionService(
	pendingRevisionRepository IAssistantPendingRevisionRepository,
	createdSubjectRepository IAssistantCreatedSubjectRepository,
	appliers []IAssistantRevisionApplier,
	now func() time.Time,
) *AssistantRevisionService {
	return &AssistantRevisionService{
		pendingRevisionRepository: pendingRevisionRepository,
		createdSubjectRepository:  createdSubjectRepository,
		appliers:                  appliers,
		now:                       now,
	}
}

// Revise checks the rewrite first, so one that could never be carried out is refused to the assistant rather than
// left for the owner; it then writes it now or leaves it pending, and returns what the assistant should read.
func (assistantRevisionService *AssistantRevisionService) Revise(
	executionContext context.Context,
	origin AssistantQueryOriginVo,
	subjectKind AssistantRevisionSubjectKindVo,
	content string,
) (string, error) {
	applier, applierError := assistantRevisionService.applierFor(string(subjectKind))
	if applierError != nil {
		return "", applierError
	}

	target, inspectError := applier.Inspect(executionContext, origin.ViewerID, content)
	if inspectError != nil {
		return "", inspectError
	}

	createdInConversation, existsError := assistantRevisionService.createdSubjectRepository.Exists(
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
	}, createdInConversation, assistantRevisionService.now())
	if proposalDomain.AppliesDirectly() {
		return applier.Apply(executionContext, origin.ViewerID, content)
	}

	savedRevision, saveError := assistantRevisionService.pendingRevisionRepository.Save(
		executionContext, proposalDomain.ToEntity())
	if saveError != nil {
		return "", saveError
	}

	payload, marshalError := json.Marshal(AssistantPendingRevisionReportDto{
		PendingRevisionID: savedRevision.ID,
		Status:            savedRevision.Status,
		Notice:            AssistantRevisionProposedNotice,
	})
	if marshalError != nil {
		return "", fmt.Errorf("render pending revision: %w", marshalError)
	}

	return string(payload), nil
}

func (assistantRevisionService *AssistantRevisionService) RecordCreatedSubject(
	executionContext context.Context,
	origin AssistantQueryOriginVo,
	subjectKind AssistantRevisionSubjectKindVo,
	subjectID uint,
) error {
	return assistantRevisionService.createdSubjectRepository.Save(executionContext, AssistantCreatedSubject{
		ConversationID: origin.ConversationID,
		SubjectKind:    string(subjectKind),
		SubjectID:      subjectID,
		CreatedAt:      assistantRevisionService.now().UTC(),
	})
}

// ConfirmPendingRevision claims the proposal before writing, so it is written at most once, and hands it back to
// pending when the ordinary rewrite refuses it, so the owner can deal with the reason and confirm again.
func (assistantRevisionService *AssistantRevisionService) ConfirmPendingRevision(
	executionContext context.Context, viewerID uint, id uint,
) (AssistantPendingRevisionDto, error) {
	revisionDomain, findError := assistantRevisionService.findActionable(executionContext, viewerID, id)
	if findError != nil {
		return AssistantPendingRevisionDto{}, findError
	}

	pendingRevision := revisionDomain.ToDto()
	content := string(pendingRevision.Content)

	applier, applierError := assistantRevisionService.applierFor(pendingRevision.SubjectKind)
	if applierError != nil {
		return AssistantPendingRevisionDto{}, applierError
	}

	target, inspectError := applier.Inspect(executionContext, viewerID, content)
	if inspectError != nil {
		return AssistantPendingRevisionDto{}, inspectError
	}

	if staleError := revisionDomain.RequireUnchangedSince(target.UpdatedAt); staleError != nil {
		return AssistantPendingRevisionDto{}, staleError
	}

	confirmedRevision, claimError := assistantRevisionService.transition(
		executionContext, pendingRevision, AssistantPendingRevisionPending, AssistantPendingRevisionConfirmed)
	if claimError != nil {
		return AssistantPendingRevisionDto{}, claimError
	}

	if _, applyError := applier.Apply(executionContext, viewerID, content); applyError != nil {
		// Detached from the request, since a press that timed out or was abandoned must still hand the revision back.
		_, reopenError := assistantRevisionService.transition(
			context.WithoutCancel(executionContext), confirmedRevision,
			AssistantPendingRevisionConfirmed, AssistantPendingRevisionPending)

		return AssistantPendingRevisionDto{}, errors.Join(applyError, reopenError)
	}

	return confirmedRevision, nil
}

func (assistantRevisionService *AssistantRevisionService) RejectPendingRevision(
	executionContext context.Context, viewerID uint, id uint,
) (AssistantPendingRevisionDto, error) {
	revisionDomain, findError := assistantRevisionService.findActionable(executionContext, viewerID, id)
	if findError != nil {
		return AssistantPendingRevisionDto{}, findError
	}

	return assistantRevisionService.transition(
		executionContext, revisionDomain.ToDto(),
		AssistantPendingRevisionPending, AssistantPendingRevisionRejected)
}

func (assistantRevisionService *AssistantRevisionService) applierFor(
	subjectKind string,
) (IAssistantRevisionApplier, error) {
	for _, applier := range assistantRevisionService.appliers {
		if string(applier.SubjectKind()) == subjectKind {
			return applier, nil
		}
	}

	return nil, fmt.Errorf("no assistant revision applier for %q", subjectKind)
}

func (assistantRevisionService *AssistantRevisionService) findActionable(
	executionContext context.Context, viewerID uint, id uint,
) (AssistantPendingRevisionDomain, error) {
	assistantPendingRevision, findError := assistantRevisionService.pendingRevisionRepository.FindOne(
		executionContext, id)
	if findError != nil {
		return AssistantPendingRevisionDomain{}, findError
	}

	revisionDomain := NewAssistantPendingRevisionDomain(assistantPendingRevision)

	return revisionDomain, revisionDomain.RequireActionableBy(viewerID)
}

// transition loses a race to a simultaneous press as "already handled", the same answer the press would get a moment later.
func (assistantRevisionService *AssistantRevisionService) transition(
	executionContext context.Context,
	revision AssistantPendingRevisionDto,
	from AssistantPendingRevisionStatusVo,
	to AssistantPendingRevisionStatusVo,
) (AssistantPendingRevisionDto, error) {
	transitioned, transitionError := assistantRevisionService.pendingRevisionRepository.TransitionStatus(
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

type AssistantRevisionApplication struct {
	assistantRevisionService *AssistantRevisionService
}

func NewAssistantRevisionApplication(
	assistantRevisionService *AssistantRevisionService,
) *AssistantRevisionApplication {
	return &AssistantRevisionApplication{assistantRevisionService: assistantRevisionService}
}

func (assistantRevisionApplication *AssistantRevisionApplication) Revise(
	executionContext context.Context,
	origin AssistantQueryOriginVo,
	subjectKind AssistantRevisionSubjectKindVo,
	content string,
) (string, error) {
	return assistantRevisionApplication.assistantRevisionService.Revise(
		executionContext, origin, subjectKind, content)
}

// RecordCreation never fails the creation it follows: the thing is already stored, and reporting a failure would
// only make the assistant create it again. Forgetting it just means rewriting it later needs confirming.
func (assistantRevisionApplication *AssistantRevisionApplication) RecordCreation(
	executionContext context.Context,
	origin AssistantQueryOriginVo,
	subjectKind AssistantRevisionSubjectKindVo,
	subjectID uint,
) {
	if recordError := assistantRevisionApplication.assistantRevisionService.RecordCreatedSubject(
		executionContext, origin, subjectKind, subjectID); recordError != nil {
		log.Printf("remember %s %d created in conversation %d: %v",
			subjectKind, subjectID, origin.ConversationID, recordError)
	}
}

func (assistantRevisionApplication *AssistantRevisionApplication) ConfirmPendingRevision(
	executionContext context.Context, viewerID uint, id uint,
) (AssistantPendingRevisionDto, error) {
	return assistantRevisionApplication.assistantRevisionService.ConfirmPendingRevision(
		executionContext, viewerID, id)
}

func (assistantRevisionApplication *AssistantRevisionApplication) RejectPendingRevision(
	executionContext context.Context, viewerID uint, id uint,
) (AssistantPendingRevisionDto, error) {
	return assistantRevisionApplication.assistantRevisionService.RejectPendingRevision(
		executionContext, viewerID, id)
}
