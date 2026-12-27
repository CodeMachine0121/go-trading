package assistant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/chartdrawing"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// Identifiers with a meaning in the storage of the assistant desk; any other one is not found.
const (
	deskViewersID   = uint(9)
	deskStrangersID = uint(10)
	deskInBotUseID  = uint(11)
	deskBrokenID    = uint(12)
)

var (
	deskNow       = time.Date(2026, 9, 17, 8, 30, 0, 0, time.UTC)
	errDeskBroken = errors.New("the database went away")
	// writtenFloat is a number outside quotes; money is always written inside them.
	writtenFloat = regexp.MustCompile(`([:\[,])(-?\d+\.\d+(?:e[-+]?\d+)?)`)
)

// assistantDesk is the whole feature behind its routes, with an assistant that asks for whatever a test wants and storage
// that writes down, in order, what it is given to keep.
type assistantDesk struct {
	router *gin.Engine
	lines  []string
	// calls are what the assistant asks for in its first reply; the second one answers.
	calls []AssistantQueryCallVo
	// firstRequest and secondRequest are what the assistant is told on its two round trips.
	firstRequest  AssistantTurnRequestVo
	secondRequest AssistantTurnRequestVo
	createdHere   bool
	revisions     map[uint]AssistantPendingRevision
	completed     chan struct{}
}

func (desk *assistantDesk) keep(what string, kept any) {
	written, marshalError := json.Marshal(kept)
	if marshalError != nil {
		panic(marshalError)
	}
	desk.lines = append(desk.lines, "  "+what+" "+string(written))
}

