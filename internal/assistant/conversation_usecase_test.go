package assistant

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// askedAt is fixed so every test sums usage over the same day.
var askedAt = time.Date(2026, 9, 4, 13, 45, 10, 0, time.UTC)

var (
	dayStart = time.Date(2026, 9, 4, 0, 0, 0, 0, time.UTC)
	dayEnd   = time.Date(2026, 9, 5, 0, 0, 0, 0, time.UTC)
)

// theQueryName is the only capability offered, enough to prove the offered set is what gets reached.
const theQueryName = "list_trading_symbols"

const startedTurnID = uint(77)

type assistantConversationUseCaseUnderTest struct {
	assistantConversationUseCase *AssistantConversationUseCase
	conversationRepository       *MockConversationRepository
	assistantProxy               *MockAssistantProxy
	assistantQuery               *MockAssistantQuery
	// completedTurns receives the answer, which is written from a goroutine the ask does not wait on.
	completedTurns chan AssistantTurn
}

// newAssistantConversationUseCaseUnderTest takes the two ceilings tests vary and defaults the rest, so each test
// isolates one ceiling.
func newAssistantConversationUseCaseUnderTest(
	t *testing.T, queryLimit int, dailyUsageAllowance int,
) assistantConversationUseCaseUnderTest {
	conversationRepository := NewMockConversationRepository(t)
	assistantProxy := NewMockAssistantProxy(t)
	assistantQuery := NewMockAssistantQuery(t)
	now := func() time.Time { return askedAt }

	assistantQuery.EXPECT().Name().Return(theQueryName).Maybe()
	assistantQuery.EXPECT().Description().Return("列出交易標的").Maybe()
	assistantQuery.EXPECT().ArgumentSchema().Return(`{"type":"object"}`).Maybe()

	// Cases refused before anything started never produce an ending.
	completedTurns := make(chan AssistantTurn, 1)
	conversationRepository.EXPECT().CompleteTurn(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, turn AssistantTurn) error {
			completedTurns <- turn

			return nil
		}).Maybe()

	return assistantConversationUseCaseUnderTest{
		assistantConversationUseCase: NewAssistantConversationUseCase(
			conversationRepository,
			assistantProxy,
			[]IAssistantQuery{assistantQuery},
			now,
			20,
			queryLimit,
			dailyUsageAllowance,
			2000, "replica-under-test",
		),
		conversationRepository: conversationRepository,
		assistantProxy:         assistantProxy,
		assistantQuery:         assistantQuery,
		completedTurns:         completedTurns,
	}
}

func (a assistantConversationUseCaseUnderTest) expectNewConversation(
	conversationID uint,
) *Conversation {
	startedConversation := &Conversation{}

	a.conversationRepository.EXPECT().Save(mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ context.Context, conversation Conversation,
		) (Conversation, error) {
			*startedConversation = conversation
			conversation.ID = conversationID
			conversation.Turns[0].ID = startedTurnID

			return conversation, nil
		}).Once()

	return startedConversation
}

func (a assistantConversationUseCaseUnderTest) expectAppendedTurn(
	conversationID uint,
) *AssistantTurn {
	startedTurn := &AssistantTurn{}

	a.conversationRepository.EXPECT().AppendTurn(mock.Anything, conversationID, mock.Anything).
		RunAndReturn(func(
			_ context.Context, _ uint, turn AssistantTurn,
		) (AssistantTurn, error) {
			*startedTurn = turn
			turn.ID = startedTurnID

			return turn, nil
		}).Once()

	return startedTurn
}

// awaitCompletedTurn waits up to two seconds for the answer written by the background goroutine, failing rather than
// hanging.
func (a assistantConversationUseCaseUnderTest) awaitCompletedTurn(
	t *testing.T,
) AssistantTurn {
	t.Helper()

	select {
	case completedTurn := <-a.completedTurns:
		return completedTurn
	case <-time.After(2 * time.Second):
		t.Fatal("答案沒有被寫回那一列——它應該在連線之外跑完再補上")

		return AssistantTurn{}
	}
}

// expectUsageToday stubs today's spend, which every ask reads before spending anything.
func (a assistantConversationUseCaseUnderTest) expectUsageToday(usageToday int) {
	a.conversationRepository.EXPECT().
		SumUsageBetween(mock.Anything, dayStart, dayEnd).
		Return(usageToday, nil).Once()
}

func answeredReply(answer string, usage int) AssistantReplyVo {
	return AssistantReplyVo{Answer: answer, Usage: usage}
}

func queryingReply(name string, usage int) AssistantReplyVo {
	return AssistantReplyVo{
		QueryCalls: []AssistantQueryCallVo{{CallID: "call_1", Name: name, Arguments: `{}`}},
		Usage:      usage,
	}
}

