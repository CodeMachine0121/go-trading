package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// portfolioCloses is what each symbol has stored, one candle an hour.
var portfolioCloses = map[string][]int64{
	"0050": {100, 100, 100}, "2330": {100, 110, 120}, "2454": {100, 115, 130},
}

type portfolioMarkets map[string]market.MarketVo

func portfolioSymbolRepository(t *testing.T, markets portfolioMarkets, findError error) tradingsymbol.ITradingSymbolRepository {
	t.Helper()
	repository := tradingsymbol.NewMockTradingSymbolRepository(gomock.NewController(t))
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

func newPortfolioService(
	t *testing.T, closes map[string][]int64, symbolRepository tradingsymbol.ITradingSymbolRepository, replay scriptReplay,
) *service.BacktestPortfolioService {
	t.Helper()
	controller := gomock.NewController(t)
	clockProxy := mocks.NewMockIClockProxy(controller)
	clockProxy.EXPECT().Now().Return(backtestRunServiceNow).AnyTimes()
	kCandleRepository := kcandle.NewMockKCandleRepository(controller)
	kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, query kcandle.KCandleQueryDomain, _ int) ([]kcandle.KCandle, error) {
			kCandles := make([]kcandle.KCandle, 0)
			for hour, closePrice := range closes[query.Symbol()] {
				price := decimal.NewFromInt(closePrice)
				kCandles = append(kCandles, kcandle.KCandle{
					Symbol: query.Symbol(), OpenTime: contractBacktestServiceStart.Add(time.Duration(hour) * time.Hour),
					Open: price, High: price, Low: price, Close: price,
				})
			}
			return kCandles, nil
		}).AnyTimes()
	indicatorScriptProxy := indicator.NewMockIndicatorScriptProxy(controller)
	indicatorScriptProxy.EXPECT().
		ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			executionContext context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain,
			kCandles []kcandle.KCandleVo, _ strategyscript.StrategyScriptParametersDomain, progress indicator.IReplayProgressSink,
		) ([]map[string]indicator.IndicatorValueVo, error) {
			return replay(executionContext, kCandles, progress)
		}).AnyTimes()
	backtestService := service.NewBacktestService(
		kCandleRepository, indicatorScriptProxy, clockProxy, symbolRepository, portfolioMarketCatalog(), 1000, 0)

	return service.NewBacktestPortfolioService(backtestService, symbolRepository, portfolioMarketCatalog())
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

func portfolioOver(symbols ...string) *dto.BacktestPortfolioDto {
	weights := map[int][]string{1: {"1"}, 2: {"0.6", "0.4"}, 3: {"0.5", "0.3", "0.2"}}[len(symbols)]
	portfolioDto := &dto.BacktestPortfolioDto{Symbols: symbols}
	for _, weight := range weights {
		portfolioDto.Weights = append(portfolioDto.Weights, decimal.RequireFromString(weight))
	}

	return portfolioDto
}

func scriptPortfolioRun(symbols ...string) dto.BacktestRunRequestDto {
	request := spotScriptRun()
	request.SpotScript.Symbol = ""
	request.SpotScript.InitialCapital = decimal.NewFromInt(100000)
	request.Portfolio = portfolioOver(symbols...)

	return request
}

func strategyPortfolioRun(symbols ...string) dto.BacktestRunRequestDto {
	script := *spotScriptRun().SpotScript

	return dto.BacktestRunRequestDto{Portfolio: portfolioOver(symbols...),
		SpotTradingStrategy: &dto.TradingStrategyBacktestRequestDto{
			StartTime: script.StartTime, EndTime: script.EndTime,
			SignalSources:  []dto.ResolvedSignalSourceDto{{Label: "A", AggregationInterval: "1h", Script: "s"}},
			BuyCondition:   tradingstrategy.TradingStrategyConditionDto{SourceLabel: "A", Signal: "buy"},
			SellCondition:  tradingstrategy.TradingStrategyConditionDto{SourceLabel: "A", Signal: "sell"},
			InitialCapital: decimal.NewFromInt(100000), PositionSizingMode: "allIn",
		}}
}

