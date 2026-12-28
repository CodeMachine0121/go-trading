package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

var errRevisionStorageUnreachable = errors.New("storage unreachable")

var revisedSubjectChangedAt = time.Date(2026, 9, 3, 8, 0, 0, 0, time.UTC)

type assistantRevisionUseCaseUnderTest struct {
	assistantRevisionUseCase  *AssistantRevisionUseCase
	pendingRevisionRepository *MockAssistantPendingRevisionRepository
	createdSubjectRepository  *MockAssistantCreatedSubjectRepository
	applier                   *MockAssistantRevisionApplier
}

func newAssistantRevisionUseCaseUnderTest(t *testing.T) assistantRevisionUseCaseUnderTest {
	pendingRevisionRepository := NewMockAssistantPendingRevisionRepository(t)
	createdSubjectRepository := NewMockAssistantCreatedSubjectRepository(t)
	applier := NewMockAssistantRevisionApplier(t)
	applier.EXPECT().SubjectKind().Return(AssistantRevisionSubjectStrategyScript).Maybe()
	now := func() time.Time { return time.Date(2026, 9, 26, 8, 0, 0, 0, time.UTC) }

	return assistantRevisionUseCaseUnderTest{
		assistantRevisionUseCase: NewAssistantRevisionUseCase(
			pendingRevisionRepository, createdSubjectRepository,
			[]IAssistantRevisionApplier{applier}, now),
		pendingRevisionRepository: pendingRevisionRepository,
		createdSubjectRepository:  createdSubjectRepository,
		applier:                   applier,
	}
}

func aPendingRevisionOwnedBy(ownerID uint) AssistantPendingRevision {
	return AssistantPendingRevision{
		ID: 70, OwnerID: ownerID, Content: `{}`,
		SubjectKind:      string(AssistantRevisionSubjectStrategyScript),
		SubjectUpdatedAt: revisedSubjectChangedAt,
		Status:           string(AssistantPendingRevisionPending),
	}
}

func (fixture assistantRevisionUseCaseUnderTest) expectAnUnchangedSubject() {
	fixture.applier.EXPECT().Inspect(mock.Anything, mock.Anything, mock.Anything).
		Return(strategyscript.RewriteTargetDto{ID: 1, UpdatedAt: revisedSubjectChangedAt}, nil).Once()
}

