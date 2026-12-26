package service_test

import (
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

type summaryServiceUnderTest struct {
	service                      *service.KCandleSummaryService
	kCandleRepository            *kcandle.MockKCandleRepository
	summaryDayRepository         *kcandle.MockKCandleSummaryDayRepository
	kCandleContractRepository    *contractkcandle.MockKCandleContractRepository
	contractSummaryDayRepository *contractkcandle.MockKCandleContractSummaryDayRepository
}

func newSummaryServiceUnderTest(
	t *testing.T, watchedSymbols []tradingsymbol.TradingSymbol, watchedContracts []tradingsymbol.ContractTradingSymbol,
) summaryServiceUnderTest {
	t.Helper()

	mockController := gomock.NewController(t)
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(mockController)
	tradingSymbolRepository.EXPECT().FindWatched(gomock.Any()).Return(watchedSymbols, nil)
	contractTradingSymbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(mockController)
	contractTradingSymbolRepository.EXPECT().FindWatched(gomock.Any()).Return(watchedContracts, nil)
	clockProxy := mocks.NewMockIClockProxy(mockController)
	clockProxy.EXPECT().Now().Return(summarizedSeriesNow).AnyTimes()
	underTest := summaryServiceUnderTest{
		kCandleRepository:            kcandle.NewMockKCandleRepository(mockController),
		summaryDayRepository:         kcandle.NewMockKCandleSummaryDayRepository(mockController),
		kCandleContractRepository:    contractkcandle.NewMockKCandleContractRepository(mockController),
		contractSummaryDayRepository: contractkcandle.NewMockKCandleContractSummaryDayRepository(mockController),
	}
	underTest.service = service.NewKCandleSummaryService(
		underTest.kCandleRepository, underTest.summaryDayRepository,
		underTest.kCandleContractRepository, underTest.contractSummaryDayRepository,
		tradingSymbolRepository, contractTradingSymbolRepository, clockProxy,
		market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}), nil, nil)

	return underTest
}

func summaryDayOn(day time.Time) gomock.Matcher {
	return gomock.Cond(func(summaryDay kcandle.KCandleSummaryDay) bool {
		return summaryDay.Day.Equal(day) && summaryDay.Summarized
	})
}

func TestBackgroundRoundSummarizesTheLastTwoFinishedDaysOfAWatchedSymbol(t *testing.T) {
	underTest := newSummaryServiceUnderTest(t,
		[]tradingsymbol.TradingSymbol{{Symbol: "BTCUSDT", Market: string(market.MarketCrypto)}}, nil)
	underTest.summaryDayRepository.EXPECT().
		FindDaysInRange(gomock.Any(), "BTCUSDT", market.AggregationIntervalOneDay, octoberDay(16), octoberDay(18)).
		Return(nil, nil)
	gomock.InOrder(
		underTest.kCandleRepository.EXPECT().
			FindInRange(gomock.Any(), stretchOf(octoberDay(16), octoberDay(18).Add(-time.Microsecond)), 1).
			Return([]kcandle.KCandle{{Symbol: "BTCUSDT", OpenTime: octoberDay(16)}}, nil),
		underTest.kCandleRepository.EXPECT().
			FindInRange(gomock.Any(), stretchOf(octoberDay(16), octoberDay(16).Add(lastMicrosecondOfADay)), minutesInADay).
			Return(nil, nil),
		underTest.summaryDayRepository.EXPECT().SaveSummarized(gomock.Any(), summaryDayOn(octoberDay(16))).Return(true, nil),
		underTest.kCandleRepository.EXPECT().
			FindInRange(gomock.Any(), stretchOf(octoberDay(17), octoberDay(17).Add(lastMicrosecondOfADay)), minutesInADay).
			Return(nil, nil),
		underTest.summaryDayRepository.EXPECT().SaveSummarized(gomock.Any(), summaryDayOn(octoberDay(17))).Return(true, nil),
	)

	require.NoError(t, underTest.service.SummarizeRecentDays(t.Context()))
}

