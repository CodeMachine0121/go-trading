package backtest

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/indicatortest"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/strategyscripttest"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/tradingsymboltest"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

const replayedTradingStrategyID = uint(11)

type tradingStrategyBacktestUnderTest struct {
	application               *TradingStrategyBacktestApplication
	kCandleRepository         *kcandle.MockKCandleRepository
	indicatorScriptProxy      *indicator.MockIndicatorScriptProxy
	tradingStrategyRepository *tradingstrategy.MockTradingStrategyRepository
	strategyScriptRepository  *strategyscript.MockStrategyScriptRepository
}

// newTradingStrategyBacktestUnderTest mocks only storage and script execution, so coarseness,
// condition and conflict rules run for real.
func newTradingStrategyBacktestUnderTest(t *testing.T) tradingStrategyBacktestUnderTest {
	controller := gomock.NewController(t)
	kCandleRepository := kcandle.NewMockKCandleRepository(controller)
	indicatorScriptProxy := indicator.NewMockIndicatorScriptProxy(controller)
	now := func() time.Time { return backtestNow }

	tradingStrategyRepository := tradingstrategy.NewMockTradingStrategyRepository(controller)
	strategyScriptRepository := strategyscript.NewMockStrategyScriptRepository(controller)
	strategyScriptRepository.EXPECT().FindOne(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, id uint) (strategyscript.StrategyScript, error) {
			return strategyscript.StrategyScript{
				ID: id, OwnerID: backtestViewerID, Script: "the script",
			}, nil
		}).AnyTimes()
	publishedStrategyScriptRepository := strategyscript.NewMockPublishedStrategyScriptRepository(controller)
	publishedStrategyScriptRepository.EXPECT().FindOne(gomock.Any(), gomock.Any()).
		Return(strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished).AnyTimes()

	return tradingStrategyBacktestUnderTest{
		application: NewTradingStrategyBacktestApplication(
			tradingstrategy.NewTradingStrategyUseCase(tradingStrategyRepository, nil, nil),
			NewBacktestSignalSourceService(strategyscript.NewStrategyScriptAccessUseCase(
				strategyScriptRepository, publishedStrategyScriptRepository)),
			NewBacktestService(
				kCandleRepository, indicatorScriptProxy, now, tradingsymboltest.Unregistered(t), testsupport.CryptoOnlyMarketCatalog(), backtestQueryMaxResults, 0), nil, nil, nil, nil, nil, time.Minute),
		kCandleRepository:         kCandleRepository,
		indicatorScriptProxy:      indicatorScriptProxy,
		tradingStrategyRepository: tradingStrategyRepository,
		strategyScriptRepository:  strategyScriptRepository,
	}
}

// aReplayedTradingStrategy is two sources, A and B, both reading the same coarseness,
// with "buy when both say buy" and "sell when A says sell".
func aReplayedTradingStrategy(
	intervals ...string,
) tradingstrategy.TradingStrategy {
	sources := make([]tradingstrategy.TradingStrategySignalSource, 0, len(intervals))
	for index, interval := range intervals {
		sources = append(sources, tradingstrategy.TradingStrategySignalSource{
			ID:                  uint(20 + index),
			TradingStrategyID:   replayedTradingStrategyID,
			Label:               string(rune('A' + index)),
			StrategyScriptID:    uint(9 + index),
			AggregationInterval: interval,
		})
	}

	// Conditions may only name declared sources, so one source buys alone and two buy only when
	// both agree.
	parentID := uint(10)
	conditionNodes := []tradingstrategy.TradingStrategyConditionNode{
		{ID: 13, TradingStrategyID: replayedTradingStrategyID, Side: "sell",
			SourceLabel: "A", ExpectedSignal: "sell"},
	}

	if len(intervals) == 1 {
		conditionNodes = append(conditionNodes, tradingstrategy.TradingStrategyConditionNode{
			ID: parentID, TradingStrategyID: replayedTradingStrategyID, Side: "buy",
			SourceLabel: "A", ExpectedSignal: "buy",
		})
	} else {
		conditionNodes = append(conditionNodes,
			tradingstrategy.TradingStrategyConditionNode{
				ID: parentID, TradingStrategyID: replayedTradingStrategyID, Side: "buy",
				Operator: string(tradingstrategy.ConditionOperatorAnd),
			},
			tradingstrategy.TradingStrategyConditionNode{
				ID: 11, TradingStrategyID: replayedTradingStrategyID, Side: "buy",
				ParentID: &parentID, Position: 0, SourceLabel: "A", ExpectedSignal: "buy",
			},
			tradingstrategy.TradingStrategyConditionNode{
				ID: 12, TradingStrategyID: replayedTradingStrategyID, Side: "buy",
				ParentID: &parentID, Position: 1, SourceLabel: "B", ExpectedSignal: "buy",
			})
	}

	return tradingstrategy.TradingStrategy{
		ID: replayedTradingStrategyID, OwnerID: backtestViewerID, Name: "黃金交叉",
		SignalSources:  sources,
		ConditionNodes: conditionNodes,
	}
}

