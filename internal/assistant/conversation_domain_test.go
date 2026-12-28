package assistant

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// conversationOf numbers its exchanges so a test can say which ones survive the trim.
func conversationOf(exchangeCount int) Conversation {
	turns := make([]AssistantTurn, 0, exchangeCount)
	for exchangeNumber := 1; exchangeNumber <= exchangeCount; exchangeNumber++ {
		turns = append(turns, AssistantTurn{
			Ask:       fmt.Sprintf("問題 %d", exchangeNumber),
			Answer:    fmt.Sprintf("回答 %d", exchangeNumber),
			CreatedAt: time.Date(2026, 9, 4, 10, exchangeNumber, 0, 0, time.UTC),
		})
	}

	return Conversation{
		ID:           7,
		LastActiveAt: time.Date(2026, 9, 4, 10, exchangeCount, 0, 0, time.UTC),
		Turns:        turns,
	}
}

func TestConversationDomain_ShowsTheAssistantAtMostTheRecentLimit(t *testing.T) {
	testCases := []struct {
		name                 string
		exchangeCount        int
		limit                int
		expectedMessageCount int
		expectedFirstContent string
		expectedLastContent  string
	}{
		{
			name: "well within the limit shows everything", exchangeCount: 3, limit: 20,
			expectedMessageCount: 6, expectedFirstContent: "問題 1", expectedLastContent: "回答 3",
		},
		{
			name: "exactly the limit shows everything", exchangeCount: 10, limit: 20,
			expectedMessageCount: 20, expectedFirstContent: "問題 1", expectedLastContent: "回答 10",
		},
		{
			// 13 exchanges are 26 messages, so the six oldest drop and the fourth exchange's question comes first.
			name: "past the limit shows only the most recent", exchangeCount: 13, limit: 20,
			expectedMessageCount: 20, expectedFirstContent: "問題 4", expectedLastContent: "回答 13",
		},
		{
			name: "a limit of one shows only the last thing said", exchangeCount: 3, limit: 1,
			expectedMessageCount: 1, expectedFirstContent: "回答 3", expectedLastContent: "回答 3",
		},
		{
			name: "a conversation with nothing in it shows nothing", exchangeCount: 0, limit: 20,
			expectedMessageCount: 0,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			conversationDomain := conversationOf(testCase.exchangeCount).ToDomain()

			recentMessages := conversationDomain.RecentMessages(testCase.limit)

			require.Len(t, recentMessages, testCase.expectedMessageCount)
			if testCase.expectedMessageCount == 0 {
				return
			}
			assert.Equal(t, testCase.expectedFirstContent, recentMessages[0].Content)
			assert.Equal(t, testCase.expectedLastContent, recentMessages[len(recentMessages)-1].Content)
		})
	}
}

func TestConversationDomain_ShowsTheAssistantOnlyQuestionsAndAnswers(t *testing.T) {
	// Earlier lookups are not resent; they were only needed while that answer was written.
	conversation := conversationOf(1)
	conversation.Turns[0].Queries = []AssistantQueryRecord{
		{Sequence: 1, QueryName: "get_k_candle_series", Outcome: "一大包 K 線"},
	}

	recentMessages := conversation.ToDomain().RecentMessages(20)

	require.Len(t, recentMessages, 2)
	assert.Equal(t, AssistantMessageRoleAsk, recentMessages[0].Role)
	assert.Equal(t, AssistantMessageRoleAnswer, recentMessages[1].Role)
	for _, message := range recentMessages {
		assert.NotContains(t, message.Content, "一大包 K 線")
	}
}

func TestConversationDomain_ToDtoKeepsEveryMessageEverSaid(t *testing.T) {
	// The assistant's memory is trimmed but the reader's record is not.
	conversationDto := conversationOf(13).ToDomain().ToDto()

	assert.Equal(t, uint(7), conversationDto.ID)
	require.Len(t, conversationDto.Messages, 26)
	assert.Equal(t, "問題 1", conversationDto.Messages[0].Content)
	assert.Equal(t, "ask", conversationDto.Messages[0].Role)
	assert.Equal(t, "answer", conversationDto.Messages[1].Role)
	assert.Equal(t, "回答 13", conversationDto.Messages[25].Content)
}