func TestBackgroundRoundSkipsDaysAlreadySummarizedForAWatchedContract(t *testing.T) {
	underTest := newSummaryServiceUnderTest(t, nil,
		[]tradingsymbol.ContractTradingSymbol{{Symbol: "BTCUSDT", IsWatched: true}})
	underTest.contractSummaryDayRepository.EXPECT().
		FindDaysInRange(gomock.Any(), "BTCUSDT", market.AggregationIntervalOneDay, octoberDay(16), octoberDay(18)).
		Return([]contractkcandle.KCandleContractSummaryDay{{Symbol: "BTCUSDT", Day: octoberDay(17), Revision: 1, Summarized: true}}, nil)
	underTest.kCandleContractRepository.EXPECT().
		FindInRange(gomock.Any(), stretchOf(octoberDay(16), octoberDay(18).Add(-time.Microsecond)), 1).
		Return([]contractkcandle.KCandleContract{contractMinuteAt(octoberDay(16), "100", "1")}, nil)
	underTest.kCandleContractRepository.EXPECT().
		FindInRange(gomock.Any(), stretchOf(octoberDay(16), octoberDay(16).Add(lastMicrosecondOfADay)), minutesInADay).
		Return([]contractkcandle.KCandleContract{contractMinuteAt(octoberDay(16).Add(time.Hour), "100", "1")}, nil)
	underTest.contractSummaryDayRepository.EXPECT().
		SaveSummarized(gomock.Any(), gomock.Cond(func(summaryDay contractkcandle.KCandleContractSummaryDay) bool {
			return summaryDay.Day.Equal(octoberDay(16)) && len(summaryDay.Summaries) == 2
		})).
		Return(true, nil)

	require.NoError(t, underTest.service.SummarizeRecentDays(t.Context()))
}

func TestBackgroundRoundGoesOnPastASymbolThatFailsAndReportsIt(t *testing.T) {
	readFailure := errors.New("database unreachable")
	underTest := newSummaryServiceUnderTest(t,
		[]tradingsymbol.TradingSymbol{{Symbol: "BTCUSDT", Market: string(market.MarketCrypto)}},
		[]tradingsymbol.ContractTradingSymbol{{Symbol: "ETHUSDT", IsWatched: true}})
	underTest.summaryDayRepository.EXPECT().
		FindDaysInRange(gomock.Any(), "BTCUSDT", market.AggregationIntervalOneDay, octoberDay(16), octoberDay(18)).
		Return(nil, readFailure)
	underTest.contractSummaryDayRepository.EXPECT().
		FindDaysInRange(gomock.Any(), "ETHUSDT", market.AggregationIntervalOneDay, octoberDay(16), octoberDay(18)).
		Return([]contractkcandle.KCandleContractSummaryDay{
			{Symbol: "ETHUSDT", Day: octoberDay(16), Summarized: true},
			{Symbol: "ETHUSDT", Day: octoberDay(17), Summarized: true},
		}, nil)

	roundError := underTest.service.SummarizeRecentDays(t.Context())

	assert.ErrorIs(t, roundError, readFailure)
	assert.ErrorContains(t, roundError, "BTCUSDT")
}

func TestBackgroundRoundReportsAnUnreadableWatchlist(t *testing.T) {
	spotWatchlistFailure := errors.New("spot watchlist unreadable")
	contractWatchlistFailure := errors.New("contract watchlist unreadable")
	testCases := []struct {
		name           string
		symbolsError   error
		contractsError error
		expectedError  error
	}{
		{"spot watchlist", spotWatchlistFailure, nil, spotWatchlistFailure},
		{"contract watchlist", nil, contractWatchlistFailure, contractWatchlistFailure},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			mockController := gomock.NewController(t)
			tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(mockController)
			tradingSymbolRepository.EXPECT().FindWatched(gomock.Any()).Return(nil, testCase.symbolsError)
			contractTradingSymbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(mockController)
			contractTradingSymbolRepository.EXPECT().FindWatched(gomock.Any()).
				Return(nil, testCase.contractsError).MaxTimes(1)
			clockProxy := mocks.NewMockIClockProxy(mockController)
			clockProxy.EXPECT().Now().Return(summarizedSeriesNow).AnyTimes()
			summaryService := service.NewKCandleSummaryService(
				kcandle.NewMockKCandleRepository(mockController), kcandle.NewMockKCandleSummaryDayRepository(mockController),
				contractkcandle.NewMockKCandleContractRepository(mockController), contractkcandle.NewMockKCandleContractSummaryDayRepository(mockController),
				tradingSymbolRepository, contractTradingSymbolRepository, clockProxy,
				market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}), nil, nil)

			roundError := summaryService.SummarizeRecentDays(t.Context())

			assert.ErrorIs(t, roundError, testCase.expectedError)
		})
	}
}

