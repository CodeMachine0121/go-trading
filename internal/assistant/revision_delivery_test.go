package assistant

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
)

var revisedSubjectLastChangedAt = time.Date(2026, 9, 3, 8, 0, 0, 0, time.UTC)

type pendingRevisionRouterUnderTest struct {
	engine                    *gin.Engine
	pendingRevisionRepository *MockAssistantPendingRevisionRepository
	applier                   *MockAssistantRevisionApplier
}

func newPendingRevisionRouterUnderTest(t *testing.T) pendingRevisionRouterUnderTest {
	gin.SetMode(gin.TestMode)
	pendingRevisionRepository := NewMockAssistantPendingRevisionRepository(t)
	applier := NewMockAssistantRevisionApplier(t)
	applier.EXPECT().SubjectKind().Return(AssistantRevisionSubjectStrategyScript).Maybe()

	pendingRevisionHandler := NewAssistantPendingRevisionHandler(
		NewAssistantRevisionUseCase(
			pendingRevisionRepository,
			NewMockAssistantCreatedSubjectRepository(t),
			[]IAssistantRevisionApplier{applier},
			testsupport.NeverReadsTime(t)))

	engine := gin.New()
	requiresSignIn := testsupport.DoorOpenFor(t, testsupport.SignedInViewerID)
	engine.POST("/chat/pending-revisions/:id/confirm", requiresSignIn, pendingRevisionHandler.Confirm)
	engine.POST("/chat/pending-revisions/:id/reject", requiresSignIn, pendingRevisionHandler.Reject)

	return pendingRevisionRouterUnderTest{
		engine: engine, pendingRevisionRepository: pendingRevisionRepository, applier: applier,
	}
}

func (p pendingRevisionRouterUnderTest) send(target string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, target, nil)
	request.Header.Set("Authorization", testsupport.SignedInProof)
	response := httptest.NewRecorder()
	p.engine.ServeHTTP(response, request)

	return response
}

func aWaitingStrategyScriptRevision(status AssistantPendingRevisionStatusVo) AssistantPendingRevision {
	return AssistantPendingRevision{
		ID: 70, OwnerID: testsupport.SignedInViewerID, SubjectKind: string(AssistantRevisionSubjectStrategyScript),
		SubjectID: 1, SubjectName: "二十根均線", Content: `{"strategyScriptId":1}`,
		SubjectUpdatedAt: revisedSubjectLastChangedAt, Status: string(status),
	}
}

func (p pendingRevisionRouterUnderTest) expectAPendingRevisionOnAnUnchangedSubject() {
	p.pendingRevisionRepository.EXPECT().FindByID(mock.Anything, uint(70)).
		Return(aWaitingStrategyScriptRevision(AssistantPendingRevisionPending), nil).Maybe()
	p.applier.EXPECT().Inspect(mock.Anything, testsupport.SignedInViewerID, `{"strategyScriptId":1}`).
		Return(strategyscript.RewriteTargetDto{ID: 1, UpdatedAt: revisedSubjectLastChangedAt}, nil).Once()
}

func TestAssistantPendingRevisionHandler_PendingRevisionRouterConfirmAnswersWithTheConfirmedRevision(t *testing.T) {
	fixture := newPendingRevisionRouterUnderTest(t)
	fixture.expectAPendingRevisionOnAnUnchangedSubject()
	fixture.pendingRevisionRepository.EXPECT().TransitionStatus(mock.Anything, uint(70), "pending", "confirmed").
		Return(true, nil).Once()
	fixture.applier.EXPECT().Apply(mock.Anything, testsupport.SignedInViewerID, `{"strategyScriptId":1}`).Return("{}", nil).Once()

	response := fixture.send("/chat/pending-revisions/70/confirm")

	assert.Equal(t, http.StatusOK, response.Code)
	assert.JSONEq(t, `{"id":70,"subjectKind":"strategyScript","subjectId":1,"subjectName":"二十根均線",
		"content":{"strategyScriptId":1},"status":"confirmed","proposedAt":"0001-01-01T00:00:00Z"}`,
		response.Body.String())
}

func TestAssistantPendingRevisionHandler_PendingRevisionRouterRejectAnswersWithTheRejectedRevision(t *testing.T) {
	fixture := newPendingRevisionRouterUnderTest(t)
	fixture.pendingRevisionRepository.EXPECT().FindByID(mock.Anything, uint(70)).
		Return(aWaitingStrategyScriptRevision(AssistantPendingRevisionPending), nil).Once()
	fixture.pendingRevisionRepository.EXPECT().TransitionStatus(mock.Anything, uint(70), "pending", "rejected").
		Return(true, nil).Once()

	response := fixture.send("/chat/pending-revisions/70/reject")

	assert.Equal(t, http.StatusOK, response.Code)
	assert.Contains(t, response.Body.String(), `"status":"rejected"`)
}

func TestAssistantPendingRevisionHandler_PendingRevisionRouterIsBehindSignIn(t *testing.T) {
	fixture := newPendingRevisionRouterUnderTest(t)

	response := testsupport.RequestWithoutProof(fixture.engine, http.MethodPost, "/chat/pending-revisions/70/confirm", "")

	assert.Equal(t, http.StatusUnauthorized, response.Code)
}