func TestConversationDomain_ToDtoHandsOutTimesInUniversalTime(t *testing.T) {
	conversation := conversationOf(1)
	elsewhere := time.FixedZone("UTC+8", 8*60*60)
	conversation.LastActiveAt = conversation.LastActiveAt.In(elsewhere)
	conversation.Turns[0].CreatedAt = conversation.Turns[0].CreatedAt.In(elsewhere)

	conversationDto := conversation.ToDomain().ToDto()

	assert.Equal(t, time.UTC, conversationDto.LastActiveAt.Location())
	assert.Equal(t, time.UTC, conversationDto.Messages[0].CreatedAt.Location())
}

func TestConversationDomain_ToSummaryDtoCountsWhatIsInIt(t *testing.T) {
	summaryDto := conversationOf(3).ToDomain().ToSummaryDto()

	assert.Equal(t, uint(7), summaryDto.ID)
	assert.Equal(t, 6, summaryDto.MessageCount)
	assert.Equal(t, time.Date(2026, 9, 4, 10, 3, 0, 0, time.UTC), summaryDto.LastActiveAt)
}

func TestConversationDomain_ToSummaryDtoCountsNothingAsNothing(t *testing.T) {
	summaryDto := conversationOf(0).ToDomain().ToSummaryDto()

	assert.Equal(t, 0, summaryDto.MessageCount)
}

// conversationEndingWith precedes the case's turn with one answered exchange, so tests also check finished ones are
// untouched.
func conversationEndingWith(turn AssistantTurn) Conversation {
	conversation := conversationOf(1)
	conversation.Turns[0].Status = string(AssistantTurnAnswered)
	conversation.Turns = append(conversation.Turns, turn)

	return conversation
}

func TestConversationDomain_ToDtoSaysWhatStateEachExchangeIsIn(t *testing.T) {
	// Unfinished exchanges must be shown with their state, or the reader sees a blank and asks again.
	testCases := []struct {
		name                  string
		turn                  AssistantTurn
		expectedMessageCount  int
		expectedLastRole      string
		expectedLastStatus    string
		expectedFailureReason string
	}{
		{
			name: "one still being written shows the question and no reply yet",
			turn: AssistantTurn{
				Ask: "還在跑的那句", Status: string(AssistantTurnRunning),
				CreatedAt: time.Date(2026, 9, 4, 10, 2, 0, 0, time.UTC),
			},
			expectedMessageCount: 3,
			expectedLastRole:     "ask",
			expectedLastStatus:   "running",
		},
		{
			name: "one that failed says why",
			turn: AssistantTurn{
				Ask: "壞掉的那句", Status: string(AssistantTurnFailed),
				FailureReason: "助手目前沒有回應，請稍後再試",
				CreatedAt:     time.Date(2026, 9, 4, 10, 2, 0, 0, time.UTC),
			},
			expectedMessageCount:  3,
			expectedLastRole:      "ask",
			expectedLastStatus:    "failed",
			expectedFailureReason: "助手目前沒有回應，請稍後再試",
		},
		{
			name: "one that was answered has both halves",
			turn: AssistantTurn{
				Ask: "答完的那句", Answer: "答案", Status: string(AssistantTurnAnswered),
				CreatedAt: time.Date(2026, 9, 4, 10, 2, 0, 0, time.UTC),
			},
			expectedMessageCount: 4,
			expectedLastRole:     "answer",
			expectedLastStatus:   "answered",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			conversationDto := conversationEndingWith(testCase.turn).ToDomain().ToDto()

			require.Len(t, conversationDto.Messages, testCase.expectedMessageCount)

			lastMessage := conversationDto.Messages[len(conversationDto.Messages)-1]
			assert.Equal(t, testCase.expectedLastRole, lastMessage.Role)
			assert.Equal(t, testCase.expectedLastStatus, lastMessage.Status)
			assert.Equal(t, testCase.expectedFailureReason, lastMessage.FailureReason)

			assert.Equal(t, "問題 1", conversationDto.Messages[0].Content)
			assert.Equal(t, "answered", conversationDto.Messages[0].Status)
		})
	}
}

