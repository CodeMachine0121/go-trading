package backtest

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/tradingsymboltest"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

const parameterSweepMaximumCellCount = 100

var errSymbolsUnreadable = errors.New("storage down")

func sweepingRange(field string, name string, from int64, to int64, step int64) ParameterSweepAxisDto {
	fromValue, toValue, stepValue := decimal.NewFromInt(from), decimal.NewFromInt(to), decimal.NewFromInt(step)

	return ParameterSweepAxisDto{
		Field: field, StrategyScriptParameterName: name, From: &fromValue, To: &toValue, Step: &stepValue,
	}
}

func sweepingValues(field string, values ...int64) ParameterSweepAxisDto {
	decimals := make([]decimal.Decimal, 0, len(values))
	for _, value := range values {
		decimals = append(decimals, decimal.NewFromInt(value))
	}

	return ParameterSweepAxisDto{Field: field, Values: decimals}
}

func sweepingDecimals(field string, values ...string) ParameterSweepAxisDto {
	decimals := make([]decimal.Decimal, 0, len(values))
	for _, value := range values {
		decimals = append(decimals, decimal.RequireFromString(value))
	}

	return ParameterSweepAxisDto{Field: field, Values: decimals}
}

// leverageAgainstEntryCost pairs leverage 1 and 20 with an entry cost of 0.05% and 1%: each value is affordable beside the
// other axis as submitted, but leverage 20 at a 1% entry cost charges 20% of the margin, so a 90% stake never opens.
func leverageAgainstEntryCost() *ParameterSweepDto {
	return sweeping(sweepingDecimals("leverage", "1", "20"), sweepingDecimals("entryCostPercentage", "0.05", "1"))
}

func sweeping(axes ...ParameterSweepAxisDto) *ParameterSweepDto {
	return &ParameterSweepDto{Axes: axes}
}

// carryingALookback runs an unsaved algorithm that declares the look-back 均線週期.
func carryingALookback() strategyscript.RunSubjectDto {
	return strategyscript.RunSubjectDto{Script: "the script",
		Parameters: []strategyscript.StrategyScriptParameterWriteDto{{Name: "均線週期", Kind: "lookbackCount", DefaultValue: 10}}}
}

func TestSubmitBacktestWithAParameterSweep(t *testing.T) {
	t.Run("a two-axis sweep is queued at once as one run describing its axes and cells", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		saved := fixture.runQueue.acceptsOneRun(0)

		runDto, err := fixture.backtestSubmissionUseCase.SubmitBacktest(t.Context(), backtestViewerID, BacktestSubmissionDto{
			RunSubject: carryingALookback(), Request: backtestRequestDto(),
			ParameterSweep: sweeping(
				sweepingRange("strategyScriptParameter", "均線週期", 10, 30, 10),
				sweepingValues("stopLossPercentage", 1, 2)),
		})

		require.NoError(t, err)
		assert.Equal(t, "queued", runDto.Status)
		require.NotNil(t, runDto.ParameterSweep)
		assert.Equal(t, 6, runDto.ParameterSweep.CellCount)
		require.Len(t, runDto.ParameterSweep.Axes, 2)
		assert.Equal(t, "均線週期", runDto.ParameterSweep.Axes[0].Label)
		assert.Equal(t, "回測止損距離", runDto.ParameterSweep.Axes[1].Label)
		assert.Nil(t, runDto.TotalReturnRate)
		require.NotNil(t, saved.Request.ParameterSweep)
		require.NotNil(t, saved.Request.SpotScript)
		assert.Equal(t, "the script", saved.Request.SpotScript.Script)
	})

	t.Run("a sweep of exactly the maximum takes one of the owner's places", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		// Two runs already active; the whole sweep is saved as exactly one more.
		saved := fixture.runQueue.acceptsOneRun(backtestRunOwnerActiveLimit - 1)

		runDto, err := fixture.backtestSubmissionUseCase.SubmitBacktest(t.Context(), backtestViewerID, BacktestSubmissionDto{
			RunSubject: carryingALookback(), Request: backtestRequestDto(),
			ParameterSweep: sweeping(
				sweepingRange("strategyScriptParameter", "均線週期", 1, 10, 1),
				sweepingRange("stopLossPercentage", "", 1, 10, 1)),
		})

		require.NoError(t, err)
		assert.Equal(t, 100, runDto.ParameterSweep.CellCount)
		require.NotNil(t, saved.Request.ParameterSweep)
		assert.Len(t, saved.Request.ParameterSweep.Axes, 2)
	})

	t.Run("a sweep is refused once the owner's places are all taken", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.runQueue.refusesAtTheLimit()

		_, err := fixture.backtestSubmissionUseCase.SubmitBacktest(t.Context(), backtestViewerID, BacktestSubmissionDto{
			RunSubject: carryingALookback(), Request: backtestRequestDto(),
			ParameterSweep: sweeping(sweepingValues("stopLossPercentage", 1, 2)),
		})

		ownerActiveLimit, limitReached := BacktestRunOwnerLimit(err)
		require.True(t, limitReached)
		assert.Equal(t, backtestRunOwnerActiveLimit, ownerActiveLimit)
	})

	refusals := []struct {
		name            string
		requestDto      func() BacktestRequestDto
		sweep           *ParameterSweepDto
		expectedReasons []string
	}{
		{name: "a start after its end", requestDto: backtestRequestDto,
			sweep:           sweeping(sweepingRange("stopLossPercentage", "", 30, 10, 1)),
			expectedReasons: []string{"起點不能大於終點"}},
		{name: "more cells than the maximum", requestDto: backtestRequestDto,
			sweep: sweeping(
				sweepingRange("strategyScriptParameter", "均線週期", 1, 11, 1),
				sweepingRange("stopLossPercentage", "", 1, 10, 1)),
			expectedReasons: []string{"100", "110"}},
		{name: "a look-back of zero", requestDto: backtestRequestDto,
			sweep:           sweeping(sweepingRange("strategyScriptParameter", "均線週期", 0, 20, 10)),
			expectedReasons: []string{"均線週期 的 0 不合法"}},
	}
	for _, refusal := range refusals {
		t.Run("refused and nothing queued: "+refusal.name, func(t *testing.T) {
			fixture := newContractBacktestUnderTest(t)
			fixture.runQueue.queuesNothing()

			_, err := fixture.backtestSubmissionUseCase.SubmitBacktest(t.Context(), backtestViewerID, BacktestSubmissionDto{
				RunSubject: carryingALookback(), Request: refusal.requestDto(),
				ParameterSweep: refusal.sweep,
			})

			require.ErrorIs(t, err, ErrParameterSweepInvalid)
			for _, expectedReason := range refusal.expectedReasons {
				assert.Contains(t, err.Error(), expectedReason)
			}
		})
	}

	t.Run("a broken base request is refused as it is today, before the sweep is judged", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.runQueue.queuesNothing()
		requestDto := backtestRequestDto()
		requestDto.EndTime = requestDto.StartTime.Add(-4 * time.Hour)

		_, err := fixture.backtestSubmissionUseCase.SubmitBacktest(t.Context(), backtestViewerID, BacktestSubmissionDto{
			RunSubject: carryingALookback(), Request: requestDto,
			ParameterSweep: sweeping(sweepingRange("stopLossPercentage", "", 30, 10, 1)),
		})

		fieldName, namesField := BacktestFieldName(err)
		require.True(t, namesField)
		assert.Equal(t, BacktestTimeRangeField, fieldName)
		assert.NotErrorIs(t, err, ErrParameterSweepInvalid)
	})
}