func TestAssistantPendingRevisionHandler_PendingRevisionRouterMapsEachRefusalToItsStatus(t *testing.T) {
	testCases := []struct {
		name           string
		target         string
		arrange        func(fixture pendingRevisionRouterUnderTest)
		expectedStatus int
	}{
		{
			name:           "an identifier that is not a positive number",
			target:         "/chat/pending-revisions/zero/confirm",
			arrange:        func(pendingRevisionRouterUnderTest) {},
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:   "a revision that is not there",
			target: "/chat/pending-revisions/70/confirm",
			arrange: func(fixture pendingRevisionRouterUnderTest) {
				fixture.pendingRevisionRepository.EXPECT().FindByID(mock.Anything, uint(70)).
					Return(AssistantPendingRevision{}, AssistantPendingRevisionNotFound(70)).Once()
			},
			expectedStatus: http.StatusNotFound,
		},
		{
			name:   "a revision already handled",
			target: "/chat/pending-revisions/70/reject",
			arrange: func(fixture pendingRevisionRouterUnderTest) {
				fixture.pendingRevisionRepository.EXPECT().FindByID(mock.Anything, uint(70)).
					Return(aWaitingStrategyScriptRevision(AssistantPendingRevisionConfirmed), nil).Once()
			},
			expectedStatus: http.StatusConflict,
		},
		{
			name:   "a revision whose subject changed since",
			target: "/chat/pending-revisions/70/confirm",
			arrange: func(fixture pendingRevisionRouterUnderTest) {
				fixture.pendingRevisionRepository.EXPECT().FindByID(mock.Anything, uint(70)).
					Return(aWaitingStrategyScriptRevision(AssistantPendingRevisionPending), nil).Maybe()
				fixture.applier.EXPECT().Inspect(mock.Anything, mock.Anything, mock.Anything).
					Return(strategyscript.RewriteTargetDto{UpdatedAt: revisedSubjectLastChangedAt.Add(time.Hour)}, nil).Once()
			},
			expectedStatus: http.StatusConflict,
		},
		{
			name:   "a subject that is gone",
			target: "/chat/pending-revisions/70/confirm",
			arrange: func(fixture pendingRevisionRouterUnderTest) {
				fixture.pendingRevisionRepository.EXPECT().FindByID(mock.Anything, uint(70)).
					Return(aWaitingStrategyScriptRevision(AssistantPendingRevisionPending), nil).Once()
				fixture.applier.EXPECT().Inspect(mock.Anything, mock.Anything, mock.Anything).
					Return(strategyscript.RewriteTargetDto{}, strategyscript.StrategyScriptNotFound(1)).Once()
			},
			expectedStatus: http.StatusNotFound,
		},
		{
			name:   "a running bot holding the rewrite back",
			target: "/chat/pending-revisions/70/confirm",
			arrange: func(fixture pendingRevisionRouterUnderTest) {
				fixture.expectRefusedRewrite(strategyscript.StrategyScriptBotRunning([]string{"早盤突破"}))
			},
			expectedStatus: http.StatusConflict,
		},
		{
			name:   "content the rewrite rules refuse",
			target: "/chat/pending-revisions/70/confirm",
			arrange: func(fixture pendingRevisionRouterUnderTest) {
				fixture.expectRefusedRewrite(strategyscript.ErrStrategyScriptValidation)
			},
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:   "stored content the capability cannot read",
			target: "/chat/pending-revisions/70/confirm",
			arrange: func(fixture pendingRevisionRouterUnderTest) {
				fixture.pendingRevisionRepository.EXPECT().FindByID(mock.Anything, uint(70)).
					Return(aWaitingStrategyScriptRevision(AssistantPendingRevisionPending), nil).Once()
				fixture.applier.EXPECT().Inspect(mock.Anything, mock.Anything, mock.Anything).
					Return(strategyscript.RewriteTargetDto{}, ErrAssistantQueryArgument).Once()
			},
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:   "storage failing",
			target: "/chat/pending-revisions/70/confirm",
			arrange: func(fixture pendingRevisionRouterUnderTest) {
				fixture.expectRefusedRewrite(errors.New("storage unreachable"))
			},
			expectedStatus: http.StatusBadGateway,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newPendingRevisionRouterUnderTest(t)
			testCase.arrange(fixture)

			response := fixture.send(testCase.target)

			assert.Equal(t, testCase.expectedStatus, response.Code)
		})
	}
}

// expectRefusedRewrite claims the revision, has the rewrite refused, and expects it handed back to pending.
func (p pendingRevisionRouterUnderTest) expectRefusedRewrite(refusal error) {
	p.expectAPendingRevisionOnAnUnchangedSubject()
	mock.InOrder(
		p.pendingRevisionRepository.EXPECT().TransitionStatus(mock.Anything, uint(70), "pending", "confirmed").
			Return(true, nil).Once(),
		p.pendingRevisionRepository.EXPECT().TransitionStatus(mock.Anything, uint(70), "confirmed", "pending").
			Return(true, nil).Once(),
	)
	p.applier.EXPECT().Apply(mock.Anything, mock.Anything, mock.Anything).Return("", refusal).Once()
}