func TestConversationDomain_DoesNotShowTheAssistantAQuestionThatWasNeverAnswered(t *testing.T) {
	// An unanswered question would read to the assistant as one it declined.
	conversation := conversationEndingWith(AssistantTurn{
		Ask: "壞掉的那句", Status: string(AssistantTurnFailed),
		FailureReason: "助手沒有回應",
		CreatedAt:     time.Date(2026, 9, 4, 10, 2, 0, 0, time.UTC),
	})

	recentMessages := conversation.ToDomain().RecentMessages(20)

	require.Len(t, recentMessages, 2)
	assert.Equal(t, "問題 1", recentMessages[0].Content)
	assert.Equal(t, "回答 1", recentMessages[1].Content)
}

func TestConversationDomain_KnowsWhetherAnAnswerIsStillBeingWritten(t *testing.T) {
	// Only an in-flight exchange blocks the next question; a failed one has nothing still being written.
	testCases := []struct {
		name             string
		status           string
		expectedInFlight bool
	}{
		{name: "one still being written", status: string(AssistantTurnRunning), expectedInFlight: true},
		{name: "one that was answered", status: string(AssistantTurnAnswered), expectedInFlight: false},
		{name: "one that failed", status: string(AssistantTurnFailed), expectedInFlight: false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			conversation := conversationEndingWith(AssistantTurn{
				Ask: "最後那句", Status: testCase.status,
				CreatedAt: time.Date(2026, 9, 4, 10, 2, 0, 0, time.UTC),
			})

			assert.Equal(t, testCase.expectedInFlight,
				conversation.ToDomain().HasAnswerInFlight())
		})
	}
}

func TestConversationDomain_ReadsAnExchangeStoredBeforeStatesExistedAsAnswered(t *testing.T) {
	// Legacy rows with no status and a full answer read as answered.
	conversationDto := conversationOf(1).ToDomain().ToDto()

	require.Len(t, conversationDto.Messages, 2)
	assert.Equal(t, "answered", conversationDto.Messages[0].Status)
	assert.Equal(t, "回答 1", conversationDto.Messages[1].Content)
}

func TestConversationDomain_ToDtoCarriesWhatAnAnswerCost(t *testing.T) {
	// This record is the only place the query counts survive.
	conversation := conversationEndingWith(AssistantTurn{
		Ask: "查到底", Answer: "只查到這些", Status: string(AssistantTurnAnswered),
		QueryCount: 40, StoppedAtQueryLimit: true, Usage: 12000,
		CreatedAt: time.Date(2026, 9, 4, 10, 2, 0, 0, time.UTC),
	})

	conversationDto := conversation.ToDomain().ToDto()

	require.Len(t, conversationDto.Messages, 4)
	answerMessage := conversationDto.Messages[3]
	assert.Equal(t, "answer", answerMessage.Role)
	assert.Equal(t, 40, answerMessage.QueryCount)
	assert.True(t, answerMessage.StoppedAtQueryLimit)
	assert.Equal(t, 12000, answerMessage.Usage)

	// Cost belongs to the answer, not the question.
	assert.Equal(t, 0, conversationDto.Messages[2].QueryCount)
	assert.Equal(t, 0, conversationDto.Messages[2].Usage)
}

func TestConversationDomain_ToDtoKeepsFinishedAndUnfinishedExchangesInOrder(t *testing.T) {
	// The unfinished exchange is read back in order as the last one, not hoisted or dropped.
	conversation := conversationOf(3)
	for index := range conversation.Turns {
		conversation.Turns[index].Status = string(AssistantTurnAnswered)
	}
	conversation.Turns = append(conversation.Turns, AssistantTurn{
		Ask: "還在跑的", Status: string(AssistantTurnRunning),
		CreatedAt: time.Date(2026, 9, 4, 10, 4, 0, 0, time.UTC),
	})

	conversationDto := conversation.ToDomain().ToDto()

	// Three finished exchanges of two messages, plus the unfinished question alone.
	require.Len(t, conversationDto.Messages, 7)
	assert.Equal(t, []string{
		"問題 1", "回答 1", "問題 2", "回答 2", "問題 3", "回答 3", "還在跑的",
	}, contentsOf(conversationDto.Messages))
	assert.Equal(t, "running", conversationDto.Messages[6].Status)
}