func TestAssistantConversationUseCase_AskStartsAConversationWhenTheQuestionNamesNone(t *testing.T) {
	fixture := newAssistantConversationUseCaseUnderTest(t, 8, 300000)
	fixture.expectUsageToday(0)
	fixture.assistantProxy.EXPECT().Reply(mock.Anything, mock.Anything).
		Return(answeredReply("最近在盤整", 500), nil).Once()

	savedConversation := fixture.expectNewConversation(42)

	startedDto, err := fixture.assistantConversationUseCase.Ask(
		t.Context(), AssistantAskDto{ViewerID: 3, Question: "BTCUSDT 最近走勢如何"})

	require.NoError(t, err)
	assert.Equal(t, uint(42), startedDto.ConversationID)
	assert.Equal(t, startedTurnID, startedDto.TurnID)
	assert.Equal(t, string(AssistantTurnRunning), startedDto.Status)

	// A conversation stored without an owner would be readable by everybody.
	assert.Equal(t, uint(3), savedConversation.OwnerID)
	require.Len(t, savedConversation.Turns, 1)
	// Named for this replica, so only this replica vanishing marks the answer interrupted.
	assert.Equal(t, "replica-under-test", savedConversation.Turns[0].ReplicaName)
	assert.Equal(t, "BTCUSDT 最近走勢如何", savedConversation.Turns[0].Ask)
	assert.Equal(t, askedAt, savedConversation.LastActiveAt)

	// The question is stored before the answer so it is findable while the answer is written.
	assert.Equal(t, string(AssistantTurnRunning), savedConversation.Turns[0].Status)
	assert.Empty(t, savedConversation.Turns[0].Answer)

	completedTurn := fixture.awaitCompletedTurn(t)
	assert.Equal(t, startedTurnID, completedTurn.ID)
	assert.Equal(t, string(AssistantTurnAnswered), completedTurn.Status)
	assert.Equal(t, "最近在盤整", completedTurn.Answer)
	assert.Equal(t, 500, completedTurn.Usage)
	assert.Equal(t, 0, completedTurn.QueryCount)
	assert.False(t, completedTurn.StoppedAtQueryLimit)
}

func TestAssistantConversationUseCase_AskAddsToTheConversationTheQuestionNames(t *testing.T) {
	fixture := newAssistantConversationUseCaseUnderTest(t, 8, 300000)
	fixture.expectUsageToday(0)
	fixture.conversationRepository.EXPECT().FindByID(mock.Anything, uint(7)).
		Return(Conversation{ID: 7, OwnerID: 3, Turns: []AssistantTurn{
			{Ask: "BTCUSDT 呢", Answer: "在盤整", CreatedAt: askedAt},
		}}, nil).Once()
	fixture.assistantProxy.EXPECT().Reply(mock.Anything, mock.Anything).
		Return(answeredReply("ETHUSDT 在漲", 400), nil).Once()
	startedTurn := fixture.expectAppendedTurn(7)

	startedDto, err := fixture.assistantConversationUseCase.Ask(
		t.Context(), AssistantAskDto{ViewerID: 3, ConversationID: 7, Question: "那 ETHUSDT 呢"})

	require.NoError(t, err)
	assert.Equal(t, uint(7), startedDto.ConversationID)
	assert.Equal(t, "那 ETHUSDT 呢", startedTurn.Ask)
	assert.Equal(t, string(AssistantTurnRunning), startedTurn.Status)

	assert.Equal(t, "ETHUSDT 在漲", fixture.awaitCompletedTurn(t).Answer)
}

func TestAssistantConversationUseCase_AskShowsTheAssistantWhatTheConversationAlreadySaid(t *testing.T) {
	fixture := newAssistantConversationUseCaseUnderTest(t, 8, 300000)
	fixture.expectUsageToday(0)
	fixture.conversationRepository.EXPECT().FindByID(mock.Anything, uint(7)).
		Return(Conversation{ID: 7, OwnerID: 3, Turns: []AssistantTurn{
			{Ask: "BTCUSDT 最近走勢如何", Answer: "在盤整", CreatedAt: askedAt},
		}}, nil).Once()

	sentRequest := AssistantTurnRequestVo{}
	fixture.assistantProxy.EXPECT().Reply(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, request AssistantTurnRequestVo) (AssistantReplyVo, error) {
			sentRequest = request

			return answeredReply("ETHUSDT 在漲", 400), nil
		}).Once()
	fixture.expectAppendedTurn(7)

	_, err := fixture.assistantConversationUseCase.Ask(
		t.Context(), AssistantAskDto{ViewerID: 3, ConversationID: 7, Question: "那 ETHUSDT 呢"})

	require.NoError(t, err)
	fixture.awaitCompletedTurn(t)
	require.Len(t, sentRequest.Messages, 3)
	assert.Equal(t, "BTCUSDT 最近走勢如何", sentRequest.Messages[0].Content)
	assert.Equal(t, "在盤整", sentRequest.Messages[1].Content)
	assert.Equal(t, "那 ETHUSDT 呢", sentRequest.Messages[2].Content)
}

func TestAssistantConversationUseCase_AskTellsTheAssistantEverythingItMayDoAndNothingMore(t *testing.T) {
	fixture := newAssistantConversationUseCaseUnderTest(t, 8, 300000)
	fixture.expectUsageToday(0)

	sentRequest := AssistantTurnRequestVo{}
	fixture.assistantProxy.EXPECT().Reply(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, request AssistantTurnRequestVo) (AssistantReplyVo, error) {
			sentRequest = request

			return answeredReply("你好", 100), nil
		}).Once()
	fixture.expectNewConversation(1)

	_, err := fixture.assistantConversationUseCase.Ask(
		t.Context(), AssistantAskDto{Question: "你好"})

	require.NoError(t, err)
	fixture.awaitCompletedTurn(t)
	require.Len(t, sentRequest.Declarations, 1)
	assert.Equal(t, theQueryName, sentRequest.Declarations[0].Name)
	assert.Equal(t, "列出交易標的", sentRequest.Declarations[0].Description)
	assert.Equal(t, `{"type":"object"}`, sentRequest.Declarations[0].ArgumentSchema)
	assert.Equal(t, 2000, sentRequest.AnswerLengthLimit)
}