func newAssistantDesk(t *testing.T) *assistantDesk {
	t.Helper()
	controller := gomock.NewController(t)
	desk := &assistantDesk{revisions: map[uint]AssistantPendingRevision{}, completed: make(chan struct{}, 1)}
	now := func() time.Time { return deskNow }
	markets := market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}})

	candles := kcandle.NewMockKCandleRepository(controller)
	candles.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, query kcandle.KCandleQueryDomain, limit int) ([]kcandle.KCandle, error) {
			desk.lines = append(desk.lines, fmt.Sprintf("  reads candles of %s from %s to %s at most %d",
				query.Symbol(), query.StartTime().Format(time.RFC3339), query.EndTime().Format(time.RFC3339), limit))
			candles := make([]kcandle.KCandle, 0)
			for _, candle := range deskCandles() {
				if !candle.OpenTime.Before(query.StartTime()) && !candle.OpenTime.After(query.EndTime()) {
					candles = append(candles, candle)
				}
			}

			return candles, nil
		}).AnyTimes()
	candles.EXPECT().FindLatestBefore(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	candleDays := kcandle.NewMockKCandleSummaryDayRepository(controller)
	candleDays.EXPECT().FindDaysInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, nil).AnyTimes()

	symbols := tradingsymbol.NewMockTradingSymbolRepository(controller)
	symbols.EXPECT().FindAll(gomock.Any()).
		Return([]tradingsymbol.TradingSymbol{{Symbol: "BTCUSDT"}, {Symbol: "ETHUSDT"}}, nil).AnyTimes()
	symbols.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, symbol string) (tradingsymbol.TradingSymbol, bool, error) {
			return tradingsymbol.TradingSymbol{Symbol: symbol, Market: string(market.MarketCrypto)}, symbol == "BTCUSDT", nil
		}).AnyTimes()

	scripts := strategyscript.NewMockStrategyScriptRepository(t)
	scripts.EXPECT().FindOne(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, id uint) (strategyscript.StrategyScript, error) { return deskScript(id) }).Maybe()
	scripts.EXPECT().FindAllOwnedBy(mock.Anything, mock.Anything).RunAndReturn(
		func(context.Context, uint) ([]strategyscript.StrategyScript, error) {
			script, _ := deskScript(deskViewersID)

			return []strategyscript.StrategyScript{script}, nil
		}).Maybe()
	scripts.EXPECT().FindAllPublished(mock.Anything).Return(nil, nil).Maybe()
	scripts.EXPECT().Save(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, script strategyscript.StrategyScript) (strategyscript.StrategyScript, error) {
			desk.keep("saves script", script)
			script.ID = 90

			return script, nil
		}).Maybe()
	scripts.EXPECT().Update(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, script strategyscript.StrategyScript) (strategyscript.StrategyScript, error) {
			desk.keep("updates script", script)

			return script, nil
		}).Maybe()
	publishedScripts := strategyscript.NewMockPublishedStrategyScriptRepository(t)
	publishedScripts.EXPECT().FindOne(mock.Anything, mock.Anything).
		Return(strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished).Maybe()
	scriptAccess := strategyscript.NewStrategyScriptAccessUseCase(scripts, publishedScripts)

	bots := strategybot.NewMockStrategyBotRepository(controller)
	botsUsing := func(_ context.Context, id uint) ([]strategybot.StrategyBot, error) {
		if id == deskInBotUseID {
			return []strategybot.StrategyBot{{ID: 3, OwnerID: assistantViewerID, Name: "bot"}}, nil
		}

		return nil, nil
	}
	bots.EXPECT().FindAllByStrategyScript(gomock.Any(), gomock.Any()).DoAndReturn(botsUsing).AnyTimes()
	bots.EXPECT().FindAllByTradingStrategy(gomock.Any(), gomock.Any()).DoAndReturn(botsUsing).AnyTimes()
	botAccess := strategybot.NewStrategyBotAccessUseCase(bots, nil)

	strategies := tradingstrategy.NewMockTradingStrategyRepository(controller)
	strategies.EXPECT().FindOne(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, id uint) (tradingstrategy.TradingStrategy, error) { return deskStrategy(id) }).AnyTimes()
	strategies.EXPECT().FindAllByOwner(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, uint) ([]tradingstrategy.TradingStrategy, error) {
			strategy, _ := deskStrategy(deskViewersID)

			return []tradingstrategy.TradingStrategy{strategy}, nil
		}).AnyTimes()
	strategies.EXPECT().Save(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, strategy tradingstrategy.TradingStrategy) (tradingstrategy.TradingStrategy, error) {
			desk.keep("saves strategy", strategy)
			if strategy.ID == 0 {
				strategy.ID = 91
			}

			return strategy, nil
		}).AnyTimes()
	strategies.EXPECT().FindNamesByStrategyScript(gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	strategyUseCase := tradingstrategy.NewTradingStrategyUseCase(strategies, scriptAccess, botAccess)

	scriptRuns := indicator.NewMockIndicatorScriptProxy(controller)
	scriptRuns.EXPECT().Execute(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, script string, resultType strategyscript.IndicatorResultTypeDomain, kCandles []kcandle.KCandleVo,
			parameters strategyscript.StrategyScriptParametersDomain,
		) (map[string]indicator.IndicatorValueVo, error) {
			desk.lines = append(desk.lines, fmt.Sprintf(
				"  runs %q for %s over %d candles with %v", script, resultType.Value(), len(kCandles), parameters.ToDtos()))

			return map[string]indicator.IndicatorValueVo{}, errDeskBroken
		}).AnyTimes()
	scriptRuns.EXPECT().ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain, kCandles []kcandle.KCandleVo,
			_ strategyscript.StrategyScriptParametersDomain, _ indicator.IReplayProgressSink,
		) ([]map[string]indicator.IndicatorValueVo, error) {
			said := []position.SignalVo{position.SignalBuy, position.SignalSell}
			values := make([]map[string]indicator.IndicatorValueVo, 0, len(kCandles))
			for index := range kCandles {
				values = append(values, map[string]indicator.IndicatorValueVo{
					position.SignalIndicatorKey: {Signal: said[index%len(said)]}})
			}

			return values, nil
		}).AnyTimes()

	boards := chartdrawing.NewMockChartDrawingBoardRepository(controller)
	boards.EXPECT().FindOne(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, ownerID uint, boardMarket string, symbol string) (chartdrawing.ChartDrawingBoard, bool, error) {
			conversationID, turnID := uint(4), uint(40)

			return chartdrawing.ChartDrawingBoard{
				ID: 1, OwnerID: ownerID, Market: boardMarket, Symbol: symbol, Revision: 6, LastDrawingID: 2,
				Drawings: []chartdrawing.ChartDrawingDto{
					{ID: 1, Kind: "horizontalLine", Color: "red", LineWidth: 1, LineStyle: "solid", Visible: true, Source: "hand"},
					{ID: 2, Kind: "horizontalLine", Color: "red", LineWidth: 1, LineStyle: "solid", Visible: true,
						Source: "assistant", AssistantConversationID: &conversationID, AssistantTurnID: &turnID},
				},
			}, true, nil
		}).AnyTimes()
	boards.EXPECT().Save(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, board chartdrawing.ChartDrawingBoard, _ int64) (chartdrawing.ChartDrawingBoard, error) {
			board.UpdatedAt = time.Time{}
			desk.keep("saves board", board)

			return board, nil
		}).AnyTimes()

	candleUseCase := kcandle.NewKCandleUseCase(candles, candleDays, symbols, symbols, now, markets, queryMaxResults, nil)
	drawingLimits := chartdrawing.ChartDrawingLimitsVo{BoardCapacity: 5, BoardAnchorCapacity: 20, AssistantBatchCapacity: 3}

	gin.SetMode(gin.TestMode)
	desk.router = gin.New()
	Register(desk.router, Deps{
		Conversations:    desk.conversations(controller),
		PendingRevisions: desk.pendingRevisions(controller),
		CreatedSubjects:  desk.createdSubjects(controller),
		Assistant:        desk.assistant(controller),
		TradingSymbols: tradingsymbol.NewTradingSymbolUseCase(symbols, tradingsymbol.NewMockKCandleSymbolLister(controller),
			tradingsymbol.NewMockSymbolLookupProxy(controller), now, markets),
		KCandles: candleUseCase,
		Indicators: indicator.NewIndicatorCalculationUseCase(scriptAccess,
			indicator.NewSpotIndicatorCalculationUseCase(candles, candleDays, symbols, scriptRuns, now, markets, queryMaxResults, nil), nil),
		StrategyScripts: strategyscript.NewStrategyScriptUseCase(scripts, botAccess,
			tradingstrategy.NewTradingStrategyUseCase(strategies, nil, nil),
			strategyscript.NewMockSymbolScreeningProfileNameReader(t)),
		StrategyScriptAccess: scriptAccess,
		TradingStrategies:    strategyUseCase,
		TradingStrategyBacktests: backtest.NewTradingStrategyBacktestUseCase(strategyUseCase,
			backtest.NewBacktestSignalSourceUseCase(scriptAccess),
			backtest.NewBacktestUseCase(candles, scriptRuns, now, symbols, markets, queryMaxResults, 0), nil, time.Minute),
		ChartDrawings: chartdrawing.NewChartDrawingUseCase(boards, candleUseCase,
			contractkcandle.NewKCandleContractUseCase(contractkcandle.NewMockKCandleContractRepository(controller),
				contractkcandle.NewMockKCandleContractSummaryDayRepository(controller),
				tradingsymbol.NewMockContractTradingSymbolRepository(controller), now, markets, queryMaxResults, nil),
			drawingLimits),
		Now:                 now,
		CandleLimit:         3,
		ChartDrawingLimits:  drawingLimits,
		RecentMessageLimit:  3,
		QueryLimit:          1 << 20,
		DailyUsageAllowance: 1000,
		AnswerLengthLimit:   500,
		ReplicaName:         "replica-a",
		RequiresSignIn:      testsupport.DoorOpenFor(t, assistantViewerID),
	})

	return desk
}

