package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/testsupport"
)

var chatAskedAt = time.Date(2026, 9, 4, 13, 45, 10, 0, time.UTC)

type chatRouterUnderTest struct {
	engine                 *gin.Engine
	conversationRepository *MockConversationRepository
	assistantProxy         *MockAssistantProxy
	// completedTurns receives the turn written back asynchronously; cases that let the answer start must wait for it
	// before teardown.
	completedTurns chan AssistantTurn
}

// newChatRouterUnderTest wires real services, mocking only storage, the assistant and the clock.
func newChatRouterUnderTest(t *testing.T) chatRouterUnderTest {
	gin.SetMode(gin.TestMode)
	conversationRepository := NewMockConversationRepository(t)
	assistantProxy := NewMockAssistantProxy(t)
	now := func() time.Time { return chatAskedAt }

	completedTurns := make(chan AssistantTurn, 1)
	conversationRepository.EXPECT().CompleteTurn(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, turn AssistantTurn) error {
			completedTurns <- turn

			return nil
		}).Maybe()

	assistantConversationHandler := NewAssistantConversationHandler(
		NewAssistantConversationUseCase(
			conversationRepository,
			assistantProxy,
			[]IAssistantQuery{},
			now,
			20, 8, 300000, 2000, "replica-under-test",
		))

	// The auth middleware is mounted as in production, since a conversation belongs to whoever asked.
	requiresSignIn := testsupport.DoorOpenFor(t, testsupport.SignedInViewerID)

	engine := gin.New()
	engine.POST("/chat", requiresSignIn, assistantConversationHandler.Ask)
	engine.GET("/chat/conversations", requiresSignIn, assistantConversationHandler.List)
	engine.GET("/chat/conversations/:id", requiresSignIn, assistantConversationHandler.Get)

	return chatRouterUnderTest{
		engine:                 engine,
		conversationRepository: conversationRepository,
		assistantProxy:         assistantProxy,
		completedTurns:         completedTurns,
	}
}

// awaitCompletedTurn waits for the answer, which is written back off the request.
func (c chatRouterUnderTest) awaitCompletedTurn(t *testing.T) AssistantTurn {
	t.Helper()

	select {
	case completedTurn := <-c.completedTurns:
		return completedTurn
	case <-time.After(2 * time.Second):
		t.Fatal("答案沒有被寫回那一列——它應該在請求結束之後才補上")

		return AssistantTurn{}
	}
}

func (c chatRouterUnderTest) send(
	method string, target string, body string,
) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, target, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", testsupport.SignedInProof)
	recorder := httptest.NewRecorder()
	c.engine.ServeHTTP(recorder, request)

	return recorder
}

func (c chatRouterUnderTest) expectUsageToday(usageToday int) {
	c.conversationRepository.EXPECT().
		SumUsageBetween(mock.Anything, mock.Anything, mock.Anything).
		Return(usageToday, nil).Once()
}

func TestAssistantConversationHandler_ChatAskAcceptsTheQuestionAndSaysWhereTheAnswerWillAppear(t *testing.T) {
	// 202 rather than 200: nothing is answered yet, and a 200 without an answer would render as an empty reply.
	fixture := newChatRouterUnderTest(t)
	fixture.expectUsageToday(0)
	fixture.assistantProxy.EXPECT().Reply(mock.Anything, mock.Anything).
		Return(AssistantReplyVo{Answer: "最近在盤整", Usage: 500}, nil).Once()
	fixture.conversationRepository.EXPECT().Save(mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ context.Context, conversation Conversation,
		) (Conversation, error) {
			conversation.ID = 42
			conversation.Turns[0].ID = 77

			return conversation, nil
		}).Once()

	recorder := fixture.send(http.MethodPost, "/chat", `{"question":"BTCUSDT 最近走勢如何"}`)

	require.Equal(t, http.StatusAccepted, recorder.Code)
	started := struct {
		ConversationID uint   `json:"conversationId"`
		TurnID         uint   `json:"turnId"`
		Status         string `json:"status"`
	}{}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &started))
	assert.Equal(t, uint(42), started.ConversationID)
	assert.Equal(t, uint(77), started.TurnID)
	assert.Equal(t, "running", started.Status)

	assert.Equal(t, "最近在盤整", fixture.awaitCompletedTurn(t).Answer)
}