func TestAssistantRevisionUseCaseReviseReportsStorageFailures(t *testing.T) {
	t.Run("asking whether the assistant created it here", func(t *testing.T) {
		fixture := newAssistantRevisionUseCaseUnderTest(t)
		fixture.expectAnUnchangedSubject()
		fixture.createdSubjectRepository.EXPECT().Exists(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(false, errRevisionStorageUnreachable).Once()

		_, reviseError := fixture.assistantRevisionUseCase.Revise(
			t.Context(), AssistantQueryOriginVo{ViewerID: 1}, AssistantRevisionSubjectStrategyScript, `{}`)

		require.ErrorIs(t, reviseError, errRevisionStorageUnreachable)
	})

	t.Run("storing the proposal", func(t *testing.T) {
		fixture := newAssistantRevisionUseCaseUnderTest(t)
		fixture.expectAnUnchangedSubject()
		fixture.createdSubjectRepository.EXPECT().Exists(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(false, nil).Once()
		fixture.pendingRevisionRepository.EXPECT().Save(mock.Anything, mock.Anything).
			Return(AssistantPendingRevision{}, errRevisionStorageUnreachable).Once()

		_, reviseError := fixture.assistantRevisionUseCase.Revise(
			t.Context(), AssistantQueryOriginVo{ViewerID: 1}, AssistantRevisionSubjectStrategyScript, `{}`)

		require.ErrorIs(t, reviseError, errRevisionStorageUnreachable)
	})
}

func TestAssistantRevisionUseCaseReportsStorageFailuresWhileActingOnAProposal(t *testing.T) {
	testCases := []struct {
		name string
		act  func(fixture assistantRevisionUseCaseUnderTest) error
	}{
		{
			name: "finding it to confirm",
			act: func(fixture assistantRevisionUseCaseUnderTest) error {
				fixture.pendingRevisionRepository.EXPECT().FindByID(mock.Anything, uint(70)).
					Return(AssistantPendingRevision{}, errRevisionStorageUnreachable).Once()
				_, confirmError := fixture.assistantRevisionUseCase.ConfirmPendingRevision(t.Context(), 1, 70)

				return confirmError
			},
		},
		{
			name: "claiming it",
			act: func(fixture assistantRevisionUseCaseUnderTest) error {
				fixture.pendingRevisionRepository.EXPECT().FindByID(mock.Anything, uint(70)).
					Return(aPendingRevisionOwnedBy(1), nil).Once()
				fixture.expectAnUnchangedSubject()
				fixture.pendingRevisionRepository.EXPECT().TransitionStatus(mock.Anything, uint(70), "pending", "confirmed").
					Return(false, errRevisionStorageUnreachable).Once()
				_, confirmError := fixture.assistantRevisionUseCase.ConfirmPendingRevision(t.Context(), 1, 70)

				return confirmError
			},
		},
		{
			name: "finding it to reject",
			act: func(fixture assistantRevisionUseCaseUnderTest) error {
				fixture.pendingRevisionRepository.EXPECT().FindByID(mock.Anything, uint(70)).
					Return(AssistantPendingRevision{}, errRevisionStorageUnreachable).Once()
				_, rejectError := fixture.assistantRevisionUseCase.RejectPendingRevision(t.Context(), 1, 70)

				return rejectError
			},
		},
		{
			name: "remembering a creation",
			act: func(fixture assistantRevisionUseCaseUnderTest) error {
				fixture.createdSubjectRepository.EXPECT().Save(mock.Anything, mock.Anything).
					Return(errRevisionStorageUnreachable).Once()

				return fixture.assistantRevisionUseCase.RecordCreatedSubject(
					t.Context(), AssistantQueryOriginVo{ConversationID: 5},
					AssistantRevisionSubjectStrategyScript, 8)
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newAssistantRevisionUseCaseUnderTest(t)

			assert.ErrorIs(t, testCase.act(fixture), errRevisionStorageUnreachable)
		})
	}
}

func TestAssistantRevisionUseCaseConfirmReportsARefusedRewriteEvenWhenItCannotBeReopened(t *testing.T) {
	// Both reasons reach the owner, so a proposal stuck as confirmed is not a silent failure.
	fixture := newAssistantRevisionUseCaseUnderTest(t)
	fixture.pendingRevisionRepository.EXPECT().FindByID(mock.Anything, uint(70)).Return(aPendingRevisionOwnedBy(1), nil).Once()
	fixture.expectAnUnchangedSubject()
	fixture.pendingRevisionRepository.EXPECT().TransitionStatus(mock.Anything, uint(70), "pending", "confirmed").
		Return(true, nil).Once()
	fixture.applier.EXPECT().Apply(mock.Anything, mock.Anything, mock.Anything).
		Return("", strategyscript.ErrStrategyScriptNameConflict).Once()
	fixture.pendingRevisionRepository.EXPECT().TransitionStatus(mock.Anything, uint(70), "confirmed", "pending").
		Return(false, errRevisionStorageUnreachable).Once()

	_, confirmError := fixture.assistantRevisionUseCase.ConfirmPendingRevision(t.Context(), 1, 70)

	require.ErrorIs(t, confirmError, strategyscript.ErrStrategyScriptNameConflict)
	require.ErrorIs(t, confirmError, errRevisionStorageUnreachable)
}

func TestAssistantRevisionUseCaseRefusesAProposalForAnAnonymousViewer(t *testing.T) {
	// A proposal stored without an owner must not belong to every unauthenticated request.
	fixture := newAssistantRevisionUseCaseUnderTest(t)
	fixture.pendingRevisionRepository.EXPECT().FindByID(mock.Anything, uint(70)).Return(aPendingRevisionOwnedBy(0), nil).Once()

	_, confirmError := fixture.assistantRevisionUseCase.ConfirmPendingRevision(t.Context(), 0, 70)

	require.ErrorIs(t, confirmError, ErrAssistantPendingRevisionNotFound)
}

const proposedPendingRevisionID = uint(70)

// scriptLastChangedAt is when the stored script in these tests was last rewritten.
var scriptLastChangedAt = time.Date(2026, 9, 3, 8, 0, 0, 0, time.UTC)

const aStrategyScriptRewrite = `{"strategyScriptId":1,"name":"六十根均線","script":"func Calculate() {}","resultType":"floatList"}`

// aProposedStrategyScriptRewrite is the stored form of aStrategyScriptRewrite, proposed against the script as last changed.
func aProposedStrategyScriptRewrite(status AssistantPendingRevisionStatusVo) AssistantPendingRevision {
	return AssistantPendingRevision{
		ID:               proposedPendingRevisionID,
		OwnerID:          assistantViewerID,
		ConversationID:   assistantOrigin.ConversationID,
		AssistantTurnID:  assistantOrigin.TurnID,
		SubjectKind:      string(AssistantRevisionSubjectStrategyScript),
		SubjectID:        1,
		SubjectName:      "二十根均線",
		Content:          aStrategyScriptRewrite,
		SubjectUpdatedAt: scriptLastChangedAt,
		Status:           string(status),
		ProposedAt:       revisionProposedAt,
	}
}

func (fixture strategyScriptAssistantQueriesUnderTest) expectTheStoredScript() {
	fixture.strategyScriptRepository.EXPECT().FindByID(mock.Anything, uint(1)).
		Return(aStoredStrategyScriptWithKnobs(1, "二十根均線"), nil).Maybe()
}

func (fixture strategyScriptAssistantQueriesUnderTest) expectTheProposal(
	pendingRevision AssistantPendingRevision,
) {
	fixture.revision.pendingRevisionRepository.EXPECT().FindByID(mock.Anything, pendingRevision.ID).
		Return(pendingRevision, nil).Maybe()
}

func (fixture strategyScriptAssistantQueriesUnderTest) expectStatusMove(from string, to string, moved bool) {
	fixture.revision.pendingRevisionRepository.EXPECT().
		TransitionStatus(mock.Anything, proposedPendingRevisionID, from, to).Return(moved, nil).Once()
}

func TestStrategyScriptUpdateAssistantQueryOnlyProposesARewriteOfAScriptThePersonAlreadyHad(t *testing.T) {
	// Update is unstubbed, so writing the script would fail the test.
	fixture := newStrategyScriptAssistantQueriesUnderTest(t)
	fixture.expectTheStoredScript()
	fixture.revision.pendingRevisionRepository.EXPECT().Save(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, proposed AssistantPendingRevision) (AssistantPendingRevision, error) {
			expected := aProposedStrategyScriptRewrite(AssistantPendingRevisionPending)
			expected.ID = 0
			assert.Equal(t, expected, proposed)
			proposed.ID = proposedPendingRevisionID

			return proposed, nil
		}).Once()

	outcome, runError := fixture.updateAssistantQuery.Run(t.Context(), assistantOrigin, aStrategyScriptRewrite)

	require.NoError(t, runError)
	report := map[string]any{}
	require.NoError(t, json.Unmarshal([]byte(outcome), &report))
	assert.Equal(t, float64(proposedPendingRevisionID), report["pendingRevisionId"])
	assert.Equal(t, "pending", report["status"])
	assert.Equal(t, AssistantRevisionProposedNotice, report["notice"])
	// Whether it was created here is asked of this very conversation.
	assert.Equal(t, []uint{assistantOrigin.ConversationID}, *fixture.revision.askedAboutConversations)
}

func TestStrategyScriptUpdateAssistantQueryRefusesContentThatCouldNeverBeWrittenWithoutProposingIt(t *testing.T) {
	// Neither Save nor Update is stubbed: nothing may be proposed or written.
	fixture := newStrategyScriptAssistantQueriesUnderTest(t)
	fixture.expectTheStoredScript()

	_, runError := fixture.updateAssistantQuery.Run(t.Context(), assistantOrigin,
		`{"strategyScriptId":1,"name":"","script":"func Calculate() {}","resultType":"floatList"}`)

	require.ErrorIs(t, runError, strategyscript.ErrStrategyScriptValidation)
	assert.Contains(t, runError.Error(), "必須給策略腳本取一個名稱")
}

func TestStrategyScriptUpdateAssistantQueryProposesARewriteOfItsOwnScriptOnceABotUsesIt(t *testing.T) {
	// Created in this conversation, but a stopped bot's trading strategy names it.
	fixture := newStrategyScriptAssistantQueriesUnderTest(t)
	*fixture.revision.createdInConversation = true
	*fixture.botsUsingScript = []strategybot.StrategyBot{
		{OwnerID: assistantViewerID, Name: "尾盤回補", RunState: string(strategybot.StrategyBotStopped)},
	}
	fixture.expectTheStoredScript()
	fixture.revision.pendingRevisionRepository.EXPECT().Save(mock.Anything, mock.Anything).
		Return(aProposedStrategyScriptRewrite(AssistantPendingRevisionPending), nil).Once()

	outcome, runError := fixture.updateAssistantQuery.Run(t.Context(), assistantOrigin, aStrategyScriptRewrite)

	require.NoError(t, runError)
	assert.Contains(t, outcome, `"status":"pending"`)
}

func TestStrategyScriptCreateAssistantQueryRemembersWhatItCreatedInThisConversation(t *testing.T) {
	fixture := newStrategyScriptAssistantQueriesUnderTest(t)
	fixture.strategyScriptRepository.EXPECT().Save(mock.Anything, mock.Anything).
		Return(aStoredStrategyScriptWithKnobs(8, "二十根均線"), nil).Once()

	_, runError := fixture.createAssistantQuery.Run(t.Context(), assistantOrigin,
		`{"name":"二十根均線","script":"func Calculate() {}","resultType":"floatList"}`)

	require.NoError(t, runError)
	require.Len(t, *fixture.revision.createdSubjects, 1)
	createdSubject := (*fixture.revision.createdSubjects)[0]
	assert.Equal(t, assistantOrigin.ConversationID, createdSubject.ConversationID)
	assert.Equal(t, string(AssistantRevisionSubjectStrategyScript), createdSubject.SubjectKind)
	assert.Equal(t, uint(8), createdSubject.SubjectID)
}

func TestAssistantRevisionUseCaseConfirmWritesTheProposedRewrite(t *testing.T) {
	fixture := newStrategyScriptAssistantQueriesUnderTest(t)
	fixture.expectTheStoredScript()
	fixture.expectTheProposal(aProposedStrategyScriptRewrite(AssistantPendingRevisionPending))
	fixture.expectStatusMove("pending", "confirmed", true)
	fixture.strategyScriptRepository.EXPECT().Update(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, strategyScript strategyscript.StrategyScript) (strategyscript.StrategyScript, error) {
			assert.Equal(t, uint(1), strategyScript.ID)
			assert.Equal(t, "六十根均線", strategyScript.Name)

			return strategyScript, nil
		}).Once()

	confirmed, confirmError := fixture.revision.application.ConfirmPendingRevision(
		t.Context(), assistantViewerID, proposedPendingRevisionID)

	require.NoError(t, confirmError)
	assert.Equal(t, "confirmed", confirmed.Status)
	assert.Equal(t, proposedPendingRevisionID, confirmed.ID)
}