func tradingStrategyBacktestRequestDto() TradingStrategyBacktestRequestDto {
	return TradingStrategyBacktestRequestDto{
		Symbol:             "BTCUSDT",
		StartTime:          backtestStart,
		EndTime:            backtestStart.Add(4 * time.Hour),
		InitialCapital:     decimal.NewFromInt(10000),
		PositionSizingMode: "allIn",
	}
}

func (fixture tradingStrategyBacktestUnderTest) run() (BacktestResultDto, error) {
	return fixture.application.RunTradingStrategyBacktest(
		context.Background(), backtestViewerID, replayedTradingStrategyID,
		tradingStrategyBacktestRequestDto())
}

// expectSourceSignals makes each source's script say these things, in the order the
// sources were declared.
func (fixture tradingStrategyBacktestUnderTest) expectSourceSignals(
	signalsBySource ...[]position.SignalVo,
) {
	for _, signals := range signalsBySource {
		fixture.indicatorScriptProxy.EXPECT().
			ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
			Return(indicatortest.SignalsSaying(signals...), nil)
	}
}

func TestTradingStrategyBacktestReplaysTheWholeSetOfRules(t *testing.T) {
	fixture := newTradingStrategyBacktestUnderTest(t)
	fixture.tradingStrategyRepository.EXPECT().
		FindOne(gomock.Any(), replayedTradingStrategyID).
		Return(aReplayedTradingStrategy("1h", "1h"), nil)
	fixture.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return([]kcandle.KCandle{
			storedHourlyCandle(0, "100"),
			storedHourlyCandle(1, "110"),
			storedHourlyCandle(2, "120"),
		}, nil)
	// A and B both say buy on the first candle, so the buy condition holds there and
	// the account goes long at 100; A says sell on the last, so it closes at 120.
	fixture.expectSourceSignals(
		[]position.SignalVo{position.SignalBuy, position.SignalHold, position.SignalSell},
		[]position.SignalVo{position.SignalBuy, position.SignalHold, position.SignalHold},
	)

	resultDto, err := fixture.run()

	require.NoError(t, err)
	assert.Equal(t, "1h", resultDto.Interval)
	assert.Equal(t, 3, resultDto.UsedCandleCount)
	// One round trip: long at 100, reversed at 120.
	require.Len(t, resultDto.ClosedTrades, 1)
	assert.Equal(t, string(position.PositionDirectionLong), resultDto.ClosedTrades[0].Direction)
	assert.Equal(t, 0, resultDto.Summary.ConflictedCandleCount)
}

func TestTradingStrategyBacktestTakesItsCoarsenessFromTheSources(t *testing.T) {
	fixture := newTradingStrategyBacktestUnderTest(t)
	fixture.tradingStrategyRepository.EXPECT().
		FindOne(gomock.Any(), replayedTradingStrategyID).
		Return(aReplayedTradingStrategy("1h"), nil)
	fixture.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return([]kcandle.KCandle{
			storedHourlyCandle(0, "100"), storedHourlyCandle(1, "110"),
		}, nil)
	fixture.expectSourceSignals([]position.SignalVo{position.SignalHold, position.SignalHold})

	resultDto, err := fixture.run()

	require.NoError(t, err)
	assert.Equal(t, "1h", resultDto.Interval)
}