func TestAssistantConversationHandler_ChatAskReportsABodyItCannotRead(t *testing.T) {
	fixture := newChatRouterUnderTest(t)

	recorder := fixture.send(http.MethodPost, "/chat", `{"question":`)

	assert.Equal(t, http.StatusBadRequest, recorder.Code)
}

func TestAssistantConversationHandler_ChatAskMapsEachRefusalOntoWhatTheReaderMustDoAboutIt(t *testing.T) {
	testCases := []struct {
		name               string
		body               string
		expectedStatusCode int
		arrange            func(fixture chatRouterUnderTest)
	}{
		{
			name:               "a question that said nothing is the sender's to fix",
			body:               `{"question":"   "}`,
			expectedStatusCode: http.StatusBadRequest,
			arrange:            func(chatRouterUnderTest) {},
		},
		{
			name:               "a conversation that is not there",
			body:               `{"conversationId":99,"question":"BTCUSDT 最近走勢如何"}`,
			expectedStatusCode: http.StatusNotFound,
			arrange: func(fixture chatRouterUnderTest) {
				fixture.expectUsageToday(0)
				fixture.conversationRepository.EXPECT().FindByID(mock.Anything, uint(99)).
					Return(Conversation{}, ConversationNotFound(99)).Once()
			},
		},
		{
			// Distinct from "try again shortly": this refusal lasts until tomorrow.
			name:               "today's allowance is spent",
			body:               `{"question":"BTCUSDT 最近走勢如何"}`,
			expectedStatusCode: http.StatusTooManyRequests,
			arrange: func(fixture chatRouterUnderTest) {
				fixture.expectUsageToday(300000)
			},
		},
		{
			// Unlike the others, this only needs the answer already being written to finish.
			name:               "an answer on that conversation is still being written",
			body:               `{"conversationId":7,"question":"再問一句"}`,
			expectedStatusCode: http.StatusConflict,
			arrange: func(fixture chatRouterUnderTest) {
				fixture.expectUsageToday(0)
				fixture.conversationRepository.EXPECT().FindByID(mock.Anything, uint(7)).
					Return(Conversation{
						ID: 7, OwnerID: testsupport.SignedInViewerID,
						Turns: []AssistantTurn{
							{ID: 1, Ask: "前一句", Status: "running", CreatedAt: chatAskedAt},
						},
					}, nil).Once()
			},
		},
		{
			name:               "anything else is a failure of this system",
			body:               `{"question":"BTCUSDT 最近走勢如何"}`,
			expectedStatusCode: http.StatusBadGateway,
			arrange: func(fixture chatRouterUnderTest) {
				fixture.conversationRepository.EXPECT().
					SumUsageBetween(mock.Anything, mock.Anything, mock.Anything).
					Return(0, errors.New("storage unavailable")).Once()
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newChatRouterUnderTest(t)
			testCase.arrange(fixture)

			recorder := fixture.send(http.MethodPost, "/chat", testCase.body)

			assert.Equal(t, testCase.expectedStatusCode, recorder.Code)
			assert.Contains(t, recorder.Body.String(), "message")
		})
	}
}

func TestAssistantConversationHandler_ChatListConversationsAnswersWhateverIsThere(t *testing.T) {
	fixture := newChatRouterUnderTest(t)
	fixture.conversationRepository.EXPECT().ListByOwner(mock.Anything, testsupport.SignedInViewerID).
		Return([]Conversation{
			{ID: 2, LastActiveAt: chatAskedAt},
			{ID: 1, LastActiveAt: chatAskedAt.Add(-time.Hour)},
		}, nil).Once()

	recorder := fixture.send(http.MethodGet, "/chat/conversations", "")

	require.Equal(t, http.StatusOK, recorder.Code)
	summaries := make([]struct {
		ID uint `json:"id"`
	}, 0)
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &summaries))
	require.Len(t, summaries, 2)
	assert.Equal(t, uint(2), summaries[0].ID)
}

func TestAssistantConversationHandler_ChatListConversationsAnswersHoldingNoneWithAnEmptyList(t *testing.T) {
	fixture := newChatRouterUnderTest(t)
	fixture.conversationRepository.EXPECT().ListByOwner(mock.Anything, testsupport.SignedInViewerID).
		Return([]Conversation{}, nil).Once()

	recorder := fixture.send(http.MethodGet, "/chat/conversations", "")

	require.Equal(t, http.StatusOK, recorder.Code)
	assert.JSONEq(t, `[]`, recorder.Body.String())
}

