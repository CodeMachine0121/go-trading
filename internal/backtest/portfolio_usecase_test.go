package backtest

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// portfolioCloses is what each symbol has stored, one candle an hour.
var portfolioCloses = map[string][]int64{
	"0050": {100, 100, 100}, "2330": {100, 110, 120}, "2454": {100, 115, 130},
}

type portfolioMarkets map[string]market.MarketVo

func portfolioSymbolReader(t *testing.T, markets portfolioMarkets, findError error) ITradingSymbolReader {
	t.Helper()
	repository := NewMockTradingSymbolReader(gomock.NewController(t))
	repository.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, symbol string) (tradingsymbol.TradingSymbol, bool, error) {
			market, isRegistered := markets[symbol]
			return tradingsymbol.TradingSymbol{Symbol: symbol, Market: string(market)}, isRegistered, findError
		}).AnyTimes()

	return repository
}

func portfolioMarketCatalog() market.MarketCatalogDomain {
	return market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{
		market.MarketCrypto: {}, market.MarketTaiwanStock: {TradingDaysPerYear: 252}})
}

func newPortfolioUseCase(
	t *testing.T, closes map[string][]int64, symbolRepository ITradingSymbolReader, replay scriptReplay,
) *BacktestPortfolioUseCase {
	t.Helper()
	controller := gomock.NewController(t)
	now := func() time.Time { return backtestRunUseCaseNow }
	kCandleRepository := kcandle.NewMockKCandleRepository(controller)
	kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, query kcandle.KCandleQueryDomain, _ int) ([]kcandle.KCandle, error) {
			kCandles := make([]kcandle.KCandle, 0)
			for hour, closePrice := range closes[query.Symbol()] {
				price := decimal.NewFromInt(closePrice)
				kCandles = append(kCandles, kcandle.KCandle{
					Symbol: query.Symbol(), OpenTime: contractBacktestUseCaseStart.Add(time.Duration(hour) * time.Hour),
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
			kCandles []kcandle.KCandleVo, _ strategyscript.StrategyScriptParametersDomain, progress indicator.IReplayProgressSink,
		) ([]map[string]indicator.IndicatorValueVo, error) {
			return replay(executionContext, kCandles, progress)
		}).Maybe()
	backtestUseCase := NewBacktestUseCase(
		kCandleRepository, indicatorScriptProxy, now, symbolRepository, portfolioMarketCatalog(), 1000, 0)

	return NewBacktestPortfolioUseCase(backtestUseCase, symbolRepository, portfolioMarketCatalog())
}

// buyingAndHolding reports every bar to the sink, so progress can be followed.
func buyingAndHolding(
	executionContext context.Context, kCandles []kcandle.KCandleVo, progress indicator.IReplayProgressSink,
) ([]map[string]indicator.IndicatorValueVo, error) {
	if progress != nil {
		progress.ReplayAdvanced(len(kCandles), len(kCandles))
	}

	return buyingFirstThenHolding(
		executionContext, "", strategyscript.IndicatorResultTypeDomain{}, kCandles, strategyscript.StrategyScriptParametersDomain{}, nil)
}

func portfolioOver(symbols ...string) *BacktestPortfolioDto {
	weights := map[int][]string{1: {"1"}, 2: {"0.6", "0.4"}, 3: {"0.5", "0.3", "0.2"}}[len(symbols)]
	portfolioDto := &BacktestPortfolioDto{Symbols: symbols}
	for _, weight := range weights {
		portfolioDto.Weights = append(portfolioDto.Weights, decimal.RequireFromString(weight))
	}

	return portfolioDto
}

func scriptPortfolioRun(symbols ...string) BacktestRunRequestDto {
	request := spotScriptRun()
	request.SpotScript.Symbol = ""
	request.SpotScript.InitialCapital = decimal.NewFromInt(100000)
	request.Portfolio = portfolioOver(symbols...)

	return request
}

func strategyPortfolioRun(symbols ...string) BacktestRunRequestDto {
	script := *spotScriptRun().SpotScript

	return BacktestRunRequestDto{Portfolio: portfolioOver(symbols...),
		SpotTradingStrategy: &TradingStrategyBacktestRequestDto{
			StartTime: script.StartTime, EndTime: script.EndTime,
			SignalSources:  []ResolvedSignalSourceDto{{Label: "A", AggregationInterval: "1h", Script: "s"}},
			BuyCondition:   tradingstrategy.TradingStrategyConditionDto{SourceLabel: "A", Signal: "buy"},
			SellCondition:  tradingstrategy.TradingStrategyConditionDto{SourceLabel: "A", Signal: "sell"},
			InitialCapital: decimal.NewFromInt(100000), PositionSizingMode: "allIn",
		}}
}

func TestPortfolioReplaysEverySymbolIntoOneReport(t *testing.T) {
	for name, request := range map[string]BacktestRunRequestDto{
		"a script":           scriptPortfolioRun("0050", "2330", "2454"),
		"a trading strategy": strategyPortfolioRun("0050", "2330", "2454"),
	} {
		t.Run(name, func(t *testing.T) {
			portfolioUseCase := newPortfolioUseCase(t, portfolioCloses, portfolioSymbolReader(t, nil, nil), buyingAndHolding)
			progress := indicator.NewMockReplayProgressSink(t)
			mock.InOrder(progress.EXPECT().ReplayAdvanced(3, 9).Once(), progress.EXPECT().ReplayAdvanced(6, 9).Once(),
				progress.EXPECT().ReplayAdvanced(9, 9).Once())

			resultDto, portfolioError := portfolioUseCase.RunPortfolioBacktest(
				t.Context(), BacktestPortfolioRequestDto{Request: request}, progress)

			require.NoError(t, portfolioError)
			assert.Equal(t, "0050,2330,2454", resultDto.Symbol)
			assert.Equal(t, "112000", resultDto.Summary.FinalEquity.String())
			assert.InDelta(t, 0.12, resultDto.Summary.TotalReturnRate, 1e-12)
			require.Len(t, resultDto.SymbolResults, 3)
		})
	}
}

func TestPortfolioCountsTheConflictsOfEverySymbol(t *testing.T) {
	request := strategyPortfolioRun("0050", "2330", "2454")
	request.SpotTradingStrategy.SellCondition = request.SpotTradingStrategy.BuyCondition
	portfolioUseCase := newPortfolioUseCase(t, portfolioCloses, portfolioSymbolReader(t, nil, nil), buyingAndHolding)

	resultDto, portfolioError := portfolioUseCase.RunPortfolioBacktest(
		t.Context(), BacktestPortfolioRequestDto{Request: request}, nil)

	require.NoError(t, portfolioError)
	assert.Equal(t, 3, resultDto.Summary.ConflictedCandleCount)
	assert.Zero(t, resultDto.TotalTradeCount)
}

func TestPortfolioGivesUpWhenOneSymbolCannotBeReplayed(t *testing.T) {
	scriptFailure := errors.New("算式執行失敗：除以零")
	unknownFillTiming := scriptPortfolioRun("0050", "2454")
	unknownFillTiming.SpotScript.FillTiming = "whenever"
	testCases := []struct {
		name            string
		request         BacktestRunRequestDto
		closes          map[string][]int64
		replay          scriptReplay
		expectedError   error
		expectedMessage string
	}{
		{"no candles", scriptPortfolioRun("0050", "2454"), map[string][]int64{"0050": {100, 100}}, buyingAndHolding, nil, "2454"},
		{"no candles, on a trading strategy", strategyPortfolioRun("0050", "2454"),
			map[string][]int64{"0050": {100, 100}}, buyingAndHolding, nil, "2454"},
		{"its script fails", scriptPortfolioRun("0050", "2454"), portfolioCloses,
			func(_ context.Context, kCandles []kcandle.KCandleVo, _ indicator.IReplayProgressSink) ([]map[string]indicator.IndicatorValueVo, error) {
				if kCandles[0].Symbol == "2454" {
					return nil, scriptFailure
				}
				return buyingAndHolding(t.Context(), kCandles, nil)
			}, scriptFailure, "投資組合裡的 2454 重演不了：算式執行失敗：除以零"},
		{"a setting no replay takes", unknownFillTiming, portfolioCloses, buyingAndHolding, ErrBacktestValidation, "0050"},
		{"the portfolio itself", scriptPortfolioRun(), portfolioCloses, buyingAndHolding, ErrBacktestValidation, "至少"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			portfolioUseCase := newPortfolioUseCase(t, testCase.closes, portfolioSymbolReader(t, nil, nil), testCase.replay)

			resultDto, portfolioError := portfolioUseCase.RunPortfolioBacktest(
				t.Context(), BacktestPortfolioRequestDto{Request: testCase.request}, nil)

			require.ErrorContains(t, portfolioError, testCase.expectedMessage)
			if testCase.expectedError != nil {
				require.ErrorIs(t, portfolioError, testCase.expectedError)
			}
			assert.Empty(t, resultDto)
		})
	}
}

