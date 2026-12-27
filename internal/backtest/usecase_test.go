package backtest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/indicatortest"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/tradingsymboltest"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// backtestNow sits well after every replayed stretch, so no replay is refused for reaching into an
// unfinished hour.
var backtestNow = time.Date(2026, 8, 30, 0, 0, 0, 0, time.UTC)

var backtestStart = time.Date(2026, 8, 29, 0, 0, 0, 0, time.UTC)

const (
	backtestViewerID         = uint(1)
	backtestStrategyScriptID = uint(9)
	backtestQueryMaxResults  = 1000
)

type backtestUnderTest struct {
	backtestSubmissionUseCase *BacktestSubmissionUseCase
	backtestUseCase           *BacktestUseCase
	runQueue                  backtestRunQueue
	kCandleRepository         *kcandle.MockKCandleRepository
	indicatorScriptProxy      *indicator.MockIndicatorScriptProxy
}

// newBacktestUnderTest wires the real domain services and models, mocking only storage and script
// execution.
func newBacktestUnderTest(t *testing.T) backtestUnderTest {
	controller := gomock.NewController(t)
	kCandleRepository := kcandle.NewMockKCandleRepository(controller)
	indicatorScriptProxy := indicator.NewMockIndicatorScriptProxy(t)
	now := func() time.Time { return backtestNow }

	strategyScriptRepository := strategyscript.NewMockStrategyScriptRepository(t)
	strategyScriptRepository.EXPECT().FindOne(mock.Anything, backtestStrategyScriptID).
		Return(strategyscript.StrategyScript{
			ID: backtestStrategyScriptID, OwnerID: backtestViewerID, Name: "均線", Script: "the script",
		}, nil).Maybe()
	publishedStrategyScriptRepository := strategyscript.NewMockPublishedStrategyScriptRepository(t)
	publishedStrategyScriptRepository.EXPECT().FindOne(mock.Anything, mock.Anything).
		Return(strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished).Maybe()

	backtestUseCase := NewBacktestUseCase(
		kCandleRepository, indicatorScriptProxy, now, tradingsymboltest.Unregistered(t), testsupport.CryptoOnlyMarketCatalog(), backtestQueryMaxResults, 0)
	runQueue := newBacktestRunQueue(controller)

	return backtestUnderTest{
		backtestSubmissionUseCase: NewBacktestSubmissionUseCase(
			strategyscript.NewStrategyScriptAccessUseCase(strategyScriptRepository, publishedStrategyScriptRepository),
			newQueueingBacktestRunUseCase(t, controller, runQueue, backtestUseCase, nil)),
		backtestUseCase:      backtestUseCase,
		runQueue:             runQueue,
		kCandleRepository:    kCandleRepository,
		indicatorScriptProxy: indicatorScriptProxy,
	}
}

func backtestRequestDto() BacktestRequestDto {
	return BacktestRequestDto{
		Symbol:              "BTCUSDT",
		AggregationInterval: "1h",
		StartTime:           backtestStart,
		EndTime:             backtestStart.Add(4 * time.Hour),
		InitialCapital:      decimal.NewFromInt(10000),
		PositionSizingMode:  "allIn",
	}
}

// replayRequestDto is the request as the queue later hands it to the replay, script already resolved.
func replayRequestDto() BacktestRequestDto {
	requestDto := backtestRequestDto()
	requestDto.Script = "the script"

	return requestDto
}

// storedHourlyCandle builds a stored candle that many hours into the stretch.
func storedHourlyCandle(hour int, closePrice string) kcandle.KCandle {
	return kcandle.KCandle{
		Symbol:   "BTCUSDT",
		OpenTime: backtestStart.Add(time.Duration(hour) * time.Hour),
		Open:     decimal.RequireFromString(closePrice),
		High:     decimal.RequireFromString(closePrice),
		Low:      decimal.RequireFromString(closePrice),
		Close:    decimal.RequireFromString(closePrice),
	}
}

func TestSubmitBacktest(t *testing.T) {
	t.Run("a well formed request is queued at once, named after its script, without reading any candle", func(t *testing.T) {
		fixture := newBacktestUnderTest(t)
		saved := fixture.runQueue.acceptsOneRun(0)

		runDto, err := fixture.backtestSubmissionUseCase.SubmitBacktest(t.Context(), backtestViewerID, BacktestSubmissionDto{
			RunSubject: namingStrategyScript(backtestStrategyScriptID), Request: backtestRequestDto(),
		})

		require.NoError(t, err)
		assert.Equal(t, "queued", runDto.Status)
		assert.Equal(t, "spotScript", runDto.Kind)
		assert.Equal(t, 0, runDto.ProgressPercent)
		assert.Equal(t, "BTCUSDT", runDto.Symbol)
		assert.Equal(t, "1h", runDto.Interval)
		assert.Equal(t, "均線", runDto.SubjectName)
		require.NotNil(t, runDto.StrategyScriptID)
		assert.Equal(t, backtestStrategyScriptID, *runDto.StrategyScriptID)
		assert.Nil(t, runDto.Leverage)
		assert.Nil(t, runDto.TotalReturnRate)
		assert.Equal(t, backtestViewerID, saved.OwnerID)
		assert.Equal(t, "the script", saved.Request.SpotScript.Script)
	})

	t.Run("a very short stretch is still queued rather than replayed on the spot", func(t *testing.T) {
		fixture := newBacktestUnderTest(t)
		fixture.runQueue.acceptsOneRun(0)
		requestDto := backtestRequestDto()
		requestDto.EndTime = backtestStart.Add(2 * time.Hour)

		runDto, err := fixture.backtestSubmissionUseCase.SubmitBacktest(t.Context(), backtestViewerID, BacktestSubmissionDto{
			RunSubject: namingStrategyScript(backtestStrategyScriptID), Request: requestDto,
		})

		require.NoError(t, err)
		assert.Equal(t, "queued", runDto.Status)
	})

	t.Run("an algorithm written in the request is queued with no script to name", func(t *testing.T) {
		fixture := newBacktestUnderTest(t)
		saved := fixture.runQueue.acceptsOneRun(0)

		runDto, err := fixture.backtestSubmissionUseCase.SubmitBacktest(t.Context(), backtestViewerID, BacktestSubmissionDto{
			RunSubject: carrying("written here"), Request: backtestRequestDto(),
		})

		require.NoError(t, err)
		assert.Nil(t, runDto.StrategyScriptID)
		assert.Equal(t, "", runDto.SubjectName)
		assert.Equal(t, "written here", saved.Request.SpotScript.Script)
	})

	t.Run("a stretch that ends before it starts is refused and nothing is queued", func(t *testing.T) {
		fixture := newBacktestUnderTest(t)
		fixture.runQueue.queuesNothing()
		requestDto := backtestRequestDto()
		requestDto.StartTime = backtestStart.Add(10 * time.Hour)
		requestDto.EndTime = backtestStart

		_, err := fixture.backtestSubmissionUseCase.SubmitBacktest(t.Context(), backtestViewerID, BacktestSubmissionDto{
			RunSubject: namingStrategyScript(backtestStrategyScriptID), Request: requestDto,
		})

		assert.ErrorIs(t, err, ErrBacktestValidation)
	})

	t.Run("starting capital of zero is refused and nothing is queued", func(t *testing.T) {
		fixture := newBacktestUnderTest(t)
		fixture.runQueue.queuesNothing()
		requestDto := backtestRequestDto()
		requestDto.InitialCapital = decimal.Zero

		_, err := fixture.backtestSubmissionUseCase.SubmitBacktest(t.Context(), backtestViewerID, BacktestSubmissionDto{
			RunSubject: namingStrategyScript(backtestStrategyScriptID), Request: requestDto,
		})

		assert.ErrorIs(t, err, ErrBacktestValidation)
	})

	t.Run("a knob nobody declared is refused by name and nothing is queued", func(t *testing.T) {
		fixture := newBacktestUnderTest(t)
		fixture.runQueue.queuesNothing()
		requestDto := backtestRequestDto()
		requestDto.ParameterValues = []strategyscript.StrategyScriptParameterValueDto{{Name: "不存在的旋鈕", Value: 3}}

		_, err := fixture.backtestSubmissionUseCase.SubmitBacktest(t.Context(), backtestViewerID, BacktestSubmissionDto{
			RunSubject: namingStrategyScript(backtestStrategyScriptID), Request: requestDto,
		})

		require.ErrorIs(t, err, ErrBacktestValidation)
		assert.Contains(t, err.Error(), "不存在的旋鈕")
	})

	t.Run("an owner at the limit is refused with the limit, and the request comes before the limit", func(t *testing.T) {
		fixture := newBacktestUnderTest(t)
		fixture.runQueue.refusesAtTheLimit()

		_, err := fixture.backtestSubmissionUseCase.SubmitBacktest(t.Context(), backtestViewerID, BacktestSubmissionDto{
			RunSubject: namingStrategyScript(backtestStrategyScriptID), Request: backtestRequestDto(),
		})

		require.ErrorIs(t, err, ErrBacktestRunOwnerLimitReached)
		limit, limitReached := BacktestRunOwnerLimit(err)
		assert.True(t, limitReached)
		assert.Equal(t, backtestRunOwnerActiveLimit, limit)
		assert.Contains(t, err.Error(), "你同時最多 3 筆回測在排隊或進行中，等其中一筆結束再送")

		invalid := backtestRequestDto()
		invalid.InitialCapital = decimal.Zero
		_, invalidError := fixture.backtestSubmissionUseCase.SubmitBacktest(t.Context(), backtestViewerID, BacktestSubmissionDto{
			RunSubject: namingStrategyScript(backtestStrategyScriptID), Request: invalid,
		})

		assert.ErrorIs(t, invalidError, ErrBacktestValidation)
		assert.NotErrorIs(t, invalidError, ErrBacktestRunOwnerLimitReached)
	})

	t.Run("one below the limit is still queued", func(t *testing.T) {
		fixture := newBacktestUnderTest(t)
		saved := fixture.runQueue.acceptsOneRun(backtestRunOwnerActiveLimit - 1)

		_, err := fixture.backtestSubmissionUseCase.SubmitBacktest(t.Context(), backtestViewerID, BacktestSubmissionDto{
			RunSubject: namingStrategyScript(backtestStrategyScriptID), Request: backtestRequestDto(),
		})

		require.NoError(t, err)
		assert.Equal(t, backtestViewerID, saved.OwnerID)
	})
}