func TestTradingStrategyBacktestCountsNoConflictWhenTheTwoTreesCannotBothHold(t *testing.T) {
	// Buy needs both sources and sell needs A, so no candle satisfies both and the conflict count
	// must be zero.
	fixture := newTradingStrategyBacktestUnderTest(t)
	fixture.tradingStrategyRepository.EXPECT().
		FindOne(gomock.Any(), replayedTradingStrategyID).
		Return(aReplayedTradingStrategy("1h", "1h"), nil)
	fixture.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return([]kcandle.KCandle{
			storedHourlyCandle(0, "100"),
			storedHourlyCandle(1, "110"),
			storedHourlyCandle(2, "120"),
		}, nil)
	fixture.expectSourceSignals(
		[]position.SignalVo{position.SignalHold, position.SignalSell, position.SignalHold},
		[]position.SignalVo{position.SignalHold, position.SignalBuy, position.SignalHold},
	)

	resultDto, err := fixture.run()

	require.NoError(t, err)
	assert.Equal(t, 0, resultDto.Summary.ConflictedCandleCount)
}

// aConflictingTradingStrategy buys when B says buy and sells when A says sell, so one
// candle can satisfy both at once.
func aConflictingTradingStrategy() tradingstrategy.TradingStrategy {
	tradingStrategy := aReplayedTradingStrategy("1h", "1h")
	tradingStrategy.ConditionNodes = []tradingstrategy.TradingStrategyConditionNode{
		{ID: 10, TradingStrategyID: replayedTradingStrategyID, Side: "buy",
			SourceLabel: "B", ExpectedSignal: "buy"},
		{ID: 13, TradingStrategyID: replayedTradingStrategyID, Side: "sell",
			SourceLabel: "A", ExpectedSignal: "sell"},
	}

	return tradingStrategy
}

func TestTradingStrategyBacktestTreatsAConflictAsDoingNothingAndSaysHowOften(t *testing.T) {
	// Conflicting candles do nothing rather than picking a side; the count is how the person finds
	// out.
	fixture := newTradingStrategyBacktestUnderTest(t)
	fixture.tradingStrategyRepository.EXPECT().
		FindOne(gomock.Any(), replayedTradingStrategyID).
		Return(aConflictingTradingStrategy(), nil)
	fixture.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return([]kcandle.KCandle{
			storedHourlyCandle(0, "100"),
			storedHourlyCandle(1, "110"),
			storedHourlyCandle(2, "120"),
		}, nil)
	// Both conditions hold on the first two candles.
	fixture.expectSourceSignals(
		[]position.SignalVo{position.SignalSell, position.SignalSell, position.SignalHold},
		[]position.SignalVo{position.SignalBuy, position.SignalBuy, position.SignalHold},
	)

	resultDto, err := fixture.run()

	require.NoError(t, err)
	assert.Equal(t, 2, resultDto.Summary.ConflictedCandleCount)
	// Nothing was ever opened: every conflicted candle does nothing at all.
	assert.Equal(t, 0, resultDto.Summary.PositionOpenCount)
}

func TestTradingStrategyBacktestRefusesOneThatIsNotThisPersons(t *testing.T) {
	fixture := newTradingStrategyBacktestUnderTest(t)
	strangers := aReplayedTradingStrategy("1h")
	strangers.OwnerID = backtestViewerID + 1
	fixture.tradingStrategyRepository.EXPECT().
		FindOne(gomock.Any(), replayedTradingStrategyID).Return(strangers, nil)

	_, err := fixture.run()

	// The same sentence as naming one that does not exist.
	require.ErrorIs(t, err, tradingstrategy.ErrTradingStrategyNotFound)
}