func TestSubmitContractBacktestWithAParameterSweep(t *testing.T) {
	t.Run("one leverage axis is one row of three cells", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.runQueue.acceptsOneRun(0)
		// The symbol is read for the base request and once more for the whole sweep.
		for range 2 {
			fixture.expectTheSymbolIsSpecified()
		}

		runDto, err := fixture.backtestSubmissionUseCase.SubmitContractBacktest(t.Context(), backtestViewerID, ContractBacktestSubmissionDto{
			RunSubject: namingStrategyScript(contractReplayScriptID), Request: contractBacktestRequestDto(),
			ParameterSweep: sweeping(sweepingValues("leverage", 2, 3, 5)),
		})

		require.NoError(t, err)
		require.NotNil(t, runDto.ParameterSweep)
		assert.Equal(t, 3, runDto.ParameterSweep.CellCount)
		assert.Equal(t, "槓桿", runDto.ParameterSweep.Axes[0].Label)
	})

	t.Run("a refused sweep queues nothing", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.runQueue.queuesNothing()
		fixture.expectTheSymbolIsSpecified()

		_, err := fixture.backtestSubmissionUseCase.SubmitContractBacktest(t.Context(), backtestViewerID, ContractBacktestSubmissionDto{
			RunSubject: namingStrategyScript(contractReplayScriptID), Request: contractBacktestRequestDto(),
			ParameterSweep: sweeping(sweepingValues("leverage", 2, 2)),
		})

		require.ErrorIs(t, err, ErrParameterSweepInvalid)
		assert.Contains(t, err.Error(), "重複")
	})
}

func TestSubmitContractBacktestJudgesEveryCombinationOfAParameterSweep(t *testing.T) {
	stakingNinetyPercent := func() ContractBacktestRequestDto {
		requestDto := contractBacktestRequestDto()
		requestDto.Leverage = decimal.NewFromInt(1)
		requestDto.EntryCostPercentage = decimal.RequireFromString("0.05")
		requestDto.PositionSizingMode = "percentage"
		requestDto.PositionSizingValue = decimal.NewFromInt(90)

		return requestDto
	}

	t.Run("a combination that never opens anything is refused and nothing is queued", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.runQueue.queuesNothing()
		fixture.expectTheSymbolIsSpecified()
		fixture.expectTheSymbolIsSpecified()

		_, err := fixture.backtestSubmissionUseCase.SubmitContractBacktest(t.Context(), backtestViewerID, ContractBacktestSubmissionDto{
			RunSubject: namingStrategyScript(contractReplayScriptID), Request: stakingNinetyPercent(),
			ParameterSweep: leverageAgainstEntryCost(),
		})

		require.ErrorIs(t, err, ErrParameterSweepInvalid)
		assert.Contains(t, err.Error(), "槓桿 20 × 進場成本率 1 這一格 不合法")
	})

	t.Run("venue rules that cannot be read are not called a refused sweep", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.runQueue.queuesNothing()
		fixture.expectTheSymbolIsSpecified()
		fixture.contractTradingSymbolReader.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
			Return(tradingsymbol.ContractTradingSymbol{}, false, errSymbolsUnreadable)

		_, err := fixture.backtestSubmissionUseCase.SubmitContractBacktest(t.Context(), backtestViewerID, ContractBacktestSubmissionDto{
			RunSubject: namingStrategyScript(contractReplayScriptID), Request: stakingNinetyPercent(),
			ParameterSweep: leverageAgainstEntryCost(),
		})

		require.ErrorIs(t, err, errSymbolsUnreadable)
		assert.NotErrorIs(t, err, ErrParameterSweepInvalid)
		assert.NotErrorIs(t, err, ErrBacktestValidation)
	})
}