func TestOneAllowanceBoundsTheWholePortfolio(t *testing.T) {
	replayedSymbols := make([]string, 0)
	portfolioUseCase := newPortfolioUseCase(t, portfolioCloses, portfolioSymbolReader(t, nil, nil),
		func(executionContext context.Context, kCandles []kcandle.KCandleVo, _ indicator.IReplayProgressSink) ([]map[string]indicator.IndicatorValueVo, error) {
			replayedSymbols = append(replayedSymbols, kCandles[0].Symbol)
			if kCandles[0].Symbol == "2330" {
				<-executionContext.Done()
				return nil, errors.New("stopped")
			}
			return buyingAndHolding(executionContext, kCandles, nil)
		})

	_, portfolioError := portfolioUseCase.RunPortfolioBacktest(t.Context(), BacktestPortfolioRequestDto{
		Request: scriptPortfolioRun("0050", "2330", "2454"), TimeAllowance: 50 * time.Millisecond}, nil)

	require.ErrorContains(t, portfolioError, "0.05 秒")
	assert.Equal(t, []string{"0050", "2330"}, replayedSymbols)
}

func TestValidatePortfolioBacktest(t *testing.T) {
	taiwanStocks := portfolioMarkets{"0050": market.MarketTaiwanStock, "2330": market.MarketTaiwanStock}
	storageFailure := errors.New("database is down")
	unknownFillTiming, strategyWithoutCapital := scriptPortfolioRun("0050", "2330"), strategyPortfolioRun("0050", "2330")
	unknownFillTiming.SpotScript.FillTiming = "whenever"
	strategyWithoutCapital.SpotTradingStrategy.InitialCapital = decimal.Zero
	testCases := []struct {
		name          string
		request       BacktestRunRequestDto
		markets       portfolioMarkets
		findError     error
		expectedError error
		expectedField string
	}{
		{"a script over one market", scriptPortfolioRun("0050", "2330"), taiwanStocks, nil, nil, ""},
		{"a trading strategy over one market", strategyPortfolioRun("0050", "2330"), taiwanStocks, nil, nil, ""},
		{"an unregistered symbol is a crypto pair", scriptPortfolioRun("0050", "BTCUSDT"), taiwanStocks, nil,
			ErrBacktestValidation, "portfolio.symbols"},
		{"no symbol", scriptPortfolioRun(), nil, nil, ErrBacktestValidation, "portfolio.symbols"},
		{"a setting no replay takes", unknownFillTiming, taiwanStocks, nil, ErrBacktestValidation, "fillTiming"},
		{"a trading strategy without capital", strategyWithoutCapital, taiwanStocks, nil,
			ErrBacktestValidation, "initialCapital"},
		{"symbols that cannot be looked up", scriptPortfolioRun("0050"), taiwanStocks, storageFailure, storageFailure, ""},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			portfolioUseCase := newPortfolioUseCase(
				t, nil, portfolioSymbolReader(t, testCase.markets, testCase.findError), buyingAndHolding)

			validationError := portfolioUseCase.ValidatePortfolioBacktest(t.Context(), testCase.request)

			require.ErrorIs(t, validationError, testCase.expectedError)
			field, _ := BacktestFieldName(validationError)
			assert.Equal(t, testCase.expectedField, field)
		})
	}
}