func TestRunBacktest(t *testing.T) {
	t.Run("reads the stretch asked for, stopping at the hour still running", func(t *testing.T) {
		fixture := newBacktestUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
			DoAndReturn(func(
				_ context.Context, query kcandle.KCandleQueryDomain, limit int,
			) ([]kcandle.KCandle, error) {
				assert.Equal(t, "BTCUSDT", query.Symbol())
				assert.Equal(t, backtestStart, query.StartTime())
				assert.Equal(t, backtestStart.Add(4*time.Hour), query.EndTime())
				// Five hourly buckets plus one spare, sixty one-minute candles each.
				assert.Equal(t, 6*60, limit)
				return []kcandle.KCandle{
					storedHourlyCandle(0, "100"), storedHourlyCandle(1, "110"),
				}, nil
			})
		fixture.indicatorScriptProxy.EXPECT().
			ExecuteForEachCandle(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(indicatortest.SignalsSaying(position.SignalHold, position.SignalHold), nil).Once()

		_, err := fixture.backtestUseCase.RunBacktest(t.Context(), replayRequestDto(), nil)

		assert.NoError(t, err)
	})

	t.Run("replays the script over the finished hours, oldest first", func(t *testing.T) {
		fixture := newBacktestUnderTest(t)
		fixture.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
			Return([]kcandle.KCandle{
				storedHourlyCandle(0, "100"),
				storedHourlyCandle(1, "110"),
				storedHourlyCandle(2, "120"),
			}, nil)
		fixture.indicatorScriptProxy.EXPECT().
			ExecuteForEachCandle(mock.Anything, "the script", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			RunAndReturn(func(
				_ context.Context,
				_ string,
				resultType strategyscript.IndicatorResultTypeDomain,
				kCandleVos []kcandle.KCandleVo,
				_ strategyscript.StrategyScriptParametersDomain,
				_ indicator.IReplayProgressSink,
			) ([]map[string]indicator.IndicatorValueVo, error) {
				// A replay always runs the script under the signal kind.
				assert.True(t, resultType.IsSignal())
				require.Len(t, kCandleVos, 3)
				assert.Equal(t, backtestStart.Unix(), kCandleVos[0].OpenTimeUnixSeconds)
				assert.Equal(t, 100.0, kCandleVos[0].Close)
				assert.Equal(t, 120.0, kCandleVos[2].Close)
				return indicatortest.SignalsSaying(position.SignalHold, position.SignalHold, position.SignalHold), nil
			}).Once()

		_, err := fixture.backtestUseCase.RunBacktest(t.Context(), replayRequestDto(), nil)

		assert.NoError(t, err)
	})

	t.Run("hands back the report card, the trades and the curve together", func(t *testing.T) {
		fixture := newBacktestUnderTest(t)
		fixture.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
			Return([]kcandle.KCandle{
				storedHourlyCandle(0, "100"),
				storedHourlyCandle(1, "110"),
				storedHourlyCandle(2, "120"),
			}, nil)
		fixture.indicatorScriptProxy.EXPECT().
			ExecuteForEachCandle(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(indicatortest.SignalsSaying(position.SignalBuy, position.SignalSell, position.SignalHold), nil).Once()

		result, err := fixture.backtestUseCase.RunBacktest(t.Context(), replayRequestDto(), nil)

		require.NoError(t, err)
		assert.Equal(t, "BTCUSDT", result.Symbol)
		assert.Equal(t, "1h", result.Interval)
		assert.Equal(t, backtestStart, result.StartTime)
		assert.Equal(t, backtestStart.Add(2*time.Hour), result.EndTime)
		assert.Equal(t, 3, result.UsedCandleCount)
		assert.Len(t, result.EquityCurve, 3)
		// Bought at 100 and sold at 110 makes 1,000; the account then sits in cash
		// through the rise to 120.
		require.Len(t, result.ClosedTrades, 1)
		assert.True(t, decimal.NewFromInt(1000).Equal(result.ClosedTrades[0].Profit),
			"profit was %s", result.ClosedTrades[0].Profit)
		assert.Equal(t, 1, result.Summary.PositionOpenCount)
		// One script cannot disagree with itself, so conflicts are always zero when replaying a
		// strategy script.
		assert.Equal(t, 0, result.Summary.ConflictedCandleCount)
	})

	t.Run("a strategy script that only ever holds reports no trades rather than a failure", func(t *testing.T) {
		fixture := newBacktestUnderTest(t)
		fixture.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
			Return([]kcandle.KCandle{
				storedHourlyCandle(0, "100"), storedHourlyCandle(1, "110"),
			}, nil)
		fixture.indicatorScriptProxy.EXPECT().
			ExecuteForEachCandle(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(indicatortest.SignalsSaying(position.SignalHold, position.SignalHold), nil).Once()

		result, err := fixture.backtestUseCase.RunBacktest(t.Context(), replayRequestDto(), nil)

		require.NoError(t, err)
		assert.Empty(t, result.ClosedTrades)
		assert.Equal(t, 0, result.Summary.PositionOpenCount)
		assert.Nil(t, result.Summary.WinRate)
		assert.Len(t, result.EquityCurve, 2)
	})

	t.Run("a stretch holding one finished hour is refused", func(t *testing.T) {
		fixture := newBacktestUnderTest(t)
		fixture.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
			Return([]kcandle.KCandle{storedHourlyCandle(0, "100")}, nil)

		_, err := fixture.backtestUseCase.RunBacktest(t.Context(), replayRequestDto(), nil)

		assert.ErrorIs(t, err, ErrBacktestValidation)
	})

	t.Run("a stretch holding nothing is refused", func(t *testing.T) {
		fixture := newBacktestUnderTest(t)
		fixture.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
			Return(nil, nil)

		_, err := fixture.backtestUseCase.RunBacktest(t.Context(), replayRequestDto(), nil)

		assert.ErrorIs(t, err, ErrBacktestValidation)
	})

	t.Run("a script that could not run brings the replay down", func(t *testing.T) {
		fixture := newBacktestUnderTest(t)
		fixture.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
			Return([]kcandle.KCandle{
				storedHourlyCandle(0, "100"), storedHourlyCandle(1, "110"),
			}, nil)
		fixture.indicatorScriptProxy.EXPECT().
			ExecuteForEachCandle(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(nil, strategyscript.ErrIndicatorScriptFailed).Once()

		_, err := fixture.backtestUseCase.RunBacktest(t.Context(), replayRequestDto(), nil)

		assert.ErrorIs(t, err, strategyscript.ErrIndicatorScriptFailed)
	})

	t.Run("a knob the script reads but nobody declared is reported by name", func(t *testing.T) {
		fixture := newBacktestUnderTest(t)
		fixture.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
			Return([]kcandle.KCandle{
				storedHourlyCandle(0, "100"), storedHourlyCandle(1, "110"),
			}, nil)
		fixture.indicatorScriptProxy.EXPECT().
			ExecuteForEachCandle(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(nil, indicator.UndeclaredParameter("period")).Once()

		_, err := fixture.backtestUseCase.RunBacktest(t.Context(), replayRequestDto(), nil)

		parameterName, isUndeclared := indicator.UndeclaredParameterName(err)
		assert.True(t, isUndeclared)
		assert.Equal(t, "period", parameterName)
	})

	t.Run("storage refusing to answer is passed on as it came", func(t *testing.T) {
		fixture := newBacktestUnderTest(t)
		storageError := errors.New("storage is down")
		fixture.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
			Return(nil, storageError)

		_, err := fixture.backtestUseCase.RunBacktest(t.Context(), replayRequestDto(), nil)

		assert.ErrorIs(t, err, storageError)
	})
}

func TestSubmitBacktestWalksTheSameGatesACalculationWalks(t *testing.T) {
	// Both use cases share the gates through the same service; this proves it on this path.
	t.Run("somebody else's published strategy script is queued", func(t *testing.T) {
		fixture := newBacktestGateUnderTest(t, true, "calculation")
		saved := fixture.runQueue.acceptsOneRun(0)

		_, err := fixture.backtestSubmissionUseCase.SubmitBacktest(t.Context(), backtestStrangerID, BacktestSubmissionDto{
			RunSubject: namingStrategyScript(backtestStrategyScriptID), Request: backtestRequestDto(),
		})

		require.NoError(t, err)
		assert.Equal(t, backtestStrangerID, saved.OwnerID)
		assert.Equal(t, "the script", saved.Request.SpotScript.Script)
	})

	t.Run("somebody else's unpublished strategy script is not there", func(t *testing.T) {
		fixture := newBacktestGateUnderTest(t, false, "calculation")
		fixture.runQueue.queuesNothing()

		_, err := fixture.backtestSubmissionUseCase.SubmitBacktest(t.Context(), backtestStrangerID, BacktestSubmissionDto{
			RunSubject: namingStrategyScript(backtestStrategyScriptID), Request: backtestRequestDto(),
		})

		require.ErrorIs(t, err, strategyscript.ErrStrategyScriptNotFound)
	})

	t.Run("a chart strategy script is not replayed", func(t *testing.T) {
		fixture := newBacktestGateUnderTest(t, true, "chart")
		fixture.runQueue.queuesNothing()

		_, err := fixture.backtestSubmissionUseCase.SubmitBacktest(t.Context(), backtestStrangerID, BacktestSubmissionDto{
			RunSubject: namingStrategyScript(backtestStrategyScriptID), Request: backtestRequestDto(),
		})

		require.ErrorIs(t, err, strategyscript.ErrStrategyScriptUsageNotCalculation)
		assert.Contains(t, err.Error(), "這支策略腳本是圖表用，不能回測")
	})

	t.Run("a strategy script whose usage cannot be read is not replayed", func(t *testing.T) {
		fixture := newBacktestGateUnderTest(t, true, "sideways")
		fixture.runQueue.queuesNothing()

		_, err := fixture.backtestSubmissionUseCase.SubmitBacktest(t.Context(), backtestStrangerID, BacktestSubmissionDto{
			RunSubject: namingStrategyScript(backtestStrategyScriptID), Request: backtestRequestDto(),
		})

		require.ErrorIs(t, err, strategyscript.ErrStrategyScriptValidation)
	})
}

// backtestStrangerID is somebody who does not own the strategy script being replayed.
const backtestStrangerID = uint(2)

// newBacktestGateUnderTest replays somebody else's strategy script, published to the marketplace or
// not per the argument, and used as the usage says.
func newBacktestGateUnderTest(t *testing.T, isPublished bool, usage string) backtestUnderTest {
	controller := gomock.NewController(t)
	kCandleRepository := kcandle.NewMockKCandleRepository(controller)
	indicatorScriptProxy := indicator.NewMockIndicatorScriptProxy(t)
	now := func() time.Time { return backtestNow }

	strategyScriptRepository := strategyscript.NewMockStrategyScriptRepository(t)
	strategyScriptRepository.EXPECT().FindOne(mock.Anything, backtestStrategyScriptID).
		Return(strategyscript.StrategyScript{
			ID: backtestStrategyScriptID, OwnerID: backtestViewerID, Script: "the script", Usage: usage,
		}, nil).Maybe()

	publishedStrategyScriptRepository := strategyscript.NewMockPublishedStrategyScriptRepository(t)
	if isPublished {
		publishedStrategyScriptRepository.EXPECT().FindOne(mock.Anything, backtestStrategyScriptID).
			Return(strategyscript.PublishedStrategyScript{StrategyScriptID: backtestStrategyScriptID}, nil).Maybe()
	} else {
		publishedStrategyScriptRepository.EXPECT().FindOne(mock.Anything, backtestStrategyScriptID).
			Return(strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished).Maybe()
	}

	backtestUseCase := NewBacktestUseCase(
		kCandleRepository, indicatorScriptProxy, now, tradingsymboltest.Unregistered(t), testsupport.CryptoOnlyMarketCatalog(), backtestQueryMaxResults, 0)
	runQueue := newBacktestRunQueue(controller)

	return backtestUnderTest{
		backtestSubmissionUseCase: NewBacktestSubmissionUseCase(
			strategyscript.NewStrategyScriptAccessUseCase(strategyScriptRepository, publishedStrategyScriptRepository),
			newQueueingBacktestRunUseCase(t, controller, runQueue, backtestUseCase, nil)),
		backtestUseCase:      backtestUseCase,
		runQueue:             runQueue,
		kCandleRepository:    kCandleRepository,
		indicatorScriptProxy: indicatorScriptProxy,
	}
}

// namingStrategyScript runs the saved strategy script with this identifier.
func namingStrategyScript(strategyScriptID uint) strategyscript.RunSubjectDto {
	return strategyscript.RunSubjectDto{StrategyScriptID: strategyScriptID}
}

// carrying is how these tests say "run this algorithm, which was never saved".
func carrying(script string) strategyscript.RunSubjectDto {
	return strategyscript.RunSubjectDto{Script: script}
}

const spotRefusesOrderFlow = "訂單流價位寬度只提供給合約行情種類的策略腳本"

// carryingWithOrderFlow is an unsaved algorithm that declares an order flow price step.
func carryingWithOrderFlow() strategyscript.RunSubjectDto {
	return strategyscript.RunSubjectDto{Script: "the script", Parameters: []strategyscript.StrategyScriptParameterWriteDto{
		{Name: "寬", Kind: "orderFlowPriceStep", DefaultValue: 10},
	}}
}

func TestASpotBacktestOfAnAlgorithmDeclaringOrderFlowIsRefusedBeforeItIsQueued(t *testing.T) {
	fixture := newBacktestUnderTest(t)

	_, err := fixture.backtestSubmissionUseCase.SubmitBacktest(t.Context(), backtestViewerID, BacktestSubmissionDto{
		RunSubject: carryingWithOrderFlow(), Request: backtestRequestDto(),
	})

	require.ErrorIs(t, err, ErrBacktestValidation)
	assert.Contains(t, err.Error(), spotRefusesOrderFlow)
}

func TestASpotReplayDeclaringOrderFlowIsRefusedBeforeReadingAnything(t *testing.T) {
	fixture := newBacktestUnderTest(t)
	requestDto := replayRequestDto()
	requestDto.Parameters = []strategyscript.StrategyScriptParameterWriteDto{{Name: "寬", Kind: "orderFlowPriceStep", DefaultValue: 10}}

	_, err := fixture.backtestUseCase.RunBacktest(t.Context(), requestDto, nil)

	require.ErrorIs(t, err, ErrBacktestValidation)
	assert.Contains(t, err.Error(), spotRefusesOrderFlow)
}

const replayTimeAllowanceUnderTest = 20 * time.Millisecond

// aScriptOutlastingItsAllowance blocks until the caller stops waiting, like a script over a very long stretch.
func aScriptOutlastingItsAllowance[Input any](
	executionContext context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain,
	_ []Input, _ strategyscript.StrategyScriptParametersDomain, _ indicator.IReplayProgressSink,
) ([]map[string]indicator.IndicatorValueVo, error) {
	<-executionContext.Done()

	return nil, errors.New("stopped because the request ended")
}

func spotStoredCandles() []kcandle.KCandle {
	kCandles := make([]kcandle.KCandle, 0, 2)
	for hour := range 2 {
		price := decimal.NewFromInt(100)
		kCandles = append(kCandles, kcandle.KCandle{
			Symbol: "BTCUSDT", OpenTime: contractBacktestUseCaseStart.Add(time.Duration(hour) * time.Hour),
			Open: price, High: price, Low: price, Close: price,
		})
	}

	return kCandles
}

func TestSpotReplayStopsWhenItsTimeAllowanceRunsOut(t *testing.T) {
	controller := gomock.NewController(t)
	kCandleRepository := kcandle.NewMockKCandleRepository(controller)
	kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(spotStoredCandles(), nil).AnyTimes()
	indicatorScriptProxy := indicator.NewMockIndicatorScriptProxy(t)
	indicatorScriptProxy.EXPECT().
		ExecuteForEachCandle(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(aScriptOutlastingItsAllowance[kcandle.KCandleVo]).Maybe()
	now := func() time.Time { return contractBacktestUseCaseStart.Add(24 * time.Hour) }
	backtestUseCase := NewBacktestUseCase(
		kCandleRepository, indicatorScriptProxy, now, tradingsymboltest.Unregistered(t), testsupport.CryptoOnlyMarketCatalog(), 1000, 0)

	t.Run("replaying a script", func(t *testing.T) {
		_, err := backtestUseCase.RunBacktest(context.Background(), BacktestRequestDto{
			Symbol: "BTCUSDT", AggregationInterval: "1h",
			StartTime: contractBacktestUseCaseStart, EndTime: contractBacktestUseCaseStart.Add(4 * time.Hour),
			Script: "the script", InitialCapital: decimal.NewFromInt(10000),
			TimeAllowance: replayTimeAllowanceUnderTest,
		}, nil)

		require.ErrorIs(t, err, ErrBacktestTimeAllowanceSpent)
		assert.Contains(t, err.Error(), "0.02 秒")
	})

	t.Run("replaying a trading strategy", func(t *testing.T) {
		_, err := backtestUseCase.RunTradingStrategyBacktest(context.Background(), TradingStrategyBacktestRequestDto{
			Symbol:    "BTCUSDT",
			StartTime: contractBacktestUseCaseStart, EndTime: contractBacktestUseCaseStart.Add(4 * time.Hour),
			SignalSources: []ResolvedSignalSourceDto{
				{Label: "A", AggregationInterval: "1h", Script: "the script"},
			},
			BuyCondition:   tradingstrategy.TradingStrategyConditionDto{SourceLabel: "A", Signal: "buy"},
			SellCondition:  tradingstrategy.TradingStrategyConditionDto{SourceLabel: "A", Signal: "sell"},
			InitialCapital: decimal.NewFromInt(10000),
			TimeAllowance:  replayTimeAllowanceUnderTest,
		}, nil)

		require.ErrorIs(t, err, ErrBacktestTimeAllowanceSpent)
	})

	t.Run("whoever asked giving up is not the allowance running out", func(t *testing.T) {
		askerContext, giveUp := context.WithCancel(context.Background())
		giveUp()

		_, err := backtestUseCase.RunBacktest(askerContext, BacktestRequestDto{
			Symbol: "BTCUSDT", AggregationInterval: "1h",
			StartTime: contractBacktestUseCaseStart, EndTime: contractBacktestUseCaseStart.Add(4 * time.Hour),
			Script: "the script", InitialCapital: decimal.NewFromInt(10000),
			TimeAllowance: replayTimeAllowanceUnderTest,
		}, nil)

		require.Error(t, err)
		assert.NotErrorIs(t, err, ErrBacktestTimeAllowanceSpent)
	})
}

func TestContractReplayStopsWhenItsTimeAllowanceRunsOut(t *testing.T) {
	stopsSlowly := func(boundaries contractBacktestUseCaseMocks) {
		boundaries.contractIndicatorScriptProxy.EXPECT().
			ExecuteForEachCandle(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			RunAndReturn(aScriptOutlastingItsAllowance[contractkcandle.ContractKCandleVo]).Once()
	}

	t.Run("replaying a script", func(t *testing.T) {
		contractBacktestUseCase := newContractBacktestUseCaseUnderTest(t, stopsSlowly)
		requestDto := contractBacktestUseCaseRequest()
		requestDto.TimeAllowance = replayTimeAllowanceUnderTest

		_, err := contractBacktestUseCase.RunContractBacktest(context.Background(), requestDto, nil)

		require.ErrorIs(t, err, ErrBacktestTimeAllowanceSpent)
		assert.Contains(t, err.Error(), "0.02 秒")
	})

	t.Run("replaying a trading strategy", func(t *testing.T) {
		contractBacktestUseCase := newContractBacktestUseCaseUnderTest(t, stopsSlowly)
		requestDto := contractTradingStrategyBacktestUseCaseRequest()
		requestDto.TimeAllowance = replayTimeAllowanceUnderTest

		_, err := contractBacktestUseCase.RunContractTradingStrategyBacktest(context.Background(), requestDto, nil)

		require.ErrorIs(t, err, ErrBacktestTimeAllowanceSpent)
	})
}

func TestContractReplayAllowanceCoversEverySourceTogether(t *testing.T) {
	// Fake time moves only while a source is waiting, so real work can never spend the allowance first.
	synctest.Test(t, func(t *testing.T) {
		// Each source takes 15ms on its own — within 20ms alone, beyond it together.
		takesFifteenMilliseconds := func(boundaries contractBacktestUseCaseMocks) {
			boundaries.contractIndicatorScriptProxy.EXPECT().
				ExecuteForEachCandle(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				RunAndReturn(func(
					executionContext context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain,
					contractKCandles []contractkcandle.ContractKCandleVo, _ strategyscript.StrategyScriptParametersDomain,
					_ indicator.IReplayProgressSink,
				) ([]map[string]indicator.IndicatorValueVo, error) {
					select {
					case <-executionContext.Done():
						return nil, errors.New("stopped because the request ended")
					case <-time.After(15 * time.Millisecond):
					}

					perBar := make([]map[string]indicator.IndicatorValueVo, 0, len(contractKCandles))
					for range contractKCandles {
						perBar = append(perBar, map[string]indicator.IndicatorValueVo{position.SignalIndicatorKey: {Signal: position.SignalHold}})
					}

					return perBar, nil
				}).Times(2)
		}
		requestDto := contractTradingStrategyBacktestUseCaseRequest()
		requestDto.SignalSources = append(requestDto.SignalSources, ResolvedSignalSourceDto{
			Label: "B", AggregationInterval: "1h", Script: "the script", MarketDataKind: "contractKCandle",
		})

		requestDto.TimeAllowance = replayTimeAllowanceUnderTest
		contractBacktestUseCase := newContractBacktestUseCaseUnderTest(t, takesFifteenMilliseconds)

		_, err := contractBacktestUseCase.RunContractTradingStrategyBacktest(context.Background(), requestDto, nil)

		require.ErrorIs(t, err, ErrBacktestTimeAllowanceSpent)
	})
}

func TestContractSplitReplayRunsTheScriptOnceOverTheWholeHistory(t *testing.T) {
	onceOverEveryBar := func(boundaries contractBacktestUseCaseMocks) {
		boundaries.contractIndicatorScriptProxy.EXPECT().
			ExecuteForEachCandle(mock.Anything, mock.Anything, mock.Anything, mock.MatchedBy(func(items []contractkcandle.ContractKCandleVo) bool { return len(items) == 2 }), mock.Anything, mock.Anything).
			Return([]map[string]indicator.IndicatorValueVo{
				{position.SignalIndicatorKey: {Signal: position.SignalHold}},
				{position.SignalIndicatorKey: {Signal: position.SignalHold}},
			}, nil).Once()
	}
	requestDto := contractBacktestUseCaseRequest()
	requestDto.ValidationStartTime = contractBacktestUseCaseStart.Add(time.Hour)

	resultDto, err := newContractBacktestUseCaseUnderTest(t, onceOverEveryBar).
		RunContractBacktest(context.Background(), requestDto, nil)

	require.NoError(t, err)
	require.NotNil(t, resultDto.Validation)
	assert.Equal(t, 1, resultDto.Validation.UsedCandleCount)
}

func TestSpotReplayAllowanceCoversReadingTheMarket(t *testing.T) {
	controller := gomock.NewController(t)
	kCandleRepository := kcandle.NewMockKCandleRepository(controller)
	kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(executionContext context.Context, _ kcandle.KCandleQueryDomain, _ int) ([]kcandle.KCandle, error) {
			<-executionContext.Done()

			return nil, executionContext.Err()
		})
	now := func() time.Time { return contractBacktestUseCaseStart.Add(24 * time.Hour) }
	backtestUseCase := NewBacktestUseCase(
		kCandleRepository, indicator.NewMockIndicatorScriptProxy(t), now, tradingsymboltest.Unregistered(t), testsupport.CryptoOnlyMarketCatalog(), 1000, 0)

	_, err := backtestUseCase.RunBacktest(context.Background(), BacktestRequestDto{
		Symbol: "BTCUSDT", AggregationInterval: "1h",
		StartTime: contractBacktestUseCaseStart, EndTime: contractBacktestUseCaseStart.Add(4 * time.Hour),
		Script: "the script", InitialCapital: decimal.NewFromInt(10000),
		TimeAllowance: replayTimeAllowanceUnderTest,
	}, nil)

	require.ErrorIs(t, err, ErrBacktestTimeAllowanceSpent)
}

func TestContractReplayAllowanceCoversReadingTheMarket(t *testing.T) {
	readsSlowly := func(boundaries contractBacktestUseCaseMocks) {
		boundaries.kCandleContractRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
			DoAndReturn(func(executionContext context.Context, _ kcandle.KCandleQueryDomain, _ int) ([]contractkcandle.KCandleContract, error) {
				<-executionContext.Done()

				return nil, executionContext.Err()
			})
	}

	requestDto := contractBacktestUseCaseRequest()
	requestDto.TimeAllowance = replayTimeAllowanceUnderTest

	_, err := newContractBacktestUseCaseUnderTest(t, readsSlowly).RunContractBacktest(context.Background(), requestDto, nil)

	require.ErrorIs(t, err, ErrBacktestTimeAllowanceSpent)
}

// neverGivenACompartment waits out the allowance for a compartment slot, as the script proxy does when every slot stays taken.
func neverGivenACompartment[Input any](
	executionContext context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain,
	_ []Input, _ strategyscript.StrategyScriptParametersDomain, _ indicator.IReplayProgressSink,
) ([]map[string]indicator.IndicatorValueVo, error) {
	<-executionContext.Done()

	return nil, fmt.Errorf("%w: every slot stayed taken", indicator.ErrIndicatorScriptCompartmentsBusy)
}

func TestReplayWaitingForACompartmentIsBlamedOnWhoeverStoppedTheWait(t *testing.T) {
	spotReplay := func(t *testing.T, executionContext context.Context) error {
		controller := gomock.NewController(t)
		kCandleRepository := kcandle.NewMockKCandleRepository(controller)
		kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
			Return(spotStoredCandles(), nil)
		indicatorScriptProxy := indicator.NewMockIndicatorScriptProxy(t)
		indicatorScriptProxy.EXPECT().
			ExecuteForEachCandle(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			RunAndReturn(neverGivenACompartment[kcandle.KCandleVo]).Once()
		now := func() time.Time { return contractBacktestUseCaseStart.Add(24 * time.Hour) }

		_, err := NewBacktestUseCase(
			kCandleRepository, indicatorScriptProxy, now, tradingsymboltest.Unregistered(t), testsupport.CryptoOnlyMarketCatalog(), 1000, 0,
		).RunBacktest(executionContext, BacktestRequestDto{
			Symbol: "BTCUSDT", AggregationInterval: "1h",
			StartTime: contractBacktestUseCaseStart, EndTime: contractBacktestUseCaseStart.Add(4 * time.Hour),
			Script: "the script", InitialCapital: decimal.NewFromInt(10000),
			TimeAllowance: replayTimeAllowanceUnderTest,
		}, nil)
		return err
	}
	contractReplay := func(t *testing.T, executionContext context.Context) error {
		contractBacktestUseCase := newContractBacktestUseCaseUnderTest(t,
			func(boundaries contractBacktestUseCaseMocks) {
				boundaries.contractIndicatorScriptProxy.EXPECT().
					ExecuteForEachCandle(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
					RunAndReturn(neverGivenACompartment[contractkcandle.ContractKCandleVo]).Once()
			})
		requestDto := contractBacktestUseCaseRequest()
		requestDto.TimeAllowance = replayTimeAllowanceUnderTest

		_, err := contractBacktestUseCase.RunContractBacktest(executionContext, requestDto, nil)
		return err
	}
	callerGivingUpFirst := func(t *testing.T) context.Context {
		callerContext, giveUp := context.WithTimeout(context.Background(), replayTimeAllowanceUnderTest/4)
		t.Cleanup(giveUp)
		return callerContext
	}
	callerWaiting := func(*testing.T) context.Context { return context.Background() }

	testCases := []struct {
		name          string
		replay        func(t *testing.T, executionContext context.Context) error
		caller        func(t *testing.T) context.Context
		expectedError error
		unexpected    error
	}{
		{name: "a spot replay that waits out its allowance", replay: spotReplay, caller: callerWaiting,
			expectedError: ErrBacktestTimeAllowanceSpent, unexpected: indicator.ErrIndicatorScriptCompartmentsBusy},
		{name: "a contract replay that waits out its allowance", replay: contractReplay, caller: callerWaiting,
			expectedError: ErrBacktestTimeAllowanceSpent, unexpected: indicator.ErrIndicatorScriptCompartmentsBusy},
		{name: "a spot replay whose caller gives up waiting", replay: spotReplay, caller: callerGivingUpFirst,
			expectedError: indicator.ErrIndicatorScriptCompartmentsBusy, unexpected: ErrBacktestTimeAllowanceSpent},
		{name: "a contract replay whose caller gives up waiting", replay: contractReplay, caller: callerGivingUpFirst,
			expectedError: indicator.ErrIndicatorScriptCompartmentsBusy, unexpected: ErrBacktestTimeAllowanceSpent},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := testCase.replay(t, testCase.caller(t))

			require.ErrorIs(t, err, testCase.expectedError)
			assert.NotErrorIs(t, err, testCase.unexpected)
		})
	}
}

var splitStart = time.Date(2025, 6, 16, 0, 0, 0, 0, time.UTC)

// splitBacktestUseCase stores a stock at 188 for two days and at 47 for the two after its 1-for-4 split; every price a script reads lands in seenCloses.
func splitBacktestUseCase(t *testing.T, registeredMarket market.MarketVo, seenCloses *[]float64) *BacktestUseCase {
	t.Helper()
	controller := gomock.NewController(t)

	kCandles := make([]kcandle.KCandle, 0, 4)
	for day, price := range []int64{188, 188, 47, 47} {
		storedPrice := decimal.NewFromInt(price)
		kCandles = append(kCandles, kcandle.KCandle{
			Symbol: "0050", OpenTime: splitStart.AddDate(0, 0, day),
			Open: storedPrice, High: storedPrice, Low: storedPrice, Close: storedPrice, Volume: decimal.NewFromInt(1),
		})
	}
	kCandleRepository := kcandle.NewMockKCandleRepository(controller)
	kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).Return(kCandles, nil)

	indicatorScriptProxy := indicator.NewMockIndicatorScriptProxy(t)
	indicatorScriptProxy.EXPECT().
		ExecuteForEachCandle(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(
			executionContext context.Context, script string, resultType strategyscript.IndicatorResultTypeDomain,
			replayedKCandles []kcandle.KCandleVo, parameters strategyscript.StrategyScriptParametersDomain,
			progress indicator.IReplayProgressSink,
		) ([]map[string]indicator.IndicatorValueVo, error) {
			for _, kCandle := range replayedKCandles {
				*seenCloses = append(*seenCloses, kCandle.Close)
			}

			return buyingFirstThenHolding(executionContext, script, resultType, replayedKCandles, parameters, progress)
		}).Maybe()
	now := func() time.Time { return splitStart.AddDate(0, 1, 0) }
	tradingSymbolReader := NewMockTradingSymbolReader(controller)
	tradingSymbolReader.EXPECT().FindBySymbol(gomock.Any(), "0050").
		Return(tradingsymbol.TradingSymbol{Symbol: "0050", Market: string(registeredMarket)}, true, nil)

	return NewBacktestUseCase(kCandleRepository, indicatorScriptProxy, now, tradingSymbolReader,
		market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{
			market.MarketCrypto:      {},
			market.MarketTaiwanStock: {DailyPriceLimitRate: decimal.RequireFromString("0.1")},
		}), 1000, 0)
}

// TestASplitOnTheCandleTheStretchStopsBeforeChangesNothing stores 188 up to the cut-off and 47 on the candle opening exactly at it, which is read but never replayed.
func TestASplitOnTheCandleTheStretchStopsBeforeChangesNothing(t *testing.T) {
	splitTime := time.Date(2025, 6, 18, 1, 0, 0, 0, time.UTC)
	startTime, endTime := splitTime.Add(-24*time.Hour), splitTime.Add(30*time.Minute)
	scriptRequest := BacktestRequestDto{
		Symbol: "0050", AggregationInterval: "1h", Script: "the script",
		StartTime: startTime, EndTime: endTime, InitialCapital: decimal.NewFromInt(18800),
	}
	portfolio := &BacktestPortfolioDto{Symbols: []string{"0050"}, Weights: []decimal.Decimal{decimal.NewFromInt(1)}}
	strategyRequest := TradingStrategyBacktestRequestDto{
		Symbol: "0050", StartTime: startTime, EndTime: endTime, InitialCapital: decimal.NewFromInt(18800),
		SignalSources: []ResolvedSignalSourceDto{
			{Label: "A", AggregationInterval: "1h", Script: "fine"},
			{Label: "B", AggregationInterval: "4h", Script: "coarse"},
		},
		BuyCondition:  tradingstrategy.TradingStrategyConditionDto{SourceLabel: "A", Signal: "buy"},
		SellCondition: tradingstrategy.TradingStrategyConditionDto{SourceLabel: "B", Signal: "sell"},
	}
	testCases := []struct {
		name string
		run  func(*BacktestUseCase, *BacktestPortfolioUseCase) (BacktestResultDto, error)
	}{
		{"a script", func(backtestUseCase *BacktestUseCase, _ *BacktestPortfolioUseCase) (BacktestResultDto, error) {
			return backtestUseCase.RunBacktest(t.Context(), scriptRequest, nil)
		}},
		{"a trading strategy", func(backtestUseCase *BacktestUseCase, _ *BacktestPortfolioUseCase) (BacktestResultDto, error) {
			return backtestUseCase.RunTradingStrategyBacktest(t.Context(), strategyRequest, nil)
		}},
		{"a script portfolio", func(_ *BacktestUseCase, portfolioUseCase *BacktestPortfolioUseCase) (BacktestResultDto, error) {
			return portfolioUseCase.RunPortfolioBacktest(t.Context(), BacktestPortfolioRequestDto{
				Request: BacktestRunRequestDto{SpotScript: &scriptRequest, Portfolio: portfolio}}, nil)
		}},
		{"a trading strategy portfolio", func(_ *BacktestUseCase, portfolioUseCase *BacktestPortfolioUseCase) (BacktestResultDto, error) {
			return portfolioUseCase.RunPortfolioBacktest(t.Context(), BacktestPortfolioRequestDto{
				Request: BacktestRunRequestDto{SpotTradingStrategy: &strategyRequest, Portfolio: portfolio}}, nil)
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			controller := gomock.NewController(t)
			kCandles := make([]kcandle.KCandle, 0)
			for hour, storedPrice := range map[int]int64{0: 188, 1: 188, 2: 188, 3: 188, 4: 188, 24: 47} {
				price := decimal.NewFromInt(storedPrice)
				kCandles = append(kCandles, kcandle.KCandle{
					Symbol: "0050", OpenTime: startTime.Add(time.Duration(hour) * time.Hour),
					Open: price, High: price, Low: price, Close: price, Volume: decimal.NewFromInt(1)})
			}
			slices.SortFunc(kCandles, func(one kcandle.KCandle, other kcandle.KCandle) int {
				return one.OpenTime.Compare(other.OpenTime)
			})
			kCandleRepository := kcandle.NewMockKCandleRepository(controller)
			kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).Return(kCandles, nil)
			seenCloses := make([]float64, 0)
			indicatorScriptProxy := indicator.NewMockIndicatorScriptProxy(t)
			indicatorScriptProxy.EXPECT().
				ExecuteForEachCandle(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				RunAndReturn(func(
					executionContext context.Context, script string, resultType strategyscript.IndicatorResultTypeDomain,
					replayedKCandles []kcandle.KCandleVo, parameters strategyscript.StrategyScriptParametersDomain,
					progress indicator.IReplayProgressSink,
				) ([]map[string]indicator.IndicatorValueVo, error) {
					for _, kCandle := range replayedKCandles {
						seenCloses = append(seenCloses, kCandle.Close)
					}

					return buyingFirstThenHolding(executionContext, script, resultType, replayedKCandles, parameters, progress)
				}).Maybe()
			now := func() time.Time { return splitTime.AddDate(0, 1, 0) }
			tradingSymbolReader := portfolioSymbolReader(t, portfolioMarkets{"0050": market.MarketTaiwanStock}, nil)
			marketCatalog := market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{
				market.MarketCrypto: {}, market.MarketTaiwanStock: {DailyPriceLimitRate: decimal.RequireFromString("0.1")}})
			backtestUseCase := NewBacktestUseCase(
				kCandleRepository, indicatorScriptProxy, now, tradingSymbolReader, marketCatalog, 1000, 0)

			resultDto, replayError := testCase.run(backtestUseCase,
				NewBacktestPortfolioUseCase(backtestUseCase, tradingSymbolReader, marketCatalog))

			require.NoError(t, replayError)
			require.NotEmpty(t, seenCloses)
			for _, seenClose := range seenCloses {
				assert.InDelta(t, 188, seenClose, 1e-12)
			}
			assert.Equal(t, startTime.Add(4*time.Hour), resultDto.EndTime)
			assert.Equal(t, 1, resultDto.Summary.PositionOpenCount)
			assert.InDelta(t, 0, resultDto.Summary.TotalReturnRate, 1e-12)
		})
	}
}

func TestASplitDoesNotDistortTheReport(t *testing.T) {
	splitEnd := splitStart.AddDate(0, 0, 4)
	runScript := func(backtestUseCase *BacktestUseCase) (BacktestResultDto, error) {
		return backtestUseCase.RunBacktest(context.Background(), BacktestRequestDto{
			Symbol: "0050", AggregationInterval: "1d", Script: "the script",
			StartTime: splitStart, EndTime: splitEnd, InitialCapital: decimal.NewFromInt(10000),
		}, nil)
	}
	runStrategy := func(backtestUseCase *BacktestUseCase) (BacktestResultDto, error) {
		// The finer source sets the pace, so the daily one has to aggregate the stored candles itself.
		return backtestUseCase.RunTradingStrategyBacktest(context.Background(), TradingStrategyBacktestRequestDto{
			Symbol: "0050", StartTime: splitStart, EndTime: splitEnd, InitialCapital: decimal.NewFromInt(10000),
			SignalSources: []ResolvedSignalSourceDto{
				{Label: "A", AggregationInterval: "4h", Script: "fine"},
				{Label: "B", AggregationInterval: "1d", Script: "coarse"},
			},
			BuyCondition:  tradingstrategy.TradingStrategyConditionDto{SourceLabel: "A", Signal: "buy"},
			SellCondition: tradingstrategy.TradingStrategyConditionDto{SourceLabel: "B", Signal: "sell"},
		}, nil)
	}

	for name, run := range map[string]func(*BacktestUseCase) (BacktestResultDto, error){
		"a script": runScript, "a trading strategy": runStrategy,
	} {
		t.Run(name+" on a Taiwan stock reads one price throughout", func(t *testing.T) {
			seenCloses := make([]float64, 0)

			resultDto, replayError := run(splitBacktestUseCase(t, market.MarketTaiwanStock, &seenCloses))

			require.NoError(t, replayError)
			require.NotEmpty(t, seenCloses)
			for _, seenClose := range seenCloses {
				assert.InDelta(t, 47, seenClose, 1e-12)
			}
			assert.InDelta(t, 0, *resultDto.Summary.BuyAndHoldTotalReturnRate, 1e-12)
			assert.Equal(t, 1, resultDto.Summary.PositionOpenCount)
			assert.InDelta(t, 0, resultDto.Summary.TotalReturnRate, 1e-12)
			assert.Zero(t, resultDto.Summary.MaximumDrawdown)
		})

		t.Run(name+" on a crypto pair keeps the crash", func(t *testing.T) {
			resultDto, replayError := run(splitBacktestUseCase(t, market.MarketCrypto, &[]float64{}))

			require.NoError(t, replayError)
			assert.InDelta(t, -0.75, *resultDto.Summary.BuyAndHoldTotalReturnRate, 1e-12)
		})
	}
}

var errSymbolLookupFailed = errors.New("the symbol registry is unreachable")

// riskAdjustedStoredCandles closes days one to three at 110, 99 and 108.9 after opening the first day at 100.
func riskAdjustedStoredCandles() []kcandle.KCandle {
	closes := []struct {
		offset     time.Duration
		closePrice string
	}{
		{0, "100"}, {23 * time.Hour, "110"}, {47 * time.Hour, "99"}, {71 * time.Hour, "108.9"},
	}
	kCandles := make([]kcandle.KCandle, 0, len(closes))
	for _, candle := range closes {
		price := decimal.RequireFromString(candle.closePrice)
		kCandles = append(kCandles, kcandle.KCandle{
			Symbol: "2330", OpenTime: contractBacktestUseCaseStart.Add(candle.offset),
			Open: price, High: price, Low: price, Close: price,
		})
	}

	return kCandles
}

// buyingFirstThenHolding buys on the first candle and holds afterwards.
func buyingFirstThenHolding(
	_ context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain,
	kCandles []kcandle.KCandleVo, _ strategyscript.StrategyScriptParametersDomain, _ indicator.IReplayProgressSink,
) ([]map[string]indicator.IndicatorValueVo, error) {
	perCandleIndicatorValues := make([]map[string]indicator.IndicatorValueVo, 0, len(kCandles))
	for candleIndex := range kCandles {
		signal := position.SignalHold
		if candleIndex == 0 {
			signal = position.SignalBuy
		}
		perCandleIndicatorValues = append(perCandleIndicatorValues,
			map[string]indicator.IndicatorValueVo{position.SignalIndicatorKey: {Signal: signal}})
	}

	return perCandleIndicatorValues, nil
}

func riskAdjustedMarketCatalog() market.MarketCatalogDomain {
	return market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{
		market.MarketCrypto:      {},
		market.MarketTaiwanStock: {TradingDaysPerYear: 252},
	})
}

func riskAdjustedBacktestUseCase(
	t *testing.T, lookUpSymbol func(*MockTradingSymbolReader), readsCandles bool,
) *BacktestUseCase {
	t.Helper()

	controller := gomock.NewController(t)
	kCandleRepository := kcandle.NewMockKCandleRepository(controller)
	indicatorScriptProxy := indicator.NewMockIndicatorScriptProxy(t)
	if readsCandles {
		kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
			Return(riskAdjustedStoredCandles(), nil)
		indicatorScriptProxy.EXPECT().
			ExecuteForEachCandle(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			RunAndReturn(buyingFirstThenHolding).Once()
	}
	now := func() time.Time { return contractBacktestUseCaseStart.Add(30 * 24 * time.Hour) }
	tradingSymbolReader := NewMockTradingSymbolReader(controller)
	lookUpSymbol(tradingSymbolReader)

	return NewBacktestUseCase(kCandleRepository, indicatorScriptProxy, now,
		tradingSymbolReader, riskAdjustedMarketCatalog(), 1000, 0)
}

func riskAdjustedScriptRequest() BacktestRequestDto {
	return BacktestRequestDto{
		Symbol: "2330", AggregationInterval: "1h",
		StartTime: contractBacktestUseCaseStart, EndTime: contractBacktestUseCaseStart.Add(72 * time.Hour),
		Script: "the script", InitialCapital: decimal.NewFromInt(10000), PositionSizingMode: "allIn",
	}
}

func riskAdjustedStrategyRequest() TradingStrategyBacktestRequestDto {
	return TradingStrategyBacktestRequestDto{
		Symbol:    "2330",
		StartTime: contractBacktestUseCaseStart, EndTime: contractBacktestUseCaseStart.Add(72 * time.Hour),
		SignalSources: []ResolvedSignalSourceDto{
			{Label: "A", AggregationInterval: "1h", Script: "the script"},
		},
		BuyCondition:       tradingstrategy.TradingStrategyConditionDto{SourceLabel: "A", Signal: "buy"},
		SellCondition:      tradingstrategy.TradingStrategyConditionDto{SourceLabel: "A", Signal: "sell"},
		InitialCapital:     decimal.NewFromInt(10000),
		PositionSizingMode: "allIn",
	}
}

func roundedToTwoPlaces(t *testing.T, ratio *float64) float64 {
	t.Helper()

	require.NotNil(t, ratio)

	return math.Round(*ratio*100) / 100
}

func TestSpotReplaysAnnualiseByTheSymbolsMarket(t *testing.T) {
	registeredAs := func(market string) func(*MockTradingSymbolReader) {
		return func(tradingSymbolReader *MockTradingSymbolReader) {
			tradingSymbolReader.EXPECT().FindBySymbol(gomock.Any(), "2330").
				Return(tradingsymbol.TradingSymbol{Symbol: "2330", Market: market}, true, nil)
		}
	}
	unregistered := func(tradingSymbolReader *MockTradingSymbolReader) {
		tradingSymbolReader.EXPECT().FindBySymbol(gomock.Any(), "2330").
			Return(tradingsymbol.TradingSymbol{}, false, nil)
	}

	replays := []struct {
		name   string
		replay func(*BacktestUseCase) (BacktestResultDto, error)
	}{
		{"replaying a script", func(backtestUseCase *BacktestUseCase) (BacktestResultDto, error) {
			return backtestUseCase.RunBacktest(context.Background(), riskAdjustedScriptRequest(), nil)
		}},
		{"replaying a trading strategy", func(backtestUseCase *BacktestUseCase) (BacktestResultDto, error) {
			return backtestUseCase.RunTradingStrategyBacktest(context.Background(), riskAdjustedStrategyRequest(), nil)
		}},
	}
	testCases := []struct {
		name            string
		lookUpSymbol    func(*MockTradingSymbolReader)
		expectedSharpe  float64
		expectedSortino float64
	}{
		{"a Taiwan stock counts 252 days a year", registeredAs(string(market.MarketTaiwanStock)), 4.58, 9.17},
		{"a crypto symbol counts 365 days a year", registeredAs(string(market.MarketCrypto)), 5.52, 11.03},
		{"an unregistered symbol counts as crypto", unregistered, 5.52, 11.03},
	}

	for _, replay := range replays {
		for _, testCase := range testCases {
			t.Run(replay.name+": "+testCase.name, func(t *testing.T) {
				resultDto, err := replay.replay(riskAdjustedBacktestUseCase(t, testCase.lookUpSymbol, true))

				require.NoError(t, err)
				assert.Equal(t, testCase.expectedSharpe, roundedToTwoPlaces(t, resultDto.Summary.SharpeRatio))
				assert.Equal(t, testCase.expectedSortino, roundedToTwoPlaces(t, resultDto.Summary.SortinoRatio))
				assert.NotNil(t, resultDto.Summary.CalmarRatio)
			})
		}

		t.Run(replay.name+": a failed market lookup ends the replay before any candle is read", func(t *testing.T) {
			_, err := replay.replay(riskAdjustedBacktestUseCase(t,
				func(tradingSymbolReader *MockTradingSymbolReader) {
					tradingSymbolReader.EXPECT().FindBySymbol(gomock.Any(), "2330").
						Return(tradingsymbol.TradingSymbol{}, false, errSymbolLookupFailed)
				}, false))

			require.ErrorIs(t, err, errSymbolLookupFailed)
		})
	}
}

func TestSpotReplaysFindALowercaseSymbolsMarket(t *testing.T) {
	registeredAsTaiwanStock := func(tradingSymbolReader *MockTradingSymbolReader) {
		tradingSymbolReader.EXPECT().FindBySymbol(gomock.Any(), "00631L").
			Return(tradingsymbol.TradingSymbol{Symbol: "00631L", Market: string(market.MarketTaiwanStock)}, true, nil)
	}

	testCases := []struct {
		name   string
		replay func(*BacktestUseCase) (BacktestResultDto, error)
	}{
		{"replaying a script", func(backtestUseCase *BacktestUseCase) (BacktestResultDto, error) {
			requestDto := riskAdjustedScriptRequest()
			requestDto.Symbol = "00631l"

			return backtestUseCase.RunBacktest(context.Background(), requestDto, nil)
		}},
		{"replaying a trading strategy", func(backtestUseCase *BacktestUseCase) (BacktestResultDto, error) {
			requestDto := riskAdjustedStrategyRequest()
			requestDto.Symbol = "00631l"

			return backtestUseCase.RunTradingStrategyBacktest(context.Background(), requestDto, nil)
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name+": a lowercase Taiwan stock still counts 252 days a year", func(t *testing.T) {
			resultDto, err := testCase.replay(riskAdjustedBacktestUseCase(t, registeredAsTaiwanStock, true))

			require.NoError(t, err)
			assert.Equal(t, 4.58, roundedToTwoPlaces(t, resultDto.Summary.SharpeRatio))
			assert.Equal(t, 9.17, roundedToTwoPlaces(t, resultDto.Summary.SortinoRatio))
		})
	}
}

func TestEveryReplayCarriesTheBuyAndHoldBenchmark(t *testing.T) {
	registeredAsTaiwanStock := func(tradingSymbolReader *MockTradingSymbolReader) {
		tradingSymbolReader.EXPECT().FindBySymbol(gomock.Any(), "2330").
			Return(tradingsymbol.TradingSymbol{Symbol: "2330", Market: string(market.MarketTaiwanStock)}, true, nil)
	}

	testCases := []struct {
		name string
		// The strategy buys all in at the first close and holds, exactly as the benchmark does.
		replay          func(*testing.T) (BacktestSummaryDto, error)
		wantTotalReturn float64
	}{
		{"replaying a script", func(t *testing.T) (BacktestSummaryDto, error) {
			resultDto, err := riskAdjustedBacktestUseCase(t, registeredAsTaiwanStock, true).
				RunBacktest(context.Background(), riskAdjustedScriptRequest(), nil)

			return resultDto.Summary, err
		}, 0.089},
		{"replaying a trading strategy", func(t *testing.T) (BacktestSummaryDto, error) {
			resultDto, err := riskAdjustedBacktestUseCase(t, registeredAsTaiwanStock, true).
				RunTradingStrategyBacktest(context.Background(), riskAdjustedStrategyRequest(), nil)

			return resultDto.Summary, err
		}, 0.089},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			summaryDto, err := testCase.replay(t)

			require.NoError(t, err)
			assert.Equal(t, testCase.wantTotalReturn, roundedToThreePlaces(t, summaryDto.BuyAndHoldTotalReturnRate))
			assert.Equal(t, 0.1, roundedToThreePlaces(t, summaryDto.BuyAndHoldMaximumDrawdown))
			require.NotNil(t, summaryDto.ExcessReturn)
			assert.Zero(t, *summaryDto.ExcessReturn)
		})
	}

	contractTestCases := []struct {
		name   string
		replay func(*testing.T) (ContractBacktestSummaryDto, error)
	}{
		{"replaying a contract script", func(t *testing.T) (ContractBacktestSummaryDto, error) {
			resultDto, err := newContractBacktestUseCaseUnderTest(t, func(contractBacktestUseCaseMocks) {}).
				RunContractBacktest(context.Background(), contractBacktestUseCaseRequest(), nil)

			return resultDto.Summary, err
		}},
		{"replaying a contract trading strategy", func(t *testing.T) (ContractBacktestSummaryDto, error) {
			resultDto, err := newContractBacktestUseCaseUnderTest(t, func(contractBacktestUseCaseMocks) {}).
				RunContractTradingStrategyBacktest(context.Background(), contractTradingStrategyBacktestUseCaseRequest(), nil)

			return resultDto.Summary, err
		}},
	}

	for _, testCase := range contractTestCases {
		t.Run(testCase.name, func(t *testing.T) {
			summaryDto, err := testCase.replay(t)

			require.NoError(t, err)
			// The stored bars stay flat at 100.
			assert.Equal(t, 0.0, roundedToThreePlaces(t, summaryDto.BuyAndHoldTotalReturnRate))
			assert.Equal(t, 0.0, roundedToThreePlaces(t, summaryDto.BuyAndHoldMaximumDrawdown))
			assert.NotNil(t, summaryDto.ExcessReturn)
		})
	}
}

func roundedToThreePlaces(t *testing.T, figure *float64) float64 {
	t.Helper()

	require.NotNil(t, figure)

	return math.Round(*figure*1000) / 1000
}

var goldenReportStart = time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)

// goldenReportUseCase replays eight days that open below and close above each other, buying on days one and five and selling on day three.
func goldenReportUseCase(t *testing.T) *BacktestUseCase {
	t.Helper()
	controller := gomock.NewController(t)

	kCandles := make([]kcandle.KCandle, 0, 8)
	for day, closePrice := range []string{"100", "104", "110", "107", "101", "96", "103", "108"} {
		closing := decimal.RequireFromString(closePrice)
		kCandles = append(kCandles, kcandle.KCandle{
			Symbol: "BTCUSDT", OpenTime: goldenReportStart.AddDate(0, 0, day),
			Open: closing.Sub(decimal.NewFromInt(1)), High: closing.Add(decimal.NewFromInt(2)),
			Low: closing.Sub(decimal.NewFromInt(3)), Close: closing, Volume: decimal.NewFromInt(10),
		})
	}
	kCandleRepository := kcandle.NewMockKCandleRepository(controller)
	kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).Return(kCandles, nil)

	indicatorScriptProxy := indicator.NewMockIndicatorScriptProxy(t)
	indicatorScriptProxy.EXPECT().
		ExecuteForEachCandle(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain, replayedKCandles []kcandle.KCandleVo,
			_ strategyscript.StrategyScriptParametersDomain, _ indicator.IReplayProgressSink,
		) ([]map[string]indicator.IndicatorValueVo, error) {
			signals := []position.SignalVo{
				position.SignalBuy, position.SignalHold, position.SignalSell, position.SignalHold,
				position.SignalBuy, position.SignalBuy, position.SignalHold, position.SignalHold,
			}
			perCandleIndicatorValues := make([]map[string]indicator.IndicatorValueVo, 0, len(replayedKCandles))
			for candleIndex := range replayedKCandles {
				perCandleIndicatorValues = append(perCandleIndicatorValues,
					map[string]indicator.IndicatorValueVo{position.SignalIndicatorKey: {Signal: signals[candleIndex]}})
			}

			return perCandleIndicatorValues, nil
		}).Once()
	now := func() time.Time { return goldenReportStart.AddDate(0, 1, 0) }

	return NewBacktestUseCase(kCandleRepository, indicatorScriptProxy, now,
		tradingsymboltest.Unregistered(t), testsupport.CryptoOnlyMarketCatalog(), 1000, 0)
}

var longRatio = regexp.MustCompile(`: -?\d+\.\d{10,}(e[-+]\d+)?`)

// steadyRatios keeps ten figures of every bare ratio, since the last ones differ between processors; money is quoted and stays exact.
func steadyRatios(t *testing.T, report string) string {
	t.Helper()

	return longRatio.ReplaceAllStringFunc(report, func(ratio string) string {
		value, parseError := strconv.ParseFloat(ratio[2:], 64)
		require.NoError(t, parseError)

		return ": " + strconv.FormatFloat(value, 'g', 10, 64)
	})
}

// TestSinglePositionReportKeepsItsJson compares with reports captured before accumulation existed, so not one key may appear, vanish or move.
func TestSinglePositionReportKeepsItsJson(t *testing.T) {
	testCases := []struct {
		name       string
		goldenFile string
		request    func(*BacktestRequestDto)
	}{
		{"filling at the close", "single_position_close.golden.json", func(*BacktestRequestDto) {}},
		{"naming the single position out loud", "single_position_close.golden.json", func(requestDto *BacktestRequestDto) {
			requestDto.Execution.ExecutionMode = "singlePosition"
		}},
		{"filling at the next open, split for validation", "single_position_next_open_split.golden.json",
			func(requestDto *BacktestRequestDto) {
				requestDto.FillTiming = "nextOpen"
				requestDto.ValidationStartTime = goldenReportStart.AddDate(0, 0, 4)
				requestDto.StopLossPercentage = decimal.NewFromInt(4)
			}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			requestDto := BacktestRequestDto{
				Symbol: "BTCUSDT", AggregationInterval: "1d", Script: "the script",
				StartTime: goldenReportStart, EndTime: goldenReportStart.AddDate(0, 0, 8),
				InitialCapital: decimal.NewFromInt(10000), PositionSizingMode: "allIn",
				EntryCostPercentage: decimal.RequireFromString("0.0855"),
				ExitCostPercentage:  decimal.RequireFromString("0.3855"),
				SlippagePercentage:  decimal.RequireFromString("0.05"),
			}
			testCase.request(&requestDto)

			resultDto, replayError := goldenReportUseCase(t).RunBacktest(context.Background(), requestDto, nil)
			require.NoError(t, replayError)
			report, encodeError := json.MarshalIndent(BacktestRunResultDto{Spot: &resultDto}, "", "  ")
			require.NoError(t, encodeError)

			goldenReport, readError := os.ReadFile(filepath.Join("testdata", testCase.goldenFile))
			require.NoError(t, readError)
			assert.Equal(t, steadyRatios(t, string(goldenReport)), steadyRatios(t, string(report)+"\n"))
		})
	}
}