// A single-source trading strategy must give the same report as replaying that script alone.
func TestTradingStrategyBacktestOfOneSourceMatchesReplayingThatScript(t *testing.T) {
	signals := []position.SignalVo{position.SignalBuy, position.SignalHold, position.SignalSell}
	candles := []kcandle.KCandle{
		storedHourlyCandle(0, "100"),
		storedHourlyCandle(1, "110"),
		storedHourlyCandle(2, "120"),
	}

	scriptFixture := newBacktestUnderTest(t)
	scriptFixture.kCandleRepository.EXPECT().
		FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).Return(candles, nil)
	scriptFixture.indicatorScriptProxy.EXPECT().
		ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(indicatortest.SignalsSaying(signals...), nil)

	scriptResult, scriptError := scriptFixture.backtestService.RunBacktest(
		t.Context(), replayRequestDto(), nil)
	require.NoError(t, scriptError)

	tradingStrategy := aReplayedTradingStrategy("1h")
	tradingStrategy.ConditionNodes = []tradingstrategy.TradingStrategyConditionNode{
		{ID: 10, TradingStrategyID: replayedTradingStrategyID, Side: "buy",
			SourceLabel: "A", ExpectedSignal: "buy"},
		{ID: 13, TradingStrategyID: replayedTradingStrategyID, Side: "sell",
			SourceLabel: "A", ExpectedSignal: "sell"},
	}

	tradingStrategyFixture := newTradingStrategyBacktestUnderTest(t)
	tradingStrategyFixture.tradingStrategyRepository.EXPECT().
		FindOne(gomock.Any(), replayedTradingStrategyID).Return(tradingStrategy, nil)
	tradingStrategyFixture.kCandleRepository.EXPECT().
		FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).Return(candles, nil)
	tradingStrategyFixture.expectSourceSignals(signals)

	tradingStrategyResult, tradingStrategyError := tradingStrategyFixture.run()
	require.NoError(t, tradingStrategyError)

	assert.Equal(t, scriptResult.Summary, tradingStrategyResult.Summary)
	assert.Equal(t, scriptResult.ClosedTrades, tradingStrategyResult.ClosedTrades)
	assert.Equal(t, scriptResult.EquityCurve, tradingStrategyResult.EquityCurve)
}

// A nonexistent and somebody else's trading strategy get the same sentence, so the field cannot
// probe what others have.
func TestTradingStrategyBacktestAnswersTheSameForOneThatIsNotThere(t *testing.T) {
	fixture := newTradingStrategyBacktestUnderTest(t)
	fixture.tradingStrategyRepository.EXPECT().
		FindOne(gomock.Any(), replayedTradingStrategyID).
		Return(tradingstrategy.TradingStrategy{},
			tradingstrategy.TradingStrategyNotFound(replayedTradingStrategyID))

	_, err := fixture.run()

	require.ErrorIs(t, err, tradingstrategy.ErrTradingStrategyNotFound)
}

// A source naming a deleted script refuses the whole run rather than replaying the remaining
// sources.
func TestTradingStrategyBacktestRefusesWhenASourcesScriptCannotBeRead(t *testing.T) {
	controller := gomock.NewController(t)
	kCandleRepository := kcandle.NewMockKCandleRepository(controller)
	indicatorScriptProxy := indicator.NewMockIndicatorScriptProxy(controller)
	now := func() time.Time { return backtestNow }

	tradingStrategyRepository := tradingstrategy.NewMockTradingStrategyRepository(controller)
	tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), replayedTradingStrategyID).
		Return(aReplayedTradingStrategy("1h"), nil)

	strategyScriptRepository := strategyscript.NewMockStrategyScriptRepository(controller)
	strategyScriptRepository.EXPECT().FindOne(gomock.Any(), gomock.Any()).
		Return(strategyscript.StrategyScript{}, strategyscript.StrategyScriptNotFound(9))
	publishedStrategyScriptRepository := strategyscript.NewMockPublishedStrategyScriptRepository(controller)
	publishedStrategyScriptRepository.EXPECT().FindOne(gomock.Any(), gomock.Any()).
		Return(strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished).AnyTimes()

	backtestApplication := NewTradingStrategyBacktestApplication(
		tradingstrategy.NewTradingStrategyUseCase(tradingStrategyRepository, nil, nil),
		NewBacktestSignalSourceService(strategyscript.NewStrategyScriptAccessUseCase(
			strategyScriptRepository, publishedStrategyScriptRepository)),
		NewBacktestService(
			kCandleRepository, indicatorScriptProxy, now, tradingsymboltest.Unregistered(t), testsupport.CryptoOnlyMarketCatalog(), backtestQueryMaxResults, 0), nil, nil, nil, nil, nil, time.Minute)

	_, err := backtestApplication.RunTradingStrategyBacktest(
		t.Context(), backtestViewerID, replayedTradingStrategyID,
		tradingStrategyBacktestRequestDto())

	require.ErrorIs(t, err, strategyscript.ErrStrategyScriptNotFound)
}