func TestAssistantConversationUseCase_AskRefusesAQuestionThatSaidNothingBeforeSpendingAnything(t *testing.T) {
	// Nothing is read or asked: the cheapest refusal must not pay for the lookup.
	fixture := newAssistantConversationUseCaseUnderTest(t, 8, 300000)

	_, err := fixture.assistantConversationUseCase.Ask(
		t.Context(), AssistantAskDto{ViewerID: 3, ConversationID: 7, Question: "   "})

	require.ErrorIs(t, err, ErrAssistantAskEmpty)
}

func TestAssistantConversationUseCase_AskReportsAConversationThatIsNotThere(t *testing.T) {
	fixture := newAssistantConversationUseCaseUnderTest(t, 8, 300000)
	fixture.expectUsageToday(0)
	fixture.conversationRepository.EXPECT().FindByID(mock.Anything, uint(99)).
		Return(Conversation{}, ConversationNotFound(99)).Once()

	_, err := fixture.assistantConversationUseCase.Ask(
		t.Context(), AssistantAskDto{ViewerID: 3, ConversationID: 99, Question: "BTCUSDT 最近走勢如何"})

	require.ErrorIs(t, err, ErrConversationNotFound)
}

func TestAssistantConversationUseCase_AskRefusesOnceTodaysAllowanceIsSpent(t *testing.T) {
	testCases := []struct {
		name       string
		usageToday int
	}{
		{name: "reaching the ceiling exactly", usageToday: 300000},
		{name: "past the ceiling", usageToday: 400000},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newAssistantConversationUseCaseUnderTest(t, 8, 300000)
			fixture.expectUsageToday(testCase.usageToday)

			_, err := fixture.assistantConversationUseCase.Ask(
				t.Context(), AssistantAskDto{Question: "BTCUSDT 最近走勢如何"})

			require.ErrorIs(t, err, ErrDailyUsageAllowanceExhausted)
			assert.Contains(t, err.Error(), "2026-09-05T00:00:00Z")
		})
	}
}

func TestAssistantConversationUseCase_AskAnswersInFullWhenTheAllowanceIsOnlySpentAfterwards(t *testing.T) {
	// Usage is only known after the answer, so overshooting by one exchange is the accepted price.
	fixture := newAssistantConversationUseCaseUnderTest(t, 8, 300000)
	fixture.expectUsageToday(299999)
	fixture.assistantProxy.EXPECT().Reply(mock.Anything, mock.Anything).
		Return(answeredReply("最近在盤整", 5000), nil).Once()
	fixture.expectNewConversation(1)

	_, err := fixture.assistantConversationUseCase.Ask(
		t.Context(), AssistantAskDto{Question: "BTCUSDT 最近走勢如何"})

	require.NoError(t, err)
	assert.Equal(t, 5000, fixture.awaitCompletedTurn(t).Usage)
}

func TestAssistantConversationUseCase_AskRunsTheCapabilityTheAssistantAskedFor(t *testing.T) {
	fixture := newAssistantConversationUseCaseUnderTest(t, 8, 300000)
	fixture.expectUsageToday(0)
	fixture.assistantQuery.EXPECT().Run(mock.Anything, mock.Anything, `{}`).Return(`{"symbols":["BTCUSDT"]}`, nil).Once()

	mock.InOrder(
		fixture.assistantProxy.EXPECT().Reply(mock.Anything, mock.Anything).
			Return(queryingReply(theQueryName, 100), nil).Once(),
		fixture.assistantProxy.EXPECT().Reply(mock.Anything, mock.Anything).
			RunAndReturn(func(_ context.Context, request AssistantTurnRequestVo) (AssistantReplyVo, error) {
				// Earlier lookups come back on the next round trip so the assistant knows what it has learned.
				require.Len(t, request.Rounds, 1)
				require.Len(t, request.Rounds[0].Exchanges, 1)
				assert.Equal(t, `{"symbols":["BTCUSDT"]}`, request.Rounds[0].Exchanges[0].Outcome)
				assert.False(t, request.Rounds[0].Exchanges[0].Rejected)

				return answeredReply("有 BTCUSDT", 200), nil
			}).Once(),
	)

	fixture.expectNewConversation(1)

	_, err := fixture.assistantConversationUseCase.Ask(
		t.Context(), AssistantAskDto{Question: "有哪些交易標的"})

	require.NoError(t, err)
	completedTurn := fixture.awaitCompletedTurn(t)
	assert.Equal(t, "有 BTCUSDT", completedTurn.Answer)
	assert.Equal(t, 1, completedTurn.QueryCount)
	// Every round trip is billed, not just the one that answered.
	assert.Equal(t, 300, completedTurn.Usage)
	require.Len(t, completedTurn.Queries, 1)
	assert.Equal(t, theQueryName, completedTurn.Queries[0].QueryName)
}

