package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/autoordertest"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/tradingsymboltest"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

const assistantTradingStrategyID = uint(11)

type tradingStrategyAssistantQueriesUnderTest struct {
	createAssistantQuery      *TradingStrategyCreateAssistantQuery
	updateAssistantQuery      *TradingStrategyUpdateAssistantQuery
	getAssistantQuery         *TradingStrategyGetAssistantQuery
	listAssistantQuery        *TradingStrategyListAssistantQuery
	tradingStrategyRepository *tradingstrategy.MockTradingStrategyRepository
	strategyBotRepository     *strategybot.MockStrategyBotRepository
	revision                  assistantRevisionUnderTest
}

// newTradingStrategyAssistantQueriesUnderTest mocks only storage, so the assistant is bound by every rule a person is.
func newTradingStrategyAssistantQueriesUnderTest(t *testing.T) tradingStrategyAssistantQueriesUnderTest {
	controller := gomock.NewController(t)

	tradingStrategyRepository := tradingstrategy.NewMockTradingStrategyRepository(controller)
	strategyBotRepository := strategybot.NewMockStrategyBotRepository(controller)
	strategyBotRunRecordRepository := strategybot.NewMockStrategyBotRunRecordRepository(controller)

	strategyScriptRepository := strategyscript.NewMockStrategyScriptRepository(controller)
	strategyScriptRepository.EXPECT().FindOne(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, id uint) (strategyscript.StrategyScript, error) {
			return strategyscript.StrategyScript{
				ID: id, OwnerID: assistantViewerID, Name: "均線", Script: "the script",
				ResultType: string(strategyscript.IndicatorResultTypeSignal),
				Parameters: []strategyscript.StrategyScriptParameter{
					{Name: "lookback", Kind: "lookbackCount", DefaultValue: 20},
				},
			}, nil
		}).AnyTimes()
	publishedStrategyScriptRepository := strategyscript.NewMockPublishedStrategyScriptRepository(controller)
	publishedStrategyScriptRepository.EXPECT().FindOne(gomock.Any(), gomock.Any()).
		Return(strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished).AnyTimes()

	tradingStrategyApplication := tradingstrategy.NewTradingStrategyApplication(
		tradingstrategy.NewTradingStrategyService(tradingStrategyRepository),
		strategyscript.NewStrategyScriptAccessUseCase(strategyScriptRepository, publishedStrategyScriptRepository),
		strategybot.NewStrategyBotService(
			strategyBotRepository, strategyBotRunRecordRepository,
			tradingsymbol.NewMockContractTradingSymbolRepository(controller),
			contractmarketdata.NewMockContractMaintenanceMarginTierRepository(controller),
			contractmarketdata.NewMockContractFundingRateSettlementRepository(controller), nil, autoordertest.NotInvolved(t), nil,
			testsupport.NeverReadsTime(t)),
	)

	revision := newAssistantRevisionUnderTest(controller, nil, tradingStrategyApplication)

	return tradingStrategyAssistantQueriesUnderTest{
		createAssistantQuery: NewTradingStrategyCreateAssistantQuery(
			tradingStrategyApplication, revision.application),
		updateAssistantQuery:      NewTradingStrategyUpdateAssistantQuery(revision.application),
		revision:                  revision,
		getAssistantQuery:         NewTradingStrategyGetAssistantQuery(tradingStrategyApplication),
		listAssistantQuery:        NewTradingStrategyListAssistantQuery(tradingStrategyApplication),
		tradingStrategyRepository: tradingStrategyRepository,
		strategyBotRepository:     strategyBotRepository,
	}
}

// aStoredTradingStrategy has a single hourly source A, buying on A's buy and selling on A's sell.
func aStoredTradingStrategy(id uint, name string, ownerID uint) tradingstrategy.TradingStrategy {
	return tradingstrategy.TradingStrategy{
		ID:        id,
		OwnerID:   ownerID,
		Name:      name,
		CreatedAt: time.Date(2026, 9, 17, 8, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 9, 17, 8, 0, 0, 0, time.UTC),
		SignalSources: []tradingstrategy.TradingStrategySignalSource{
			{
				ID: 20, TradingStrategyID: id, Label: "A",
				StrategyScriptID: 9, AggregationInterval: "1h",
				ParameterValues: []tradingstrategy.TradingStrategySignalSourceParameterValue{
					{Name: "lookback", Value: 20},
				},
			},
		},
		ConditionNodes: []tradingstrategy.TradingStrategyConditionNode{
			{ID: 30, TradingStrategyID: id, Side: "buy", SourceLabel: "A", ExpectedSignal: "buy"},
			{ID: 31, TradingStrategyID: id, Side: "sell", SourceLabel: "A", ExpectedSignal: "sell"},
		},
	}
}

// aWellFormedTradingStrategyArgument builds the same strategy as aStoredTradingStrategy.
const aWellFormedTradingStrategyArgument = `{
  "name": "動能追蹤",
  "signalSources": [
    {"label": "A", "strategyScriptId": 9, "aggregationInterval": "1h",
     "parameterValues": [{"name": "lookback", "value": 20}]}
  ],
  "buyCondition": {"sourceLabel": "A", "signal": "buy"},
  "sellCondition": {"sourceLabel": "A", "signal": "sell"}
}`

func TestTradingStrategyCreateAssistantQueryStoresItForWhoeverAskedTheAssistant(t *testing.T) {
	// The assistant cannot name an owner, so what it builds belongs to the asker.
	fixture := newTradingStrategyAssistantQueriesUnderTest(t)
	fixture.tradingStrategyRepository.EXPECT().
		Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, stored tradingstrategy.TradingStrategy) (tradingstrategy.TradingStrategy, error) {
			assert.Equal(t, assistantViewerID, stored.OwnerID)
			assert.Equal(t, "動能追蹤", stored.Name)
			stored.ID = assistantTradingStrategyID
			return stored, nil
		})

	outcome, runError := fixture.createAssistantQuery.Run(
		t.Context(), assistantOrigin, aWellFormedTradingStrategyArgument)

	require.NoError(t, runError)
	assert.Contains(t, outcome, "動能追蹤")
	assert.Contains(t, outcome, `"id":11`)
}

func TestTradingStrategyCreateAssistantQueryOffersNoWayToNameAnOwner(t *testing.T) {
	// The schema is the whole of what the assistant may send, so the missing owner field is checked there.
	fixture := newTradingStrategyAssistantQueriesUnderTest(t)

	assert.NotContains(t, fixture.createAssistantQuery.ArgumentSchema(), "ownerId")
	assert.NotContains(t, fixture.updateAssistantQuery.ArgumentSchema(), "ownerId")
}