func TestSubmitContractTradingStrategyBacktestJudgesEveryCombinationOfAParameterSweep(t *testing.T) {
	stakingNinetyPercent := contractTradingStrategyBacktestRequestDto()
	stakingNinetyPercent.Leverage = decimal.NewFromInt(1)
	stakingNinetyPercent.EntryCostPercentage = decimal.RequireFromString("0.05")
	stakingNinetyPercent.PositionSizingMode = "percentage"
	stakingNinetyPercent.PositionSizingValue = decimal.NewFromInt(90)

	t.Run("a combination that never opens anything is refused and nothing is queued", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.tradingStrategyRepository.EXPECT().FindOne(mock.Anything, contractReplayTradingStrategyID).
			Return(aContractTradingStrategy("contractKCandle"), nil).Once()
		fixture.runQueue.queuesNothing()
		fixture.expectTheSymbolIsSpecified()
		fixture.expectTheSymbolIsSpecified()

		_, err := fixture.tradingStrategyBacktestUseCase.SubmitContractTradingStrategyBacktest(t.Context(), backtestViewerID, ContractTradingStrategyBacktestSubmissionDto{
			TradingStrategyID: contractReplayTradingStrategyID, Request: stakingNinetyPercent,
			ParameterSweep: leverageAgainstEntryCost(),
		})

		require.ErrorIs(t, err, ErrParameterSweepInvalid)
		assert.Contains(t, err.Error(), "槓桿 20 × 進場成本率 1 這一格 不合法")
	})

	t.Run("venue rules that cannot be read are not called a refused sweep", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.tradingStrategyRepository.EXPECT().FindOne(mock.Anything, contractReplayTradingStrategyID).
			Return(aContractTradingStrategy("contractKCandle"), nil).Once()
		fixture.runQueue.queuesNothing()
		fixture.expectTheSymbolIsSpecified()
		fixture.contractTradingSymbolReader.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
			Return(tradingsymbol.ContractTradingSymbol{}, false, errSymbolsUnreadable)

		_, err := fixture.tradingStrategyBacktestUseCase.SubmitContractTradingStrategyBacktest(t.Context(), backtestViewerID, ContractTradingStrategyBacktestSubmissionDto{
			TradingStrategyID: contractReplayTradingStrategyID, Request: stakingNinetyPercent,
			ParameterSweep: leverageAgainstEntryCost(),
		})

		require.ErrorIs(t, err, errSymbolsUnreadable)
		assert.NotErrorIs(t, err, ErrParameterSweepInvalid)
	})
}

func TestSubmitTradingStrategyBacktestWithAParameterSweep(t *testing.T) {
	t.Run("a contract trading strategy sweep is queued", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.tradingStrategyRepository.EXPECT().FindOne(mock.Anything, contractReplayTradingStrategyID).
			Return(aContractTradingStrategy("contractKCandle"), nil).Once()
		for range 2 {
			fixture.expectTheSymbolIsSpecified()
		}
		fixture.runQueue.acceptsOneRun(0)

		runDto, err := fixture.tradingStrategyBacktestUseCase.SubmitContractTradingStrategyBacktest(t.Context(), backtestViewerID, ContractTradingStrategyBacktestSubmissionDto{
			TradingStrategyID: contractReplayTradingStrategyID, Request: contractTradingStrategyBacktestRequestDto(),
			ParameterSweep: sweeping(sweepingValues("stopLossPercentage", 1, 2)),
		})

		require.NoError(t, err)
		assert.Equal(t, 2, runDto.ParameterSweep.CellCount)
	})

	t.Run("a contract trading strategy parameter with no signal source is refused", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.tradingStrategyRepository.EXPECT().FindOne(mock.Anything, contractReplayTradingStrategyID).
			Return(aContractTradingStrategy("contractKCandle"), nil).Once()
		fixture.expectTheSymbolIsSpecified()
		fixture.runQueue.queuesNothing()

		_, err := fixture.tradingStrategyBacktestUseCase.SubmitContractTradingStrategyBacktest(t.Context(), backtestViewerID, ContractTradingStrategyBacktestSubmissionDto{
			TradingStrategyID: contractReplayTradingStrategyID, Request: contractTradingStrategyBacktestRequestDto(),
			ParameterSweep: sweeping(sweepingRange("strategyScriptParameter", "均線週期", 10, 20, 10)),
		})

		require.ErrorIs(t, err, ErrParameterSweepInvalid)
		assert.Contains(t, err.Error(), "要指明是哪一個信號來源")
	})

	t.Run("a sweep over someone else's trading strategy is not found and queues nothing", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.tradingStrategyRepository.EXPECT().FindOne(mock.Anything, contractReplayTradingStrategyID).
			Return(tradingstrategy.TradingStrategy{}, tradingstrategy.ErrTradingStrategyNotFound).Once()
		fixture.runQueue.queuesNothing()

		_, err := fixture.tradingStrategyBacktestUseCase.SubmitContractTradingStrategyBacktest(t.Context(), backtestViewerID, ContractTradingStrategyBacktestSubmissionDto{
			TradingStrategyID: contractReplayTradingStrategyID, Request: contractTradingStrategyBacktestRequestDto(),
			ParameterSweep: sweeping(sweepingValues("stopLossPercentage", 1, 2)),
		})

		require.ErrorIs(t, err, tradingstrategy.ErrTradingStrategyNotFound)
	})

	spotTradingStrategy := aContractTradingStrategy("")
	spotTradingStrategy.SignalSources[0].StrategyScriptID = contractReplayKCandleScriptID

	t.Run("a spot trading strategy sweep is queued", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.tradingStrategyRepository.EXPECT().FindOne(mock.Anything, contractReplayTradingStrategyID).
			Return(spotTradingStrategy, nil).Once()
		fixture.runQueue.acceptsOneRun(0)

		runDto, err := fixture.tradingStrategyBacktestUseCase.SubmitTradingStrategyBacktest(t.Context(), backtestViewerID, TradingStrategyBacktestSubmissionDto{
			TradingStrategyID: contractReplayTradingStrategyID, Request: tradingStrategyBacktestRequestDto(),
			ParameterSweep: sweeping(sweepingValues("takeProfitPercentage", 3, 5, 8)),
		})

		require.NoError(t, err)
		assert.Equal(t, 3, runDto.ParameterSweep.CellCount)
	})

	t.Run("a spot trading strategy cannot sweep leverage", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.tradingStrategyRepository.EXPECT().FindOne(mock.Anything, contractReplayTradingStrategyID).
			Return(spotTradingStrategy, nil).Once()
		fixture.runQueue.queuesNothing()

		_, err := fixture.tradingStrategyBacktestUseCase.SubmitTradingStrategyBacktest(t.Context(), backtestViewerID, TradingStrategyBacktestSubmissionDto{
			TradingStrategyID: contractReplayTradingStrategyID, Request: tradingStrategyBacktestRequestDto(),
			ParameterSweep: sweeping(sweepingValues("leverage", 2, 3)),
		})

		require.ErrorIs(t, err, ErrParameterSweepInvalid)
		assert.Contains(t, err.Error(), "現貨回測不能掃槓桿")
	})
}

// sweptScriptReplay stands in for the script proxy, seeing the threshold the cell sets.
type sweptScriptReplay func(
	executionContext context.Context, threshold float64, kCandles []kcandle.KCandleVo, progress indicator.IReplayProgressSink,
) ([]map[string]indicator.IndicatorValueVo, error)