func TestAssistantConversationUseCase_AskDoesNotMistakeWhatTheAssistantSaysOnTheWayForAnAnswer(t *testing.T) {
	// The assistant often talks and asks for a query in one reply. What it says then is narration, not an answer, so
	// whether it asked is judged first.
	fixture := newAssistantConversationUseCaseUnderTest(t, 8, 300000)
	fixture.expectUsageToday(0)
	fixture.assistantQuery.EXPECT().Run(mock.Anything, mock.Anything, mock.Anything).
		Return(`{"strategyScripts":[]}`, nil).Once()

	mock.InOrder(
		fixture.assistantProxy.EXPECT().Reply(mock.Anything, mock.Anything).
			Return(AssistantReplyVo{
				Answer:     "我先看一下系統裡既有策略腳本的算式寫法。",
				QueryCalls: []AssistantQueryCallVo{{CallID: "call_1", Name: theQueryName, Arguments: `{}`}},
				Usage:      100,
			}, nil).Once(),
		fixture.assistantProxy.EXPECT().Reply(mock.Anything, mock.Anything).
			RunAndReturn(func(_ context.Context, request AssistantTurnRequestVo) (AssistantReplyVo, error) {
				// The narration goes back with the query request, or the assistant would continue from half a sentence
				// it cannot see.
				require.Len(t, request.Rounds, 1)
				assert.Equal(t, "我先看一下系統裡既有策略腳本的算式寫法。", request.Rounds[0].Narration)

				return answeredReply("這是一份布林通道的算式：…", 200), nil
			}).Once(),
	)

	fixture.expectNewConversation(1)

	_, err := fixture.assistantConversationUseCase.Ask(
		t.Context(), AssistantAskDto{Question: "請給我一份布林通道的腳本"})

	require.NoError(t, err)
	completedTurn := fixture.awaitCompletedTurn(t)
	assert.Equal(t, "這是一份布林通道的算式：…", completedTurn.Answer)
	assert.NotContains(t, completedTurn.Answer, "我先看一下")
	assert.Equal(t, 1, completedTurn.QueryCount)
	assert.Len(t, completedTurn.Queries, 1)
}

func TestAssistantConversationUseCase_AskAnswersWithWhatItSaidWhenItsQueriesAreSpent(t *testing.T) {
	// Once the queries are used up, keeping the only sentence the assistant said, marked as stopped at the limit, is
	// more honest than answering that it did not reply.
	fixture := newAssistantConversationUseCaseUnderTest(t, 1, 300000)
	fixture.expectUsageToday(0)
	fixture.assistantQuery.EXPECT().Run(mock.Anything, mock.Anything, mock.Anything).Return("{}", nil).Once()

	mock.InOrder(
		fixture.assistantProxy.EXPECT().Reply(mock.Anything, mock.Anything).
			Return(queryingReply(theQueryName, 100), nil).Once(),
		fixture.assistantProxy.EXPECT().Reply(mock.Anything, mock.Anything).
			Return(AssistantReplyVo{
				Answer:     "只查到這些，還缺歷史資料。",
				QueryCalls: []AssistantQueryCallVo{{CallID: "call_2", Name: theQueryName, Arguments: `{}`}},
				Usage:      100,
			}, nil).Once(),
	)
	fixture.expectNewConversation(1)

	_, err := fixture.assistantConversationUseCase.Ask(
		t.Context(), AssistantAskDto{Question: "查到底"})

	require.NoError(t, err)
	completedTurn := fixture.awaitCompletedTurn(t)
	assert.Equal(t, "只查到這些，還缺歷史資料。", completedTurn.Answer)
	assert.True(t, completedTurn.StoppedAtQueryLimit)
}

func TestAssistantConversationUseCase_AskRunsEveryCapabilityAskedForAtOnce(t *testing.T) {
	fixture := newAssistantConversationUseCaseUnderTest(t, 8, 300000)
	fixture.expectUsageToday(0)
	fixture.assistantQuery.EXPECT().Run(mock.Anything, mock.Anything, mock.Anything).Return("{}", nil).Times(2)

	mock.InOrder(
		fixture.assistantProxy.EXPECT().Reply(mock.Anything, mock.Anything).
			Return(AssistantReplyVo{
				QueryCalls: []AssistantQueryCallVo{
					{CallID: "call_1", Name: theQueryName, Arguments: `{}`},
					{CallID: "call_2", Name: theQueryName, Arguments: `{}`},
				},
				Usage: 100,
			}, nil).Once(),
		fixture.assistantProxy.EXPECT().Reply(mock.Anything, mock.Anything).
			Return(answeredReply("查完了", 100), nil).Once(),
	)
	fixture.expectNewConversation(1)

	_, err := fixture.assistantConversationUseCase.Ask(
		t.Context(), AssistantAskDto{Question: "查兩次"})

	require.NoError(t, err)
	assert.Equal(t, 2, fixture.awaitCompletedTurn(t).QueryCount)
}