func contentsOf(messages []ConversationMessageDto) []string {
	contents := make([]string, 0, len(messages))
	for _, message := range messages {
		contents = append(contents, message.Content)
	}

	return contents
}

const theTurnID = uint(7)

func anExchange(queryLimit int) AssistantExchangeDomain {
	return NewAssistantExchangeDomain(
		"BTCUSDT 最近走勢如何",
		[]AssistantMessageVo{
			{Role: AssistantMessageRoleAsk, Content: "上次問的"},
			{Role: AssistantMessageRoleAnswer, Content: "上次答的"},
		},
		[]AssistantQueryDeclarationVo{{Name: "list_trading_symbols"}},
		queryLimit,
		2000,
	)
}

func aCall(name string) AssistantQueryCallVo {
	return AssistantQueryCallVo{CallID: "call_" + name, Name: name, Arguments: `{}`}
}

func aRound(outcomes ...AssistantQueryExchangeVo) []AssistantQueryExchangeVo {
	return outcomes
}

func anOutcome(name string, outcome string, rejected bool) AssistantQueryExchangeVo {
	return AssistantQueryExchangeVo{Call: aCall(name), Outcome: outcome, Rejected: rejected}
}

func TestAssistantExchangeDomain_RequestPutsTheQuestionAfterWhatCameBefore(t *testing.T) {
	request := anExchange(8).Request()

	require.Len(t, request.Messages, 3)
	assert.Equal(t, "上次問的", request.Messages[0].Content)
	assert.Equal(t, "上次答的", request.Messages[1].Content)
	assert.Equal(t, "BTCUSDT 最近走勢如何", request.Messages[2].Content)
	assert.Equal(t, AssistantMessageRoleAsk, request.Messages[2].Role)
	assert.Equal(t, 2000, request.AnswerLengthLimit)
	assert.False(t, request.QueryLimitReached)
	assert.Empty(t, request.Rounds)
}

func TestAssistantExchangeDomain_ShowsTheAssistantWhatItHasAlreadyLookedAt(t *testing.T) {
	exchange := anExchange(8).RecordRound("", aRound(
		anOutcome("list_trading_symbols", `{"symbols":["BTCUSDT"]}`, false)))

	request := exchange.Request()

	require.Len(t, request.Rounds, 1)
	require.Len(t, request.Rounds[0].Exchanges, 1)
	assert.Equal(t, "list_trading_symbols", request.Rounds[0].Exchanges[0].Call.Name)
	assert.Equal(t, `{"symbols":["BTCUSDT"]}`, request.Rounds[0].Exchanges[0].Outcome)
	assert.False(t, request.Rounds[0].Exchanges[0].Rejected)
}

func TestAssistantExchangeDomain_KeepsWhatTheAssistantSaidOnTheWay(t *testing.T) {
	// The thinking goes back with the query request, or the assistant's next round would continue from a thought it
	// cannot see.
	exchange := anExchange(8).RecordRound(
		"我先看一下系統裡既有策略腳本的算式寫法。",
		aRound(anOutcome("list_strategy_scripts", `{"strategyScripts":[]}`, false)))

	request := exchange.Request()

	require.Len(t, request.Rounds, 1)
	assert.Equal(t, "我先看一下系統裡既有策略腳本的算式寫法。", request.Rounds[0].Narration)
}