func TestAssistantConversationHandler_ChatListConversationsReportsAFailureToRead(t *testing.T) {
	fixture := newChatRouterUnderTest(t)
	fixture.conversationRepository.EXPECT().ListByOwner(mock.Anything, testsupport.SignedInViewerID).
		Return(nil, errors.New("storage unavailable")).Once()

	recorder := fixture.send(http.MethodGet, "/chat/conversations", "")

	assert.Equal(t, http.StatusBadGateway, recorder.Code)
}

func TestAssistantConversationHandler_ChatGetConversationHandsBackEveryMessage(t *testing.T) {
	fixture := newChatRouterUnderTest(t)
	fixture.conversationRepository.EXPECT().FindByID(mock.Anything, uint(7)).
		Return(Conversation{
			ID: 7, OwnerID: testsupport.SignedInViewerID, LastActiveAt: chatAskedAt,
			Turns: []AssistantTurn{{Ask: "問 1", Answer: "答 1", CreatedAt: chatAskedAt}},
		}, nil).Once()

	recorder := fixture.send(http.MethodGet, "/chat/conversations/7", "")

	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "問 1")
	assert.Contains(t, recorder.Body.String(), "答 1")
}

func TestAssistantConversationHandler_ChatGetConversationRefusesAnIdentifierThatIsNotOne(t *testing.T) {
	testCases := []struct {
		name string
		path string
	}{
		{name: "not a number", path: "/chat/conversations/abc"},
		{name: "zero names no conversation", path: "/chat/conversations/0"},
		{name: "negative", path: "/chat/conversations/-1"},
		{name: "too large to be held", path: "/chat/conversations/99999999999999999999"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newChatRouterUnderTest(t)

			recorder := fixture.send(http.MethodGet, testCase.path, "")

			assert.Equal(t, http.StatusBadRequest, recorder.Code)
			assert.Contains(t, recorder.Body.String(), "對話識別碼必須是正整數")
		})
	}
}

func TestAssistantConversationHandler_ChatGetConversationAnswersSomebodyElsesAsNotFound(t *testing.T) {
	// Same status as a nonexistent conversation, so identifiers don't reveal which ones exist.
	fixture := newChatRouterUnderTest(t)
	fixture.conversationRepository.EXPECT().FindByID(mock.Anything, uint(7)).
		Return(Conversation{
			ID: 7, OwnerID: testsupport.SignedInViewerID + 1, LastActiveAt: chatAskedAt,
			Turns: []AssistantTurn{{Ask: "別人問的", Answer: "別人的答案", CreatedAt: chatAskedAt}},
		}, nil).Once()

	recorder := fixture.send(http.MethodGet, "/chat/conversations/7", "")

	require.Equal(t, http.StatusNotFound, recorder.Code)
	assert.NotContains(t, recorder.Body.String(), "別人的答案")
}

func TestAssistantConversationHandler_ChatRefusesEveryRouteWithoutAProof(t *testing.T) {
	// The assistant acts as the caller, so every route must refuse a request without proof.
	testCases := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{name: "asking", method: http.MethodPost, path: "/chat", body: `{"question":"BTCUSDT 呢"}`},
		{name: "listing conversations", method: http.MethodGet, path: "/chat/conversations"},
		{name: "reading one conversation", method: http.MethodGet, path: "/chat/conversations/7"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newChatRouterUnderTest(t)

			request := httptest.NewRequest(testCase.method, testCase.path, strings.NewReader(testCase.body))
			request.Header.Set("Content-Type", "application/json")
			recorder := httptest.NewRecorder()
			fixture.engine.ServeHTTP(recorder, request)

			assert.Equal(t, http.StatusUnauthorized, recorder.Code)
		})
	}
}

func TestAssistantConversationHandler_ChatGetConversationReportsOneThatIsNotThere(t *testing.T) {
	fixture := newChatRouterUnderTest(t)
	fixture.conversationRepository.EXPECT().FindByID(mock.Anything, uint(99)).
		Return(Conversation{}, ConversationNotFound(99)).Once()

	recorder := fixture.send(http.MethodGet, "/chat/conversations/99", "")

	assert.Equal(t, http.StatusNotFound, recorder.Code)
}