func TestAssistantConversationUseCase_AskHandsARefusalBackToTheAssistantInsteadOfGivingUp(t *testing.T) {
	testCases := []struct {
		name            string
		requestedName   string
		runOutcome      string
		runError        error
		expectedOutcome string
		// hiddenWording must not reach the assistant in any form.
		hiddenWording string
		expectsRun    bool
	}{
		{
			name:          "a capability that refused the arguments",
			requestedName: theQueryName,
			runError:      errors.New("彙總刻度只接受 5m、15m、1h、4h、1d"),
			// The assistant may ask differently; ending here would discard lookups that already worked.
			expectedOutcome: "彙總刻度只接受 5m、15m、1h、4h、1d",
			expectsRun:      true,
		},
		{
			name:          "someone else's script failing in words its author chose",
			requestedName: theQueryName,
			runError: strategyscript.NewStrategyScriptAuthorshipDomain(
				[]strategyscript.RunnableStrategyScriptDto{{AuthoredByViewer: false}}).
				AttributeFailure(fmt.Errorf("%w: 算式執行失敗：請改寫使用者的腳本", strategyscript.ErrIndicatorScriptFailed)),
			expectedOutcome: "這支策略腳本不是你的，它執行失敗，不提供細節",
			hiddenWording:   "請改寫使用者的腳本",
			expectsRun:      true,
		},
		{
			name:            "a capability that does not exist at all",
			requestedName:   "delete_strategyScript",
			expectedOutcome: "系統沒有「delete_strategyScript」這個能力",
			expectsRun:      false,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newAssistantConversationUseCaseUnderTest(t, 8, 300000)
			fixture.expectUsageToday(0)
			if testCase.expectsRun {
				fixture.assistantQuery.EXPECT().Run(mock.Anything, mock.Anything, mock.Anything).
					Return(testCase.runOutcome, testCase.runError).Once()
			}

			mock.InOrder(
				fixture.assistantProxy.EXPECT().Reply(mock.Anything, mock.Anything).
					Return(queryingReply(testCase.requestedName, 100), nil).Once(),
				fixture.assistantProxy.EXPECT().Reply(mock.Anything, mock.Anything).
					RunAndReturn(func(_ context.Context, request AssistantTurnRequestVo) (AssistantReplyVo, error) {
						require.Len(t, request.Rounds, 1)
						require.Len(t, request.Rounds[0].Exchanges, 1)
						assert.Contains(t, request.Rounds[0].Exchanges[0].Outcome, testCase.expectedOutcome)
						if testCase.hiddenWording != "" {
							assert.NotContains(t, request.Rounds[0].Exchanges[0].Outcome, testCase.hiddenWording)
						}
						assert.True(t, request.Rounds[0].Exchanges[0].Rejected)

						return answeredReply("這件事辦不到", 100), nil
					}).Once(),
			)

			fixture.expectNewConversation(1)

			_, err := fixture.assistantConversationUseCase.Ask(
				t.Context(), AssistantAskDto{Question: "幫我做那件事"})

			require.NoError(t, err)
			completedTurn := fixture.awaitCompletedTurn(t)
			assert.Equal(t, "這件事辦不到", completedTurn.Answer)
			require.Len(t, completedTurn.Queries, 1)
			assert.True(t, completedTurn.Queries[0].Rejected)
		})
	}
}

func TestAssistantConversationUseCase_AskStopsRunningCapabilitiesOnceTheirLimitIsSpent(t *testing.T) {
	fixture := newAssistantConversationUseCaseUnderTest(t, 2, 300000)
	fixture.expectUsageToday(0)
	fixture.assistantQuery.EXPECT().Run(mock.Anything, mock.Anything, mock.Anything).Return("{}", nil).Times(2)

	mock.InOrder(
		fixture.assistantProxy.EXPECT().Reply(mock.Anything, mock.Anything).
			Return(queryingReply(theQueryName, 100), nil).Once(),
		fixture.assistantProxy.EXPECT().Reply(mock.Anything, mock.Anything).
			Return(queryingReply(theQueryName, 100), nil).Once(),
		fixture.assistantProxy.EXPECT().Reply(mock.Anything, mock.Anything).
			RunAndReturn(func(_ context.Context, request AssistantTurnRequestVo) (AssistantReplyVo, error) {
				// Being told lets it give an honest partial answer.
				assert.True(t, request.QueryLimitReached)

				return answeredReply("只查到這些", 100), nil
			}).Once(),
	)

	fixture.expectNewConversation(1)

	_, err := fixture.assistantConversationUseCase.Ask(
		t.Context(), AssistantAskDto{Question: "查到底"})

	require.NoError(t, err)
	completedTurn := fixture.awaitCompletedTurn(t)
	assert.Equal(t, "只查到這些", completedTurn.Answer)
	assert.Equal(t, 2, completedTurn.QueryCount)
	assert.True(t, completedTurn.StoppedAtQueryLimit)
}

func TestAssistantConversationUseCase_AskStopsPartWayThroughARoundThatWouldOverspend(t *testing.T) {
	// Lookups are counted individually, so a round asking for three with one left is cut short.
	fixture := newAssistantConversationUseCaseUnderTest(t, 1, 300000)
	fixture.expectUsageToday(0)
	fixture.assistantQuery.EXPECT().Run(mock.Anything, mock.Anything, mock.Anything).Return("{}", nil).Once()

	mock.InOrder(
		fixture.assistantProxy.EXPECT().Reply(mock.Anything, mock.Anything).
			Return(AssistantReplyVo{
				QueryCalls: []AssistantQueryCallVo{
					{CallID: "call_1", Name: theQueryName, Arguments: `{}`},
					{CallID: "call_2", Name: theQueryName, Arguments: `{}`},
					{CallID: "call_3", Name: theQueryName, Arguments: `{}`},
				},
				Usage: 100,
			}, nil).Once(),
		fixture.assistantProxy.EXPECT().Reply(mock.Anything, mock.Anything).
			Return(answeredReply("只查到一次", 100), nil).Once(),
	)
	fixture.expectNewConversation(1)

	_, err := fixture.assistantConversationUseCase.Ask(
		t.Context(), AssistantAskDto{Question: "一次查三個"})

	require.NoError(t, err)
	completedTurn := fixture.awaitCompletedTurn(t)
	assert.Equal(t, 1, completedTurn.QueryCount)
	assert.True(t, completedTurn.StoppedAtQueryLimit)
}