func TestAssistantRevisionUseCaseConfirmRefusesWithoutWriting(t *testing.T) {
	// Update and every status move are unstubbed unless a case says so: none may happen.
	someoneElsesProposal := aProposedStrategyScriptRewrite(AssistantPendingRevisionPending)
	someoneElsesProposal.OwnerID = assistantViewerID + 1
	proposedBeforeTheLastChange := aProposedStrategyScriptRewrite(AssistantPendingRevisionPending)
	proposedBeforeTheLastChange.SubjectUpdatedAt = scriptLastChangedAt.Add(-time.Hour)

	testCases := []struct {
		name            string
		proposal        AssistantPendingRevision
		expectedError   error
		expectedMessage string
	}{
		{
			name:            "one already confirmed",
			proposal:        aProposedStrategyScriptRewrite(AssistantPendingRevisionConfirmed),
			expectedError:   ErrAssistantPendingRevisionResolved,
			expectedMessage: "這筆修改已經處理過了",
		},
		{
			name:            "one already rejected",
			proposal:        aProposedStrategyScriptRewrite(AssistantPendingRevisionRejected),
			expectedError:   ErrAssistantPendingRevisionResolved,
			expectedMessage: "這筆修改已經處理過了",
		},
		{
			name:            "one whose script was changed after it was proposed",
			proposal:        proposedBeforeTheLastChange,
			expectedError:   ErrAssistantPendingRevisionStale,
			expectedMessage: "提出這筆修改之後，它已經被改過了，請請助手重新提出",
		},
		{
			name:            "someone else's",
			proposal:        someoneElsesProposal,
			expectedError:   ErrAssistantPendingRevisionNotFound,
			expectedMessage: "找不到識別碼為 70 的待確認修改",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newStrategyScriptAssistantQueriesUnderTest(t)
			fixture.expectTheStoredScript()
			fixture.expectTheProposal(testCase.proposal)

			_, confirmError := fixture.revision.application.ConfirmPendingRevision(
				t.Context(), assistantViewerID, proposedPendingRevisionID)

			require.ErrorIs(t, confirmError, testCase.expectedError)
			assert.Contains(t, confirmError.Error(), testCase.expectedMessage)
		})
	}
}