// conversations keeps one conversation of the viewer's, with an answered, a failed and a proposing exchange, one still
// being answered and one of a stranger's.
func (desk *assistantDesk) conversations(controller *gomock.Controller) *MockConversationRepository {
	turns := []AssistantTurn{
		{ID: 31, Ask: "first question", Answer: "first answer", Status: "answered", Usage: 5, QueryCount: 1, CreatedAt: deskNow.Add(-3 * time.Hour)},
		{ID: 32, Ask: "second question", Status: "failed", FailureReason: "broke", CreatedAt: deskNow.Add(-2 * time.Hour)},
		{ID: 33, Ask: "third question", Answer: "third answer", Status: "answered", StoppedAtQueryLimit: true, CreatedAt: deskNow.Add(-time.Hour)},
	}
	conversations := NewMockConversationRepository(controller)
	conversations.EXPECT().SumUsageBetween(gomock.Any(), gomock.Any(), gomock.Any()).Return(999, nil).AnyTimes()
	conversations.EXPECT().FindOne(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, id uint) (Conversation, error) {
			switch id {
			case deskViewersID:
				return Conversation{ID: id, OwnerID: assistantViewerID, LastActiveAt: deskNow, Turns: turns}, nil
			case deskStrangersID:
				return Conversation{ID: id, OwnerID: assistantViewerID + 1, Turns: turns}, nil
			case deskInBotUseID:
				return Conversation{ID: id, OwnerID: assistantViewerID, Turns: []AssistantTurn{{ID: 34, Ask: "asked", Status: "running"}}}, nil
			case deskBrokenID:
				return Conversation{}, errDeskBroken
			}

			return Conversation{}, ConversationNotFound(id)
		}).AnyTimes()
	conversations.EXPECT().FindAllOwnedBy(gomock.Any(), gomock.Any()).
		Return([]Conversation{{ID: deskViewersID, OwnerID: assistantViewerID, LastActiveAt: deskNow, Turns: turns}}, nil).AnyTimes()
	conversations.EXPECT().Save(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, conversation Conversation) (Conversation, error) {
			desk.keep("saves conversation", conversation)
			conversation.ID, conversation.Turns[0].ID = 5, 50

			return conversation, nil
		}).AnyTimes()
	conversations.EXPECT().AppendTurn(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, conversationID uint, turn AssistantTurn) (AssistantTurn, error) {
			desk.keep(fmt.Sprintf("appends to conversation %d", conversationID), turn)
			turn.ID = 51

			return turn, nil
		}).AnyTimes()
	conversations.EXPECT().CompleteTurn(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, turn AssistantTurn) error {
			desk.keep("completes turn", turn)
			desk.completed <- struct{}{}

			return nil
		}).AnyTimes()

	return conversations
}