// endedPortfolioRun claims one queued portfolio run and reports how it ended and what it stored.
func endedPortfolioRun(
	t *testing.T, request BacktestRunRequestDto, closes map[string][]int64, timeAllowance time.Duration, replay scriptReplay,
) (BacktestRun, *BacktestRunResult) {
	t.Helper()
	writes, stored := portfolioRunWrites(t, request, closes, timeAllowance, replay)

	return writes[len(writes)-1], stored
}

// portfolioRunWrites is endedPortfolioRun with every write along the way, the ending last; progress is written every 100 bars.
func portfolioRunWrites(
	t *testing.T, request BacktestRunRequestDto, closes map[string][]int64, timeAllowance time.Duration, replay scriptReplay,
) ([]BacktestRun, *BacktestRunResult) {
	t.Helper()
	controller := gomock.NewController(t)
	now := func() time.Time { return backtestRunUseCaseNow }
	transactionRepository := NewMockTransactionRepository(controller)
	transactionRepository.EXPECT().Atomically(gomock.Any(), gomock.Any()).
		DoAndReturn(func(executionContext context.Context, work func(context.Context) error) error {
			return work(executionContext)
		}).AnyTimes()
	queued := claimedBacktestRun(BacktestRunSpotScript, request, BacktestRunQueued)
	runRepository := NewMockBacktestRunRepository(controller)
	runRepository.EXPECT().LockOldestQueued(gomock.Any()).Return(queued, true, nil)
	runRepository.EXPECT().SaveClaim(gomock.Any(), gomock.Any()).Return(nil)
	writesMutex, writes := sync.Mutex{}, make([]BacktestRun, 0)
	runRepository.EXPECT().UpdateIfRunning(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, write BacktestRun) (bool, error) {
			writesMutex.Lock()
			defer writesMutex.Unlock()
			writes = append(writes, write)
			return true, nil
		}).AnyTimes()
	var stored *BacktestRunResult
	resultRepository := NewMockBacktestRunResultRepository(controller)
	resultRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, result BacktestRunResult) error {
			stored = &result
			return nil
		}).AnyTimes()
	portfolioUseCase := newPortfolioUseCase(t, closes, portfolioSymbolReader(t, nil, nil), replay)
	backtestRunUseCase := NewBacktestRunUseCase(
		runRepository, resultRepository, transactionRepository, now, testsupport.NeverSleeps(t),
		nil, nil, nil, nil, portfolioUseCase,
		NewBacktestRunAdmissionDomain(3), BacktestRunSettingsDto{
			ReplicaName: "replica-a", TimeAllowance: timeAllowance, ParameterSweepTimeAllowance: timeAllowance,
			ProgressWriteEveryBars: 100, StatusCheckInterval: time.Minute,
		})

	claimed, claimError := backtestRunUseCase.ClaimAndRun(t.Context())
	require.NoError(t, claimError)
	require.True(t, claimed)
	require.Eventually(t, func() bool { return backtestRunUseCase.RunningCount() == 0 }, 5*time.Second, 5*time.Millisecond)
	writesMutex.Lock()
	defer writesMutex.Unlock()

	require.NotEmpty(t, writes)

	return writes, stored
}