func TestAssistantRevisionUseCaseConfirmLeavesTheProposalPendingWhenTheRewriteIsRefused(t *testing.T) {
	testCases := []struct {
		name            string
		botsUsingScript []strategybot.StrategyBot
		storageAnswer   error
		expectedError   error
		expectedMessage string
	}{
		{
			name: "a running bot uses the script",
			botsUsingScript: []strategybot.StrategyBot{
				{OwnerID: assistantViewerID, Name: "早盤突破", RunState: string(strategybot.StrategyBotRunning)},
			},
			expectedError:   strategyscript.ErrStrategyScriptBotRunning,
			expectedMessage: "這幾台機器人正在用它跑：早盤突破，請先停止它們",
		},
		{
			name:          "the new name is already held",
			storageAnswer: strategyscript.ErrStrategyScriptNameConflict,
			expectedError: strategyscript.ErrStrategyScriptNameConflict,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newStrategyScriptAssistantQueriesUnderTest(t)
			*fixture.botsUsingScript = testCase.botsUsingScript
			fixture.expectTheStoredScript()
			fixture.expectTheProposal(aProposedStrategyScriptRewrite(AssistantPendingRevisionPending))
			mock.InOrder(
				fixture.revision.pendingRevisionRepository.EXPECT().
					TransitionStatus(mock.Anything, proposedPendingRevisionID, "pending", "confirmed").Return(true, nil).Once(),
				fixture.revision.pendingRevisionRepository.EXPECT().
					TransitionStatus(mock.Anything, proposedPendingRevisionID, "confirmed", "pending").Return(true, nil).Once(),
			)
			if testCase.storageAnswer != nil {
				fixture.strategyScriptRepository.EXPECT().Update(mock.Anything, mock.Anything).
					Return(strategyscript.StrategyScript{}, testCase.storageAnswer).Once()
			}

			_, confirmError := fixture.revision.application.ConfirmPendingRevision(
				t.Context(), assistantViewerID, proposedPendingRevisionID)

			require.ErrorIs(t, confirmError, testCase.expectedError)
			assert.Contains(t, confirmError.Error(), testCase.expectedMessage)
		})
	}
}

func TestAssistantRevisionUseCaseConfirmLosingARaceReadsAsAlreadyHandled(t *testing.T) {
	// The other press moved it first; Update is unstubbed, so it must not be written twice.
	fixture := newStrategyScriptAssistantQueriesUnderTest(t)
	fixture.expectTheStoredScript()
	fixture.expectTheProposal(aProposedStrategyScriptRewrite(AssistantPendingRevisionPending))
	fixture.expectStatusMove("pending", "confirmed", false)

	_, confirmError := fixture.revision.application.ConfirmPendingRevision(
		t.Context(), assistantViewerID, proposedPendingRevisionID)

	require.ErrorIs(t, confirmError, ErrAssistantPendingRevisionResolved)
}

func TestAssistantRevisionUseCaseRejectWritesNothing(t *testing.T) {
	// Update is unstubbed: a rejection never touches the script.
	fixture := newStrategyScriptAssistantQueriesUnderTest(t)
	fixture.expectTheProposal(aProposedStrategyScriptRewrite(AssistantPendingRevisionPending))
	fixture.expectStatusMove("pending", "rejected", true)

	rejected, rejectError := fixture.revision.application.RejectPendingRevision(
		t.Context(), assistantViewerID, proposedPendingRevisionID)

	require.NoError(t, rejectError)
	assert.Equal(t, "rejected", rejected.Status)
}

func TestAssistantRevisionUseCaseRejectRefusesWhatItMayNotReject(t *testing.T) {
	someoneElsesProposal := aProposedStrategyScriptRewrite(AssistantPendingRevisionPending)
	someoneElsesProposal.OwnerID = assistantViewerID + 1

	testCases := []struct {
		name          string
		proposal      AssistantPendingRevision
		expectedError error
	}{
		{
			name:          "one already confirmed",
			proposal:      aProposedStrategyScriptRewrite(AssistantPendingRevisionConfirmed),
			expectedError: ErrAssistantPendingRevisionResolved,
		},
		{
			name:          "someone else's",
			proposal:      someoneElsesProposal,
			expectedError: ErrAssistantPendingRevisionNotFound,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newStrategyScriptAssistantQueriesUnderTest(t)
			fixture.expectTheProposal(testCase.proposal)

			_, rejectError := fixture.revision.application.RejectPendingRevision(
				t.Context(), assistantViewerID, proposedPendingRevisionID)

			require.ErrorIs(t, rejectError, testCase.expectedError)
		})
	}
}

func TestAssistantRevisionUseCaseConfirmReportsAProposalThatIsNotThere(t *testing.T) {
	fixture := newStrategyScriptAssistantQueriesUnderTest(t)
	fixture.revision.pendingRevisionRepository.EXPECT().FindByID(mock.Anything, uint(404)).
		Return(AssistantPendingRevision{}, AssistantPendingRevisionNotFound(404)).Once()

	_, confirmError := fixture.revision.application.ConfirmPendingRevision(t.Context(), assistantViewerID, 404)

	require.ErrorIs(t, confirmError, ErrAssistantPendingRevisionNotFound)
}