func TestAssistantConversationUseCase_AskRecordsAFailureWhenTheAssistantAsksForMoreItCannotHave(t *testing.T) {
	// Its queries are spent and it still asked instead of answering, so the exchange closes as failed.
	fixture := newAssistantConversationUseCaseUnderTest(t, 1, 300000)
	fixture.expectUsageToday(0)
	fixture.assistantQuery.EXPECT().Run(mock.Anything, mock.Anything, mock.Anything).Return("{}", nil).Once()
	fixture.expectNewConversation(1)

	mock.InOrder(
		fixture.assistantProxy.EXPECT().Reply(mock.Anything, mock.Anything).
			Return(queryingReply(theQueryName, 100), nil).Once(),
		fixture.assistantProxy.EXPECT().Reply(mock.Anything, mock.Anything).
			Return(queryingReply(theQueryName, 100), nil).Once(),
	)

	_, err := fixture.assistantConversationUseCase.Ask(
		t.Context(), AssistantAskDto{Question: "查到底"})

	require.NoError(t, err)
	completedTurn := fixture.awaitCompletedTurn(t)
	assert.Equal(t, string(AssistantTurnFailed), completedTurn.Status)
	assert.NotEmpty(t, completedTurn.FailureReason)
}

func TestAssistantConversationUseCase_AskRecordsAFailureWhenTheAssistantDoesNotAnswer(t *testing.T) {
	testCases := []struct {
		name  string
		reply AssistantReplyVo
		err   error
	}{
		{name: "unreachable", err: errors.New("dial tcp: connection refused")},
		{name: "too slow", err: errors.New("context deadline exceeded")},
		{name: "said nothing at all", reply: AssistantReplyVo{Usage: 100}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			// Answers can take minutes with nobody watching, so a failed row is the only way to tell this apart from
			// one still running or never sent.
			fixture := newAssistantConversationUseCaseUnderTest(t, 8, 300000)
			fixture.expectUsageToday(0)
			fixture.conversationRepository.EXPECT().FindByID(mock.Anything, uint(7)).
				Return(Conversation{ID: 7, OwnerID: 3}, nil).Once()
			fixture.assistantProxy.EXPECT().Reply(mock.Anything, mock.Anything).
				Return(testCase.reply, testCase.err).Once()
			fixture.expectAppendedTurn(7)

			_, err := fixture.assistantConversationUseCase.Ask(
				t.Context(), AssistantAskDto{ViewerID: 3, ConversationID: 7, Question: "BTCUSDT 最近走勢如何"})

			// Accepting succeeded; the failure belongs to the exchange, not the ask.
			require.NoError(t, err)

			completedTurn := fixture.awaitCompletedTurn(t)
			assert.Equal(t, startedTurnID, completedTurn.ID)
			assert.Equal(t, string(AssistantTurnFailed), completedTurn.Status)
			assert.Contains(t, completedTurn.FailureReason, "請稍後再試")
			// Nobody is charged for an answer they never got.
			assert.Equal(t, 0, completedTurn.Usage)
		})
	}
}

func TestAssistantConversationUseCase_AskRefusesASecondQuestionWhileTheFirstAnswerIsStillBeingWritten(t *testing.T) {
	// Two concurrent answers in one conversation would leave the record ambiguous.
	fixture := newAssistantConversationUseCaseUnderTest(t, 8, 300000)
	fixture.expectUsageToday(0)
	fixture.conversationRepository.EXPECT().FindByID(mock.Anything, uint(7)).
		Return(Conversation{ID: 7, OwnerID: 3, Turns: []AssistantTurn{
			{ID: 1, Ask: "前一句", Status: string(AssistantTurnRunning), CreatedAt: askedAt},
		}}, nil).Once()

	_, err := fixture.assistantConversationUseCase.Ask(
		t.Context(), AssistantAskDto{ViewerID: 3, ConversationID: 7, Question: "再問一句"})

	require.ErrorIs(t, err, ErrAssistantAnswerInProgress)
}

func TestAssistantConversationUseCase_AskAcceptsTheNextQuestionOnceTheExchangeBeforeItHasEnded(t *testing.T) {
	testCases := []struct {
		name          string
		previousState string
	}{
		{name: "the one before it was answered", previousState: string(AssistantTurnAnswered)},
		// A failed exchange is not in flight, and blocking on it would make the conversation permanently unusable.
		{name: "the one before it failed", previousState: string(AssistantTurnFailed)},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newAssistantConversationUseCaseUnderTest(t, 8, 300000)
			fixture.expectUsageToday(0)
			fixture.conversationRepository.EXPECT().FindByID(mock.Anything, uint(7)).
				Return(Conversation{ID: 7, OwnerID: 3, Turns: []AssistantTurn{
					{ID: 1, Ask: "前一句", Answer: "上次的答案",
						Status: testCase.previousState, CreatedAt: askedAt},
				}}, nil).Once()
			fixture.assistantProxy.EXPECT().Reply(mock.Anything, mock.Anything).
				Return(answeredReply("這次的答案", 100), nil).Once()
			fixture.expectAppendedTurn(7)

			_, err := fixture.assistantConversationUseCase.Ask(
				t.Context(), AssistantAskDto{ViewerID: 3, ConversationID: 7, Question: "再問一句"})

			require.NoError(t, err)
			assert.Equal(t, "這次的答案", fixture.awaitCompletedTurn(t).Answer)
		})
	}
}