type parameterSweepUseCaseUnderTest struct {
	sweepUseCase    *BacktestParameterSweepUseCase
	backtestUseCase *BacktestUseCase
}

func newParameterSweepUseCaseUnderTest(
	t *testing.T, replay sweptScriptReplay, ladderFor func(contractBacktestUseCaseMocks),
) parameterSweepUseCaseUnderTest {
	t.Helper()
	controller := gomock.NewController(t)
	now := func() time.Time { return backtestRunUseCaseNow }
	kCandleRepository := kcandle.NewMockKCandleRepository(controller)
	kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(context.Context, kcandle.KCandleQueryDomain, int) ([]kcandle.KCandle, error) {
			kCandles := make([]kcandle.KCandle, 0, 3)
			for hour, closePrice := range []int64{100, 110, 120} {
				price := decimal.NewFromInt(closePrice)
				kCandles = append(kCandles, kcandle.KCandle{
					Symbol: "BTCUSDT", OpenTime: contractBacktestUseCaseStart.Add(time.Duration(hour) * time.Hour),
					Open: price, High: price, Low: price, Close: price,
				})
			}
			return kCandles, nil
		}).AnyTimes()
	indicatorScriptProxy := indicator.NewMockIndicatorScriptProxy(t)
	indicatorScriptProxy.EXPECT().
		ExecuteForEachCandle(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(
			executionContext context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain,
			kCandles []kcandle.KCandleVo, parameters strategyscript.StrategyScriptParametersDomain, progress indicator.IReplayProgressSink,
		) ([]map[string]indicator.IndicatorValueVo, error) {
			threshold, _ := parameters.NumberOf("門檻")
			return replay(executionContext, threshold, kCandles, progress)
		}).Maybe()

	backtestUseCase := NewBacktestUseCase(kCandleRepository, indicatorScriptProxy, now, tradingsymboltest.Unregistered(t), testsupport.CryptoOnlyMarketCatalog(), 1000, 0)

	return parameterSweepUseCaseUnderTest{
		sweepUseCase: NewBacktestParameterSweepUseCase(
			backtestUseCase, newContractBacktestUseCaseUnderTest(t, ladderFor), 100),
		backtestUseCase: backtestUseCase,
	}
}

// sellingAfterThreshold buys on the first bar and sells on the bar the threshold names (10 → second, 30 → third), reporting every bar; 20 makes the script fail.
func sellingAfterThreshold(
	_ context.Context, threshold float64, kCandles []kcandle.KCandleVo, progress indicator.IReplayProgressSink,
) ([]map[string]indicator.IndicatorValueVo, error) {
	if threshold == 20 {
		return nil, errors.New("腳本在第 2 根 K 線出錯")
	}
	sellingBar := 1
	if threshold >= 30 {
		sellingBar = 2
	}
	perBar := make([]map[string]indicator.IndicatorValueVo, 0, len(kCandles))
	for barIndex := range kCandles {
		signal := position.SignalHold
		switch barIndex {
		case 0:
			signal = position.SignalBuy
		case sellingBar:
			signal = position.SignalSell
		}
		perBar = append(perBar, map[string]indicator.IndicatorValueVo{position.SignalIndicatorKey: {Signal: signal}})
		if progress != nil {
			progress.ReplayAdvanced(barIndex+1, len(kCandles))
		}
	}

	return perBar, nil
}

func sweptSpotScript() BacktestRequestDto {
	requestDto := *spotScriptRun().SpotScript
	requestDto.Parameters = []strategyscript.StrategyScriptParameterWriteDto{{Name: "門檻", Kind: "number", DefaultValue: 10}}

	return requestDto
}

func sweepAxisListing(field string, name string, values ...int64) ParameterSweepAxisDto {
	decimals := make([]decimal.Decimal, 0, len(values))
	for _, value := range values {
		decimals = append(decimals, decimal.NewFromInt(value))
	}

	return ParameterSweepAxisDto{Field: field, StrategyScriptParameterName: name, Values: decimals}
}

func sweptSpotTradingStrategy() TradingStrategyBacktestRequestDto {
	return TradingStrategyBacktestRequestDto{
		Symbol: "BTCUSDT", StartTime: contractBacktestUseCaseStart, EndTime: contractBacktestUseCaseStart.Add(4 * time.Hour),
		SignalSources: []ResolvedSignalSourceDto{{
			Label: "A", AggregationInterval: "1h", Script: "the script", MarketDataKind: "kCandle",
			Parameters: []strategyscript.StrategyScriptParameterWriteDto{{Name: "門檻", Kind: "number", DefaultValue: 10}},
		}},
		BuyCondition:                  tradingstrategy.TradingStrategyConditionDto{SourceLabel: "A", Signal: "buy"},
		SellCondition:                 tradingstrategy.TradingStrategyConditionDto{SourceLabel: "A", Signal: "sell"},
		TradingStrategyMarketDataKind: "kCandle",
		InitialCapital:                decimal.NewFromInt(10000),
		PositionSizingMode:            "allIn",
	}
}

func TestParameterSweepUseCaseRunsEveryCellAsASingleReplayWould(t *testing.T) {
	fixture := newParameterSweepUseCaseUnderTest(t, sellingAfterThreshold, func(contractBacktestUseCaseMocks) {})
	requestDto := sweptSpotScript()
	requestDto.TimeAllowance = time.Minute

	resultDto, err := fixture.sweepUseCase.RunSweep(t.Context(), ParameterSweepRequestDto{
		Kind:    "spotScript",
		Request: BacktestRunRequestDto{SpotScript: &requestDto},
		Sweep: ParameterSweepDto{Axes: []ParameterSweepAxisDto{
			sweepAxisListing("strategyScriptParameter", "門檻", 10, 30),
			sweepAxisListing("stopLossPercentage", "", 50, 60),
		}},
		TimeAllowance: time.Minute,
	}, nil)

	require.NoError(t, err)
	require.Len(t, resultDto.Axes, 2)
	assert.Equal(t, "門檻", resultDto.Axes[0].Label)
	assert.Equal(t, "回測止損距離", resultDto.Axes[1].Label)
	require.Len(t, resultDto.Cells, 4)
	expectedValues := [][]int64{{10, 50}, {10, 60}, {30, 50}, {30, 60}}
	for cellIndex, cell := range resultDto.Cells {
		assert.True(t, decimal.NewFromInt(expectedValues[cellIndex][0]).Equal(cell.Values[0]), "cell %d", cellIndex)
		assert.True(t, decimal.NewFromInt(expectedValues[cellIndex][1]).Equal(cell.Values[1]), "cell %d", cellIndex)
		require.NotNil(t, cell.Summary, "cell %d", cellIndex)
		assert.Empty(t, cell.FailureReason)
	}
	assert.InDelta(t, 0.1, resultDto.Cells[0].Summary.Spot.TotalReturnRate, 1e-9)
	assert.InDelta(t, 0.2, resultDto.Cells[2].Summary.Spot.TotalReturnRate, 1e-9)

	single := sweptSpotScript()
	single.ParameterValues = []strategyscript.StrategyScriptParameterValueDto{{Name: "門檻", Value: 30}}
	single.StopLossPercentage = decimal.NewFromInt(60)
	singleResult, singleError := fixture.backtestUseCase.RunBacktest(t.Context(), single, nil)
	require.NoError(t, singleError)
	assert.Equal(t, singleResult.Summary, *resultDto.Cells[3].Summary.Spot)
}