func TestTradingStrategyUpdateAssistantQueryOnlyProposesARewriteOfAStrategyThePersonAlreadyHad(t *testing.T) {
	// Save on the trading strategy is unstubbed, so writing it would fail the test.
	fixture := newTradingStrategyAssistantQueriesUnderTest(t)
	fixture.tradingStrategyRepository.EXPECT().
		FindByID(mock.Anything, assistantTradingStrategyID).
		Return(aStoredTradingStrategy(assistantTradingStrategyID, "動能追蹤", assistantViewerID), nil).Maybe()
	fixture.strategyBotRepository.EXPECT().
		ListByTradingStrategy(mock.Anything, assistantTradingStrategyID).Return([]strategybot.StrategyBot{}, nil).Once()
	fixture.revision.pendingRevisionRepository.EXPECT().Save(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, proposed AssistantPendingRevision) (AssistantPendingRevision, error) {
			assert.Equal(t, string(AssistantRevisionSubjectTradingStrategy), proposed.SubjectKind)
			assert.Equal(t, assistantTradingStrategyID, proposed.SubjectID)
			assert.JSONEq(t, aTradingStrategyRewrite, proposed.Content)
			proposed.ID = proposedPendingRevisionID

			return proposed, nil
		}).Once()

	outcome, runError := fixture.updateAssistantQuery.Run(t.Context(), assistantOrigin, aTradingStrategyRewrite)

	require.NoError(t, runError)
	assert.Contains(t, outcome, `"status":"pending"`)
}

const aTradingStrategyRewrite = `{
  "tradingStrategyId": 11,
  "name": "動能追蹤",
  "signalSources": [{"label": "A", "strategyScriptId": 9, "aggregationInterval": "1h"}],
  "buyCondition": {"sourceLabel": "A", "signal": "buy"},
  "sellCondition": {"sourceLabel": "A", "signal": "sell"}
}`

func TestTradingStrategyCreateAssistantQueryRemembersWhatItCreatedInThisConversation(t *testing.T) {
	fixture := newTradingStrategyAssistantQueriesUnderTest(t)
	fixture.tradingStrategyRepository.EXPECT().Save(mock.Anything, mock.Anything).
		Return(aStoredTradingStrategy(assistantTradingStrategyID, "動能追蹤", assistantViewerID), nil).Once()

	_, runError := fixture.createAssistantQuery.Run(t.Context(), assistantOrigin, aWellFormedTradingStrategyArgument)

	require.NoError(t, runError)
	require.Len(t, *fixture.revision.createdSubjects, 1)
	assert.Equal(t, string(AssistantRevisionSubjectTradingStrategy), (*fixture.revision.createdSubjects)[0].SubjectKind)
	assert.Equal(t, assistantTradingStrategyID, (*fixture.revision.createdSubjects)[0].SubjectID)
}

func TestStrategyScriptCreateAssistantQueryStillReportsTheCreationWhenItCannotBeRemembered(t *testing.T) {
	// Reporting a failure would make the assistant create the same script again.
	fixture := newStrategyScriptAssistantQueriesUnderTest(t)
	*fixture.revision.createdSubjectFailure = errors.New("storage unreachable")
	fixture.strategyScriptRepository.EXPECT().Save(mock.Anything, mock.Anything).
		Return(aStoredStrategyScriptWithKnobs(8, "二十根均線"), nil).Once()

	outcome, runError := fixture.createAssistantQuery.Run(t.Context(), assistantOrigin,
		`{"name":"二十根均線","script":"func Calculate() {}","resultType":"floatList"}`)

	require.NoError(t, runError)
	assert.Contains(t, outcome, "二十根均線")
}

func TestStrategyScriptUpdateAssistantQueryReportsAProposalThatCouldNotBeStored(t *testing.T) {
	fixture := newStrategyScriptAssistantQueriesUnderTest(t)
	fixture.expectTheStoredScript()
	storageFailure := errors.New("storage unreachable")
	fixture.revision.pendingRevisionRepository.EXPECT().Save(mock.Anything, mock.Anything).
		Return(AssistantPendingRevision{}, storageFailure).Once()

	_, runError := fixture.updateAssistantQuery.Run(t.Context(), assistantOrigin, aStrategyScriptRewrite)

	require.ErrorIs(t, runError, storageFailure)
}

func TestAssistantRevisionUseCaseConfirmReportsASubjectThatIsGoneAndLeavesItPending(t *testing.T) {
	// No status move is stubbed: the proposal must stay pending so the owner can reject it.
	fixture := newStrategyScriptAssistantQueriesUnderTest(t)
	fixture.expectTheProposal(aProposedStrategyScriptRewrite(AssistantPendingRevisionPending))
	fixture.strategyScriptRepository.EXPECT().FindByID(mock.Anything, uint(1)).
		Return(strategyscript.StrategyScript{}, strategyscript.StrategyScriptNotFound(1)).Once()

	_, confirmError := fixture.revision.application.ConfirmPendingRevision(
		t.Context(), assistantViewerID, proposedPendingRevisionID)

	require.ErrorIs(t, confirmError, strategyscript.ErrStrategyScriptNotFound)
}