func TestTradingStrategyCreateAssistantQueryHandsBackTheRefusalWhenTheNameIsTaken(t *testing.T) {
	// The assistant reads the refusal and can rename and retry.
	fixture := newTradingStrategyAssistantQueriesUnderTest(t)
	fixture.tradingStrategyRepository.EXPECT().
		Save(gomock.Any(), gomock.Any()).
		Return(tradingstrategy.TradingStrategy{}, fmt.Errorf(
			"%w: 交易策略名稱「動能追蹤」已被使用", tradingstrategy.ErrTradingStrategyNameConflict))

	_, runError := fixture.createAssistantQuery.Run(
		t.Context(), assistantOrigin, aWellFormedTradingStrategyArgument)

	require.ErrorIs(t, runError, tradingstrategy.ErrTradingStrategyNameConflict)
	assert.Contains(t, runError.Error(), "動能追蹤")
}

func TestTradingStrategyCreateAssistantQueryHandsBackTheRefusalWhenAConditionNamesAnUndeclaredLabel(t *testing.T) {
	// An undeclared source is the most likely assistant mistake, and the error tells it what to declare.
	fixture := newTradingStrategyAssistantQueriesUnderTest(t)
	fixture.tradingStrategyRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Times(0)

	_, runError := fixture.createAssistantQuery.Run(t.Context(), assistantOrigin, `{
      "name": "動能追蹤",
      "signalSources": [{"label": "A", "strategyScriptId": 9, "aggregationInterval": "1h"}],
      "buyCondition": {"sourceLabel": "C", "signal": "buy"},
      "sellCondition": {"sourceLabel": "A", "signal": "sell"}
    }`)

	require.Error(t, runError)
	assert.Contains(t, runError.Error(), "C")
}

func TestTradingStrategyCreateAssistantQueryRefusesArgumentsThatAreNotJson(t *testing.T) {
	fixture := newTradingStrategyAssistantQueriesUnderTest(t)

	_, runError := fixture.createAssistantQuery.Run(t.Context(), assistantOrigin, "not json")

	require.ErrorIs(t, runError, ErrAssistantQueryArgument)
}

func TestTradingStrategyUpdateAssistantQueryRewritesTheNamedOne(t *testing.T) {
	// Created by the assistant in this conversation and followed by no bot, so the rewrite needs no confirmation.
	fixture := newTradingStrategyAssistantQueriesUnderTest(t)
	*fixture.revision.createdInConversation = true
	fixture.tradingStrategyRepository.EXPECT().
		FindOne(gomock.Any(), assistantTradingStrategyID).
		Return(aStoredTradingStrategy(assistantTradingStrategyID, "動能追蹤", assistantViewerID), nil).
		AnyTimes()
	fixture.strategyBotRepository.EXPECT().
		FindAllByTradingStrategy(gomock.Any(), assistantTradingStrategyID).
		Return([]strategybot.StrategyBot{}, nil).AnyTimes()
	fixture.tradingStrategyRepository.EXPECT().
		Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, stored tradingstrategy.TradingStrategy) (tradingstrategy.TradingStrategy, error) {
			assert.Equal(t, assistantTradingStrategyID, stored.ID)
			assert.Equal(t, assistantViewerID, stored.OwnerID)
			return stored, nil
		})

	outcome, runError := fixture.updateAssistantQuery.Run(t.Context(), assistantOrigin, `{
      "tradingStrategyId": 11,
      "name": "動能追蹤",
      "signalSources": [{"label": "A", "strategyScriptId": 9, "aggregationInterval": "1h",
        "parameterValues": [{"name": "lookback", "value": 60}]}],
      "buyCondition": {"sourceLabel": "A", "signal": "buy"},
      "sellCondition": {"sourceLabel": "A", "signal": "sell"}
    }`)

	require.NoError(t, runError)
	assert.Contains(t, outcome, "動能追蹤")
}

func TestTradingStrategyUpdateAssistantQueryLeavesTheRewriteForTheOwnerOnceABotFollowsIt(t *testing.T) {
	// Even one the assistant just created is not rewritten behind a bot's back; the refusal comes at confirmation.
	fixture := newTradingStrategyAssistantQueriesUnderTest(t)
	*fixture.revision.createdInConversation = true
	fixture.tradingStrategyRepository.EXPECT().
		FindOne(gomock.Any(), assistantTradingStrategyID).
		Return(aStoredTradingStrategy(assistantTradingStrategyID, "動能追蹤", assistantViewerID), nil).
		AnyTimes()
	fixture.strategyBotRepository.EXPECT().
		FindAllByTradingStrategy(gomock.Any(), assistantTradingStrategyID).
		Return([]strategybot.StrategyBot{
			{ID: 3, Name: "夜班", TradingStrategyID: assistantTradingStrategyID, RunState: "stopped"},
		}, nil)
	fixture.revision.pendingRevisionRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, proposed AssistantPendingRevision) (AssistantPendingRevision, error) {
			proposed.ID = 70

			return proposed, nil
		})

	outcome, runError := fixture.updateAssistantQuery.Run(t.Context(), assistantOrigin, `{
      "tradingStrategyId": 11,
      "name": "動能追蹤",
      "signalSources": [{"label": "A", "strategyScriptId": 9, "aggregationInterval": "1h"}],
      "buyCondition": {"sourceLabel": "A", "signal": "buy"},
      "sellCondition": {"sourceLabel": "A", "signal": "sell"}
    }`)

	require.NoError(t, runError)
	assert.Contains(t, outcome, `"pendingRevisionId":70`)
	assert.Contains(t, outcome, `"status":"pending"`)
}

func TestTradingStrategyGetAssistantQueryReadsItInFull(t *testing.T) {
	// A full read is needed because a rewrite replaces everything.
	fixture := newTradingStrategyAssistantQueriesUnderTest(t)
	fixture.tradingStrategyRepository.EXPECT().
		FindOne(gomock.Any(), assistantTradingStrategyID).
		Return(aStoredTradingStrategy(assistantTradingStrategyID, "動能追蹤", assistantViewerID), nil)

	outcome, runError := fixture.getAssistantQuery.Run(
		t.Context(), assistantOrigin, `{"tradingStrategyId": 11}`)

	require.NoError(t, runError)
	assert.Contains(t, outcome, "動能追蹤")
	assert.Contains(t, outcome, `"sourceLabel":"A"`)
	assert.Contains(t, outcome, `"lookback"`)
}