func (desk *assistantDesk) pendingRevisions(controller *gomock.Controller) *MockAssistantPendingRevisionRepository {
	revisions := NewMockAssistantPendingRevisionRepository(controller)
	revisions.EXPECT().Save(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, revision AssistantPendingRevision) (AssistantPendingRevision, error) {
			desk.keep("saves revision", revision)
			revision.ID = 70

			return revision, nil
		}).AnyTimes()
	revisions.EXPECT().FindOne(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, id uint) (AssistantPendingRevision, error) {
			if revision, found := desk.revisions[id]; found {
				return revision, nil
			}

			return AssistantPendingRevision{}, AssistantPendingRevisionNotFound(id)
		}).AnyTimes()
	revisions.EXPECT().TransitionStatus(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, id uint, from string, to string) (bool, error) {
			desk.lines = append(desk.lines, fmt.Sprintf("  revision %d goes from %s to %s", id, from, to))
			revision := desk.revisions[id]
			if revision.Status != from {
				return false, nil
			}
			revision.Status = to
			desk.revisions[id] = revision

			return true, nil
		}).AnyTimes()

	return revisions
}

func (desk *assistantDesk) createdSubjects(controller *gomock.Controller) *MockAssistantCreatedSubjectRepository {
	subjects := NewMockAssistantCreatedSubjectRepository(controller)
	subjects.EXPECT().Exists(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, uint, string, uint) (bool, error) { return desk.createdHere, nil }).AnyTimes()
	subjects.EXPECT().Save(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, subject AssistantCreatedSubject) error {
			desk.keep("remembers creation", subject)

			return nil
		}).AnyTimes()

	return subjects
}

func (desk *assistantDesk) assistant(controller *gomock.Controller) *MockAssistantProxy {
	assistant := NewMockAssistantProxy(controller)
	assistant.EXPECT().Reply(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, request AssistantTurnRequestVo) (AssistantReplyVo, error) {
			if len(request.Rounds) == 0 && len(desk.calls) > 0 {
				desk.firstRequest = request

				return AssistantReplyVo{Answer: "let me look", QueryCalls: desk.calls, Usage: 10}, nil
			}
			desk.secondRequest = request

			return AssistantReplyVo{Answer: "the answer", Usage: 7}, nil
		}).AnyTimes()

	return assistant
}

// send returns the status and the body of the answer to one request.
func (desk *assistantDesk) send(method string, target string, body string) string {
	request := httptest.NewRequest(method, target, strings.NewReader(body))
	request.Header.Set("Authorization", testsupport.SignedInProof)
	recorder := httptest.NewRecorder()
	desk.router.ServeHTTP(recorder, request)

	return fmt.Sprintf("%d %s", recorder.Code, recorder.Body.String())
}

// ask has the assistant call one tool, and returns what was written down and what the tool answered.
func (desk *assistantDesk) ask(tool string, arguments string) string {
	desk.calls, desk.lines = []AssistantQueryCallVo{{CallID: "call", Name: tool, Arguments: arguments}}, nil
	accepted := desk.send(http.MethodPost, "/chat", `{"question":" what now? "}`)
	if !strings.HasPrefix(accepted, "202") {
		return accepted
	}
	<-desk.completed

	kept := make([]string, 0, len(desk.lines))
	for _, line := range desk.lines {
		// The conversation around the call is the same every time, and recorded once.
		if !strings.HasPrefix(line, "  saves conversation") && !strings.HasPrefix(line, "  completes turn") {
			kept = append(kept, line)
		}
	}
	outcome := desk.secondRequest.Rounds[0].Exchanges[0]

	return strings.Join(append(kept, fmt.Sprintf("  rejected=%t %s", outcome.Rejected, outcome.Outcome)), "\n")
}