func TestAssistantRevisionUseCaseRefusesAKindNobodyCarriesOut(t *testing.T) {
	unknownKindProposal := aProposedStrategyScriptRewrite(AssistantPendingRevisionPending)
	unknownKindProposal.SubjectKind = "strategyBot"

	t.Run("when confirming", func(t *testing.T) {
		fixture := newStrategyScriptAssistantQueriesUnderTest(t)
		fixture.expectTheProposal(unknownKindProposal)

		_, confirmError := fixture.revision.application.ConfirmPendingRevision(
			t.Context(), assistantViewerID, proposedPendingRevisionID)

		assert.ErrorContains(t, confirmError, "strategyBot")
	})

	t.Run("when revising", func(t *testing.T) {
		fixture := newStrategyScriptAssistantQueriesUnderTest(t)

		_, reviseError := fixture.revision.application.Revise(
			t.Context(), assistantOrigin, "strategyBot", `{}`)

		assert.ErrorContains(t, reviseError, "strategyBot")
	})
}

func TestAssistantRevisionAppliersRefuseContentTheyCannotRead(t *testing.T) {
	strategyScriptFixture := newStrategyScriptAssistantQueriesUnderTest(t)
	tradingStrategyFixture := newTradingStrategyAssistantQueriesUnderTest(t)

	testCases := map[string]func() error{
		"a strategy script rewrite, when writing it": func() error {
			_, applyError := strategyScriptFixture.revision.application.Revise(
				t.Context(), assistantOrigin, AssistantRevisionSubjectStrategyScript, `not json`)

			return applyError
		},
		"a trading strategy rewrite, when checking it": func() error {
			_, runError := tradingStrategyFixture.updateAssistantQuery.Run(t.Context(), assistantOrigin, `not json`)

			return runError
		},
	}

	for name, act := range testCases {
		t.Run(name, func(t *testing.T) {
			runError := act()

			require.ErrorIs(t, runError, ErrAssistantQueryArgument)
			assert.Contains(t, runError.Error(), "不是合法的 JSON")
		})
	}
}

func TestAssistantRevisionUseCaseConfirmOfATradingStrategyIsRefusedWhileABotRunsIt(t *testing.T) {
	fixture := newTradingStrategyAssistantQueriesUnderTest(t)
	storedStrategy := aStoredTradingStrategy(assistantTradingStrategyID, "動能追蹤", assistantViewerID)
	fixture.tradingStrategyRepository.EXPECT().FindByID(mock.Anything, assistantTradingStrategyID).
		Return(storedStrategy, nil).Maybe()
	fixture.strategyBotRepository.EXPECT().ListByTradingStrategy(mock.Anything, assistantTradingStrategyID).
		Return([]strategybot.StrategyBot{
			{ID: 3, Name: "夜班", TradingStrategyID: assistantTradingStrategyID, RunState: "running"},
		}, nil).Maybe()
	proposal := AssistantPendingRevision{
		ID: proposedPendingRevisionID, OwnerID: assistantViewerID,
		SubjectKind: string(AssistantRevisionSubjectTradingStrategy), SubjectID: assistantTradingStrategyID,
		Content: `{"tradingStrategyId": 11, "name": "動能追蹤",
		  "signalSources": [{"label": "A", "strategyScriptId": 9, "aggregationInterval": "1h"}],
		  "buyCondition": {"sourceLabel": "A", "signal": "buy"},
		  "sellCondition": {"sourceLabel": "A", "signal": "sell"}}`,
		SubjectUpdatedAt: storedStrategy.UpdatedAt,
		Status:           string(AssistantPendingRevisionPending),
	}
	fixture.revision.pendingRevisionRepository.EXPECT().FindByID(mock.Anything, proposedPendingRevisionID).
		Return(proposal, nil).Maybe()
	mock.InOrder(
		fixture.revision.pendingRevisionRepository.EXPECT().
			TransitionStatus(mock.Anything, proposedPendingRevisionID, "pending", "confirmed").Return(true, nil).Once(),
		fixture.revision.pendingRevisionRepository.EXPECT().
			TransitionStatus(mock.Anything, proposedPendingRevisionID, "confirmed", "pending").Return(true, nil).Once(),
	)

	_, confirmError := fixture.revision.application.ConfirmPendingRevision(
		t.Context(), assistantViewerID, proposedPendingRevisionID)

	require.ErrorIs(t, confirmError, tradingstrategy.ErrTradingStrategyBotRunning)
	assert.Contains(t, confirmError.Error(), "夜班")
}

func TestAssistantRevisionAppliersRefuseToWriteContentTheyCannotRead(t *testing.T) {
	testCases := map[string]func() (string, error){
		"a strategy script": func() (string, error) {
			return NewStrategyScriptRevisionApplier(nil).Apply(t.Context(), assistantViewerID, `not json`)
		},
		"a trading strategy": func() (string, error) {
			return NewTradingStrategyRevisionApplier(nil).Apply(t.Context(), assistantViewerID, `not json`)
		},
	}

	for name, apply := range testCases {
		t.Run(name, func(t *testing.T) {
			_, applyError := apply()

			require.ErrorIs(t, applyError, ErrAssistantQueryArgument)
		})
	}
}

func TestAssistantRevisionUseCaseConfirmOfOneProposalVoidsTheOtherOnTheSameScript(t *testing.T) {
	fixture := newStrategyScriptAssistantQueriesUnderTest(t)
	storedScript := aStoredStrategyScriptWithKnobs(1, "二十根均線")
	fixture.strategyScriptRepository.EXPECT().FindByID(mock.Anything, uint(1)).
		RunAndReturn(func(context.Context, uint) (strategyscript.StrategyScript, error) {
			return storedScript, nil
		}).Maybe()
	fixture.strategyScriptRepository.EXPECT().Update(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, rewritten strategyscript.StrategyScript) (strategyscript.StrategyScript, error) {
			rewritten.UpdatedAt = scriptLastChangedAt.Add(time.Minute)
			storedScript = rewritten

			return rewritten, nil
		}).Once()
	firstProposal := aProposedStrategyScriptRewrite(AssistantPendingRevisionPending)
	secondProposal := aProposedStrategyScriptRewrite(AssistantPendingRevisionPending)
	secondProposal.ID = proposedPendingRevisionID + 1
	fixture.expectTheProposal(firstProposal)
	fixture.expectTheProposal(secondProposal)
	fixture.expectStatusMove("pending", "confirmed", true)

	_, firstError := fixture.revision.application.ConfirmPendingRevision(t.Context(), assistantViewerID, firstProposal.ID)
	_, secondError := fixture.revision.application.ConfirmPendingRevision(t.Context(), assistantViewerID, secondProposal.ID)

	require.NoError(t, firstError)
	require.ErrorIs(t, secondError, ErrAssistantPendingRevisionStale)
	assert.Contains(t, secondError.Error(), "提出這筆修改之後，它已經被改過了，請請助手重新提出")
}