func TestTradingStrategyGetAssistantQueryAnswersSomebodyElsesAsNotFound(t *testing.T) {
	fixture := newTradingStrategyAssistantQueriesUnderTest(t)
	fixture.tradingStrategyRepository.EXPECT().
		FindOne(gomock.Any(), assistantTradingStrategyID).
		Return(aStoredTradingStrategy(assistantTradingStrategyID, "別人的", assistantViewerID+1), nil)

	_, runError := fixture.getAssistantQuery.Run(
		t.Context(), assistantOrigin, `{"tradingStrategyId": 11}`)

	require.ErrorIs(t, runError, tradingstrategy.ErrTradingStrategyNotFound)
}

func TestTradingStrategyListAssistantQueryNamesEachOneWithItsCoarseness(t *testing.T) {
	// The coarseness is in the digest so the assistant can see which strategies it cannot replay without reading each in full.
	fixture := newTradingStrategyAssistantQueriesUnderTest(t)

	fixture.tradingStrategyRepository.EXPECT().
		FindAllByOwner(gomock.Any(), assistantViewerID).
		Return([]tradingstrategy.TradingStrategy{
			aStoredTradingStrategy(assistantTradingStrategyID, "動能追蹤", assistantViewerID),
		}, nil)

	outcome, runError := fixture.listAssistantQuery.Run(t.Context(), assistantOrigin, "")

	require.NoError(t, runError)

	digests := struct {
		TradingStrategies []struct {
			ID                   uint     `json:"id"`
			Name                 string   `json:"name"`
			SourceLabels         []string `json:"sourceLabels"`
			AggregationIntervals []string `json:"aggregationIntervals"`
		} `json:"tradingStrategies"`
	}{}
	require.NoError(t, json.Unmarshal([]byte(outcome), &digests))
	require.Len(t, digests.TradingStrategies, 1)
	assert.Equal(t, assistantTradingStrategyID, digests.TradingStrategies[0].ID)
	assert.Equal(t, "動能追蹤", digests.TradingStrategies[0].Name)
	assert.Equal(t, []string{"A"}, digests.TradingStrategies[0].SourceLabels)
	assert.Equal(t, []string{"1h"}, digests.TradingStrategies[0].AggregationIntervals)
}

func TestTradingStrategyListAssistantQueryAnswersHoldingNoneWithAnEmptyList(t *testing.T) {
	fixture := newTradingStrategyAssistantQueriesUnderTest(t)
	fixture.tradingStrategyRepository.EXPECT().
		FindAllByOwner(gomock.Any(), assistantViewerID).
		Return([]tradingstrategy.TradingStrategy{}, nil)

	outcome, runError := fixture.listAssistantQuery.Run(t.Context(), assistantOrigin, "")

	require.NoError(t, runError)
	assert.JSONEq(t, `{"tradingStrategies":[]}`, outcome)
}

func TestTradingStrategyAssistantQueriesAreNamedSoTheAssistantCanTellThemApart(t *testing.T) {
	fixture := newTradingStrategyAssistantQueriesUnderTest(t)

	assert.Equal(t, "create_trading_strategy", fixture.createAssistantQuery.Name())
	assert.Equal(t, "update_trading_strategy", fixture.updateAssistantQuery.Name())
	assert.Equal(t, "get_trading_strategy", fixture.getAssistantQuery.Name())
	assert.Equal(t, "list_trading_strategies", fixture.listAssistantQuery.Name())
}

func TestTradingStrategyCreateAssistantQueryHandsBackTheRefusalWhenASourceNamesAStrategyScriptItCannotSee(t *testing.T) {
	// Someone else's unpublished script reads as missing, so a strategy's sources can't probe other people's algorithms.
	controller := gomock.NewController(t)

	strategyScriptRepository := strategyscript.NewMockStrategyScriptRepository(controller)
	strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(9)).
		Return(strategyscript.StrategyScript{ID: 9, OwnerID: assistantViewerID + 1, Script: "別人的"}, nil)
	publishedStrategyScriptRepository := strategyscript.NewMockPublishedStrategyScriptRepository(controller)
	publishedStrategyScriptRepository.EXPECT().FindOne(gomock.Any(), gomock.Any()).
		Return(strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished).AnyTimes()

	tradingStrategyRepository := tradingstrategy.NewMockTradingStrategyRepository(controller)
	tradingStrategyRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Times(0)

	createAssistantQuery := NewTradingStrategyCreateAssistantQuery(
		tradingstrategy.NewTradingStrategyApplication(
			tradingstrategy.NewTradingStrategyService(tradingStrategyRepository),
			strategyscript.NewStrategyScriptAccessUseCase(
				strategyScriptRepository, publishedStrategyScriptRepository),
			strategybot.NewStrategyBotService(
				strategybot.NewMockStrategyBotRepository(controller),
				strategybot.NewMockStrategyBotRunRecordRepository(controller),
				tradingsymbol.NewMockContractTradingSymbolRepository(controller),
				contractmarketdata.NewMockContractMaintenanceMarginTierRepository(controller),
				contractmarketdata.NewMockContractFundingRateSettlementRepository(controller), nil, autoordertest.NotInvolved(t), nil,
				testsupport.NeverReadsTime(t)),
		),
		// Refused before anything is stored, so nothing is remembered as created.
		newAssistantRevisionUnderTest(controller, nil, nil).application)

	_, runError := createAssistantQuery.Run(
		t.Context(), assistantOrigin, aWellFormedTradingStrategyArgument)

	require.ErrorIs(t, runError, strategyscript.ErrStrategyScriptNotFound)
}

func TestTradingStrategyCreateAssistantQueryHandsBackTheRefusalWhenASourceSetsAKnobNobodyDeclared(t *testing.T) {
	// An undeclared knob is refused at save time by name, rather than failing when the script runs.
	fixture := newTradingStrategyAssistantQueriesUnderTest(t)
	fixture.tradingStrategyRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Times(0)

	_, runError := fixture.createAssistantQuery.Run(t.Context(), assistantOrigin, `{
      "name": "動能追蹤",
      "signalSources": [{"label": "A", "strategyScriptId": 9, "aggregationInterval": "1h",
        "parameterValues": [{"name": "這支腳本沒宣告過的參數", "value": 3}]}],
      "buyCondition": {"sourceLabel": "A", "signal": "buy"},
      "sellCondition": {"sourceLabel": "A", "signal": "sell"}
    }`)

	require.Error(t, runError)
	assert.Contains(t, runError.Error(), "這支腳本沒宣告過的參數")
}