func deskCandles() []kcandle.KCandle {
	candles := make([]kcandle.KCandle, 0, 5)
	for hour, price := range []int64{100, 125, 100, 80, 100} {
		candle := kCandleAt(time.Date(2026, 9, 17, 3+hour, 0, 0, 0, time.UTC), strconv.FormatInt(price, 10))
		candle.High, candle.Low = decimal.NewFromInt(130), decimal.NewFromInt(80)
		candles = append(candles, candle)
	}

	return candles
}

func deskScript(id uint) (strategyscript.StrategyScript, error) {
	script := strategyscript.StrategyScript{
		ID: id, OwnerID: assistantViewerID, Name: "average", Description: "an average", Script: "the script",
		ResultType: "signal", MarketDataKind: "kCandle", Usage: "calculation", UpdatedAt: revisedSubjectChangedAt,
		Parameters: []strategyscript.StrategyScriptParameter{{Name: "lookback", Kind: "lookbackCount", DefaultValue: 20}},
	}
	switch id {
	case deskStrangersID:
		script.OwnerID++
	case deskViewersID, deskInBotUseID:
	case deskBrokenID:
		return strategyscript.StrategyScript{}, errDeskBroken
	default:
		return strategyscript.StrategyScript{}, strategyscript.ErrStrategyScriptNotFound
	}

	return script, nil
}

func deskStrategy(id uint) (tradingstrategy.TradingStrategy, error) {
	strategy := aStoredTradingStrategy(id, "momentum", assistantViewerID)
	strategy.MarketDataKind = "kCandle"
	switch id {
	case deskStrangersID:
		strategy.OwnerID++
	case deskViewersID, deskInBotUseID:
	case deskBrokenID:
		return tradingstrategy.TradingStrategy{}, errDeskBroken
	default:
		return tradingstrategy.TradingStrategy{}, tradingstrategy.ErrTradingStrategyNotFound
	}

	return strategy, nil
}

const (
	deskScriptFields   = `"name":"renamed","description":"new words","script":"new script","resultType":"signal","parameters":[{"name":"lookback","kind":"number","defaultValue":2.5}]`
	deskStrategyFields = `"name":"renamed","signalSources":[{"label":"A","strategyScriptId":9,"aggregationInterval":"1h","parameterValues":[{"name":"lookback","value":7}]}],` +
		`"buyCondition":{"operator":"and","conditions":[{"sourceLabel":"A","signal":"buy"},{"operator":"or","conditions":[{"sourceLabel":"A","signal":"buy"},{"sourceLabel":"A","signal":"hold"}]}]},` +
		`"sellCondition":{"sourceLabel":"A","signal":"sell"}`
	deskHours       = `"startTime":"2026-09-17T00:00:00Z","endTime":"2026-09-17T08:00:00+08:00"`
	deskReplayStart = `"tradingStrategyId":9,"symbol":"BTCUSDT","startTime":"2026-09-17T00:00:00Z","endTime":"2026-09-17T08:00:00Z"`
	deskPlace       = `"market":"spot","symbol":"BTCUSDT"`
	deskAnchor      = `{"openTime":"2026-09-17T03:00:00Z","price":"101.5"}`
)

