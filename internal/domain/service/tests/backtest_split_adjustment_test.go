package service_test

import (
	"context"
	"slices"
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
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

var splitStart = time.Date(2025, 6, 16, 0, 0, 0, 0, time.UTC)

// splitBacktestService stores a stock at 188 for two days and at 47 for the two after its 1-for-4 split; every price a script reads lands in seenCloses.
func splitBacktestService(t *testing.T, registeredMarket market.MarketVo, seenCloses *[]float64) *service.BacktestService {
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

	indicatorScriptProxy := indicator.NewMockIndicatorScriptProxy(controller)
	indicatorScriptProxy.EXPECT().
		ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			executionContext context.Context, script string, resultType strategyscript.IndicatorResultTypeDomain,
			replayedKCandles []kcandle.KCandleVo, parameters strategyscript.StrategyScriptParametersDomain,
			progress indicator.IReplayProgressSink,
		) ([]map[string]indicator.IndicatorValueVo, error) {
			for _, kCandle := range replayedKCandles {
				*seenCloses = append(*seenCloses, kCandle.Close)
			}

			return buyingFirstThenHolding(executionContext, script, resultType, replayedKCandles, parameters, progress)
		}).AnyTimes()
	clockProxy := mocks.NewMockIClockProxy(controller)
	clockProxy.EXPECT().Now().Return(splitStart.AddDate(0, 1, 0)).AnyTimes()
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(controller)
	tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "0050").
		Return(tradingsymbol.TradingSymbol{Symbol: "0050", Market: string(registeredMarket)}, true, nil)

	return service.NewBacktestService(kCandleRepository, indicatorScriptProxy, clockProxy, tradingSymbolRepository,
		market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{
			market.MarketCrypto:      {},
			market.MarketTaiwanStock: {DailyPriceLimitRate: decimal.RequireFromString("0.1")},
		}), 1000, 0)
}