func TestAssistantExchangeDomain_KeepsOneRoundsLookupsTogether(t *testing.T) {
	// Asking three things in a round is still one round; sending them back apart would teach the assistant not to ask
	// several things at once.
	exchange := anExchange(8).RecordRound("一次查三件", aRound(
		anOutcome("list_trading_symbols", "{}", false),
		anOutcome("list_strategy_scripts", "{}", false),
		anOutcome("get_k_candles", "{}", false)))

	request := exchange.Request()

	require.Len(t, request.Rounds, 1)
	assert.Len(t, request.Rounds[0].Exchanges, 3)
}

func TestAssistantExchangeDomain_CountsEveryLookupInARound(t *testing.T) {
	// Queries are counted one by one, not by the round.
	exchange := anExchange(8).RecordRound("", aRound(
		anOutcome("a", "{}", false),
		anOutcome("b", "{}", false),
		anOutcome("c", "{}", false)))

	assert.Len(t, exchange.AllowedCalls([]AssistantQueryCallVo{
		aCall("d"), aCall("e"), aCall("f"), aCall("g"), aCall("h"), aCall("i"),
	}), 5)
	assert.Equal(t, 3, exchange.ToAnsweredTurn(theTurnID, "答完了").QueryCount)
}

func TestAssistantExchangeDomain_RecordsNothingForARoundThatLookedAtNothing(t *testing.T) {
	// A round without a query leaves no record.
	exchange := anExchange(8).RecordRound("只是說說話", aRound())

	assert.Empty(t, exchange.Request().Rounds)
	assert.Equal(t, 0, exchange.ToAnsweredTurn(theTurnID, "答完了").QueryCount)
}

func TestAssistantExchangeDomain_TellsTheAssistantWhenItsQueriesAreSpent(t *testing.T) {
	// Telling the assistant lets it answer with what it has instead of asking again.
	exchange := anExchange(1).RecordRound("", aRound(
		anOutcome("list_trading_symbols", "{}", false)))

	assert.Empty(t, exchange.AllowedCalls([]AssistantQueryCallVo{aCall("get_k_candles")}))
	assert.True(t, exchange.Request().QueryLimitReached)
}

func TestAssistantExchangeDomain_AllowsOnlyAsManyLookupsAsItHasLeft(t *testing.T) {
	// Asking for five with two left lets the first two through.
	exchange := anExchange(3).RecordRound("", aRound(anOutcome("a", "{}", false)))

	allowed := exchange.AllowedCalls([]AssistantQueryCallVo{
		aCall("b"), aCall("c"), aCall("d"), aCall("e"),
	})

	require.Len(t, allowed, 2)
	assert.Equal(t, "b", allowed[0].Name)
	assert.Equal(t, "c", allowed[1].Name)
}

func TestAssistantExchangeDomain_AllowsEveryLookupWhenThereIsRoom(t *testing.T) {
	allowed := anExchange(8).AllowedCalls([]AssistantQueryCallVo{aCall("a"), aCall("b")})

	assert.Len(t, allowed, 2)
}

func TestAssistantExchangeDomain_AddsUpWhatEveryRoundTripCost(t *testing.T) {
	// Lookup-only round trips still count toward usage.
	exchange := anExchange(8).RecordUsage(100).RecordUsage(150).RecordUsage(50)

	turn := exchange.ToAnsweredTurn(theTurnID, "答完了")

	assert.Equal(t, 300, turn.Usage)
}

func TestAssistantExchangeDomain_ToStartedTurnReservesThePlaceTheAnswerWillGo(t *testing.T) {
	// Written before the assistant is asked, so an in-progress answer is visible and a restart can sweep it up.
	exchange := anExchange(8)

	turn := exchange.ToStartedTurn(time.Date(2026, 9, 4, 10, 30, 0, 0, time.UTC), "replica-a")

	assert.Equal(t, "BTCUSDT 最近走勢如何", turn.Ask)
	assert.Equal(t, string(AssistantTurnRunning), turn.Status)
	// Named so only this replica vanishing can mark the answer interrupted.
	assert.Equal(t, "replica-a", turn.ReplicaName)
	assert.Empty(t, turn.Answer)
	assert.Equal(t, 0, turn.Usage)
	assert.Equal(t, time.Date(2026, 9, 4, 10, 30, 0, 0, time.UTC), turn.CreatedAt)
}