// deskArguments are what the assistant sends to each tool besides what it sends to every one.
var deskArguments = map[string][]string{
	"get_k_candle_series": {
		`{"symbol":"BTCUSDT","interval":"5m",` + deskHours + `}`,
		`{"symbol":"BTCUSDT","interval":"5m","startTime":"2026-09-17T00:00:00Z","endTime":"2026-09-17T08:00:00Z"}`,
		`{"symbol":"BTCUSDT","interval":"1m","startTime":"2026-09-17T00:00:00Z","endTime":"2026-09-17T08:00:00Z","candleCount":2}`,
		`{"symbol":"BTCUSDT","interval":"1m","startTime":"2026-09-17T00:00:00Z","endTime":"2026-09-17T08:00:00Z","candleCount":4}`,
		`{"symbol":"BTCUSDT","interval":"1m","candleCount":-1}`, `{"symbol":"BTCUSDT","startTime":"yesterday"}`,
		`{"symbol":"BTCUSDT","startTime":"2026-09-17T00:00:00Z"}`, `{"candleCount":1.5}`, `{"candleCount":"3"}`,
	},
	"get_k_candles": {
		`{"symbol":"BTCUSDT","startTime":"2026-09-17T00:00:00Z","endTime":"2026-09-17T08:00:00Z"}`,
		`{"symbol":"BTCUSDT","startTime":"2026-09-17T00:00:00Z","endTime":"2026-09-17T08:00:00Z","candleCount":1}`,
		`{"symbol":"","startTime":"2026-09-17T00:00:00Z","endTime":"2026-09-17T08:00:00Z"}`,
		`{"symbol":"BTCUSDT","startTime":"2026-09-17T08:00:00Z","endTime":"2026-09-17T00:00:00Z"}`,
		`{"candleCount":-5}`, `{"startTime":"2026-09-17"}`, `{"startTime":"2026-09-17T00:00:00Z","endTime":"x"}`,
	},
	"calculate_indicator": {
		`{"symbol":"BTCUSDT","interval":"1h","strategyScriptId":9,"startTime":"2026-09-17T05:00:00Z","endTime":"2026-09-17T07:00:00Z"}`,
		`{"symbol":"BTCUSDT","interval":"1h","strategyScriptId":9,"startTime":"2026-09-17T05:00:00Z","parameterValues":[{"name":"lookback","value":2}]}`,
		`{"symbol":"BTCUSDT","interval":"1h","script":"own","resultType":"float","startTime":"2026-09-17T05:00:00Z","endTime":""}`,
		`{"symbol":"BTCUSDT","interval":"1h","script":"own","strategyScriptId":9,"startTime":"2026-09-17T05:00:00Z"}`,
		`{"symbol":"BTCUSDT","interval":"1h","strategyScriptId":10,"startTime":"2026-09-17T05:00:00Z"}`,
		`{"startTime":"x"}`, `{"startTime":"2026-09-17T05:00:00Z","endTime":"x"}`, `{"parameterValues":[{"value":"1"}]}`,
	},
	"get_strategy_script": {
		`{"strategyScriptId":9}`, `{"strategyScriptId":10}`, `{"strategyScriptId":12}`, `{"strategyScriptId":13}`,
		`{"strategyScriptId":-1}`, `{"strategyScriptId":"9"}`, `{"STRATEGYSCRIPTID":9}`, `{"strategyScriptId":9} trailing`,
	},
	"create_strategy_script": {
		`{` + deskScriptFields + `}`, `{"strategyScriptId":9,"extra":1,` + deskScriptFields + `}`, `{` + deskScriptFields + `}{}`,
		`{"name":" ","script":"x"}`, `{"parameters":{}}`, `{"parameters":[{"defaultValue":"a"}]}`,
	},
	"update_strategy_script": {
		`{"strategyScriptId":9,` + deskScriptFields + `}`, `{"strategyScriptId":11,` + deskScriptFields + `}`,
		`{"strategyScriptId":10,` + deskScriptFields + `}`, `{"strategyScriptId":13,` + deskScriptFields + `}`,
		`{"strategyScriptId":9,"extra":1,` + deskScriptFields + `}`, `{"strategyScriptId":9,` + deskScriptFields + `} `,
		`{"strategyScriptId":9,` + deskScriptFields + `}{}`, `{"strategyScriptId":9,` + deskScriptFields + `} trailing`,
		`{"strategyScriptId":9,` + deskScriptFields + `}]`, `{"parameters":[{"kind":1}]}`,
	},
	"get_trading_strategy": {
		`{"tradingStrategyId":9}`, `{"tradingStrategyId":10}`, `{"tradingStrategyId":12}`, `{"tradingStrategyId":13}`,
		`{"tradingStrategyId":1e3}`, `{"tradingStrategyId":true}`,
	},
	"create_trading_strategy": {
		`{` + deskStrategyFields + `}`, `{"tradingStrategyId":9,"extra":[],` + deskStrategyFields + `}`,
		`{"name":"no sources"}`, `{"buyCondition":[]}`, `{"buyCondition":{"conditions":[{"conditions":1}]}}`,
		`{"signalSources":[{"parameterValues":[{"value":"x"}]}]}`,
	},
	"update_trading_strategy": {
		`{"tradingStrategyId":9,` + deskStrategyFields + `}`, `{"tradingStrategyId":11,` + deskStrategyFields + `}`,
		`{"tradingStrategyId":10,` + deskStrategyFields + `}`, `{"tradingStrategyId":9,"extra":[],` + deskStrategyFields + `}`,
		`{"tradingStrategyId":9,` + deskStrategyFields + `},`, `{"tradingStrategyId":9,` + deskStrategyFields + `}}`,
		`{"buyCondition":{"conditions":[{"extra":1}]}}`, `{"signalSources":[1]}`,
	},
	"run_trading_strategy_backtest": {
		`{` + deskReplayStart + `,"initialCapital":"10000","positionSizingMode":"allIn"}`,
		`{` + deskReplayStart + `,"initialCapital":"10000","positionSizingMode":"fixedAmount","positionSizingValue":"500","stopLossPercentage":"0.05","takeProfitPercentage":"0.1","entryCostPercentage":"0.001","exitCostPercentage":"0.002","slippagePercentage":"0.0005"}`,
		`{` + deskReplayStart + `,"initialCapital":"a lot"}`, `{` + deskReplayStart + `,"initialCapital":"1e400"}`,
		`{` + deskReplayStart + `,"initialCapital":"1","slippagePercentage":"half"}`,
		`{"tradingStrategyId":13}`, `{"startTime":"yesterday"}`, `{"initialCapital":10000}`,
	},
	"create_chart_drawings": {
		`{` + deskPlace + `,"interval":"1h","drawings":[{"kind":"horizontalLine","anchors":[` + deskAnchor + `],"color":"red","lineWidth":2,"lineStyle":"dashed"}]}`,
		`{` + deskPlace + `,"interval":"1h","drawings":[]}`, `{` + deskPlace + `,"drawings":[{"kind":"circle"}]}`,
		`{` + deskPlace + `,"drawings":[{"anchors":[{"openTime":"noon"}]}]}`, `{"drawings":[{"anchors":[{"price":"abc"}]}]}`,
		`{"drawings":[{"anchors":[{"price":{}}]}]}`, `{"drawings":[{"lineWidth":"2"}]}`,
	},
	"list_chart_drawings":   {`{` + deskPlace + `}`, `{"market":"moon","symbol":"BTCUSDT"}`, `{"market":1}`},
	"remove_chart_drawings": {`{` + deskPlace + `,"drawingIds":[2]}`, `{` + deskPlace + `,"drawingIds":[1]}`, `{"drawingIds":[-1]}`, `{"drawingIds":2}`},
}