// The schema offers no trading mode, since any choice would be refused.
func TestTradingStrategyWritingAssistantQueriesOfferNoTradingMode(t *testing.T) {
	fixture := newTradingStrategyAssistantQueriesUnderTest(t)

	for _, schema := range []string{
		fixture.createAssistantQuery.ArgumentSchema(),
		fixture.updateAssistantQuery.ArgumentSchema(),
	} {
		assert.NotContains(t, schema, "tradingMode")
		assert.NotContains(t, schema, "longShort")
		assert.NotContains(t, schema, "shortOnly")
		assert.NotContains(t, schema, "leveragedLong")
	}
}

// A trading strategy holds no trading mode; the bot running it does, so the list must not promise one.
func TestTradingStrategyListAssistantQueryPromisesNoTradingMode(t *testing.T) {
	fixture := newTradingStrategyAssistantQueriesUnderTest(t)

	assert.NotContains(t, fixture.listAssistantQuery.Description(), "交易模式")
}

// replayNow sits well after every stretch starting at replayStart, so none reaches into an unfinished interval.
var (
	replayStart = time.Date(2026, 9, 10, 0, 0, 0, 0, time.UTC)
	replayNow   = time.Date(2026, 9, 17, 0, 0, 0, 0, time.UTC)
)

type tradingStrategyBacktestAssistantQueryUnderTest struct {
	backtestAssistantQuery    *TradingStrategyBacktestAssistantQuery
	tradingStrategyRepository *tradingstrategy.MockTradingStrategyRepository
	kCandleRepository         *kcandle.MockKCandleRepository
	indicatorScriptProxy      *indicator.MockIndicatorScriptProxy
}

// newTradingStrategyBacktestAssistantQueryUnderTest mocks only storage and script execution, so the assistant runs the same replay a person does.
func newTradingStrategyBacktestAssistantQueryUnderTest(
	t *testing.T,
) tradingStrategyBacktestAssistantQueryUnderTest {
	return newTradingStrategyBacktestAssistantQueryAllowing(t, time.Minute)
}

func newTradingStrategyBacktestAssistantQueryAllowing(
	t *testing.T, onDemandAllowance time.Duration,
) tradingStrategyBacktestAssistantQueryUnderTest {
	controller := gomock.NewController(t)

	kCandleRepository := kcandle.NewMockKCandleRepository(controller)
	indicatorScriptProxy := indicator.NewMockIndicatorScriptProxy(controller)
	now := func() time.Time { return replayNow }

	tradingStrategyRepository := tradingstrategy.NewMockTradingStrategyRepository(controller)
	strategyScriptRepository := strategyscript.NewMockStrategyScriptRepository(controller)
	strategyScriptRepository.EXPECT().FindOne(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, id uint) (strategyscript.StrategyScript, error) {
			return strategyscript.StrategyScript{
				ID: id, OwnerID: assistantViewerID, Script: "the script",
			}, nil
		}).AnyTimes()
	publishedStrategyScriptRepository := strategyscript.NewMockPublishedStrategyScriptRepository(controller)
	publishedStrategyScriptRepository.EXPECT().FindOne(gomock.Any(), gomock.Any()).
		Return(strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished).AnyTimes()

	tradingStrategyBacktestApplication := backtest.NewTradingStrategyBacktestApplication(
		tradingstrategy.NewTradingStrategyService(tradingStrategyRepository),
		backtest.NewBacktestSignalSourceService(strategyscript.NewStrategyScriptAccessUseCase(strategyScriptRepository, publishedStrategyScriptRepository)),
		backtest.NewBacktestService(
			kCandleRepository, indicatorScriptProxy, now, tradingsymboltest.Unregistered(t), testsupport.CryptoOnlyMarketCatalog(), queryMaxResults, 0), nil, nil, nil, nil, nil, onDemandAllowance)

	return tradingStrategyBacktestAssistantQueryUnderTest{
		backtestAssistantQuery: NewTradingStrategyBacktestAssistantQuery(
			tradingStrategyBacktestApplication),
		tradingStrategyRepository: tradingStrategyRepository,
		kCandleRepository:         kCandleRepository,
		indicatorScriptProxy:      indicatorScriptProxy,
	}
}

// aReplayableTradingStrategy has one source A per interval, buying on A's buy and selling on A's sell; two intervals trigger the mismatch refusal.
func aReplayableTradingStrategy(intervals ...string) tradingstrategy.TradingStrategy {
	sources := make([]tradingstrategy.TradingStrategySignalSource, 0, len(intervals))
	for index, interval := range intervals {
		sources = append(sources, tradingstrategy.TradingStrategySignalSource{
			ID: uint(20 + index), TradingStrategyID: assistantTradingStrategyID,
			Label: string(rune('A' + index)), StrategyScriptID: uint(9 + index),
			AggregationInterval: interval,
		})
	}

	return tradingstrategy.TradingStrategy{
		ID: assistantTradingStrategyID, OwnerID: assistantViewerID, Name: "動能追蹤",
		SignalSources: sources,
		ConditionNodes: []tradingstrategy.TradingStrategyConditionNode{
			{ID: 30, TradingStrategyID: assistantTradingStrategyID,
				Side: "buy", SourceLabel: "A", ExpectedSignal: "buy"},
			{ID: 31, TradingStrategyID: assistantTradingStrategyID,
				Side: "sell", SourceLabel: "A", ExpectedSignal: "sell"},
		},
	}
}

// replayedCandle builds a stored candle that many hours into the stretch.
func replayedCandle(hour int, closePrice string) kcandle.KCandle {
	return kcandle.KCandle{
		Symbol:   "BTCUSDT",
		OpenTime: replayStart.Add(time.Duration(hour) * time.Hour),
		Open:     decimal.RequireFromString(closePrice),
		High:     decimal.RequireFromString(closePrice),
		Low:      decimal.RequireFromString(closePrice),
		Close:    decimal.RequireFromString(closePrice),
	}
}

// replaySignals is what one source's script said, one signal per candle.
func replaySignals(signals ...position.SignalVo) []map[string]indicator.IndicatorValueVo {
	perCandleIndicatorValues := make([]map[string]indicator.IndicatorValueVo, 0, len(signals))
	for _, signal := range signals {
		perCandleIndicatorValues = append(perCandleIndicatorValues,
			map[string]indicator.IndicatorValueVo{position.SignalIndicatorKey: {Signal: signal}})
	}

	return perCandleIndicatorValues
}