func TestAssistantExchangeDomain_ToFailedTurnChargesNobodyForAnAnswerTheyNeverGot(t *testing.T) {
	// A failed exchange records zero usage so repeated failures can't spend someone's daily allowance without an
	// answer.
	exchange := anExchange(8).RecordUsage(120).RecordRound("", aRound(
		anOutcome("list_trading_symbols", "{}", false)))

	turn := exchange.ToFailedTurn(theTurnID, "助手目前沒有回應，請稍後再試")

	assert.Equal(t, theTurnID, turn.ID)
	assert.Equal(t, string(AssistantTurnFailed), turn.Status)
	assert.Equal(t, "助手目前沒有回應，請稍後再試", turn.FailureReason)
	assert.Equal(t, 0, turn.Usage)
	assert.Empty(t, turn.Answer)
	assert.Empty(t, turn.Queries)
}

func TestAssistantExchangeDomain_ToAnsweredTurnIsWhatWillBeStored(t *testing.T) {
	exchange := anExchange(8).
		RecordUsage(120).
		RecordRound("", aRound(
			anOutcome("list_trading_symbols", `{"symbols":["BTCUSDT"]}`, false))).
		RecordRound("", aRound(
			anOutcome("get_k_candle_series", "彙總刻度只接受 5m、15m、1h、4h、1d", true)))

	turn := exchange.ToAnsweredTurn(theTurnID, "最近在盤整")

	assert.Equal(t, theTurnID, turn.ID)
	assert.Equal(t, "最近在盤整", turn.Answer)
	assert.Equal(t, string(AssistantTurnAnswered), turn.Status)
	assert.Equal(t, 120, turn.Usage)
	assert.Equal(t, 2, turn.QueryCount)
	assert.False(t, turn.StoppedAtQueryLimit)
	// The question was settled when the exchange began and isn't rewritten.
	assert.Empty(t, turn.Ask)

	require.Len(t, turn.Queries, 2)
	assert.Equal(t, 1, turn.Queries[0].Sequence)
	assert.Equal(t, "list_trading_symbols", turn.Queries[0].QueryName)
	assert.False(t, turn.Queries[0].Rejected)
	assert.Equal(t, 2, turn.Queries[1].Sequence)
	assert.Equal(t, "彙總刻度只接受 5m、15m、1h、4h、1d", turn.Queries[1].Outcome)
	assert.True(t, turn.Queries[1].Rejected)
}

func TestAssistantExchangeDomain_ToAnsweredTurnMarksAnAnswerThatRanOutOfQueries(t *testing.T) {
	// Recorded so an answer that stopped early is distinguishable from a poor one.
	exchange := anExchange(2).
		RecordRound("", aRound(anOutcome("list_trading_symbols", "{}", false))).
		RecordRound("", aRound(anOutcome("get_k_candles", "{}", false)))

	turn := exchange.ToAnsweredTurn(theTurnID, "只查到這些")

	assert.True(t, turn.StoppedAtQueryLimit)
	assert.Equal(t, 2, turn.QueryCount)
}

func TestAssistantExchangeDomain_ToStartedTurnStoresTheMomentInUniversalTime(t *testing.T) {
	elsewhere := time.FixedZone("UTC+8", 8*60*60)

	turn := anExchange(8).ToStartedTurn(time.Date(2026, 9, 4, 18, 0, 0, 0, elsewhere), "replica-a")

	assert.Equal(t, time.Date(2026, 9, 4, 10, 0, 0, 0, time.UTC), turn.CreatedAt.UTC())
	assert.Equal(t, time.UTC, turn.CreatedAt.Location())
}

func TestAssistantExchangeDomain_LeavesTheValueItWasAskedFromAlone(t *testing.T) {
	exchange := anExchange(8)

	recorded := exchange.RecordUsage(100).RecordRound("", aRound(
		anOutcome("list_trading_symbols", "{}", false)))

	assert.Empty(t, exchange.Request().Rounds)
	assert.Equal(t, 0, exchange.ToAnsweredTurn(theTurnID, "x").Usage)
	assert.Len(t, recorded.Request().Rounds, 1)
}