func TestParameterSweepUseCaseRecordsAFailingCellAndRunsTheRest(t *testing.T) {
	fixture := newParameterSweepUseCaseUnderTest(t, sellingAfterThreshold, func(contractBacktestUseCaseMocks) {})
	requestDto := sweptSpotScript()

	resultDto, err := fixture.sweepUseCase.RunSweep(t.Context(), ParameterSweepRequestDto{
		Kind:    "spotScript",
		Request: BacktestRunRequestDto{SpotScript: &requestDto},
		Sweep: ParameterSweepDto{Axes: []ParameterSweepAxisDto{
			sweepAxisListing("strategyScriptParameter", "門檻", 10, 20),
			sweepAxisListing("stopLossPercentage", "", 50, 60),
		}},
	}, nil)

	require.NoError(t, err)
	require.Len(t, resultDto.Cells, 4)
	assert.NotNil(t, resultDto.Cells[0].Summary)
	assert.NotNil(t, resultDto.Cells[1].Summary)
	for _, failedCell := range resultDto.Cells[2:] {
		assert.Nil(t, failedCell.Summary)
		assert.Contains(t, failedCell.FailureReason, "腳本在第 2 根 K 線出錯")
		assert.True(t, decimal.NewFromInt(20).Equal(failedCell.Values[0]))
	}
}

func TestParameterSweepUseCaseCarriesTheInSampleAndValidationSummaries(t *testing.T) {
	fixture := newParameterSweepUseCaseUnderTest(t, sellingAfterThreshold, func(contractBacktestUseCaseMocks) {})
	requestDto := sweptSpotScript()
	requestDto.ValidationStartTime = contractBacktestUseCaseStart.Add(time.Hour)

	resultDto, err := fixture.sweepUseCase.RunSweep(t.Context(), ParameterSweepRequestDto{
		Kind: "spotScript", Request: BacktestRunRequestDto{SpotScript: &requestDto},
		Sweep: ParameterSweepDto{Axes: []ParameterSweepAxisDto{sweepAxisListing("stopLossPercentage", "", 50)}},
	}, nil)

	require.NoError(t, err)
	require.Len(t, resultDto.Cells, 1)
	assert.NotNil(t, resultDto.Cells[0].InSampleSummary)
	assert.NotNil(t, resultDto.Cells[0].ValidationSummary)
}

func TestParameterSweepUseCaseRunsEveryKind(t *testing.T) {
	contractScript := contractBacktestUseCaseRequest()
	contractStrategy := contractTradingStrategyBacktestUseCaseRequest()
	spotStrategy := sweptSpotTradingStrategy()
	spotScript := sweptSpotScript()
	testCases := []struct {
		kind       string
		request    BacktestRunRequestDto
		isContract bool
	}{
		{kind: "spotScript", request: BacktestRunRequestDto{SpotScript: &spotScript}},
		{kind: "spotTradingStrategy", request: BacktestRunRequestDto{SpotTradingStrategy: &spotStrategy}},
		{kind: "contractScript", request: BacktestRunRequestDto{ContractScript: &contractScript}, isContract: true},
		{kind: "contractTradingStrategy", request: BacktestRunRequestDto{ContractTradingStrategy: &contractStrategy},
			isContract: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.kind, func(t *testing.T) {
			fixture := newParameterSweepUseCaseUnderTest(t, sellingAfterThreshold, func(contractBacktestUseCaseMocks) {})

			resultDto, err := fixture.sweepUseCase.RunSweep(t.Context(), ParameterSweepRequestDto{
				Kind: testCase.kind, Request: testCase.request,
				Sweep: ParameterSweepDto{Axes: []ParameterSweepAxisDto{sweepAxisListing("takeProfitPercentage", "", 50, 80)}},
			}, nil)

			require.NoError(t, err)
			require.Len(t, resultDto.Cells, 2)
			for _, cell := range resultDto.Cells {
				require.NotNil(t, cell.Summary, cell.FailureReason)
				assert.Equal(t, testCase.isContract, cell.Summary.Contract != nil)
				assert.Equal(t, !testCase.isContract, cell.Summary.Spot != nil)
			}
		})
	}
}

func TestParameterSweepUseCaseRunsAnAcceptedSweepEvenOverTheCurrentCap(t *testing.T) {
	fixture := newParameterSweepUseCaseUnderTest(t, sellingAfterThreshold, func(contractBacktestUseCaseMocks) {})
	requestDto := sweptSpotScript()
	stopLosses, takeProfits := []int64{}, []int64{}
	for value := range int64(11) {
		stopLosses = append(stopLosses, value+1)
	}
	for value := range int64(10) {
		takeProfits = append(takeProfits, value+1)
	}

	resultDto, err := fixture.sweepUseCase.RunSweep(t.Context(), ParameterSweepRequestDto{
		Kind: "spotScript", Request: BacktestRunRequestDto{SpotScript: &requestDto},
		Sweep: ParameterSweepDto{Axes: []ParameterSweepAxisDto{
			sweepAxisListing("stopLossPercentage", "", stopLosses...),
			sweepAxisListing("takeProfitPercentage", "", takeProfits...),
		}},
	}, nil)

	require.NoError(t, err)
	assert.Len(t, resultDto.Cells, 110)
}