const aReplayArgument = `{
  "tradingStrategyId": 11,
  "symbol": "BTCUSDT",
  "startTime": "2026-09-10T00:00:00Z",
  "endTime": "2026-09-10T04:00:00Z",
  "initialCapital": "10000",
  "positionSizingMode": "allIn"
}`

type replayReport struct {
	Symbol   string `json:"symbol"`
	Interval string `json:"interval"`
	Summary  struct {
		InitialCapital        string   `json:"initialCapital"`
		FinalEquity           string   `json:"finalEquity"`
		TotalReturnRate       float64  `json:"totalReturnRate"`
		MaximumDrawdown       float64  `json:"maximumDrawdown"`
		WinRate               *float64 `json:"winRate"`
		PositionOpenCount     int      `json:"positionOpenCount"`
		ConflictedCandleCount int      `json:"conflictedCandleCount"`
		TotalTransactionCost  string   `json:"totalTransactionCost"`
		StopLossExitCount     int      `json:"stopLossExitCount"`
	} `json:"summary"`
	ClosedTrades []struct {
		Direction  string `json:"direction"`
		EntryPrice string `json:"entryPrice"`
		ExitPrice  string `json:"exitPrice"`
		Profit     string `json:"profit"`
		EntryCost  string `json:"entryCost"`
		ExitCost   string `json:"exitCost"`
		ExitReason string `json:"exitReason"`
	} `json:"closedTrades"`
}

func (fixture tradingStrategyBacktestAssistantQueryUnderTest) replay(
	t *testing.T, arguments string,
) (replayReport, string) {
	t.Helper()

	outcome, runError := fixture.backtestAssistantQuery.Run(
		t.Context(), assistantOrigin, arguments)
	require.NoError(t, runError)

	report := replayReport{}
	require.NoError(t, json.Unmarshal([]byte(outcome), &report))

	return report, outcome
}

func TestTradingStrategyBacktestAssistantQueryHandsBackTheReportCard(t *testing.T) {
	fixture := newTradingStrategyBacktestAssistantQueryUnderTest(t)
	fixture.tradingStrategyRepository.EXPECT().
		FindOne(gomock.Any(), assistantTradingStrategyID).
		Return(aReplayableTradingStrategy("1h"), nil)
	fixture.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return([]kcandle.KCandle{
			replayedCandle(0, "100"), replayedCandle(1, "110"), replayedCandle(2, "120"),
		}, nil)
	fixture.indicatorScriptProxy.EXPECT().
		ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(replaySignals(position.SignalBuy, position.SignalHold, position.SignalSell), nil)

	report, _ := fixture.replay(t, aReplayArgument)

	assert.Equal(t, "BTCUSDT", report.Symbol)
	assert.Equal(t, "1h", report.Interval)
	assert.Equal(t, "10000", report.Summary.InitialCapital)
	// One opening: the sell closed to cash rather than reversing.
	assert.Equal(t, 1, report.Summary.PositionOpenCount)
	require.Len(t, report.ClosedTrades, 1)
	assert.Equal(t, string(position.PositionDirectionLong), report.ClosedTrades[0].Direction)
}

func TestTradingStrategyBacktestAssistantQueryLeavesTheEquityCurveOut(t *testing.T) {
	// The equity curve is omitted since it crowds the report and is derivable from the trades and opening capital.
	fixture := newTradingStrategyBacktestAssistantQueryUnderTest(t)
	fixture.tradingStrategyRepository.EXPECT().
		FindOne(gomock.Any(), assistantTradingStrategyID).
		Return(aReplayableTradingStrategy("1h"), nil)
	fixture.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return([]kcandle.KCandle{
			replayedCandle(0, "100"), replayedCandle(1, "110"),
		}, nil)
	fixture.indicatorScriptProxy.EXPECT().
		ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(replaySignals(position.SignalHold, position.SignalHold), nil)

	_, outcome := fixture.replay(t, aReplayArgument)

	assert.NotContains(t, outcome, "equityCurve")
}

func TestTradingStrategyBacktestAssistantQueryAlwaysReportsTheConflictCount(t *testing.T) {
	// Without this, a report with almost no trades reads as a steady strategy rather than one that decided nothing.
	fixture := newTradingStrategyBacktestAssistantQueryUnderTest(t)
	fixture.tradingStrategyRepository.EXPECT().
		FindOne(gomock.Any(), assistantTradingStrategyID).
		Return(aConflictingTradingStrategy(), nil)
	fixture.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return([]kcandle.KCandle{
			replayedCandle(0, "100"), replayedCandle(1, "110"), replayedCandle(2, "120"),
		}, nil)
	fixture.indicatorScriptProxy.EXPECT().
		ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(replaySignals(position.SignalBuy, position.SignalBuy, position.SignalBuy), nil)

	report, outcome := fixture.replay(t, aReplayArgument)

	assert.Contains(t, outcome, "conflictedCandleCount")
	assert.Equal(t, 3, report.Summary.ConflictedCandleCount)
	assert.Equal(t, 0, report.Summary.PositionOpenCount)
}

func TestTradingStrategyBacktestAssistantQueryHandsBackTheUnknownIntervalRefusal(t *testing.T) {
	// The refusal names the interval so the assistant can correct it.
	fixture := newTradingStrategyBacktestAssistantQueryUnderTest(t)
	fixture.tradingStrategyRepository.EXPECT().
		FindOne(gomock.Any(), assistantTradingStrategyID).
		Return(aReplayableTradingStrategy("1h", "3h"), nil)

	_, runError := fixture.backtestAssistantQuery.Run(
		t.Context(), assistantOrigin, aReplayArgument)

	require.Error(t, runError)
	assert.Contains(t, runError.Error(), "1m、5m、15m、1h、4h、1d")
}

func TestTradingStrategyBacktestAssistantQueryIsCutOffByTheOnDemandAllowance(t *testing.T) {
	fixture := newTradingStrategyBacktestAssistantQueryAllowing(t, 20*time.Millisecond)
	fixture.tradingStrategyRepository.EXPECT().
		FindOne(gomock.Any(), assistantTradingStrategyID).
		Return(aReplayableTradingStrategy("1h"), nil)
	fixture.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return([]kcandle.KCandle{replayedCandle(0, "100"), replayedCandle(1, "110")}, nil)
	fixture.indicatorScriptProxy.EXPECT().
		ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			executionContext context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain, _ []kcandle.KCandleVo,
			_ strategyscript.StrategyScriptParametersDomain, _ indicator.IReplayProgressSink,
		) ([]map[string]indicator.IndicatorValueVo, error) {
			<-executionContext.Done()
			return nil, errors.New("算式已中止，因為發動它的請求已經結束")
		})

	_, runError := fixture.backtestAssistantQuery.Run(t.Context(), assistantOrigin, aReplayArgument)

	require.ErrorIs(t, runError, backtest.ErrBacktestTimeAllowanceSpent)
}