func TestBackgroundRoundReportsAContractThatFails(t *testing.T) {
	readFailure := errors.New("database unreachable")
	underTest := newSummaryServiceUnderTest(t, nil,
		[]tradingsymbol.ContractTradingSymbol{{Symbol: "ETHUSDT", IsWatched: true}})
	underTest.contractSummaryDayRepository.EXPECT().
		FindDaysInRange(gomock.Any(), "ETHUSDT", market.AggregationIntervalOneDay, octoberDay(16), octoberDay(18)).
		Return(nil, readFailure)

	roundError := underTest.service.SummarizeRecentDays(t.Context())

	assert.ErrorIs(t, roundError, readFailure)
	assert.ErrorContains(t, roundError, "ETHUSDT")
}

func TestBackgroundRoundStoresTheFinishedDayWithEachOfItsHours(t *testing.T) {
	underTest := newSummaryServiceUnderTest(t,
		[]tradingsymbol.TradingSymbol{{Symbol: "BTCUSDT", Market: string(market.MarketCrypto)}}, nil)
	underTest.summaryDayRepository.EXPECT().
		FindDaysInRange(gomock.Any(), "BTCUSDT", market.AggregationIntervalOneDay, octoberDay(16), octoberDay(18)).
		Return([]kcandle.KCandleSummaryDay{{Symbol: "BTCUSDT", Day: octoberDay(16), Summarized: true}}, nil)
	underTest.kCandleRepository.EXPECT().
		FindInRange(gomock.Any(), stretchOf(octoberDay(17), octoberDay(18).Add(-time.Microsecond)), 1).
		Return([]kcandle.KCandle{{Symbol: "BTCUSDT", OpenTime: octoberDay(17)}}, nil)
	underTest.kCandleRepository.EXPECT().
		FindInRange(gomock.Any(), stretchOf(octoberDay(17), octoberDay(17).Add(lastMicrosecondOfADay)), minutesInADay).
		Return([]kcandle.KCandle{
			{Symbol: "BTCUSDT", OpenTime: octoberDay(17).Add(9 * time.Hour), Volume: decimal.RequireFromString("1")},
			{Symbol: "BTCUSDT", OpenTime: octoberDay(17).Add(15 * time.Hour), Volume: decimal.RequireFromString("2")},
		}, nil)
	underTest.summaryDayRepository.EXPECT().
		SaveSummarized(gomock.Any(), gomock.Cond(func(summaryDay kcandle.KCandleSummaryDay) bool {
			intervals := map[string]int{}
			for _, summary := range summaryDay.Summaries {
				intervals[summary.Interval]++
			}

			return summaryDay.Day.Equal(octoberDay(17)) && intervals["1h"] == 2 && intervals["1d"] == 1
		})).
		Return(true, nil)

	require.NoError(t, underTest.service.SummarizeRecentDays(t.Context()))
}

func TestBackgroundRoundNeverSummarizesASymbolOnNoList(t *testing.T) {
	underTest := newSummaryServiceUnderTest(t,
		[]tradingsymbol.TradingSymbol{{Symbol: "BTCUSDT", Market: string(market.MarketCrypto)}}, nil)
	underTest.summaryDayRepository.EXPECT().
		FindDaysInRange(gomock.Any(), "BTCUSDT", gomock.Any(), gomock.Any(), gomock.Any()).
		Return([]kcandle.KCandleSummaryDay{
			{Symbol: "BTCUSDT", Day: octoberDay(16), Summarized: true},
			{Symbol: "BTCUSDT", Day: octoberDay(17), Summarized: true},
		}, nil)
	underTest.summaryDayRepository.EXPECT().
		FindDaysInRange(gomock.Any(), "ETHUSDT", gomock.Any(), gomock.Any(), gomock.Any()).Times(0)
	underTest.contractSummaryDayRepository.EXPECT().
		FindDaysInRange(gomock.Any(), "ETHUSDT", gomock.Any(), gomock.Any(), gomock.Any()).Times(0)
	underTest.summaryDayRepository.EXPECT().SaveSummarized(gomock.Any(), gomock.Any()).Times(0)

	require.NoError(t, underTest.service.SummarizeRecentDays(t.Context()))
}