func TestDailyUsageAllowanceDomain_IsSpentOnceItIsReached(t *testing.T) {
	testCases := []struct {
		name              string
		allowance         int
		usageToday        int
		expectedExhausted bool
	}{
		{name: "nothing used yet", allowance: 300000, usageToday: 0, expectedExhausted: false},
		{name: "part way through the day", allowance: 300000, usageToday: 150000, expectedExhausted: false},
		{name: "one short of the ceiling", allowance: 300000, usageToday: 299999, expectedExhausted: false},
		{
			// The allowance is what may be used, not what may be exceeded.
			name: "reaching the ceiling exactly spends it", allowance: 300000, usageToday: 300000,
			expectedExhausted: true,
		},
		{name: "past the ceiling is spent too", allowance: 300000, usageToday: 400000, expectedExhausted: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			allowance := NewDailyUsageAllowanceDomain(
				testCase.allowance, time.Date(2026, 9, 4, 13, 45, 10, 0, time.UTC))

			assert.Equal(t, testCase.expectedExhausted, allowance.IsExhaustedBy(testCase.usageToday))
			assert.Equal(t, testCase.allowance, allowance.Allowance())
		})
	}
}

func TestDailyUsageAllowanceDomain_CutsTheDayAtUniversalMidnight(t *testing.T) {
	testCases := []struct {
		name               string
		now                time.Time
		expectedStartOfDay time.Time
		expectedResetsAt   time.Time
	}{
		{
			name:               "mid-afternoon",
			now:                time.Date(2026, 9, 4, 13, 45, 10, 0, time.UTC),
			expectedStartOfDay: time.Date(2026, 9, 4, 0, 0, 0, 0, time.UTC),
			expectedResetsAt:   time.Date(2026, 9, 5, 0, 0, 0, 0, time.UTC),
		},
		{
			// Midnight itself belongs to the day it opens, not the one it closed.
			name:               "midnight itself",
			now:                time.Date(2026, 9, 4, 0, 0, 0, 0, time.UTC),
			expectedStartOfDay: time.Date(2026, 9, 4, 0, 0, 0, 0, time.UTC),
			expectedResetsAt:   time.Date(2026, 9, 5, 0, 0, 0, 0, time.UTC),
		},
		{
			name:               "the last second of the day",
			now:                time.Date(2026, 9, 4, 23, 59, 59, 0, time.UTC),
			expectedStartOfDay: time.Date(2026, 9, 4, 0, 0, 0, 0, time.UTC),
			expectedResetsAt:   time.Date(2026, 9, 5, 0, 0, 0, 0, time.UTC),
		},
		{
			// The day is determined in UTC regardless of the instant's zone.
			name: "the same instant told in another zone",
			now: time.Date(2026, 9, 4, 21, 45, 10, 0,
				time.FixedZone("UTC+8", 8*60*60)),
			expectedStartOfDay: time.Date(2026, 9, 4, 0, 0, 0, 0, time.UTC),
			expectedResetsAt:   time.Date(2026, 9, 5, 0, 0, 0, 0, time.UTC),
		},
		{
			name:               "the last day of a month rolls into the next",
			now:                time.Date(2026, 9, 30, 12, 0, 0, 0, time.UTC),
			expectedStartOfDay: time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC),
			expectedResetsAt:   time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC),
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			allowance := NewDailyUsageAllowanceDomain(300000, testCase.now)

			assert.Equal(t, testCase.expectedStartOfDay, allowance.StartOfDay())
			assert.Equal(t, testCase.expectedResetsAt, allowance.ResetsAt())
		})
	}
}

func aPendingRevisionRow(id uint, status AssistantPendingRevisionStatusVo) AssistantPendingRevision {
	return AssistantPendingRevision{
		ID:          id,
		SubjectKind: string(AssistantRevisionSubjectStrategyScript),
		SubjectID:   1,
		SubjectName: "二十根均線",
		Content:     `{"strategyScriptId":1,"name":"六十根均線"}`,
		Status:      string(status),
		ProposedAt:  time.Date(2026, 9, 26, 8, 0, 0, 0, time.UTC),
	}
}