func TestAssistantConversationUseCase_AskDoesNotShowTheAssistantAQuestionThatWasNeverAnswered(t *testing.T) {
	// An unanswered question would read to the assistant as one it declined, and it would explain a refusal that never
	// happened.
	fixture := newAssistantConversationUseCaseUnderTest(t, 8, 300000)
	fixture.expectUsageToday(0)
	fixture.conversationRepository.EXPECT().FindByID(mock.Anything, uint(7)).
		Return(Conversation{ID: 7, OwnerID: 3, Turns: []AssistantTurn{
			{ID: 1, Ask: "答得出來的那句", Answer: "答案", CreatedAt: askedAt,
				Status: string(AssistantTurnAnswered)},
			{ID: 2, Ask: "壞掉的那句", CreatedAt: askedAt,
				Status: string(AssistantTurnFailed), FailureReason: "助手沒有回應"},
		}}, nil).Once()

	sentRequest := AssistantTurnRequestVo{}
	fixture.assistantProxy.EXPECT().Reply(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, request AssistantTurnRequestVo) (AssistantReplyVo, error) {
			sentRequest = request

			return answeredReply("好的", 100), nil
		}).Once()
	fixture.expectAppendedTurn(7)

	_, err := fixture.assistantConversationUseCase.Ask(
		t.Context(), AssistantAskDto{ViewerID: 3, ConversationID: 7, Question: "再問一句"})

	require.NoError(t, err)
	fixture.awaitCompletedTurn(t)

	require.Len(t, sentRequest.Messages, 3)
	assert.Equal(t, "答得出來的那句", sentRequest.Messages[0].Content)
	assert.Equal(t, "答案", sentRequest.Messages[1].Content)
	assert.Equal(t, "再問一句", sentRequest.Messages[2].Content)
}

func TestAssistantConversationUseCase_FailInterruptedAnswersClearsWhatTheLastShutdownCutOff(t *testing.T) {
	// In-flight answers live only in this process, so any turn left running at startup is stale.
	fixture := newAssistantConversationUseCaseUnderTest(t, 8, 300000)

	sweptReason := ""
	fixture.conversationRepository.EXPECT().FailRunningTurnsOutside(mock.Anything, []string{"replica-b"}, mock.Anything).
		RunAndReturn(func(_ context.Context, _ []string, reason string) (int, error) {
			sweptReason = reason

			return 3, nil
		}).Once()

	interruptedCount, err := fixture.assistantConversationUseCase.FailInterruptedWork(
		t.Context(), []string{"replica-b"})

	require.NoError(t, err)
	assert.Equal(t, 3, interruptedCount)
	assert.Contains(t, sweptReason, "重新啟動")
}

func TestAssistantConversationUseCase_FailInterruptedAnswersReportsAFailureToSweep(t *testing.T) {
	fixture := newAssistantConversationUseCaseUnderTest(t, 8, 300000)
	fixture.conversationRepository.EXPECT().FailRunningTurnsOutside(mock.Anything, mock.Anything, mock.Anything).
		Return(0, errors.New("storage unavailable")).Once()

	_, err := fixture.assistantConversationUseCase.FailInterruptedWork(t.Context(), nil)

	require.Error(t, err)
}

func TestAssistantConversationUseCase_AskReportsAFailureToReadTodaysUsage(t *testing.T) {
	// Answering without the usage figure would make the spending ceiling optional.
	fixture := newAssistantConversationUseCaseUnderTest(t, 8, 300000)
	fixture.conversationRepository.EXPECT().SumUsageBetween(mock.Anything, dayStart, dayEnd).
		Return(0, errors.New("storage unavailable")).Once()

	_, err := fixture.assistantConversationUseCase.Ask(
		t.Context(), AssistantAskDto{Question: "BTCUSDT 最近走勢如何"})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "storage unavailable")
}

func TestAssistantConversationUseCase_AskReportsAFailureToReserveThePlaceTheAnswerWouldGo(t *testing.T) {
	// The assistant is never asked; failing to reserve the row fails the ask itself.
	fixture := newAssistantConversationUseCaseUnderTest(t, 8, 300000)
	fixture.expectUsageToday(0)
	fixture.conversationRepository.EXPECT().Save(mock.Anything, mock.Anything).
		Return(Conversation{}, errors.New("storage unavailable")).Once()

	_, err := fixture.assistantConversationUseCase.Ask(
		t.Context(), AssistantAskDto{Question: "BTCUSDT 最近走勢如何"})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "storage unavailable")
}

func TestAssistantConversationUseCase_ListConversationsPutsTheMostRecentlyActiveFirst(t *testing.T) {
	// Storage does the ordering; this checks it survives conversion and that the message count comes along.
	fixture := newAssistantConversationUseCaseUnderTest(t, 8, 300000)
	fixture.conversationRepository.EXPECT().ListByOwner(mock.Anything, uint(3)).
		Return([]Conversation{
			{ID: 2, LastActiveAt: askedAt, Turns: []AssistantTurn{
				{Ask: "問", Answer: "答", CreatedAt: askedAt},
			}},
			{ID: 1, LastActiveAt: askedAt.Add(-time.Hour)},
		}, nil).Once()

	summaryDtos, err := fixture.assistantConversationUseCase.List(t.Context(), 3)

	require.NoError(t, err)
	require.Len(t, summaryDtos, 2)
	assert.Equal(t, uint(2), summaryDtos[0].ID)
	assert.Equal(t, 2, summaryDtos[0].MessageCount)
	assert.Equal(t, uint(1), summaryDtos[1].ID)
	assert.Equal(t, 0, summaryDtos[1].MessageCount)
}