// TestASplitOnTheCandleTheStretchStopsBeforeChangesNothing stores 188 up to the cut-off and 47 on the candle opening exactly at it, which is read but never replayed.
func TestASplitOnTheCandleTheStretchStopsBeforeChangesNothing(t *testing.T) {
	splitTime := time.Date(2025, 6, 18, 1, 0, 0, 0, time.UTC)
	startTime, endTime := splitTime.Add(-24*time.Hour), splitTime.Add(30*time.Minute)
	scriptRequest := dto.BacktestRequestDto{
		Symbol: "0050", AggregationInterval: "1h", Script: "the script",
		StartTime: startTime, EndTime: endTime, InitialCapital: decimal.NewFromInt(18800),
	}
	portfolio := &dto.BacktestPortfolioDto{Symbols: []string{"0050"}, Weights: []decimal.Decimal{decimal.NewFromInt(1)}}
	strategyRequest := dto.TradingStrategyBacktestRequestDto{
		Symbol: "0050", StartTime: startTime, EndTime: endTime, InitialCapital: decimal.NewFromInt(18800),
		SignalSources: []dto.ResolvedSignalSourceDto{
			{Label: "A", AggregationInterval: "1h", Script: "fine"},
			{Label: "B", AggregationInterval: "4h", Script: "coarse"},
		},
		BuyCondition:  tradingstrategy.TradingStrategyConditionDto{SourceLabel: "A", Signal: "buy"},
		SellCondition: tradingstrategy.TradingStrategyConditionDto{SourceLabel: "B", Signal: "sell"},
	}
	testCases := []struct {
		name string
		run  func(*service.BacktestService, *service.BacktestPortfolioService) (dto.BacktestResultDto, error)
	}{
		{"a script", func(backtestService *service.BacktestService, _ *service.BacktestPortfolioService) (dto.BacktestResultDto, error) {
			return backtestService.RunBacktest(t.Context(), scriptRequest, nil)
		}},
		{"a trading strategy", func(backtestService *service.BacktestService, _ *service.BacktestPortfolioService) (dto.BacktestResultDto, error) {
			return backtestService.RunTradingStrategyBacktest(t.Context(), strategyRequest, nil)
		}},
		{"a script portfolio", func(_ *service.BacktestService, portfolioService *service.BacktestPortfolioService) (dto.BacktestResultDto, error) {
			return portfolioService.RunPortfolioBacktest(t.Context(), dto.BacktestPortfolioRequestDto{
				Request: dto.BacktestRunRequestDto{SpotScript: &scriptRequest, Portfolio: portfolio}}, nil)
		}},
		{"a trading strategy portfolio", func(_ *service.BacktestService, portfolioService *service.BacktestPortfolioService) (dto.BacktestResultDto, error) {
			return portfolioService.RunPortfolioBacktest(t.Context(), dto.BacktestPortfolioRequestDto{
				Request: dto.BacktestRunRequestDto{SpotTradingStrategy: &strategyRequest, Portfolio: portfolio}}, nil)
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
			indicatorScriptProxy := indicator.NewMockIndicatorScriptProxy(controller)
			indicatorScriptProxy.EXPECT().
				ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
				DoAndReturn(func(
					executionContext context.Context, script string, resultType strategyscript.IndicatorResultTypeDomain,
					replayedKCandles []kcandle.KCandleVo, parameters strategyscript.StrategyScriptParametersDomain,
					progress indicator.IReplayProgressSink,
				) ([]map[string]indicator.IndicatorValueVo, error) {
					for _, kCandle := range replayedKCandles {
						seenCloses = append(seenCloses, kCandle.Close)
					}

					return buyingFirstThenHolding(executionContext, script, resultType, replayedKCandles, parameters, progress)
				}).AnyTimes()
			clockProxy := mocks.NewMockIClockProxy(controller)
			clockProxy.EXPECT().Now().Return(splitTime.AddDate(0, 1, 0)).AnyTimes()
			tradingSymbolRepository := portfolioSymbolRepository(t, portfolioMarkets{"0050": market.MarketTaiwanStock}, nil)
			marketCatalog := market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{
				market.MarketCrypto: {}, market.MarketTaiwanStock: {DailyPriceLimitRate: decimal.RequireFromString("0.1")}})
			backtestService := service.NewBacktestService(
				kCandleRepository, indicatorScriptProxy, clockProxy, tradingSymbolRepository, marketCatalog, 1000, 0)

			resultDto, replayError := testCase.run(backtestService,
				service.NewBacktestPortfolioService(backtestService, tradingSymbolRepository, marketCatalog))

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
	runScript := func(backtestService *service.BacktestService) (dto.BacktestResultDto, error) {
		return backtestService.RunBacktest(context.Background(), dto.BacktestRequestDto{
			Symbol: "0050", AggregationInterval: "1d", Script: "the script",
			StartTime: splitStart, EndTime: splitEnd, InitialCapital: decimal.NewFromInt(10000),
		}, nil)
	}
	runStrategy := func(backtestService *service.BacktestService) (dto.BacktestResultDto, error) {
		// The finer source sets the pace, so the daily one has to aggregate the stored candles itself.
		return backtestService.RunTradingStrategyBacktest(context.Background(), dto.TradingStrategyBacktestRequestDto{
			Symbol: "0050", StartTime: splitStart, EndTime: splitEnd, InitialCapital: decimal.NewFromInt(10000),
			SignalSources: []dto.ResolvedSignalSourceDto{
				{Label: "A", AggregationInterval: "4h", Script: "fine"},
				{Label: "B", AggregationInterval: "1d", Script: "coarse"},
			},
			BuyCondition:  tradingstrategy.TradingStrategyConditionDto{SourceLabel: "A", Signal: "buy"},
			SellCondition: tradingstrategy.TradingStrategyConditionDto{SourceLabel: "B", Signal: "sell"},
		}, nil)
	}

	for name, run := range map[string]func(*service.BacktestService) (dto.BacktestResultDto, error){
		"a script": runScript, "a trading strategy": runStrategy,
	} {
		t.Run(name+" on a Taiwan stock reads one price throughout", func(t *testing.T) {
			seenCloses := make([]float64, 0)

			resultDto, replayError := run(splitBacktestService(t, market.MarketTaiwanStock, &seenCloses))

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
			resultDto, replayError := run(splitBacktestService(t, market.MarketCrypto, &[]float64{}))

			require.NoError(t, replayError)
			assert.InDelta(t, -0.75, *resultDto.Summary.BuyAndHoldTotalReturnRate, 1e-12)
		})
	}
}