// argumentsForEveryTool are texts that are not the object a tool wants.
var argumentsForEveryTool = []string{
	``, ` `, `{}`, `null`, `[]`, `1`, `"text"`, `{`, `{"symbol":}`, `{} {}`, `{}x`, "{\"symbol\":\"\x01\"}", `{"symbol":["BTCUSDT"],"name":{}}`,
}

// TestTheAssistantFeatureAsWrittenDown records every tool as it is described to the assistant, what each answers to what
// it may be sent, and what a person reads and decides through the routes.
func TestTheAssistantFeatureAsWrittenDown(t *testing.T) {
	desk := newAssistantDesk(t)
	written := bytes.Buffer{}
	record := func(format string, values ...any) { fmt.Fprintf(&written, format+"\n", values...) }

	desk.calls = []AssistantQueryCallVo{{CallID: "a", Name: "list_trading_symbols"}, {CallID: "b", Name: "no_such_tool"}}
	record("asking a first question: %s", desk.send(http.MethodPost, "/chat", `{"question":" what now? "}`))
	<-desk.completed
	record("%s", strings.Join(desk.lines, "\n"))
	record("first told %+v limit=%t length=%d", desk.firstRequest.Messages, desk.firstRequest.QueryLimitReached, desk.firstRequest.AnswerLengthLimit)
	record("then told %+v %+v limit=%t", desk.secondRequest.Messages, desk.secondRequest.Rounds, desk.secondRequest.QueryLimitReached)
	declarations := desk.firstRequest.Declarations
	for _, declaration := range declarations {
		record("tool %s\n  %s\n  %s", declaration.Name, declaration.Description, declaration.ArgumentSchema)
	}

	for _, createdHere := range []bool{false, true} {
		desk.createdHere = createdHere
		for _, declaration := range declarations {
			for _, arguments := range append(append([]string{}, argumentsForEveryTool...), deskArguments[declaration.Name]...) {
				record("created here=%t %s %q\n%s", createdHere, declaration.Name, arguments, desk.ask(declaration.Name, arguments))
			}
		}
	}

	desk.calls = nil
	for _, conversationID := range []uint{deskViewersID, deskStrangersID, deskInBotUseID, deskBrokenID, 13} {
		desk.lines = nil
		answer := desk.send(http.MethodPost, "/chat", fmt.Sprintf(`{"conversationId":%d,"question":"and then?"}`, conversationID))
		if strings.HasPrefix(answer, "202") {
			<-desk.completed
			record("told %+v", desk.secondRequest.Messages)
		}
		record("asking on in conversation %d: %s\n%s", conversationID, answer, strings.Join(desk.lines, "\n"))
	}
	for _, target := range []string{"", "/9", "/10", "/12", "/13", "/0", "/-1", "/x", "/9223372036854775808", "/99999999999999999999"} {
		record("GET conversations%s: %s", target, desk.send(http.MethodGet, "/chat/conversations"+target, ""))
	}
	for _, body := range []string{``, `[]`, `{"question":"  "}`, `{"question":1}`, `{"conversationId":-1,"question":"x"}`} {
		record("asking %q: %s", body, desk.send(http.MethodPost, "/chat", body))
	}

	desk.recordDecisions(record)

	goldenPath := filepath.Join("testdata", "assistant_feature.golden.txt")
	// The last digits of a float differ between processors.
	recorded := writtenFloat.ReplaceAllStringFunc(written.String(), func(match string) string {
		figure, _ := strconv.ParseFloat(match[1:], 64)

		return match[:1] + strconv.FormatFloat(figure, 'g', 10, 64)
	})
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		require.NoError(t, os.MkdirAll(filepath.Dir(goldenPath), 0o755))
		require.NoError(t, os.WriteFile(goldenPath, []byte(recorded), 0o644))
	}
	golden, readError := os.ReadFile(goldenPath)
	require.NoError(t, readError)
	assert.Equal(t, string(golden), recorded)
}