func TestTradingStrategyBacktestAssistantQueryAnswersSomebodyElsesAsNotFound(t *testing.T) {
	fixture := newTradingStrategyBacktestAssistantQueryUnderTest(t)
	strangersTradingStrategy := aReplayableTradingStrategy("1h")
	strangersTradingStrategy.OwnerID = assistantViewerID + 1
	fixture.tradingStrategyRepository.EXPECT().
		FindOne(gomock.Any(), assistantTradingStrategyID).
		Return(strangersTradingStrategy, nil)

	_, runError := fixture.backtestAssistantQuery.Run(
		t.Context(), assistantOrigin, aReplayArgument)

	require.ErrorIs(t, runError, tradingstrategy.ErrTradingStrategyNotFound)
}

func TestTradingStrategyBacktestAssistantQueryRefusesArgumentsThatAreNotJson(t *testing.T) {
	fixture := newTradingStrategyBacktestAssistantQueryUnderTest(t)

	_, runError := fixture.backtestAssistantQuery.Run(t.Context(), assistantOrigin, "not json")

	require.ErrorIs(t, runError, ErrAssistantQueryArgument)
}

func TestTradingStrategyBacktestAssistantQueryIsNamedForWhatItReplays(t *testing.T) {
	fixture := newTradingStrategyBacktestAssistantQueryUnderTest(t)

	assert.Equal(t, "run_trading_strategy_backtest", fixture.backtestAssistantQuery.Name())
}

// aConflictingTradingStrategy buys and sells on the same signal, so both conditions hold on every candle its source speaks on.
func aConflictingTradingStrategy() tradingstrategy.TradingStrategy {
	tradingStrategy := aReplayableTradingStrategy("1h")
	tradingStrategy.ConditionNodes = []tradingstrategy.TradingStrategyConditionNode{
		{ID: 30, TradingStrategyID: assistantTradingStrategyID,
			Side: "buy", SourceLabel: "A", ExpectedSignal: "buy"},
		{ID: 31, TradingStrategyID: assistantTradingStrategyID,
			Side: "sell", SourceLabel: "A", ExpectedSignal: "buy"},
	}

	return tradingStrategy
}

func TestTradingStrategyBacktestAssistantQueryCapsTheTradesItHandsOverAndSaysSo(t *testing.T) {
	// Trades are capped because the result is replayed on every later round of the answer, and the cap is reported so a partial list isn't read as complete.
	fixture := newTradingStrategyBacktestAssistantQueryUnderTest(t)
	fixture.tradingStrategyRepository.EXPECT().
		FindOne(gomock.Any(), assistantTradingStrategyID).
		Return(aReplayableTradingStrategy("1h"), nil)

	// Alternating buy and sell every candle maximises round trips.
	candleCount := 260
	candles := make([]kcandle.KCandle, 0, candleCount)
	signals := make([]position.SignalVo, 0, candleCount)
	for candleIndex := range candleCount {
		candles = append(candles, replayedCandle(candleIndex, "100"))
		if candleIndex%2 == 0 {
			signals = append(signals, position.SignalBuy)
			continue
		}
		signals = append(signals, position.SignalSell)
	}

	fixture.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(candles, nil)
	fixture.indicatorScriptProxy.EXPECT().
		ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(replaySignals(signals...), nil)

	report, outcome := fixture.replay(t, `{
      "tradingStrategyId": 11,
      "symbol": "BTCUSDT",
      "startTime": "2026-09-10T00:00:00Z",
      "endTime": "2026-09-20T00:00:00Z",
      "initialCapital": "10000",
      "positionSizingMode": "allIn"
    }`)

	assert.Len(t, report.ClosedTrades, 50)
	assert.Contains(t, outcome, "只列出最近的 50 筆")
	// The summary still counts every trade, so omitting some loses nothing that matters.
	assert.Greater(t, report.Summary.PositionOpenCount, 50)
}

func TestTradingStrategyBacktestAssistantQuerySaysNothingAboutTruncationWhenNothingWasLeftOut(t *testing.T) {
	fixture := newTradingStrategyBacktestAssistantQueryUnderTest(t)
	fixture.tradingStrategyRepository.EXPECT().
		FindOne(gomock.Any(), assistantTradingStrategyID).
		Return(aReplayableTradingStrategy("1h"), nil)
	fixture.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return([]kcandle.KCandle{
			replayedCandle(0, "100"), replayedCandle(1, "110"), replayedCandle(2, "120"),
		}, nil)
	fixture.indicatorScriptProxy.EXPECT().
		ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(replaySignals(position.SignalBuy, position.SignalHold, position.SignalSell), nil)

	_, outcome := fixture.replay(t, aReplayArgument)

	assert.NotContains(t, outcome, "closedTradesTruncated")
}

// Spot is the only mode, so there is nothing for the assistant to declare.
func TestTradingStrategyBacktestAssistantQueryReplaysSpot(t *testing.T) {
	fixture := newTradingStrategyBacktestAssistantQueryUnderTest(t)
	fixture.tradingStrategyRepository.EXPECT().
		FindOne(gomock.Any(), assistantTradingStrategyID).
		Return(aReplayableTradingStrategy("1h"), nil)
	fixture.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return([]kcandle.KCandle{
			replayedCandle(0, "100"), replayedCandle(1, "120"), replayedCandle(2, "90"),
		}, nil)
	fixture.indicatorScriptProxy.EXPECT().
		ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(replaySignals(position.SignalBuy, position.SignalSell, position.SignalHold), nil)

	report, _ := fixture.replay(t, aReplayArgument)

	// Sold at 120 and stood aside for the fall to 90.
	assert.Equal(t, "12000", report.Summary.FinalEquity)
	assert.Equal(t, 1, report.Summary.PositionOpenCount)
	require.Len(t, report.ClosedTrades, 1)
	assert.Equal(t, string(position.PositionDirectionLong), report.ClosedTrades[0].Direction)
}