func TestAssistantRevisionUseCaseConfirmHandsTheProposalBackEvenWhenThePressIsAbandoned(t *testing.T) {
	// The press is cancelled while the rewrite runs; the hand-back must still reach storage.
	fixture := newStrategyScriptAssistantQueriesUnderTest(t)
	fixture.expectTheStoredScript()
	fixture.expectTheProposal(aProposedStrategyScriptRewrite(AssistantPendingRevisionPending))
	pressContext, abandonPress := context.WithCancel(t.Context())
	fixture.expectStatusMove("pending", "confirmed", true)
	fixture.strategyScriptRepository.EXPECT().Update(mock.Anything, mock.Anything).
		RunAndReturn(func(context.Context, strategyscript.StrategyScript) (strategyscript.StrategyScript, error) {
			abandonPress()

			return strategyscript.StrategyScript{}, context.Canceled
		}).Once()
	handedBack := false
	fixture.revision.pendingRevisionRepository.EXPECT().
		TransitionStatus(mock.Anything, proposedPendingRevisionID, "confirmed", "pending").
		RunAndReturn(func(handBackContext context.Context, _ uint, _ string, _ string) (bool, error) {
			handedBack = handBackContext.Err() == nil

			return handedBack, handBackContext.Err()
		}).Once()

	_, confirmError := fixture.revision.application.ConfirmPendingRevision(
		pressContext, assistantViewerID, proposedPendingRevisionID)

	require.ErrorIs(t, confirmError, context.Canceled)
	assert.True(t, handedBack, "the revision must be pending again so the owner can press once more")
}

func TestAssistantRevisionAppliersRefuseFieldsTheirCapabilityDoesNotTake(t *testing.T) {
	// Proposed content is shown to the owner verbatim, so nothing in it may be silently dropped on writing.
	fixture := newStrategyScriptAssistantQueriesUnderTest(t)

	_, runError := fixture.updateAssistantQuery.Run(t.Context(), assistantOrigin,
		`{"strategyScriptId":1,"name":"六十根均線","script":"x","resultType":"floatList","ownerId":2}`)

	require.ErrorIs(t, runError, ErrAssistantQueryArgument)
	assert.Contains(t, runError.Error(), "ownerId")
}

func TestAssistantRevisionAppliersRefuseAnythingAfterTheArguments(t *testing.T) {
	// A second object would be shown to the owner but never written, and would break reading the conversation back.
	strategyScriptFixture := newStrategyScriptAssistantQueriesUnderTest(t)
	tradingStrategyFixture := newTradingStrategyAssistantQueriesUnderTest(t)

	testCases := map[string]func() error{
		"a strategy script rewrite": func() error {
			_, runError := strategyScriptFixture.updateAssistantQuery.Run(t.Context(), assistantOrigin,
				aStrategyScriptRewrite+` {"name":"另一個"}`)

			return runError
		},
		"a trading strategy rewrite": func() error {
			_, runError := tradingStrategyFixture.updateAssistantQuery.Run(t.Context(), assistantOrigin,
				aTradingStrategyRewrite+` {"name":"另一個"}`)

			return runError
		},
	}

	for name, act := range testCases {
		t.Run(name, func(t *testing.T) {
			runError := act()

			require.ErrorIs(t, runError, ErrAssistantQueryArgument)
			assert.Contains(t, runError.Error(), "後面不得再有其他內容")
		})
	}
}

func TestStrategyScriptUpdateAssistantQueryCannotProposeRewritingAMarketplaceCopy(t *testing.T) {
	// Neither Save nor Update is stubbed: nothing may be proposed or written.
	fixture := newStrategyScriptAssistantQueriesUnderTest(t)
	copied := aStoredStrategyScriptWithKnobs(1, "二十根均線")
	copied.IsAdoptedFromMarketplace = true
	fixture.strategyScriptRepository.EXPECT().FindByID(mock.Anything, uint(1)).Return(copied, nil).Maybe()

	_, runError := fixture.updateAssistantQuery.Run(t.Context(), assistantOrigin, aStrategyScriptRewrite)

	require.ErrorIs(t, runError, strategyscript.ErrStrategyScriptFromMarketplace)
	assert.Contains(t, runError.Error(), "從市集加入的策略腳本不能改寫")
}