// recordDecisions confirms and rejects every kind of proposal there can be.
func (desk *assistantDesk) recordDecisions(record func(format string, values ...any)) {
	scriptContent := func(id uint) string { return fmt.Sprintf(`{"strategyScriptId":%d,%s}`, id, deskScriptFields) }
	strategyContent := func(id uint) string { return fmt.Sprintf(`{"tradingStrategyId":%d,%s}`, id, deskStrategyFields) }
	strategyChangedAt := time.Date(2026, 9, 17, 8, 0, 0, 0, time.UTC)
	proposals := []AssistantPendingRevision{
		{SubjectKind: "strategyScript", Content: scriptContent(deskViewersID), SubjectUpdatedAt: revisedSubjectChangedAt},
		{SubjectKind: "strategyScript", Content: scriptContent(deskViewersID), SubjectUpdatedAt: deskNow},
		{SubjectKind: "strategyScript", Content: scriptContent(deskInBotUseID), SubjectUpdatedAt: revisedSubjectChangedAt},
		{SubjectKind: "strategyScript", Content: scriptContent(deskStrangersID), SubjectUpdatedAt: revisedSubjectChangedAt},
		{SubjectKind: "strategyScript", Content: scriptContent(deskBrokenID), SubjectUpdatedAt: revisedSubjectChangedAt},
		{SubjectKind: "strategyScript", Content: `{"strategyScriptId":9,"name":""}`, SubjectUpdatedAt: revisedSubjectChangedAt},
		{SubjectKind: "strategyScript", Content: `{"extra":1}`},
		{SubjectKind: "tradingStrategy", Content: strategyContent(deskViewersID), SubjectUpdatedAt: strategyChangedAt},
		{SubjectKind: "tradingStrategy", Content: strategyContent(13), SubjectUpdatedAt: strategyChangedAt},
		{SubjectKind: "somethingElse", Content: `{}`},
		{SubjectKind: "tradingStrategy", Content: `{}`, Status: "rejected"},
		{SubjectKind: "tradingStrategy", Content: `{}`, OwnerID: assistantViewerID + 1},
	}
	for index, proposal := range proposals {
		for _, decision := range []string{"confirm", "reject"} {
			proposal.ID, proposal.SubjectName, proposal.ProposedAt = 70, "average", deskNow
			if proposal.OwnerID == 0 {
				proposal.OwnerID = assistantViewerID
			}
			if proposal.Status == "" {
				proposal.Status = "pending"
			}
			desk.revisions[70], desk.lines = proposal, nil
			answer := desk.send(http.MethodPost, "/chat/pending-revisions/70/"+decision, "")
			record("%s proposal %d: %s\n%s", decision, index+1, answer, strings.Join(desk.lines, "\n"))
			desk.lines = nil
			record("and again: %s", desk.send(http.MethodPost, "/chat/pending-revisions/70/"+decision, ""))
		}
	}
	for _, id := range []string{"0", "-1", "x", "71", "9223372036854775808"} {
		record("confirm %s: %s", id, desk.send(http.MethodPost, "/chat/pending-revisions/"+id+"/confirm", ""))
	}
}