func TestParameterSweepUseCaseRefusesASweepItCannotRead(t *testing.T) {
	fixture := newParameterSweepUseCaseUnderTest(t, sellingAfterThreshold, func(contractBacktestUseCaseMocks) {})
	requestDto := sweptSpotScript()

	_, err := fixture.sweepUseCase.RunSweep(t.Context(), ParameterSweepRequestDto{
		Kind: "spotScript", Request: BacktestRunRequestDto{SpotScript: &requestDto},
	}, nil)

	assert.ErrorIs(t, err, ErrParameterSweepInvalid)
}

func TestParameterSweepUseCaseReplaysOneCellAtATime(t *testing.T) {
	replaying, mostAtOnce := atomic.Int32{}, atomic.Int32{}
	fixture := newParameterSweepUseCaseUnderTest(t, func(
		executionContext context.Context, threshold float64, kCandles []kcandle.KCandleVo, progress indicator.IReplayProgressSink,
	) ([]map[string]indicator.IndicatorValueVo, error) {
		now := replaying.Add(1)
		defer replaying.Add(-1)
		if now > mostAtOnce.Load() {
			mostAtOnce.Store(now)
		}
		time.Sleep(5 * time.Millisecond)
		return sellingAfterThreshold(executionContext, threshold, kCandles, progress)
	}, func(contractBacktestUseCaseMocks) {})
	requestDto := sweptSpotScript()

	_, err := fixture.sweepUseCase.RunSweep(t.Context(), ParameterSweepRequestDto{
		Kind: "spotScript", Request: BacktestRunRequestDto{SpotScript: &requestDto},
		Sweep: ParameterSweepDto{Axes: []ParameterSweepAxisDto{sweepAxisListing("stopLossPercentage", "", 1, 2, 3, 4)}},
	}, nil)

	require.NoError(t, err)
	assert.Equal(t, int32(1), mostAtOnce.Load())
}

func TestParameterSweepUseCaseReportsProgressAsAShareOfEveryCell(t *testing.T) {
	progress := indicator.NewMockReplayProgressSink(t)
	reportsMutex := sync.Mutex{}
	reports := [][2]int{}
	progress.EXPECT().ReplayAdvanced(mock.Anything, mock.Anything).Run(func(completed int, total int) {
		reportsMutex.Lock()
		defer reportsMutex.Unlock()
		reports = append(reports, [2]int{completed, total})
	}).Maybe()
	fixture := newParameterSweepUseCaseUnderTest(t, sellingAfterThreshold, func(contractBacktestUseCaseMocks) {})
	requestDto := sweptSpotScript()

	_, err := fixture.sweepUseCase.RunSweep(t.Context(), ParameterSweepRequestDto{
		Kind: "spotScript", Request: BacktestRunRequestDto{SpotScript: &requestDto},
		Sweep: ParameterSweepDto{Axes: []ParameterSweepAxisDto{
			sweepAxisListing("stopLossPercentage", "", 1, 2, 3),
			sweepAxisListing("takeProfitPercentage", "", 1, 2),
		}},
	}, progress)

	require.NoError(t, err)
	// Three bars a cell, six cells: the third cell's last bar is half of everything.
	assert.Contains(t, reports, [2]int{9, 18})
	assert.Equal(t, [2]int{18, 18}, reports[len(reports)-1])
	for reportIndex := 1; reportIndex < len(reports); reportIndex++ {
		assert.GreaterOrEqual(t, reports[reportIndex][0], reports[reportIndex-1][0])
	}
}

func TestParameterSweepUseCaseEndsWithNoMatrixWhenStopped(t *testing.T) {
	blockedUntilTheEnd := func(
		executionContext context.Context, _ float64, _ []kcandle.KCandleVo, _ indicator.IReplayProgressSink,
	) ([]map[string]indicator.IndicatorValueVo, error) {
		<-executionContext.Done()
		return nil, errors.New("算式已中止")
	}

	t.Run("its own time allowance running out", func(t *testing.T) {
		fixture := newParameterSweepUseCaseUnderTest(t, blockedUntilTheEnd, func(contractBacktestUseCaseMocks) {})
		requestDto := sweptSpotScript()

		resultDto, err := fixture.sweepUseCase.RunSweep(t.Context(), ParameterSweepRequestDto{
			Kind: "spotScript", Request: BacktestRunRequestDto{SpotScript: &requestDto},
			Sweep:         ParameterSweepDto{Axes: []ParameterSweepAxisDto{sweepAxisListing("stopLossPercentage", "", 1, 2)}},
			TimeAllowance: 20 * time.Millisecond,
		}, nil)

		require.ErrorIs(t, err, ErrBacktestTimeAllowanceSpent)
		assert.Empty(t, resultDto.Cells)
	})

	t.Run("a cancel", func(t *testing.T) {
		fixture := newParameterSweepUseCaseUnderTest(t, blockedUntilTheEnd, func(contractBacktestUseCaseMocks) {})
		requestDto := sweptSpotScript()
		executionContext, cancel := context.WithCancel(t.Context())
		time.AfterFunc(20*time.Millisecond, cancel)

		resultDto, err := fixture.sweepUseCase.RunSweep(executionContext, ParameterSweepRequestDto{
			Kind: "spotScript", Request: BacktestRunRequestDto{SpotScript: &requestDto},
			Sweep:         ParameterSweepDto{Axes: []ParameterSweepAxisDto{sweepAxisListing("stopLossPercentage", "", 1, 2)}},
			TimeAllowance: time.Minute,
		}, nil)

		require.ErrorIs(t, err, context.Canceled)
		assert.NotErrorIs(t, err, ErrBacktestTimeAllowanceSpent)
		assert.Empty(t, resultDto.Cells)
	})
}

func withBitcoinLeverageCappedAt(maximumLeverage int) func(contractBacktestUseCaseMocks) {
	return func(boundaries contractBacktestUseCaseMocks) {
		boundaries.tierRepository.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).
			Return([]contractmarketdata.ContractMaintenanceMarginTier{{
				Symbol: "BTCUSDT", Tier: 1, NotionalFloor: decimal.Zero, NotionalCap: decimal.RequireFromString("1000000"),
				MaintenanceMarginRate: decimal.RequireFromString("0.004"), MaximumLeverage: maximumLeverage,
				ConfirmedAt: contractBacktestUseCaseStart,
			}}, nil).AnyTimes()
	}
}