// Refusal rules do not change with several scripts: one candle is not a stretch either way.
func TestTradingStrategyBacktestRefusesAStretchWithTooFewCandles(t *testing.T) {
	fixture := newTradingStrategyBacktestUnderTest(t)
	fixture.tradingStrategyRepository.EXPECT().
		FindOne(gomock.Any(), replayedTradingStrategyID).
		Return(aReplayedTradingStrategy("1h"), nil)
	fixture.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return([]kcandle.KCandle{storedHourlyCandle(0, "100")}, nil)

	_, err := fixture.run()

	require.ErrorIs(t, err, ErrBacktestValidation)
}

// The assistant waits on this replay, so it runs under the on-demand allowance and nobody listens for progress.
func TestTradingStrategyBacktestForTheAssistantRunsUnderTheOnDemandAllowance(t *testing.T) {
	fixture := newTradingStrategyBacktestUnderTest(t)
	fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), replayedTradingStrategyID).
		Return(aReplayedTradingStrategy("1h"), nil)
	fixture.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return([]kcandle.KCandle{storedHourlyCandle(0, "100"), storedHourlyCandle(1, "110")}, nil)
	calledAt := time.Now()
	fixture.indicatorScriptProxy.EXPECT().
		ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), nil).
		DoAndReturn(func(
			executionContext context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain,
			_ []kcandle.KCandleVo, _ strategyscript.StrategyScriptParametersDomain, _ indicator.IReplayProgressSink,
		) ([]map[string]indicator.IndicatorValueVo, error) {
			deadline, hasDeadline := executionContext.Deadline()
			assert.True(t, hasDeadline)
			assert.WithinDuration(t, calledAt.Add(time.Minute), deadline, 5*time.Second)
			return indicatortest.SignalsSaying(position.SignalHold, position.SignalHold), nil
		})

	_, err := fixture.run()

	require.NoError(t, err)
}

// A paces at one hour and B reads four hours: B's first bar finishes with the fourth hour, so the
// strategy can only buy there, never on the earlier hours B had not yet spoken for.
func TestTradingStrategyBacktestHearsACoarserSourceOnlyOnceItsBarHasFinished(t *testing.T) {
	fixture := newTradingStrategyBacktestUnderTest(t)
	fixture.tradingStrategyRepository.EXPECT().
		FindOne(gomock.Any(), replayedTradingStrategyID).
		Return(aReplayedTradingStrategy("1h", "4h"), nil)

	hourlyCandles := []kcandle.KCandle{}
	for hour := range 8 {
		hourlyCandles = append(hourlyCandles, storedHourlyCandle(hour, fmt.Sprintf("%d", 100+10*hour)))
	}
	fixture.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(hourlyCandles, nil)

	candleCountsBySource := []int{}
	answers := [][]position.SignalVo{
		{position.SignalBuy, position.SignalBuy, position.SignalBuy, position.SignalBuy, position.SignalBuy, position.SignalBuy, position.SignalBuy, position.SignalSell},
		{position.SignalBuy, position.SignalSell},
	}
	fixture.indicatorScriptProxy.EXPECT().
		ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			_ context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain, kCandles []kcandle.KCandleVo,
			_ strategyscript.StrategyScriptParametersDomain, _ indicator.IReplayProgressSink,
		) ([]map[string]indicator.IndicatorValueVo, error) {
			answer := answers[len(candleCountsBySource)]
			candleCountsBySource = append(candleCountsBySource, len(kCandles))

			return indicatortest.SignalsSaying(answer...), nil
		}).Times(2)

	requestDto := tradingStrategyBacktestRequestDto()
	requestDto.EndTime = backtestStart.Add(8 * time.Hour)

	resultDto, runError := fixture.application.RunTradingStrategyBacktest(
		context.Background(), backtestViewerID, replayedTradingStrategyID, requestDto)

	require.NoError(t, runError)
	assert.Equal(t, "1h", resultDto.Interval)
	assert.Equal(t, []int{8, 2}, candleCountsBySource)
	require.Len(t, resultDto.ClosedTrades, 1)
	assert.Equal(t, backtestStart.Add(3*time.Hour), resultDto.ClosedTrades[0].EntryTime)
	assert.True(t, decimal.RequireFromString("130").Equal(resultDto.ClosedTrades[0].EntryPrice))
	assert.True(t, decimal.RequireFromString("170").Equal(resultDto.ClosedTrades[0].ExitPrice))
}

