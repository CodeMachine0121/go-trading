package service_test

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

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
			Symbol: "2330", OpenTime: contractBacktestServiceStart.Add(candle.offset),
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

func riskAdjustedBacktestService(
	t *testing.T, lookUpSymbol func(*tradingsymbol.MockTradingSymbolRepository), readsCandles bool,
) *service.BacktestService {
	t.Helper()

	controller := gomock.NewController(t)
	kCandleRepository := kcandle.NewMockKCandleRepository(controller)
	indicatorScriptProxy := indicator.NewMockIndicatorScriptProxy(controller)
	if readsCandles {
		kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
			Return(riskAdjustedStoredCandles(), nil)
		indicatorScriptProxy.EXPECT().
			ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
			DoAndReturn(buyingFirstThenHolding)
	}
	clockProxy := mocks.NewMockIClockProxy(controller)
	clockProxy.EXPECT().Now().Return(contractBacktestServiceStart.Add(30 * 24 * time.Hour)).AnyTimes()
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(controller)
	lookUpSymbol(tradingSymbolRepository)

	return service.NewBacktestService(kCandleRepository, indicatorScriptProxy, clockProxy,
		tradingSymbolRepository, riskAdjustedMarketCatalog(), 1000, 0)
}

func riskAdjustedScriptRequest() dto.BacktestRequestDto {
	return dto.BacktestRequestDto{
		Symbol: "2330", AggregationInterval: "1h",
		StartTime: contractBacktestServiceStart, EndTime: contractBacktestServiceStart.Add(72 * time.Hour),
		Script: "the script", InitialCapital: decimal.NewFromInt(10000), PositionSizingMode: "allIn",
	}
}

func riskAdjustedStrategyRequest() dto.TradingStrategyBacktestRequestDto {
	return dto.TradingStrategyBacktestRequestDto{
		Symbol:    "2330",
		StartTime: contractBacktestServiceStart, EndTime: contractBacktestServiceStart.Add(72 * time.Hour),
		SignalSources: []dto.ResolvedSignalSourceDto{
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
	registeredAs := func(market string) func(*tradingsymbol.MockTradingSymbolRepository) {
		return func(tradingSymbolRepository *tradingsymbol.MockTradingSymbolRepository) {
			tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "2330").
				Return(tradingsymbol.TradingSymbol{Symbol: "2330", Market: market}, true, nil)
		}
	}
	unregistered := func(tradingSymbolRepository *tradingsymbol.MockTradingSymbolRepository) {
		tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "2330").
			Return(tradingsymbol.TradingSymbol{}, false, nil)
	}

	replays := []struct {
		name   string
		replay func(*service.BacktestService) (dto.BacktestResultDto, error)
	}{
		{"replaying a script", func(backtestService *service.BacktestService) (dto.BacktestResultDto, error) {
			return backtestService.RunBacktest(context.Background(), riskAdjustedScriptRequest(), nil)
		}},
		{"replaying a trading strategy", func(backtestService *service.BacktestService) (dto.BacktestResultDto, error) {
			return backtestService.RunTradingStrategyBacktest(context.Background(), riskAdjustedStrategyRequest(), nil)
		}},
	}
	testCases := []struct {
		name            string
		lookUpSymbol    func(*tradingsymbol.MockTradingSymbolRepository)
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
				resultDto, err := replay.replay(riskAdjustedBacktestService(t, testCase.lookUpSymbol, true))

				require.NoError(t, err)
				assert.Equal(t, testCase.expectedSharpe, roundedToTwoPlaces(t, resultDto.Summary.SharpeRatio))
				assert.Equal(t, testCase.expectedSortino, roundedToTwoPlaces(t, resultDto.Summary.SortinoRatio))
				assert.NotNil(t, resultDto.Summary.CalmarRatio)
			})
		}

		t.Run(replay.name+": a failed market lookup ends the replay before any candle is read", func(t *testing.T) {
			_, err := replay.replay(riskAdjustedBacktestService(t,
				func(tradingSymbolRepository *tradingsymbol.MockTradingSymbolRepository) {
					tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "2330").
						Return(tradingsymbol.TradingSymbol{}, false, errSymbolLookupFailed)
				}, false))

			require.ErrorIs(t, err, errSymbolLookupFailed)
		})
	}
}

func TestSpotReplaysFindALowercaseSymbolsMarket(t *testing.T) {
	registeredAsTaiwanStock := func(tradingSymbolRepository *tradingsymbol.MockTradingSymbolRepository) {
		tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "00631L").
			Return(tradingsymbol.TradingSymbol{Symbol: "00631L", Market: string(market.MarketTaiwanStock)}, true, nil)
	}

	testCases := []struct {
		name   string
		replay func(*service.BacktestService) (dto.BacktestResultDto, error)
	}{
		{"replaying a script", func(backtestService *service.BacktestService) (dto.BacktestResultDto, error) {
			requestDto := riskAdjustedScriptRequest()
			requestDto.Symbol = "00631l"

			return backtestService.RunBacktest(context.Background(), requestDto, nil)
		}},
		{"replaying a trading strategy", func(backtestService *service.BacktestService) (dto.BacktestResultDto, error) {
			requestDto := riskAdjustedStrategyRequest()
			requestDto.Symbol = "00631l"

			return backtestService.RunTradingStrategyBacktest(context.Background(), requestDto, nil)
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name+": a lowercase Taiwan stock still counts 252 days a year", func(t *testing.T) {
			resultDto, err := testCase.replay(riskAdjustedBacktestService(t, registeredAsTaiwanStock, true))

			require.NoError(t, err)
			assert.Equal(t, 4.58, roundedToTwoPlaces(t, resultDto.Summary.SharpeRatio))
			assert.Equal(t, 9.17, roundedToTwoPlaces(t, resultDto.Summary.SortinoRatio))
		})
	}
}
