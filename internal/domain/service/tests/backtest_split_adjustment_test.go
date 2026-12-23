package service_test

import (
	"context"
	"testing"
	"time"

	domaininterface "github.com/CodeMachine0121/go-trading/internal/domain/interface"
	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

var splitStart = time.Date(2025, 6, 16, 0, 0, 0, 0, time.UTC)

// splitBacktestService stores a stock at 188 for two days and at 47 for the two after its 1-for-4 split; every price a script reads lands in seenCloses.
func splitBacktestService(t *testing.T, registeredMarket vo.MarketVo, seenCloses *[]float64) *service.BacktestService {
	t.Helper()
	controller := gomock.NewController(t)

	kCandles := make([]entities.KCandle, 0, 4)
	for day, price := range []int64{188, 188, 47, 47} {
		storedPrice := decimal.NewFromInt(price)
		kCandles = append(kCandles, entities.KCandle{
			Symbol: "0050", OpenTime: splitStart.AddDate(0, 0, day),
			Open: storedPrice, High: storedPrice, Low: storedPrice, Close: storedPrice, Volume: decimal.NewFromInt(1),
		})
	}
	kCandleRepository := mocks.NewMockIKCandleRepository(controller)
	kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).Return(kCandles, nil)

	indicatorScriptProxy := mocks.NewMockIIndicatorScriptProxy(controller)
	indicatorScriptProxy.EXPECT().
		ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			executionContext context.Context, script string, resultType domains.IndicatorResultTypeDomain,
			replayedKCandles []vo.KCandleVo, parameters domains.StrategyScriptParametersDomain,
			progress domaininterface.IReplayProgressSink,
		) ([]map[string]vo.IndicatorValueVo, error) {
			for _, kCandle := range replayedKCandles {
				*seenCloses = append(*seenCloses, kCandle.Close)
			}

			return buyingFirstThenHolding(executionContext, script, resultType, replayedKCandles, parameters, progress)
		}).AnyTimes()
	clockProxy := mocks.NewMockIClockProxy(controller)
	clockProxy.EXPECT().Now().Return(splitStart.AddDate(0, 1, 0)).AnyTimes()
	tradingSymbolRepository := mocks.NewMockITradingSymbolRepository(controller)
	tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "0050").
		Return(entities.TradingSymbol{Symbol: "0050", Market: string(registeredMarket)}, true, nil)

	return service.NewBacktestService(kCandleRepository, indicatorScriptProxy, clockProxy, tradingSymbolRepository,
		domains.NewMarketCatalogDomain(map[vo.MarketVo]vo.MarketRulesVo{
			vo.MarketCrypto:      {},
			vo.MarketTaiwanStock: {DailyPriceLimitRate: decimal.RequireFromString("0.1")},
		}), 1000, 0)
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
			BuyCondition:  dto.TradingStrategyConditionDto{SourceLabel: "A", Signal: "buy"},
			SellCondition: dto.TradingStrategyConditionDto{SourceLabel: "B", Signal: "sell"},
		}, nil)
	}

	for name, run := range map[string]func(*service.BacktestService) (dto.BacktestResultDto, error){
		"a script": runScript, "a trading strategy": runStrategy,
	} {
		t.Run(name+" on a Taiwan stock reads one price throughout", func(t *testing.T) {
			seenCloses := make([]float64, 0)

			resultDto, replayError := run(splitBacktestService(t, vo.MarketTaiwanStock, &seenCloses))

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
			resultDto, replayError := run(splitBacktestService(t, vo.MarketCrypto, &[]float64{}))

			require.NoError(t, replayError)
			assert.InDelta(t, -0.75, *resultDto.Summary.BuyAndHoldTotalReturnRate, 1e-12)
		})
	}
}