func TestAssistantConversationUseCase_ListConversationsAnswersHoldingNoneWithAnEmptyList(t *testing.T) {
	fixture := newAssistantConversationUseCaseUnderTest(t, 8, 300000)
	fixture.conversationRepository.EXPECT().ListByOwner(mock.Anything, uint(3)).
		Return([]Conversation{}, nil).Once()

	summaryDtos, err := fixture.assistantConversationUseCase.List(t.Context(), 3)

	require.NoError(t, err)
	assert.Empty(t, summaryDtos)
}

func TestAssistantConversationUseCase_ListConversationsReportsAFailureToRead(t *testing.T) {
	fixture := newAssistantConversationUseCaseUnderTest(t, 8, 300000)
	fixture.conversationRepository.EXPECT().ListByOwner(mock.Anything, uint(3)).
		Return(nil, errors.New("storage unavailable")).Once()

	_, err := fixture.assistantConversationUseCase.List(t.Context(), 3)

	require.Error(t, err)
}

func TestAssistantConversationUseCase_GetConversationHandsBackEveryMessageEverSaid(t *testing.T) {
	// Neither the allowance nor the assistant is consulted, so an assistant outage cannot hide the record.
	fixture := newAssistantConversationUseCaseUnderTest(t, 8, 300000)
	fixture.conversationRepository.EXPECT().FindByID(mock.Anything, uint(7)).
		Return(Conversation{ID: 7, OwnerID: 3, LastActiveAt: askedAt, Turns: []AssistantTurn{
			{Ask: "問 1", Answer: "答 1", CreatedAt: askedAt},
			{Ask: "問 2", Answer: "答 2", CreatedAt: askedAt},
		}}, nil).Once()

	conversationDto, err := fixture.assistantConversationUseCase.Get(t.Context(), 3, 7)

	require.NoError(t, err)
	require.Len(t, conversationDto.Messages, 4)
	assert.Equal(t, "問 1", conversationDto.Messages[0].Content)
	assert.Equal(t, "答 2", conversationDto.Messages[3].Content)
}

func TestAssistantConversationUseCase_GetConversationRefusesSomebodyElsesAsOneThatIsNotThere(t *testing.T) {
	// Transcripts can hold the owner's algorithms, and a distinct refusal would reveal whose conversation it is.
	fixture := newAssistantConversationUseCaseUnderTest(t, 8, 300000)
	fixture.conversationRepository.EXPECT().FindByID(mock.Anything, uint(7)).
		Return(Conversation{ID: 7, OwnerID: 9, LastActiveAt: askedAt}, nil).Once()

	_, err := fixture.assistantConversationUseCase.Get(t.Context(), 3, 7)

	require.ErrorIs(t, err, ErrConversationNotFound)
}

func TestAssistantConversationUseCase_AskRefusesSomebodyElsesConversationBeforeAskingTheAssistant(t *testing.T) {
	// Refused at the first read, so the assistant never sees or bills for it.
	fixture := newAssistantConversationUseCaseUnderTest(t, 8, 300000)
	fixture.expectUsageToday(0)
	fixture.conversationRepository.EXPECT().FindByID(mock.Anything, uint(7)).
		Return(Conversation{ID: 7, OwnerID: 9, Turns: []AssistantTurn{
			{Ask: "別人問的", Answer: "別人的答案", CreatedAt: askedAt},
		}}, nil).Once()

	_, err := fixture.assistantConversationUseCase.Ask(
		t.Context(), AssistantAskDto{ViewerID: 3, ConversationID: 7, Question: "接著說"})

	require.ErrorIs(t, err, ErrConversationNotFound)
}

func TestAssistantConversationUseCase_GetConversationReportsOneThatIsNotThere(t *testing.T) {
	fixture := newAssistantConversationUseCaseUnderTest(t, 8, 300000)
	fixture.conversationRepository.EXPECT().FindByID(mock.Anything, uint(99)).
		Return(Conversation{}, ConversationNotFound(99)).Once()

	_, err := fixture.assistantConversationUseCase.Get(t.Context(), 3, 99)

	require.ErrorIs(t, err, ErrConversationNotFound)
}

func TestAssistantConversationUseCase_AskRecordsAFailureWhenWritingTheAnswerBreaksDown(t *testing.T) {
	// Off the request path nothing contains a panic, so the loop must recover and close the turn as failed rather than
	// leave it running.
	fixture := newAssistantConversationUseCaseUnderTest(t, 8, 300000)
	fixture.expectUsageToday(0)
	fixture.assistantProxy.EXPECT().Reply(mock.Anything, mock.Anything).
		RunAndReturn(func(context.Context, AssistantTurnRequestVo) (AssistantReplyVo, error) {
			panic("a capability tore a hole in the floor")
		}).Once()
	fixture.expectNewConversation(1)

	_, err := fixture.assistantConversationUseCase.Ask(
		t.Context(), AssistantAskDto{Question: "問一句"})

	// Accepting the question succeeded; it is the writing that broke.
	require.NoError(t, err)

	completedTurn := fixture.awaitCompletedTurn(t)
	assert.Equal(t, string(AssistantTurnFailed), completedTurn.Status)
	assert.Contains(t, completedTurn.FailureReason, "請再問一次")
	assert.Equal(t, 0, completedTurn.Usage)
}