func TestConversationDomain_ToDtoCarriesEachExchangesProposalsOnItsLastMessage(t *testing.T) {
	testCases := []struct {
		name                    string
		status                  string
		expectedMessageCount    int
		expectedCarryingMessage int
	}{
		{name: "an answered exchange carries them on its answer", status: "answered",
			expectedMessageCount: 2, expectedCarryingMessage: 1},
		{name: "a failed exchange keeps them on its question", status: "failed",
			expectedMessageCount: 1, expectedCarryingMessage: 0},
		{name: "a running exchange shows them on its question already", status: "running",
			expectedMessageCount: 1, expectedCarryingMessage: 0},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			conversation := Conversation{Turns: []AssistantTurn{{
				Ask: "幫我把均線改成六十根", Answer: "已提出", Status: testCase.status,
				PendingRevisions: []AssistantPendingRevision{
					aPendingRevisionRow(70, AssistantPendingRevisionPending),
					aPendingRevisionRow(71, AssistantPendingRevisionConfirmed),
				},
			}}}

			messages := conversation.ToDomain().ToDto().Messages

			require.Len(t, messages, testCase.expectedMessageCount)
			for index, message := range messages {
				if index != testCase.expectedCarryingMessage {
					assert.Empty(t, message.PendingRevisions)
					continue
				}

				require.Len(t, message.PendingRevisions, 2)
				assert.Equal(t, uint(70), message.PendingRevisions[0].ID)
				assert.Equal(t, "strategyScript", message.PendingRevisions[0].SubjectKind)
				assert.Equal(t, "二十根均線", message.PendingRevisions[0].SubjectName)
				assert.JSONEq(t, `{"strategyScriptId":1,"name":"六十根均線"}`, string(message.PendingRevisions[0].Content))
				assert.Equal(t, "pending", message.PendingRevisions[0].Status)
				assert.Equal(t, time.Date(2026, 9, 26, 8, 0, 0, 0, time.UTC), message.PendingRevisions[0].ProposedAt)
				assert.Equal(t, "confirmed", message.PendingRevisions[1].Status)
			}
		})
	}
}

func TestConversationDomain_ToDtoCarriesNoProposalsWhenThereAreNone(t *testing.T) {
	conversationDto := conversationOf(1).ToDomain().ToDto()

	payload, err := json.Marshal(conversationDto)
	require.NoError(t, err)

	assert.NotContains(t, string(payload), "pendingRevisions")
}

func TestAssistantRevisionProposalDomain_WritesNowOnlyWhatTheAssistantCreatedHereAndNoBotUses(t *testing.T) {
	testCases := []struct {
		name                    string
		createdInConversation   bool
		botReferenceCount       int
		expectedAppliesDirectly bool
	}{
		{name: "created here and used by no bot", createdInConversation: true, botReferenceCount: 0, expectedAppliesDirectly: true},
		{name: "created here but used by a bot", createdInConversation: true, botReferenceCount: 1, expectedAppliesDirectly: false},
		{name: "not created here", createdInConversation: false, botReferenceCount: 0, expectedAppliesDirectly: false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			proposal := aProposal(testCase.botReferenceCount)

			proposalDomain := NewAssistantRevisionProposalDomain(
				proposal, testCase.createdInConversation, time.Now())

			assert.Equal(t, testCase.expectedAppliesDirectly, proposalDomain.AppliesDirectly())
		})
	}
}

func aProposal(botReferenceCount int) AssistantRevisionProposalDto {
	return AssistantRevisionProposalDto{
		ViewerID: 1, ConversationID: 5, TurnID: 50, SubjectKind: "strategyScript",
		Target:  strategyscript.RewriteTargetDto{ID: 1, Name: "二十根均線", BotReferenceCount: botReferenceCount},
		Content: `{}`,
	}
}