func TestAPortfolioIsOneRun(t *testing.T) {
	ending, stored := endedPortfolioRun(
		t, scriptPortfolioRun("0050", "2330", "2454"), portfolioCloses, time.Minute, buyingAndHolding)

	assert.Equal(t, "succeeded", ending.Status, ending.FailureReason)
	require.NotNil(t, ending.TotalReturnRate)
	assert.InDelta(t, 0.12, *ending.TotalReturnRate, 1e-12)
	require.NotNil(t, stored)
	assert.Equal(t, claimedBacktestRunID, stored.BacktestRunID)
	require.NotNil(t, stored.SpotResult)
	assert.Len(t, stored.SpotResult.SymbolResults, 3)
}

func TestAShorterSymbolStillWritesItsProgress(t *testing.T) {
	barCounts := map[float64]int{100: 1000, 200: 400}
	reportingEveryBar := func(
		executionContext context.Context, kCandles []kcandle.KCandleVo, progress indicator.IReplayProgressSink,
	) ([]map[string]indicator.IndicatorValueVo, error) {
		barCount := barCounts[kCandles[0].Close]
		for completed := 1; completed <= barCount; completed++ {
			progress.ReplayAdvanced(completed, barCount)
		}

		return buyingAndHolding(executionContext, kCandles, nil)
	}

	writes, _ := portfolioRunWrites(t, scriptPortfolioRun("0050", "2330"),
		map[string][]int64{"0050": {100, 100}, "2330": {200, 200}}, time.Minute, reportingEveryBar)

	percents := make([]int, 0)
	for _, write := range writes[:len(writes)-1] {
		// The second symbol counts out of 800, the first out of 2000.
		if write.TotalBarCount == 800 {
			percents = append(percents, write.CompletedBarCount*100/write.TotalBarCount)
		}
	}
	assert.Equal(t, []int{50, 62, 75, 87, 100}, percents)
}

func TestAPortfolioThatCannotFinishLeavesItsReasonAndNoReport(t *testing.T) {
	testCases := []struct {
		name           string
		closes         map[string][]int64
		timeAllowance  time.Duration
		replay         scriptReplay
		expectedReason string
	}{
		{"one symbol has no candles", map[string][]int64{"0050": {100, 100}, "2330": {100, 100}}, time.Minute, buyingAndHolding, "2454"},
		{"running past the time allowance", portfolioCloses, 20 * time.Millisecond,
			func(executionContext context.Context, _ []kcandle.KCandleVo, _ indicator.IReplayProgressSink) ([]map[string]indicator.IndicatorValueVo, error) {
				<-executionContext.Done()
				return nil, errors.New("stopped")
			}, "超過時間上限"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			ending, stored := endedPortfolioRun(
				t, scriptPortfolioRun("0050", "2330", "2454"), testCase.closes, testCase.timeAllowance, testCase.replay)

			assert.Equal(t, "failed", ending.Status)
			assert.Contains(t, ending.FailureReason, testCase.expectedReason)
			assert.Nil(t, stored)
		})
	}
}