func TestPortfolioReplaysEverySymbolIntoOneReport(t *testing.T) {
	for name, request := range map[string]dto.BacktestRunRequestDto{
		"a script":           scriptPortfolioRun("0050", "2330", "2454"),
		"a trading strategy": strategyPortfolioRun("0050", "2330", "2454"),
	} {
		t.Run(name, func(t *testing.T) {
			portfolioService := newPortfolioService(t, portfolioCloses, portfolioSymbolRepository(t, nil, nil), buyingAndHolding)
			progress := indicator.NewMockReplayProgressSink(gomock.NewController(t))
			gomock.InOrder(progress.EXPECT().ReplayAdvanced(3, 9), progress.EXPECT().ReplayAdvanced(6, 9),
				progress.EXPECT().ReplayAdvanced(9, 9))

			resultDto, portfolioError := portfolioService.RunPortfolioBacktest(
				t.Context(), dto.BacktestPortfolioRequestDto{Request: request}, progress)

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
	portfolioService := newPortfolioService(t, portfolioCloses, portfolioSymbolRepository(t, nil, nil), buyingAndHolding)

	resultDto, portfolioError := portfolioService.RunPortfolioBacktest(
		t.Context(), dto.BacktestPortfolioRequestDto{Request: request}, nil)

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
		request         dto.BacktestRunRequestDto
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
		{"a setting no replay takes", unknownFillTiming, portfolioCloses, buyingAndHolding, domains.ErrBacktestValidation, "0050"},
		{"the portfolio itself", scriptPortfolioRun(), portfolioCloses, buyingAndHolding, domains.ErrBacktestValidation, "至少"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			portfolioService := newPortfolioService(t, testCase.closes, portfolioSymbolRepository(t, nil, nil), testCase.replay)

			resultDto, portfolioError := portfolioService.RunPortfolioBacktest(
				t.Context(), dto.BacktestPortfolioRequestDto{Request: testCase.request}, nil)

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
	portfolioService := newPortfolioService(t, portfolioCloses, portfolioSymbolRepository(t, nil, nil),
		func(executionContext context.Context, kCandles []kcandle.KCandleVo, _ indicator.IReplayProgressSink) ([]map[string]indicator.IndicatorValueVo, error) {
			replayedSymbols = append(replayedSymbols, kCandles[0].Symbol)
			if kCandles[0].Symbol == "2330" {
				<-executionContext.Done()
				return nil, errors.New("stopped")
			}
			return buyingAndHolding(executionContext, kCandles, nil)
		})

	_, portfolioError := portfolioService.RunPortfolioBacktest(t.Context(), dto.BacktestPortfolioRequestDto{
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
		request       dto.BacktestRunRequestDto
		markets       portfolioMarkets
		findError     error
		expectedError error
		expectedField string
	}{
		{"a script over one market", scriptPortfolioRun("0050", "2330"), taiwanStocks, nil, nil, ""},
		{"a trading strategy over one market", strategyPortfolioRun("0050", "2330"), taiwanStocks, nil, nil, ""},
		{"an unregistered symbol is a crypto pair", scriptPortfolioRun("0050", "BTCUSDT"), taiwanStocks, nil,
			domains.ErrBacktestValidation, "portfolio.symbols"},
		{"no symbol", scriptPortfolioRun(), nil, nil, domains.ErrBacktestValidation, "portfolio.symbols"},
		{"a setting no replay takes", unknownFillTiming, taiwanStocks, nil, domains.ErrBacktestValidation, "fillTiming"},
		{"a trading strategy without capital", strategyWithoutCapital, taiwanStocks, nil,
			domains.ErrBacktestValidation, "initialCapital"},
		{"symbols that cannot be looked up", scriptPortfolioRun("0050"), taiwanStocks, storageFailure, storageFailure, ""},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			portfolioService := newPortfolioService(
				t, nil, portfolioSymbolRepository(t, testCase.markets, testCase.findError), buyingAndHolding)

			validationError := portfolioService.ValidatePortfolioBacktest(t.Context(), testCase.request)

			require.ErrorIs(t, validationError, testCase.expectedError)
			field, _ := domains.BacktestFieldName(validationError)
			assert.Equal(t, testCase.expectedField, field)
		})
	}
}