func TestParameterSweepUseCaseJudgesEveryValueAtSubmit(t *testing.T) {
	lookbackScript := sweptSpotScript()
	lookbackScript.Parameters = []strategyscript.StrategyScriptParameterWriteDto{{Name: "均線週期", Kind: "lookbackCount", DefaultValue: 10}}
	lookbackStrategy := sweptSpotTradingStrategy()
	lookbackStrategy.SignalSources[0].Parameters = lookbackScript.Parameters
	contractScript := contractBacktestUseCaseRequest()
	contractStrategy := contractTradingStrategyBacktestUseCaseRequest()
	lookbackAxis := sweepAxisListing("strategyScriptParameter", "均線週期", 0, 10, 20)
	sourcedLookbackAxis := lookbackAxis
	sourcedLookbackAxis.SignalSourceLabel = "A"
	testCases := []struct {
		name            string
		kind            string
		request         BacktestRunRequestDto
		axes            []ParameterSweepAxisDto
		expectedReasons []string
	}{
		{name: "a look-back of zero in a script", kind: "spotScript",
			request: BacktestRunRequestDto{SpotScript: &lookbackScript},
			axes:    []ParameterSweepAxisDto{lookbackAxis}, expectedReasons: []string{"均線週期 的 0 不合法"}},
		{name: "a look-back of zero in a trading strategy", kind: "spotTradingStrategy",
			request: BacktestRunRequestDto{SpotTradingStrategy: &lookbackStrategy},
			axes:    []ParameterSweepAxisDto{sourcedLookbackAxis}, expectedReasons: []string{"A／均線週期 的 0 不合法"}},
		{name: "a leverage over the symbol's cap", kind: "contractScript",
			request:         BacktestRunRequestDto{ContractScript: &contractScript},
			axes:            []ParameterSweepAxisDto{sweepAxisListing("leverage", "", 10, 50, 200)},
			expectedReasons: []string{"槓桿 的 200 不合法", "125"}},
		{name: "a leverage over the cap in a contract trading strategy", kind: "contractTradingStrategy",
			request:         BacktestRunRequestDto{ContractTradingStrategy: &contractStrategy},
			axes:            []ParameterSweepAxisDto{sweepAxisListing("leverage", "", 200)},
			expectedReasons: []string{"槓桿 的 200 不合法"}},
		{name: "too many cells", kind: "spotScript",
			request: BacktestRunRequestDto{SpotScript: &lookbackScript},
			axes: []ParameterSweepAxisDto{
				{Field: "stopLossPercentage", From: axisBound("1"), To: axisBound("11"), Step: axisBound("1")},
				{Field: "takeProfitPercentage", From: axisBound("1"), To: axisBound("10"), Step: axisBound("1")},
			}, expectedReasons: []string{"100", "110"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newParameterSweepUseCaseUnderTest(t, sellingAfterThreshold, withBitcoinLeverageCappedAt(125))

			err := fixture.sweepUseCase.ValidateSweep(t.Context(), testCase.kind, testCase.request,
				ParameterSweepDto{Axes: testCase.axes})

			require.ErrorIs(t, err, ErrParameterSweepInvalid)
			for _, expectedReason := range testCase.expectedReasons {
				assert.Contains(t, err.Error(), expectedReason)
			}
		})
	}

	t.Run("a refused value is named before too many cells", func(t *testing.T) {
		fixture := newParameterSweepUseCaseUnderTest(t, sellingAfterThreshold, withBitcoinLeverageCappedAt(125))

		err := fixture.sweepUseCase.ValidateSweep(t.Context(), "spotScript",
			BacktestRunRequestDto{SpotScript: &lookbackScript}, ParameterSweepDto{Axes: []ParameterSweepAxisDto{
				{Field: "strategyScriptParameter", StrategyScriptParameterName: "均線週期",
					From: axisBound("0"), To: axisBound("10"), Step: axisBound("1")},
				{Field: "stopLossPercentage", From: axisBound("1"), To: axisBound("10"), Step: axisBound("1")},
			}})

		require.ErrorIs(t, err, ErrParameterSweepInvalid)
		assert.Contains(t, err.Error(), "均線週期 的 0 不合法（搭配 回測止損距離 1）")
		assert.NotContains(t, err.Error(), "110")
	})

	t.Run("every value acceptable", func(t *testing.T) {
		fixture := newParameterSweepUseCaseUnderTest(t, sellingAfterThreshold, withBitcoinLeverageCappedAt(125))

		assert.NoError(t, fixture.sweepUseCase.ValidateSweep(t.Context(), "spotScript",
			BacktestRunRequestDto{SpotScript: &lookbackScript},
			ParameterSweepDto{Axes: []ParameterSweepAxisDto{sweepAxisListing("strategyScriptParameter", "均線週期", 5, 10)}}))
		assert.NoError(t, fixture.sweepUseCase.ValidateSweep(t.Context(), "contractScript",
			BacktestRunRequestDto{ContractScript: &contractScript},
			ParameterSweepDto{Axes: []ParameterSweepAxisDto{sweepAxisListing("leverage", "", 10, 50, 125)}}))
	})
}

func axisBound(value string) *decimal.Decimal {
	parsed := decimal.RequireFromString(value)

	return &parsed
}

func TestParameterSweepUseCasePassesOnAFailureToReadTheVenueRules(t *testing.T) {
	contractScript := contractBacktestUseCaseRequest()
	contractStrategy := contractTradingStrategyBacktestUseCaseRequest()
	testCases := []struct {
		kind    string
		request BacktestRunRequestDto
	}{
		{kind: "contractScript", request: BacktestRunRequestDto{ContractScript: &contractScript}},
		{kind: "contractTradingStrategy", request: BacktestRunRequestDto{ContractTradingStrategy: &contractStrategy}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.kind, func(t *testing.T) {
			fixture := newParameterSweepUseCaseUnderTest(t, sellingAfterThreshold,
				func(boundaries contractBacktestUseCaseMocks) {
					boundaries.tierRepository.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).
						Return(nil, errStorageUnavailable)
				})

			err := fixture.sweepUseCase.ValidateSweep(t.Context(), testCase.kind, testCase.request,
				ParameterSweepDto{Axes: []ParameterSweepAxisDto{
					sweepAxisListing("leverage", "", 2, 3), sweepAxisListing("stopLossPercentage", "", 1, 2),
				}})

			require.ErrorIs(t, err, errStorageUnavailable)
			assert.NotErrorIs(t, err, ErrParameterSweepInvalid)
		})
	}
}