// Transaction costs and the two exit distances are the assistant's to set, matching the other replay entry points so report cards stay comparable.
func TestTradingStrategyBacktestAssistantQueryChargesWhatTheAssistantSaysItCosts(t *testing.T) {
	replayingWith := func(t *testing.T, costArguments string) replayReport {
		t.Helper()

		fixture := newTradingStrategyBacktestAssistantQueryUnderTest(t)
		fixture.tradingStrategyRepository.EXPECT().
			FindOne(gomock.Any(), assistantTradingStrategyID).
			Return(aReplayableTradingStrategy("1h"), nil)
		fixture.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
			Return([]kcandle.KCandle{
				replayedCandle(0, "100"), replayedCandle(1, "120"), replayedCandle(2, "90"),
			}, nil)
		fixture.indicatorScriptProxy.EXPECT().
			ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
			Return(replaySignals(position.SignalBuy, position.SignalSell, position.SignalHold), nil)

		report, _ := fixture.replay(t, `{
  "tradingStrategyId": 11,
  "symbol": "BTCUSDT",
  "startTime": "2026-09-10T00:00:00Z",
  "endTime": "2026-09-10T04:00:00Z",
  "initialCapital": "10100",
  "positionSizingMode": "allIn"`+costArguments+`
}`)

		return report
	}

	t.Run("naming rates charges them", func(t *testing.T) {
		report := replayingWith(t, `,
  "entryCostPercentage": "1",
  "exitCostPercentage": "1"`)

		assert.Equal(t, "11880", report.Summary.FinalEquity)
		assert.Equal(t, "220", report.Summary.TotalTransactionCost)
		require.Len(t, report.ClosedTrades, 1)
		assert.Equal(t, "100", report.ClosedTrades[0].EntryCost)
		assert.Equal(t, "120", report.ClosedTrades[0].ExitCost)
		assert.Equal(t, "1780", report.ClosedTrades[0].Profit)
	})

	t.Run("naming none leaves the report card exactly as it was", func(t *testing.T) {
		report := replayingWith(t, "")

		assert.Equal(t, "12120", report.Summary.FinalEquity)
		assert.Equal(t, "0", report.Summary.TotalTransactionCost)
		require.Len(t, report.ClosedTrades, 1)
		assert.Equal(t, "2020", report.ClosedTrades[0].Profit)
	})

	t.Run("a rate nobody could charge is refused, and nothing partial gets through", func(t *testing.T) {
		fixture := newTradingStrategyBacktestAssistantQueryUnderTest(t)
		fixture.tradingStrategyRepository.EXPECT().
			FindOne(gomock.Any(), assistantTradingStrategyID).
			Return(aReplayableTradingStrategy("1h"), nil)

		outcome, runError := fixture.backtestAssistantQuery.Run(
			t.Context(), assistantOrigin, `{
  "tradingStrategyId": 11,
  "symbol": "BTCUSDT",
  "startTime": "2026-09-10T00:00:00Z",
  "endTime": "2026-09-10T04:00:00Z",
  "initialCapital": "10100",
  "positionSizingMode": "allIn",
  "entryCostPercentage": "-1"
}`)

		require.Error(t, runError)
		assert.ErrorIs(t, runError, backtest.ErrBacktestValidation)
		assert.Empty(t, outcome)
	})
}

// The assistant's slippage reaches the replay exactly as a person's would: dearer in, cheaper out.
func TestTradingStrategyBacktestAssistantQuerySlipsEveryFillItWasToldTo(t *testing.T) {
	replayingWith := func(t *testing.T, slippageArgument string) replayReport {
		t.Helper()

		fixture := newTradingStrategyBacktestAssistantQueryUnderTest(t)
		fixture.tradingStrategyRepository.EXPECT().
			FindOne(gomock.Any(), assistantTradingStrategyID).
			Return(aReplayableTradingStrategy("1h"), nil)
		fixture.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
			Return([]kcandle.KCandle{
				replayedCandle(0, "100"), replayedCandle(1, "120"), replayedCandle(2, "90"),
			}, nil)
		fixture.indicatorScriptProxy.EXPECT().
			ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
			Return(replaySignals(position.SignalBuy, position.SignalSell, position.SignalHold), nil)

		report, _ := fixture.replay(t, `{
  "tradingStrategyId": 11,
  "symbol": "BTCUSDT",
  "startTime": "2026-09-10T00:00:00Z",
  "endTime": "2026-09-10T04:00:00Z",
  "initialCapital": "10100",
  "positionSizingMode": "allIn"`+slippageArgument+`
}`)

		return report
	}

	t.Run("one percent buys at 101 and sells at 118.8", func(t *testing.T) {
		report := replayingWith(t, `,
  "slippagePercentage": "1"`)

		require.Len(t, report.ClosedTrades, 1)
		assert.Equal(t, "101", report.ClosedTrades[0].EntryPrice)
		assert.Equal(t, "118.8", report.ClosedTrades[0].ExitPrice)
		assert.Equal(t, "1780", report.ClosedTrades[0].Profit)
		assert.Equal(t, "11880", report.Summary.FinalEquity)
	})

	t.Run("naming none fills at the prices themselves", func(t *testing.T) {
		report := replayingWith(t, "")

		require.Len(t, report.ClosedTrades, 1)
		assert.Equal(t, "100", report.ClosedTrades[0].EntryPrice)
		assert.Equal(t, "120", report.ClosedTrades[0].ExitPrice)
		assert.Equal(t, "12120", report.Summary.FinalEquity)
	})
}

// Checks the exit distances are actually simulated, not merely declared in the schema.
func TestTradingStrategyBacktestAssistantQuerySimulatesTheExitDistancesItWasGiven(t *testing.T) {
	replayingWith := func(t *testing.T, exitArguments string) replayReport {
		t.Helper()

		fixture := newTradingStrategyBacktestAssistantQueryUnderTest(t)
		fixture.tradingStrategyRepository.EXPECT().
			FindOne(gomock.Any(), assistantTradingStrategyID).
			Return(aReplayableTradingStrategy("1h"), nil)
		fixture.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
			Return([]kcandle.KCandle{
				replayedCandle(0, "100"), replayedCandle(1, "120"), replayedCandle(2, "90"),
			}, nil)
		fixture.indicatorScriptProxy.EXPECT().
			ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
			Return(replaySignals(position.SignalBuy, position.SignalHold, position.SignalHold), nil)

		report, _ := fixture.replay(t, `{
  "tradingStrategyId": 11,
  "symbol": "BTCUSDT",
  "startTime": "2026-09-10T00:00:00Z",
  "endTime": "2026-09-10T04:00:00Z",
  "initialCapital": "10100",
  "positionSizingMode": "allIn"`+exitArguments+`
}`)

		return report
	}

	t.Run("naming a stop gets the bet taken off at it", func(t *testing.T) {
		report := replayingWith(t, `,
  "stopLossPercentage": "2"`)

		require.Len(t, report.ClosedTrades, 1)
		assert.Equal(t, string(position.TradeExitReasonStopLoss), report.ClosedTrades[0].ExitReason)
		assert.Equal(t, 1, report.Summary.StopLossExitCount)
		// 101 units bought at 100; the flat bar at 90 gaps through the 98 stop, so they come off at 90.
		assert.Equal(t, "9090", report.Summary.FinalEquity)
	})

	t.Run("naming none rides the fall all the way down", func(t *testing.T) {
		report := replayingWith(t, "")

		assert.Empty(t, report.ClosedTrades)
		assert.Equal(t, 0, report.Summary.StopLossExitCount)
		assert.Equal(t, "9090", report.Summary.FinalEquity)
	})
}

