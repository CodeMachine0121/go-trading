package kcandlesummary

import (
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

type summaryServiceUnderTest struct {
	useCase                      *KCandleSummaryUseCase
	kCandleRepository            *kcandle.MockKCandleRepository
	summaryDayRepository         *kcandle.MockKCandleSummaryDayRepository
	contractKCandleRepository    *contractkcandle.MockContractKCandleRepository
	contractSummaryDayRepository *contractkcandle.MockContractKCandleSummaryDayRepository
}

func newSummaryServiceUnderTest(
	t *testing.T, watchedSymbols []tradingsymbol.TradingSymbol, watchedContracts []tradingsymbol.ContractTradingSymbol,
) summaryServiceUnderTest {
	t.Helper()

	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(t)
	tradingSymbolRepository.EXPECT().ListWatched(mock.Anything).Return(watchedSymbols, nil).Once()
	contractTradingSymbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(t)
	contractTradingSymbolRepository.EXPECT().ListWatched(mock.Anything).Return(watchedContracts, nil).Once()
	now := func() time.Time { return summarizedSeriesNow }
	underTest := summaryServiceUnderTest{
		kCandleRepository:            kcandle.NewMockKCandleRepository(t),
		summaryDayRepository:         kcandle.NewMockKCandleSummaryDayRepository(t),
		contractKCandleRepository:    contractkcandle.NewMockContractKCandleRepository(t),
		contractSummaryDayRepository: contractkcandle.NewMockContractKCandleSummaryDayRepository(t),
	}
	underTest.useCase = NewKCandleSummaryUseCase(
		underTest.kCandleRepository, underTest.summaryDayRepository,
		underTest.contractKCandleRepository, underTest.contractSummaryDayRepository,
		tradingSymbolRepository, contractTradingSymbolRepository, now,
		market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}), nil, nil)

	return underTest
}

func summaryDayOn(day time.Time) any {
	return mock.MatchedBy(func(summaryDay kcandle.KCandleSummaryDay) bool {
		return summaryDay.Day.Equal(day) && summaryDay.Summarized
	})
}

func TestKCandleSummaryUseCase_BackgroundRoundSummarizesTheLastTwoFinishedDaysOfAWatchedSymbol(t *testing.T) {
	underTest := newSummaryServiceUnderTest(t,
		[]tradingsymbol.TradingSymbol{{Symbol: "BTCUSDT", Market: string(market.MarketCrypto)}}, nil)
	underTest.summaryDayRepository.EXPECT().
		ListDaysInRange(mock.Anything, "BTCUSDT", market.AggregationIntervalOneDay, octoberDay(16), octoberDay(18)).
		Return(nil, nil).Once()
	mock.InOrder(
		underTest.kCandleRepository.EXPECT().
			ListInRange(mock.Anything, stretchOf(octoberDay(16), octoberDay(18).Add(-time.Microsecond)), 1).
			Return([]kcandle.KCandle{{Symbol: "BTCUSDT", OpenTime: octoberDay(16)}}, nil).Once(),
		underTest.kCandleRepository.EXPECT().
			ListInRange(mock.Anything, stretchOf(octoberDay(16), octoberDay(16).Add(lastMicrosecondOfADay)), minutesInADay).
			Return(nil, nil).Once(),
		underTest.summaryDayRepository.EXPECT().SaveSummarized(mock.Anything, summaryDayOn(octoberDay(16))).Return(true, nil).Once(),
		underTest.kCandleRepository.EXPECT().
			ListInRange(mock.Anything, stretchOf(octoberDay(17), octoberDay(17).Add(lastMicrosecondOfADay)), minutesInADay).
			Return(nil, nil).Once(),
		underTest.summaryDayRepository.EXPECT().SaveSummarized(mock.Anything, summaryDayOn(octoberDay(17))).Return(true, nil).Once(),
	)

	require.NoError(t, underTest.useCase.RunRound(t.Context()))
}