func sweptSpotScriptRun(stopLossPercentages ...int64) BacktestRunRequestDto {
	run := spotScriptRun()
	run.ParameterSweep = &ParameterSweepDto{Axes: []ParameterSweepAxisDto{
		sweepAxisListing("stopLossPercentage", "", stopLossPercentages...),
	}}

	return run
}

func TestBacktestRunnerStoresASweepsMatrixInPlaceOfAReport(t *testing.T) {
	fixture := newBacktestRunUseCaseUnderTest(t, time.Minute, 1, buyingThenSelling)
	fixture.queueHolds(BacktestRunSpotScript, sweptSpotScriptRun(50, 60))
	stored := BacktestRunResult{}
	fixture.resultRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, result BacktestRunResult) error {
			stored = result
			return nil
		})

	ending := fixture.claimAndWaitForTheEnding(t)

	assert.Equal(t, "succeeded", ending.Status)
	assert.Equal(t, claimedBacktestRunID, stored.BacktestRunID)
	assert.Nil(t, stored.SpotResult)
	assert.Nil(t, stored.ContractResult)
	require.NotNil(t, stored.ParameterSweepResult)
	require.Len(t, stored.ParameterSweepResult.Cells, 2)
	for _, cell := range stored.ParameterSweepResult.Cells {
		require.NotNil(t, cell.Summary)
		assert.InDelta(t, 0.1, cell.Summary.Spot.TotalReturnRate, 1e-9)
	}
	// Two cells of three bars each make six bars in all.
	assert.Equal(t, 6, ending.CompletedBarCount)
	assert.Equal(t, 6, ending.TotalBarCount)
}

func TestBacktestRunnerFailsASweepPastItsAllowanceWithNoMatrix(t *testing.T) {
	started := make(chan struct{})
	// The single-run allowance is long, so only the sweep's own allowance can end it.
	fixture := newBacktestRunUseCaseAllowing(t, time.Minute, time.Hour, 30*time.Millisecond, 1, waitingForTheEnd(started))
	fixture.queueHolds(BacktestRunSpotScript, sweptSpotScriptRun(50, 60))
	fixture.resultRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Times(0)

	ending := fixture.claimAndWaitForTheEnding(t)

	assert.Equal(t, "failed", ending.Status)
	assert.Equal(t, "超過時間上限", ending.FailureReason)
}

func TestBacktestRunnerStoresNoMatrixForACancelledSweep(t *testing.T) {
	started := make(chan struct{})
	fixture := newBacktestRunUseCaseUnderTest(t, time.Minute, 1, waitingForTheEnd(started))
	fixture.stillRunning = func(BacktestRun) bool { return false }
	fixture.queueHolds(BacktestRunSpotScript, sweptSpotScriptRun(50, 60))
	fixture.resultRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Times(0)

	fixture.claim(t)

	require.Eventually(t, fixture.runnerHasEnded, 5*time.Second, 5*time.Millisecond)
	// The cancel already ended the run; the runner writes no ending of its own over it.
	for _, write := range fixture.writtenSoFar() {
		assert.Equal(t, "running", write.Status)
	}
}

func TestBacktestRunnerGivesASweepItsOwnAllowanceRatherThanASingleRuns(t *testing.T) {
	fixture := newBacktestRunUseCaseAllowing(t, time.Minute, 30*time.Millisecond, time.Minute, 1,
		func(executionContext context.Context, kCandles []kcandle.KCandleVo, progress indicator.IReplayProgressSink,
		) ([]map[string]indicator.IndicatorValueVo, error) {
			time.Sleep(40 * time.Millisecond)
			return buyingThenSelling(executionContext, kCandles, progress)
		})
	fixture.queueHolds(BacktestRunSpotScript, sweptSpotScriptRun(50, 60))
	fixture.resultRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil)

	ending := fixture.claimAndWaitForTheEnding(t)

	assert.Equal(t, "succeeded", ending.Status)
}

func TestBacktestRunnerCompletesASweepWhoseCellsFail(t *testing.T) {
	testCases := []struct {
		name             string
		failingStopLoss  map[string]bool
		expectedFailures int
	}{
		{name: "some cells fail", failingStopLoss: map[string]bool{"60": true}, expectedFailures: 1},
		{name: "every cell fails", failingStopLoss: map[string]bool{"50": true, "60": true}, expectedFailures: 2},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			replayed := atomic.Int32{}
			fixture := newBacktestRunUseCaseUnderTest(t, time.Minute, 1, func(
				executionContext context.Context, kCandles []kcandle.KCandleVo, progress indicator.IReplayProgressSink,
			) ([]map[string]indicator.IndicatorValueVo, error) {
				stopLoss := []string{"50", "60"}[replayed.Add(1)-1]
				if testCase.failingStopLoss[stopLoss] {
					return nil, errors.New("腳本在第 2 根 K 線出錯")
				}
				return buyingThenSelling(executionContext, kCandles, progress)
			})
			fixture.queueHolds(BacktestRunSpotScript, sweptSpotScriptRun(50, 60))
			stored := BacktestRunResult{}
			fixture.resultRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
				DoAndReturn(func(_ context.Context, result BacktestRunResult) error {
					stored = result
					return nil
				})

			ending := fixture.claimAndWaitForTheEnding(t)

			assert.Equal(t, "succeeded", ending.Status)
			require.NotNil(t, stored.ParameterSweepResult)
			failures := 0
			for _, cell := range stored.ParameterSweepResult.Cells {
				if cell.FailureReason != "" {
					failures++
					assert.Contains(t, cell.FailureReason, "腳本在第 2 根 K 線出錯")
					assert.Nil(t, cell.Summary)
				}
			}
			assert.Equal(t, testCase.expectedFailures, failures)
		})
	}
}