// All four fields are optional: a required cost rate would force a fee argument on every replay.
func TestTradingStrategyBacktestAssistantQueryOffersCostsAndExitsWithoutDemandingThem(t *testing.T) {
	fixture := newTradingStrategyBacktestAssistantQueryUnderTest(t)

	argumentSchema := fixture.backtestAssistantQuery.ArgumentSchema()

	// The schema is hand-assembled from strings, so check it is valid JSON here rather than failing far away when tools are described.
	require.True(t, json.Valid([]byte(argumentSchema)), "argument schema is not valid JSON")

	requiredStart := strings.Index(argumentSchema, `"required":`)
	require.GreaterOrEqual(t, requiredStart, 0, "argument schema names no required arguments")
	requiredArguments := argumentSchema[requiredStart:]
	for _, optionalArgument := range []string{
		"entryCostPercentage", "exitCostPercentage",
		"stopLossPercentage", "takeProfitPercentage",
		"slippagePercentage",
	} {
		assert.Contains(t, argumentSchema, optionalArgument)
		assert.NotContains(t, requiredArguments, optionalArgument)
	}

	// The description warns that omitting costs flatters strategies that trade constantly.
	assert.Contains(t, fixture.backtestAssistantQuery.Description(), "totalTransactionCost")
	assert.Contains(t, fixture.backtestAssistantQuery.Description(), "淨額")
}

// The tool offers no mode or borrowing, since either would be refused.
func TestTradingStrategyBacktestAssistantQueryOffersNoModeAndNoBorrowing(t *testing.T) {
	fixture := newTradingStrategyBacktestAssistantQueryUnderTest(t)

	argumentSchema := fixture.backtestAssistantQuery.ArgumentSchema()
	description := fixture.backtestAssistantQuery.Description()

	assert.NotContains(t, argumentSchema, "tradingMode")
	assert.NotContains(t, argumentSchema, "leverage")
	assert.NotContains(t, argumentSchema, "maintenanceMarginRate")
	assert.Contains(t, argumentSchema, `"additionalProperties":false`)

	// The description says the replay is spot only, so a request to short gets an answer instead of a substituted setting.
	assert.Contains(t, description, "只做現貨")
	assert.Contains(t, description, "沒有交易模式可以給")
	assert.NotContains(t, description, "liquidationExitCount")
}

// Read as zero, a stop loss, cost or slippage nobody could read would be left out of the replay without a word.
// Nothing is stubbed: the refusal comes before anything is read.
func TestTradingStrategyBacktestAssistantQueryRefusesAnAmountItCannotRead(t *testing.T) {
	testCases := []struct {
		argumentName string
		unreadable   string
	}{
		{argumentName: "initialCapital", unreadable: "10,000"},
		{argumentName: "positionSizingValue", unreadable: "一半"},
		{argumentName: "stopLossPercentage", unreadable: "2%"},
		{argumentName: "takeProfitPercentage", unreadable: "5%"},
		{argumentName: "entryCostPercentage", unreadable: "0.1%"},
		{argumentName: "exitCostPercentage", unreadable: "免費"},
		{argumentName: "slippagePercentage", unreadable: " "},
	}

	for _, testCase := range testCases {
		t.Run(testCase.argumentName, func(t *testing.T) {
			fixture := newTradingStrategyBacktestAssistantQueryUnderTest(t)
			arguments := map[string]json.RawMessage{}
			require.NoError(t, json.Unmarshal([]byte(aReplayArgument), &arguments))
			arguments[testCase.argumentName] = json.RawMessage(`"` + testCase.unreadable + `"`)
			encodedArguments, encodeError := json.Marshal(arguments)
			require.NoError(t, encodeError)

			outcome, runError := fixture.backtestAssistantQuery.Run(t.Context(), assistantOrigin, string(encodedArguments))

			require.ErrorIs(t, runError, ErrAssistantQueryArgument)
			assert.Equal(t, "assistant query argument rejected: "+testCase.argumentName+
				" 必須是數字（例如 0.05），收到的是「"+testCase.unreadable+"」", runError.Error())
			assert.Empty(t, outcome)
		})
	}
}

// One comparison with a number such as 1e100000000 takes many seconds and nothing can interrupt it.
// Nothing is stubbed: the refusal comes before anything is read or calculated.
func TestTradingStrategyBacktestAssistantQueryRefusesAnAmountTooBigToCalculateWith(t *testing.T) {
	for _, argumentName := range []string{
		"initialCapital", "positionSizingValue", "stopLossPercentage", "takeProfitPercentage",
		"entryCostPercentage", "exitCostPercentage", "slippagePercentage",
	} {
		for _, oversized := range []string{"1e100000000", "1e-100000000", strings.Repeat("9", 41)} {
			t.Run(argumentName+" "+oversized, func(t *testing.T) {
				fixture := newTradingStrategyBacktestAssistantQueryUnderTest(t)
				arguments := map[string]json.RawMessage{}
				require.NoError(t, json.Unmarshal([]byte(aReplayArgument), &arguments))
				arguments[argumentName] = json.RawMessage(`"` + oversized + `"`)
				encodedArguments, encodeError := json.Marshal(arguments)
				require.NoError(t, encodeError)

				outcome, runError := fixture.backtestAssistantQuery.Run(t.Context(), assistantOrigin, string(encodedArguments))

				require.ErrorIs(t, runError, ErrAssistantQueryArgument)
				assert.Equal(t, "assistant query argument rejected: "+argumentName+
					" 數字位數超出可接受的範圍：有效數字最多 40 位，10 的次方須介於 -30 到 30 之間", runError.Error())
				assert.Empty(t, outcome)
			})
		}
	}
}