func TestKCandleSummaryUseCase_BackgroundRoundSkipsDaysAlreadySummarizedForAWatchedContract(t *testing.T) {
	underTest := newSummaryServiceUnderTest(t, nil,
		[]tradingsymbol.ContractTradingSymbol{{Symbol: "BTCUSDT", IsWatched: true}})
	underTest.contractSummaryDayRepository.EXPECT().
		ListDaysInRange(mock.Anything, "BTCUSDT", market.AggregationIntervalOneDay, octoberDay(16), octoberDay(18)).
		Return([]contractkcandle.ContractKCandleSummaryDay{{Symbol: "BTCUSDT", Day: octoberDay(17), Revision: 1, Summarized: true}}, nil).Once()
	underTest.contractKCandleRepository.EXPECT().
		ListInRange(mock.Anything, stretchOf(octoberDay(16), octoberDay(18).Add(-time.Microsecond)), 1).
		Return([]contractkcandle.ContractKCandle{contractMinuteAt(octoberDay(16), "100", "1")}, nil).Once()
	underTest.contractKCandleRepository.EXPECT().
		ListInRange(mock.Anything, stretchOf(octoberDay(16), octoberDay(16).Add(lastMicrosecondOfADay)), minutesInADay).
		Return([]contractkcandle.ContractKCandle{contractMinuteAt(octoberDay(16).Add(time.Hour), "100", "1")}, nil).Once()
	underTest.contractSummaryDayRepository.EXPECT().
		SaveSummarized(mock.Anything, mock.MatchedBy(func(summaryDay contractkcandle.ContractKCandleSummaryDay) bool {
			return summaryDay.Day.Equal(octoberDay(16)) && len(summaryDay.Summaries) == 2
		})).
		Return(true, nil).Once()

	require.NoError(t, underTest.useCase.RunRound(t.Context()))
}

func TestKCandleSummaryUseCase_BackgroundRoundGoesOnPastASymbolThatFailsAndReportsIt(t *testing.T) {
	readFailure := errors.New("database unreachable")
	underTest := newSummaryServiceUnderTest(t,
		[]tradingsymbol.TradingSymbol{{Symbol: "BTCUSDT", Market: string(market.MarketCrypto)}},
		[]tradingsymbol.ContractTradingSymbol{{Symbol: "ETHUSDT", IsWatched: true}})
	underTest.summaryDayRepository.EXPECT().
		ListDaysInRange(mock.Anything, "BTCUSDT", market.AggregationIntervalOneDay, octoberDay(16), octoberDay(18)).
		Return(nil, readFailure).Once()
	underTest.contractSummaryDayRepository.EXPECT().
		ListDaysInRange(mock.Anything, "ETHUSDT", market.AggregationIntervalOneDay, octoberDay(16), octoberDay(18)).
		Return([]contractkcandle.ContractKCandleSummaryDay{
			{Symbol: "ETHUSDT", Day: octoberDay(16), Summarized: true},
			{Symbol: "ETHUSDT", Day: octoberDay(17), Summarized: true},
		}, nil).Once()

	err := underTest.useCase.RunRound(t.Context())

	assert.ErrorIs(t, err, readFailure)
	assert.ErrorContains(t, err, "BTCUSDT")
}

func TestKCandleSummaryUseCase_BackgroundRoundReportsAnUnreadableWatchlist(t *testing.T) {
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
			tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(t)
			tradingSymbolRepository.EXPECT().ListWatched(mock.Anything).Return(nil, testCase.symbolsError).Once()
			contractTradingSymbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(t)
			if testCase.symbolsError == nil {
				contractTradingSymbolRepository.EXPECT().ListWatched(mock.Anything).
					Return(nil, testCase.contractsError).Once()
			}
			now := func() time.Time { return summarizedSeriesNow }
			summaryUseCase := NewKCandleSummaryUseCase(
				kcandle.NewMockKCandleRepository(t), kcandle.NewMockKCandleSummaryDayRepository(t),
				contractkcandle.NewMockContractKCandleRepository(t), contractkcandle.NewMockContractKCandleSummaryDayRepository(t),
				tradingSymbolRepository, contractTradingSymbolRepository, now,
				market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}), nil, nil)

			err := summaryUseCase.RunRound(t.Context())

			assert.ErrorIs(t, err, testCase.expectedError)
		})
	}
}