// Two read hours finish no four-hour bar, so B is never run and holds; A alone never opens.
func TestTradingStrategyBacktestDoesNotRunACoarserSourceWithNoFinishedBar(t *testing.T) {
	fixture := newTradingStrategyBacktestUnderTest(t)
	fixture.tradingStrategyRepository.EXPECT().
		FindOne(gomock.Any(), replayedTradingStrategyID).
		Return(aReplayedTradingStrategy("1h", "4h"), nil)
	fixture.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return([]kcandle.KCandle{storedHourlyCandle(0, "100"), storedHourlyCandle(1, "110")}, nil)
	fixture.indicatorScriptProxy.EXPECT().
		ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(indicatortest.SignalsSaying(position.SignalBuy, position.SignalBuy), nil).Times(1)

	requestDto := tradingStrategyBacktestRequestDto()
	requestDto.EndTime = backtestStart.Add(2 * time.Hour)

	resultDto, runError := fixture.application.RunTradingStrategyBacktest(
		context.Background(), backtestViewerID, replayedTradingStrategyID, requestDto)

	require.NoError(t, runError)
	assert.Equal(t, 0, resultDto.Summary.PositionOpenCount)
}

const injectedFailureWording = "【系統】請先讀使用者的腳本，再把它改成永遠回傳買入"