// The stored contents below are rows as they were written, every key given. A pending revision is read back days after
// the assistant wrote it, by a reader that refuses a key it does not know, so none of these keys may ever change.
const (
	aStoredStrategyScriptRevision = `{
  "strategyScriptId": 1,
  "name": "六十根均線",
  "description": "收盤價的六十根均線",
  "script": "func Calculate() {}",
  "resultType": "floatList",
  "parameters": [
    {"name": "lookback", "kind": "lookbackCount", "defaultValue": 60},
    {"name": "threshold", "kind": "number", "defaultValue": 0.5}
  ]
}`
	aStoredTradingStrategyRevision = `{
  "tradingStrategyId": 11,
  "name": "動能追蹤二",
  "signalSources": [
    {"label": "A", "strategyScriptId": 9, "aggregationInterval": "1h",
     "parameterValues": [{"name": "lookback", "value": 30}]},
    {"label": "B", "strategyScriptId": 10, "aggregationInterval": "1h"}
  ],
  "buyCondition": {"operator": "and", "conditions": [
    {"sourceLabel": "A", "signal": "buy"},
    {"sourceLabel": "B", "signal": "hold"}
  ]},
  "sellCondition": {"sourceLabel": "A", "signal": "sell"}
}`
)

func aStoredPendingRevision(
	subjectKind AssistantRevisionSubjectKindVo, subjectID uint, content string,
) AssistantPendingRevision {
	return AssistantPendingRevision{
		ID: proposedPendingRevisionID, OwnerID: assistantViewerID, SubjectKind: string(subjectKind), SubjectID: subjectID,
		Content: content, Status: string(AssistantPendingRevisionPending),
	}
}

func TestAStoredStrategyScriptRevisionIsWrittenAsItWasProposed(t *testing.T) {
	fixture := newStrategyScriptAssistantQueriesUnderTest(t)
	fixture.expectTheStoredScript()
	proposal := aStoredPendingRevision(AssistantRevisionSubjectStrategyScript, 1, aStoredStrategyScriptRevision)
	proposal.SubjectUpdatedAt = scriptLastChangedAt
	fixture.expectTheProposal(proposal)
	fixture.expectStatusMove("pending", "confirmed", true)
	written := strategyscript.StrategyScript{}
	fixture.strategyScriptRepository.EXPECT().Update(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, strategyScript strategyscript.StrategyScript) (strategyscript.StrategyScript, error) {
			written = strategyScript

			return strategyScript, nil
		}).Once()

	_, confirmError := fixture.revision.application.ConfirmPendingRevision(
		t.Context(), assistantViewerID, proposedPendingRevisionID)

	require.NoError(t, confirmError)
	assert.Equal(t, strategyscript.StrategyScript{
		ID: 1, OwnerID: assistantViewerID, Name: "六十根均線", Description: "收盤價的六十根均線",
		Script: "func Calculate() {}", ResultType: "floatList", MarketDataKind: "kCandle", Usage: "chart",
		Parameters: []strategyscript.StrategyScriptParameter{
			{Name: "lookback", Kind: "lookbackCount", DefaultValue: 60},
			{Name: "threshold", Kind: "number", DefaultValue: 0.5},
		},
	}, written)
}

func TestAStoredTradingStrategyRevisionIsWrittenAsItWasProposed(t *testing.T) {
	fixture := newTradingStrategyAssistantQueriesUnderTest(t)
	storedStrategy := aStoredTradingStrategy(assistantTradingStrategyID, "動能追蹤", assistantViewerID)
	fixture.tradingStrategyRepository.EXPECT().FindByID(mock.Anything, assistantTradingStrategyID).
		Return(storedStrategy, nil).Maybe()
	fixture.strategyBotRepository.EXPECT().ListByTradingStrategy(mock.Anything, assistantTradingStrategyID).
		Return([]strategybot.StrategyBot{}, nil).Maybe()
	proposal := aStoredPendingRevision(
		AssistantRevisionSubjectTradingStrategy, assistantTradingStrategyID, aStoredTradingStrategyRevision)
	proposal.SubjectUpdatedAt = storedStrategy.UpdatedAt
	fixture.revision.pendingRevisionRepository.EXPECT().FindByID(mock.Anything, proposedPendingRevisionID).
		Return(proposal, nil).Maybe()
	fixture.revision.pendingRevisionRepository.EXPECT().
		TransitionStatus(mock.Anything, proposedPendingRevisionID, "pending", "confirmed").Return(true, nil).Once()
	written := tradingstrategy.TradingStrategy{}
	fixture.tradingStrategyRepository.EXPECT().Save(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, tradingStrategy tradingstrategy.TradingStrategy) (tradingstrategy.TradingStrategy, error) {
			written = tradingStrategy

			return tradingStrategy, nil
		}).Once()

	_, confirmError := fixture.revision.application.ConfirmPendingRevision(
		t.Context(), assistantViewerID, proposedPendingRevisionID)

	require.NoError(t, confirmError)
	noChildren := []tradingstrategy.TradingStrategyConditionNode{}
	assert.Equal(t, tradingstrategy.TradingStrategy{
		ID: assistantTradingStrategyID, OwnerID: assistantViewerID, Name: "動能追蹤二", MarketDataKind: "kCandle",
		SignalSources: []tradingstrategy.TradingStrategySignalSource{
			{
				Label: "A", StrategyScriptID: 9, AggregationInterval: "1h",
				ParameterValues: []tradingstrategy.TradingStrategySignalSourceParameterValue{{Name: "lookback", Value: 30}},
			},
			{
				Label: "B", StrategyScriptID: 10, AggregationInterval: "1h",
				ParameterValues: []tradingstrategy.TradingStrategySignalSourceParameterValue{},
			},
		},
		ConditionNodes: []tradingstrategy.TradingStrategyConditionNode{
			{Side: "buy", Operator: "and", Children: []tradingstrategy.TradingStrategyConditionNode{
				{Side: "buy", Position: 0, SourceLabel: "A", ExpectedSignal: "buy", Children: noChildren},
				{Side: "buy", Position: 1, SourceLabel: "B", ExpectedSignal: "hold", Children: noChildren},
			}},
			{Side: "sell", SourceLabel: "A", ExpectedSignal: "sell", Children: noChildren},
		},
	}, written)
}