func TestKCandleSummaryUseCase_BackgroundRoundReportsAContractThatFails(t *testing.T) {
	readFailure := errors.New("database unreachable")
	underTest := newSummaryServiceUnderTest(t, nil,
		[]tradingsymbol.ContractTradingSymbol{{Symbol: "ETHUSDT", IsWatched: true}})
	underTest.contractSummaryDayRepository.EXPECT().
		ListDaysInRange(mock.Anything, "ETHUSDT", market.AggregationIntervalOneDay, octoberDay(16), octoberDay(18)).
		Return(nil, readFailure).Once()

	err := underTest.useCase.RunRound(t.Context())

	assert.ErrorIs(t, err, readFailure)
	assert.ErrorContains(t, err, "ETHUSDT")
}

func TestKCandleSummaryUseCase_BackgroundRoundStoresTheFinishedDayWithEachOfItsHours(t *testing.T) {
	underTest := newSummaryServiceUnderTest(t,
		[]tradingsymbol.TradingSymbol{{Symbol: "BTCUSDT", Market: string(market.MarketCrypto)}}, nil)
	underTest.summaryDayRepository.EXPECT().
		ListDaysInRange(mock.Anything, "BTCUSDT", market.AggregationIntervalOneDay, octoberDay(16), octoberDay(18)).
		Return([]kcandle.KCandleSummaryDay{{Symbol: "BTCUSDT", Day: octoberDay(16), Summarized: true}}, nil).Once()
	underTest.kCandleRepository.EXPECT().
		ListInRange(mock.Anything, stretchOf(octoberDay(17), octoberDay(18).Add(-time.Microsecond)), 1).
		Return([]kcandle.KCandle{{Symbol: "BTCUSDT", OpenTime: octoberDay(17)}}, nil).Once()
	underTest.kCandleRepository.EXPECT().
		ListInRange(mock.Anything, stretchOf(octoberDay(17), octoberDay(17).Add(lastMicrosecondOfADay)), minutesInADay).
		Return([]kcandle.KCandle{
			{Symbol: "BTCUSDT", OpenTime: octoberDay(17).Add(9 * time.Hour), Volume: decimal.RequireFromString("1")},
			{Symbol: "BTCUSDT", OpenTime: octoberDay(17).Add(15 * time.Hour), Volume: decimal.RequireFromString("2")},
		}, nil).Once()
	underTest.summaryDayRepository.EXPECT().
		SaveSummarized(mock.Anything, mock.MatchedBy(func(summaryDay kcandle.KCandleSummaryDay) bool {
			intervals := map[string]int{}
			for _, summary := range summaryDay.Summaries {
				intervals[summary.Interval]++
			}

			return summaryDay.Day.Equal(octoberDay(17)) && intervals["1h"] == 2 && intervals["1d"] == 1
		})).
		Return(true, nil).Once()

	require.NoError(t, underTest.useCase.RunRound(t.Context()))
}

func TestKCandleSummaryUseCase_BackgroundRoundNeverSummarizesASymbolOnNoList(t *testing.T) {
	underTest := newSummaryServiceUnderTest(t,
		[]tradingsymbol.TradingSymbol{{Symbol: "BTCUSDT", Market: string(market.MarketCrypto)}}, nil)
	underTest.summaryDayRepository.EXPECT().
		ListDaysInRange(mock.Anything, "BTCUSDT", mock.Anything, mock.Anything, mock.Anything).
		Return([]kcandle.KCandleSummaryDay{
			{Symbol: "BTCUSDT", Day: octoberDay(16), Summarized: true},
			{Symbol: "BTCUSDT", Day: octoberDay(17), Summarized: true},
		}, nil).Once()

	require.NoError(t, underTest.useCase.RunRound(t.Context()))
}