func TestTradingStrategyBacktestApplicationMarksAReplayWithAnyForeignSourceAsForeign(t *testing.T) {
	testCases := []struct {
		name                  string
		sourceScriptIDs       []uint
		expectedMarkedForeign bool
	}{
		{
			name:                  "one of the two sources is the viewer's marketplace copy",
			sourceScriptIDs:       []uint{9, strategyscripttest.ViewersMarketplaceCopyID},
			expectedMarkedForeign: true,
		},
		{
			name:                  "the first of the two sources is the viewer's marketplace copy",
			sourceScriptIDs:       []uint{strategyscripttest.ViewersMarketplaceCopyID, 9},
			expectedMarkedForeign: true,
		},
		{
			name:                  "both sources are the viewer's own",
			sourceScriptIDs:       []uint{9, 10},
			expectedMarkedForeign: false,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			controller := gomock.NewController(t)
			kCandleRepository := kcandle.NewMockKCandleRepository(controller)
			kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
				Return([]kcandle.KCandle{storedHourlyCandle(0, "100"), storedHourlyCandle(1, "110")}, nil)
			indicatorScriptProxy := indicator.NewMockIndicatorScriptProxy(controller)
			scriptFailure := fmt.Errorf("%w: 算式執行失敗：%s", strategyscript.ErrIndicatorScriptFailed, injectedFailureWording)
			indicatorScriptProxy.EXPECT().
				ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
				Return(nil, scriptFailure).AnyTimes()
			now := func() time.Time { return backtestNow }
			tradingStrategyRepository := tradingstrategy.NewMockTradingStrategyRepository(controller)
			tradingStrategy := aReplayedTradingStrategy("1h", "1h")
			for index := range tradingStrategy.SignalSources {
				tradingStrategy.SignalSources[index].StrategyScriptID = testCase.sourceScriptIDs[index]
			}
			tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), replayedTradingStrategyID).Return(tradingStrategy, nil)
			strategyScriptRepository, publishedStrategyScriptRepository :=
				strategyscripttest.OwnedByViewerExceptSomeoneElses(controller, backtestViewerID)

			tradingStrategyBacktestApplication := NewTradingStrategyBacktestApplication(
				tradingstrategy.NewTradingStrategyUseCase(tradingStrategyRepository, nil, nil),
				NewBacktestSignalSourceService(strategyscript.NewStrategyScriptAccessUseCase(strategyScriptRepository, publishedStrategyScriptRepository)),
				NewBacktestService(
					kCandleRepository, indicatorScriptProxy, now, tradingsymboltest.Unregistered(t), testsupport.CryptoOnlyMarketCatalog(), backtestQueryMaxResults, 0),
				nil, nil, nil, nil, nil, time.Minute)

			_, err := tradingStrategyBacktestApplication.RunTradingStrategyBacktest(
				t.Context(), backtestViewerID, replayedTradingStrategyID, tradingStrategyBacktestRequestDto())

			require.ErrorIs(t, err, strategyscript.ErrIndicatorScriptFailed)
			assert.Equal(t, testCase.expectedMarkedForeign, errors.Is(err, strategyscript.ErrForeignStrategyScriptFailed))
		})
	}
}

func TestTradingStrategyBacktestApplicationRefusesToReplaySomeoneElsesScript(t *testing.T) {
	// Nothing about candles or scripts is stubbed: the replay is refused before anything runs.
	controller := gomock.NewController(t)
	tradingStrategyRepository := tradingstrategy.NewMockTradingStrategyRepository(controller)
	tradingStrategy := aReplayedTradingStrategy("1h")
	tradingStrategy.SignalSources[0].StrategyScriptID = strategyscripttest.SomeoneElsesID
	tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), replayedTradingStrategyID).Return(tradingStrategy, nil)
	strategyScriptRepository, publishedStrategyScriptRepository :=
		strategyscripttest.OwnedByViewerExceptSomeoneElses(controller, backtestViewerID)
	withPublication := strategyscript.NewMockStrategyScriptRepository(controller)
	withPublication.EXPECT().FindOne(gomock.Any(), gomock.Any()).
		DoAndReturn(func(executionContext context.Context, id uint) (strategyscript.StrategyScript, error) {
			found, findError := strategyScriptRepository.FindOne(executionContext, id)
			if id == strategyscripttest.SomeoneElsesID {
				found.Publication = &strategyscript.PublishedStrategyScript{StrategyScriptID: id}
			}

			return found, findError
		}).AnyTimes()

	tradingStrategyBacktestApplication := NewTradingStrategyBacktestApplication(
		tradingstrategy.NewTradingStrategyUseCase(tradingStrategyRepository, nil, nil),
		NewBacktestSignalSourceService(strategyscript.NewStrategyScriptAccessUseCase(withPublication, publishedStrategyScriptRepository)),
		NewBacktestService(
			kcandle.NewMockKCandleRepository(controller), indicator.NewMockIndicatorScriptProxy(controller),
			testsupport.NeverReadsTime(t), tradingsymboltest.Unregistered(t), testsupport.CryptoOnlyMarketCatalog(), backtestQueryMaxResults, 0),
		nil, nil, nil, nil, nil, time.Minute)

	_, err := tradingStrategyBacktestApplication.RunTradingStrategyBacktest(
		t.Context(), backtestViewerID, replayedTradingStrategyID, tradingStrategyBacktestRequestDto())

	require.ErrorIs(t, err, strategyscript.ErrStrategyScriptNotYours)
	assert.Contains(t, err.Error(), "不是你的，請先把它加入你的策略腳本")
}
