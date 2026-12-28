package indicator

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/contractorderflow"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/contractkcandletest"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/contractorderflowtest"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

var contractCalculationNow = time.Date(2026, 8, 29, 23, 0, 0, 0, time.UTC)

func onTheDay(hour int, minute int) time.Time {
	return time.Date(2026, 8, 29, hour, minute, 0, 0, time.UTC)
}

// aStoredContractCandle has ordinary figures; each test changes only what its outcome depends on.
func aStoredContractCandle(openTime time.Time) contractkcandle.ContractKCandle {
	figure := decimal.RequireFromString("100")
	return contractkcandle.ContractKCandle{
		Symbol: "BTCUSDT", OpenTime: openTime,
		Open: figure, High: figure, Low: figure, Close: figure,
		Volume: decimal.RequireFromString("1"), QuoteVolume: decimal.RequireFromString("100"),
		TakerBuyBaseVolume: decimal.RequireFromString("0.5"), TakerBuyQuoteVolume: decimal.RequireFromString("50"),
		TradeCount: 200,
		MarkOpen:   figure, MarkHigh: figure, MarkLow: figure, MarkClose: figure,
		IndexOpen: decimal.NewNullDecimal(figure), IndexHigh: decimal.NewNullDecimal(figure),
		IndexLow: decimal.NewNullDecimal(figure), IndexClose: decimal.NewNullDecimal(figure),
		PremiumIndexOpen:  decimal.NewNullDecimal(decimal.RequireFromString("0.0001")),
		PremiumIndexHigh:  decimal.NewNullDecimal(decimal.RequireFromString("0.0001")),
		PremiumIndexLow:   decimal.NewNullDecimal(decimal.RequireFromString("0.0001")),
		PremiumIndexClose: decimal.NewNullDecimal(decimal.RequireFromString("0.0001")),
	}
}

// oneCandleAtEachHour stores one candle per listed hour, so each hour is its own one-hour bar.
func oneCandleAtEachHour(hours ...int) []contractkcandle.ContractKCandle {
	contractKCandles := make([]contractkcandle.ContractKCandle, 0, len(hours))
	for _, hour := range hours {
		contractKCandles = append(contractKCandles, aStoredContractCandle(onTheDay(hour, 0)))
	}

	return contractKCandles
}

func aSettlement(settlementTime time.Time, fundingRate string) contractmarketdata.ContractFundingRateSettlement {
	return contractmarketdata.ContractFundingRateSettlement{
		Symbol: "BTCUSDT", SettlementTime: settlementTime, FundingRate: decimal.RequireFromString(fundingRate),
	}
}

func aStatistic(statisticTime time.Time, openInterest string) contractmarketdata.ContractPositionStatistic {
	return contractmarketdata.ContractPositionStatistic{
		Symbol: "BTCUSDT", StatisticTime: statisticTime, OpenInterest: decimal.RequireFromString(openInterest),
	}
}

func hourlyRequest(startHour int, endHour int) IndicatorCalculationRequestDto {
	return IndicatorCalculationRequestDto{
		Symbol: "BTCUSDT", AggregationInterval: "1h",
		StartTime: onTheDay(startHour, 0), EndTime: onTheDay(endHour, 0), Script: "the script",
	}
}

type contractCalculationUnderTest struct {
	contractIndicatorCalculationUseCase     *ContractIndicatorCalculationUseCase
	contractKCandleRepository               *contractkcandle.MockContractKCandleRepository
	contractKCandleSummaryDayRepository     *contractkcandle.MockContractKCandleSummaryDayRepository
	contractFundingRateSettlementRepository *contractmarketdata.MockContractFundingRateSettlementRepository
	contractPositionStatisticRepository     *contractmarketdata.MockContractPositionStatisticRepository
	contractIndicatorScriptProxy            *MockContractIndicatorScriptProxy
}

func newContractCalculationUnderTest(t *testing.T) contractCalculationUnderTest {
	contractKCandleRepository := contractkcandle.NewMockContractKCandleRepository(t)
	contractKCandleSummaryDayRepository := contractkcandle.NewMockContractKCandleSummaryDayRepository(t)
	contractFundingRateSettlementRepository := contractmarketdata.NewMockContractFundingRateSettlementRepository(t)
	contractPositionStatisticRepository := contractmarketdata.NewMockContractPositionStatisticRepository(t)
	contractIndicatorScriptProxy := NewMockContractIndicatorScriptProxy(t)
	now := func() time.Time { return contractCalculationNow }

	return contractCalculationUnderTest{
		contractIndicatorCalculationUseCase: NewContractIndicatorCalculationUseCase(
			contractKCandleRepository, contractKCandleSummaryDayRepository, contractFundingRateSettlementRepository, contractPositionStatisticRepository,
			contractIndicatorScriptProxy, contractorderflowtest.NoOrderFlow(t), now,
			market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}), serviceMaxCandleCount, nil),
		contractKCandleRepository:               contractKCandleRepository,
		contractKCandleSummaryDayRepository:     contractKCandleSummaryDayRepository,
		contractFundingRateSettlementRepository: contractFundingRateSettlementRepository,
		contractPositionStatisticRepository:     contractPositionStatisticRepository,
		contractIndicatorScriptProxy:            contractIndicatorScriptProxy,
	}
}

// barsHandedToTheScript returns the bars the script received, where every alignment rule becomes visible.
func (c contractCalculationUnderTest) barsHandedToTheScript(
	t *testing.T,
	requestDto IndicatorCalculationRequestDto,
	contractKCandles []contractkcandle.ContractKCandle,
	settlements []contractmarketdata.ContractFundingRateSettlement,
	statistics []contractmarketdata.ContractPositionStatistic,
) []contractkcandle.ContractKCandleVo {
	t.Helper()
	c.holdContractCandles(contractKCandles)
	c.holdSettlements(settlements)
	c.holdStatistics(statistics)
	handedBars := []contractkcandle.ContractKCandleVo{}
	c.contractIndicatorScriptProxy.EXPECT().
		Execute(mock.Anything, "the script", mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain,
			contractKCandleVos []contractkcandle.ContractKCandleVo, _ strategyscript.StrategyScriptParametersDomain,
		) (map[string]IndicatorValueVo, error) {
			handedBars = contractKCandleVos
			return map[string]IndicatorValueVo{}, nil
		}).Once()

	_, err := c.contractIndicatorCalculationUseCase.Calculate(t.Context(), requestDto)
	require.NoError(t, err)

	return handedBars
}

// holdContractCandles stubs storage holding exactly these minutes and no summarized day yet, so every read path answers
// from them.
func (c contractCalculationUnderTest) holdContractCandles(contractKCandles []contractkcandle.ContractKCandle) {
	c.contractKCandleRepository.EXPECT().
		ListLatestBefore(mock.Anything, "BTCUSDT", mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _ string, cutoffTime time.Time, limit int) ([]contractkcandle.ContractKCandle, error) {
			newestFirst := []contractkcandle.ContractKCandle{}
			for _, contractKCandle := range contractKCandles {
				if contractKCandle.OpenTime.Before(cutoffTime) {
					newestFirst = append(newestFirst, contractKCandle)
				}
			}
			slices.SortFunc(newestFirst, func(former, latter contractkcandle.ContractKCandle) int {
				return latter.OpenTime.Compare(former.OpenTime)
			})
			return newestFirst[:min(limit, len(newestFirst))], nil
		}).Maybe()
	c.contractKCandleRepository.EXPECT().
		ListInRange(mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, query kcandle.KCandleQueryDomain, limit int) ([]contractkcandle.ContractKCandle, error) {
			earliestFirst := []contractkcandle.ContractKCandle{}
			for _, contractKCandle := range contractKCandles {
				if !contractKCandle.OpenTime.Before(query.StartTime()) && !contractKCandle.OpenTime.After(query.EndTime()) {
					earliestFirst = append(earliestFirst, contractKCandle)
				}
			}
			slices.SortFunc(earliestFirst, func(former, latter contractkcandle.ContractKCandle) int {
				return former.OpenTime.Compare(latter.OpenTime)
			})
			return earliestFirst[:min(limit, len(earliestFirst))], nil
		}).Maybe()
	c.contractKCandleSummaryDayRepository.EXPECT().
		ListDaysInRange(mock.Anything, "BTCUSDT", mock.Anything, mock.Anything, mock.Anything).
		Return(nil, nil).Maybe()
	c.contractKCandleSummaryDayRepository.EXPECT().
		SaveSummarized(mock.Anything, mock.Anything).Return(true, nil).Maybe()
}

// holdStatistics stubs the statistic times inside a stretch and the statistics stamped at the times asked for.
func (c contractCalculationUnderTest) holdStatistics(statistics []contractmarketdata.ContractPositionStatistic) {
	c.contractPositionStatisticRepository.EXPECT().
		ListStatisticTimesInRange(mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, query kcandle.KCandleQueryDomain, _ int) ([]time.Time, error) {
			statisticTimes := []time.Time{}
			for _, statistic := range statistics {
				if !statistic.StatisticTime.Before(query.StartTime()) && !statistic.StatisticTime.After(query.EndTime()) {
					statisticTimes = append(statisticTimes, statistic.StatisticTime)
				}
			}
			return statisticTimes, nil
		}).Maybe()
	c.contractPositionStatisticRepository.EXPECT().
		ListAtTimes(mock.Anything, "BTCUSDT", mock.Anything).
		RunAndReturn(func(_ context.Context, _ string, statisticTimes []time.Time) ([]contractmarketdata.ContractPositionStatistic, error) {
			found := []contractmarketdata.ContractPositionStatistic{}
			for _, statistic := range statistics {
				if slices.ContainsFunc(statisticTimes, statistic.StatisticTime.Equal) {
					found = append(found, statistic)
				}
			}
			return found, nil
		}).Maybe()
}

// holdSettlements stubs the range read with the settlements inside the stretch and the lead-in read with the latest one
// before the cut-off.
func (c contractCalculationUnderTest) holdSettlements(settlements []contractmarketdata.ContractFundingRateSettlement) {
	c.contractFundingRateSettlementRepository.EXPECT().
		ListInRange(mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, query kcandle.KCandleQueryDomain, _ int) ([]contractmarketdata.ContractFundingRateSettlement, error) {
			inside := []contractmarketdata.ContractFundingRateSettlement{}
			for _, settlement := range settlements {
				if !settlement.SettlementTime.Before(query.StartTime()) && !settlement.SettlementTime.After(query.EndTime()) {
					inside = append(inside, settlement)
				}
			}
			return inside, nil
		}).Maybe()
	c.contractFundingRateSettlementRepository.EXPECT().
		FindLatestBefore(mock.Anything, "BTCUSDT", mock.Anything).
		RunAndReturn(func(_ context.Context, _ string, cutoffTime time.Time) (contractmarketdata.ContractFundingRateSettlement, bool, error) {
			latest, found := contractmarketdata.ContractFundingRateSettlement{}, false
			for _, settlement := range settlements {
				if settlement.SettlementTime.Before(cutoffTime) && (!found || settlement.SettlementTime.After(latest.SettlementTime)) {
					latest, found = settlement, true
				}
			}
			return latest, found, nil
		}).Maybe()
}

func barOpeningAt(t *testing.T, bars []contractkcandle.ContractKCandleVo, openTime time.Time) contractkcandle.ContractKCandleVo {
	t.Helper()
	for _, bar := range bars {
		if bar.OpenTimeUnixSeconds == openTime.Unix() {
			return bar
		}
	}
	require.Failf(t, "no such bar", "the script saw no bar opening at %s", openTime)

	return contractkcandle.ContractKCandleVo{}
}

func TestContractIndicatorCalculationUseCase_ContractCalculationMergesABucketOfContractCandlesIntoOneBar(t *testing.T) {
	sixtyMinutes := make([]contractkcandle.ContractKCandle, 0, 60)
	for minute := range 60 {
		contractKCandle := aStoredContractCandle(onTheDay(9, minute))
		sixtyMinutes = append(sixtyMinutes, contractKCandle)
	}
	sixtyMinutes[0].Open = decimal.RequireFromString("100")
	sixtyMinutes[59].Close = decimal.RequireFromString("105")
	sixtyMinutes[30].MarkHigh = decimal.RequireFromString("106")
	sixtyMinutes[45].PremiumIndexLow = decimal.NewNullDecimal(decimal.RequireFromString("-0.0009"))
	sixtyMinutes[0].IndexOpen = decimal.NewNullDecimal(decimal.RequireFromString("99"))
	sixtyMinutes[20].IndexHigh = decimal.NewNullDecimal(decimal.RequireFromString("107"))
	sixtyMinutes[40].IndexLow = decimal.NewNullDecimal(decimal.RequireFromString("95"))
	sixtyMinutes[59].IndexClose = decimal.NewNullDecimal(decimal.RequireFromString("104"))

	bars := newContractCalculationUnderTest(t).barsHandedToTheScript(
		t, hourlyRequest(9, 10), sixtyMinutes, nil, nil)

	require.Len(t, bars, 1)
	bar := bars[0]
	assert.Equal(t, 100.0, bar.Open)
	assert.Equal(t, 105.0, bar.Close)
	assert.Equal(t, int64(12000), bar.TradeCount)
	assert.Equal(t, 60.0, bar.Volume)
	assert.Equal(t, 6000.0, bar.QuoteVolume)
	assert.Equal(t, 30.0, bar.TakerBuyBaseVolume)
	assert.Equal(t, 3000.0, bar.TakerBuyQuoteVolume)
	assert.Equal(t, 106.0, bar.Mark.High)
	assert.Equal(t, -0.0009, bar.PremiumIndex.Low)
	assert.Equal(t, contractkcandle.PriceLineVo{Open: 99, High: 107, Low: 95, Close: 104}, bar.Index)
	assert.Equal(t, onTheDay(9, 0).Unix(), bar.OpenTimeUnixSeconds)
	assert.Equal(t, "BTCUSDT", bar.Symbol)
}

func TestContractIndicatorCalculationUseCase_ContractCalculationGivesZeroForLinesAnOldCandleNeverHad(t *testing.T) {
	sixtyMinutes := make([]contractkcandle.ContractKCandle, 0, 60)
	for minute := range 60 {
		sixtyMinutes = append(sixtyMinutes, aStoredContractCandle(onTheDay(9, minute)))
	}
	sixtyMinutes[10].IndexOpen = decimal.NullDecimal{}
	sixtyMinutes[10].IndexHigh = decimal.NullDecimal{}
	sixtyMinutes[10].IndexLow = decimal.NullDecimal{}
	sixtyMinutes[10].IndexClose = decimal.NullDecimal{}
	sixtyMinutes[10].PremiumIndexOpen = decimal.NullDecimal{}
	sixtyMinutes[10].PremiumIndexHigh = decimal.NullDecimal{}
	sixtyMinutes[10].PremiumIndexLow = decimal.NullDecimal{}
	sixtyMinutes[10].PremiumIndexClose = decimal.NullDecimal{}

	bars := newContractCalculationUnderTest(t).barsHandedToTheScript(
		t, hourlyRequest(9, 10), sixtyMinutes, nil, nil)

	require.Len(t, bars, 1)
	assert.Equal(t, contractkcandle.PriceLineVo{}, bars[0].Index)
	assert.Equal(t, contractkcandle.PriceLineVo{}, bars[0].PremiumIndex)
	assert.Equal(t, contractkcandle.PriceLineVo{Open: 100, High: 100, Low: 100, Close: 100}, bars[0].Mark)
}

func TestContractIndicatorCalculationUseCase_ContractCalculationFeedsTheLatestBarsWhenMoreAreStoredThanAskedFor(t *testing.T) {
	bars := newContractCalculationUnderTest(t).barsHandedToTheScript(
		t, hourlyRequest(10, 12), oneCandleAtEachHour(11, 10, 9), nil, nil)

	require.Len(t, bars, 2)
	assert.Equal(t, onTheDay(10, 0).Unix(), bars[0].OpenTimeUnixSeconds)
	assert.Equal(t, onTheDay(11, 0).Unix(), bars[1].OpenTimeUnixSeconds)
}

func TestContractIndicatorCalculationUseCase_ContractCalculationHasNoBarWhereNoContractCandleWasStored(t *testing.T) {
	bars := newContractCalculationUnderTest(t).barsHandedToTheScript(
		t, hourlyRequest(8, 11), oneCandleAtEachHour(8, 10), nil,
		[]contractmarketdata.ContractPositionStatistic{aStatistic(onTheDay(9, 30), "5000")})

	require.Len(t, bars, 2)
	assert.Equal(t, onTheDay(8, 0).Unix(), bars[0].OpenTimeUnixSeconds)
	assert.Equal(t, onTheDay(10, 0).Unix(), bars[1].OpenTimeUnixSeconds)
}

func TestContractIndicatorCalculationUseCase_ContractCalculationCarriesTheFundingRateInForceAtEachClose(t *testing.T) {
	testCases := []struct {
		name                string
		request             IndicatorCalculationRequestDto
		contractKCandles    []contractkcandle.ContractKCandle
		settlements         []contractmarketdata.ContractFundingRateSettlement
		barOpen             time.Time
		expectedFundingRate float64
		expectedSettled     bool
	}{
		{
			name:    "the bar a settlement falls in carries its rate and says it settled",
			request: hourlyRequest(7, 17), contractKCandles: oneCandleAtEachHour(7, 8, 9, 10, 11, 12, 13, 14, 15, 16),
			settlements: []contractmarketdata.ContractFundingRateSettlement{
				aSettlement(onTheDay(8, 0), "0.0001"), aSettlement(onTheDay(16, 0), "0.0005")},
			barOpen: onTheDay(8, 0), expectedFundingRate: 0.0001, expectedSettled: true,
		},
		{
			name:    "a bar between two settlements inherits the earlier rate without settling",
			request: hourlyRequest(7, 17), contractKCandles: oneCandleAtEachHour(7, 8, 9, 10, 11, 12, 13, 14, 15, 16),
			settlements: []contractmarketdata.ContractFundingRateSettlement{
				aSettlement(onTheDay(8, 0), "0.0001"), aSettlement(onTheDay(16, 0), "0.0005")},
			barOpen: onTheDay(15, 0), expectedFundingRate: 0.0001, expectedSettled: false,
		},
		{
			name:    "a settlement a millisecond past the hour is not in the bar before it",
			request: hourlyRequest(7, 9), contractKCandles: oneCandleAtEachHour(7, 8),
			settlements: []contractmarketdata.ContractFundingRateSettlement{
				aSettlement(onTheDay(0, 0), "0.0001"), aSettlement(onTheDay(8, 0).Add(time.Millisecond), "0.0002")},
			barOpen: onTheDay(7, 0), expectedFundingRate: 0.0001, expectedSettled: false,
		},
		{
			name:    "a settlement a millisecond past the hour is in the bar it falls in",
			request: hourlyRequest(7, 9), contractKCandles: oneCandleAtEachHour(7, 8),
			settlements: []contractmarketdata.ContractFundingRateSettlement{
				aSettlement(onTheDay(0, 0), "0.0001"), aSettlement(onTheDay(8, 0).Add(time.Millisecond), "0.0002")},
			barOpen: onTheDay(8, 0), expectedFundingRate: 0.0002, expectedSettled: true,
		},
		{
			name:    "a negative rate is carried as it is",
			request: hourlyRequest(8, 9), contractKCandles: oneCandleAtEachHour(8),
			settlements: []contractmarketdata.ContractFundingRateSettlement{aSettlement(onTheDay(8, 0), "-0.00003")},
			barOpen:     onTheDay(8, 0), expectedFundingRate: -0.00003, expectedSettled: true,
		},
		{
			name:    "a bar before any settlement carries zero and did not settle",
			request: hourlyRequest(8, 9), contractKCandles: oneCandleAtEachHour(8),
			barOpen: onTheDay(8, 0), expectedFundingRate: 0, expectedSettled: false,
		},
		{
			name:    "the last settlement before the window carries into the first bar",
			request: hourlyRequest(10, 11), contractKCandles: oneCandleAtEachHour(10),
			settlements: []contractmarketdata.ContractFundingRateSettlement{aSettlement(onTheDay(8, 0), "0.0001")},
			barOpen:     onTheDay(10, 0), expectedFundingRate: 0.0001, expectedSettled: false,
		},
		{
			name:    "settlements arriving out of order are still read latest-last",
			request: hourlyRequest(8, 9), contractKCandles: oneCandleAtEachHour(8),
			settlements: []contractmarketdata.ContractFundingRateSettlement{
				aSettlement(onTheDay(8, 0), "0.0003"), aSettlement(onTheDay(0, 0), "0.0001")},
			barOpen: onTheDay(8, 0), expectedFundingRate: 0.0003, expectedSettled: true,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			bars := newContractCalculationUnderTest(t).barsHandedToTheScript(
				t, testCase.request, testCase.contractKCandles, testCase.settlements, nil)

			bar := barOpeningAt(t, bars, testCase.barOpen)
			assert.Equal(t, testCase.expectedFundingRate, bar.FundingRate)
			assert.Equal(t, testCase.expectedSettled, bar.FundingSettledInBar)
		})
	}
}

func TestContractIndicatorCalculationUseCase_ContractCalculationTakesTheLastOfSeveralSettlementsInsideOneBar(t *testing.T) {
	dailyRequest := IndicatorCalculationRequestDto{
		Symbol: "BTCUSDT", AggregationInterval: "1d",
		StartTime: time.Date(2026, 8, 28, 0, 0, 0, 0, time.UTC), EndTime: onTheDay(0, 0), Script: "the script",
	}
	theDayBefore := []contractkcandle.ContractKCandle{aStoredContractCandle(time.Date(2026, 8, 28, 12, 0, 0, 0, time.UTC))}

	bars := newContractCalculationUnderTest(t).barsHandedToTheScript(t, dailyRequest, theDayBefore,
		[]contractmarketdata.ContractFundingRateSettlement{
			aSettlement(time.Date(2026, 8, 28, 0, 0, 0, 0, time.UTC), "0.0001"),
			aSettlement(time.Date(2026, 8, 28, 8, 0, 0, 0, time.UTC), "-0.0002"),
			aSettlement(time.Date(2026, 8, 28, 16, 0, 0, 0, time.UTC), "0.0003"),
		}, nil)

	require.Len(t, bars, 1)
	assert.Equal(t, 0.0003, bars[0].FundingRate)
	assert.True(t, bars[0].FundingSettledInBar)
}

func TestContractIndicatorCalculationUseCase_ContractCalculationCarriesTheLatestRecentEnoughPositionStatistic(t *testing.T) {
	everyFiveMinutesFromNine := make([]contractmarketdata.ContractPositionStatistic, 0, 12)
	for minute := 0; minute < 60; minute += 5 {
		everyFiveMinutesFromNine = append(everyFiveMinutesFromNine,
			aStatistic(onTheDay(9, minute), decimal.NewFromInt(int64(1000+minute)).String()))
	}
	oneMinuteRequest := func(startMinute int, endMinute int) IndicatorCalculationRequestDto {
		return IndicatorCalculationRequestDto{
			Symbol: "BTCUSDT", AggregationInterval: "1m",
			StartTime: onTheDay(9, startMinute), EndTime: onTheDay(9, endMinute), Script: "the script",
		}
	}
	oneCandleAtEachMinute := func(minutes ...int) []contractkcandle.ContractKCandle {
		contractKCandles := make([]contractkcandle.ContractKCandle, 0, len(minutes))
		for _, minute := range minutes {
			contractKCandles = append(contractKCandles, aStoredContractCandle(onTheDay(9, minute)))
		}
		return contractKCandles
	}

	testCases := []struct {
		name                 string
		request              IndicatorCalculationRequestDto
		contractKCandles     []contractkcandle.ContractKCandle
		statistics           []contractmarketdata.ContractPositionStatistic
		barOpen              time.Time
		expectedOpenInterest float64
	}{
		{
			name:    "of the twelve inside an hour bar, the latest",
			request: hourlyRequest(9, 10), contractKCandles: oneCandleAtEachHour(9),
			statistics: everyFiveMinutesFromNine, barOpen: onTheDay(9, 0), expectedOpenInterest: 1055,
		},
		{
			name:    "a one-minute bar carries the statistic taken within five minutes of its close",
			request: oneMinuteRequest(0, 5), contractKCandles: oneCandleAtEachMinute(0, 1, 2, 3, 4),
			statistics: []contractmarketdata.ContractPositionStatistic{aStatistic(onTheDay(9, 0), "5000")},
			barOpen:    onTheDay(9, 3), expectedOpenInterest: 5000,
		},
		{
			name:    "a one-minute bar whose latest statistic is older than five minutes carries zero",
			request: oneMinuteRequest(5, 6), contractKCandles: oneCandleAtEachMinute(5),
			statistics: []contractmarketdata.ContractPositionStatistic{aStatistic(onTheDay(9, 0), "5000")},
			barOpen:    onTheDay(9, 5), expectedOpenInterest: 0,
		},
		{
			name:    "an hour bar with no statistic inside it carries zero rather than the one before",
			request: hourlyRequest(9, 10), contractKCandles: oneCandleAtEachHour(9),
			statistics: []contractmarketdata.ContractPositionStatistic{aStatistic(onTheDay(8, 55), "5000")},
			barOpen:    onTheDay(9, 0), expectedOpenInterest: 0,
		},
		{
			name:    "a statistic taken at a bar's close belongs to the next bar, not this one",
			request: hourlyRequest(9, 11), contractKCandles: oneCandleAtEachHour(9, 10),
			statistics: []contractmarketdata.ContractPositionStatistic{
				aStatistic(onTheDay(9, 50), "5000"), aStatistic(onTheDay(10, 0), "6000")},
			barOpen: onTheDay(9, 0), expectedOpenInterest: 5000,
		},
		{
			name:    "the next bar carries the statistic taken at its open",
			request: hourlyRequest(9, 11), contractKCandles: oneCandleAtEachHour(9, 10),
			statistics: []contractmarketdata.ContractPositionStatistic{
				aStatistic(onTheDay(9, 50), "5000"), aStatistic(onTheDay(10, 0), "6000")},
			barOpen: onTheDay(10, 0), expectedOpenInterest: 6000,
		},
		{
			name:    "statistics arriving out of order are still read latest-last",
			request: hourlyRequest(9, 10), contractKCandles: oneCandleAtEachHour(9),
			statistics: []contractmarketdata.ContractPositionStatistic{
				aStatistic(onTheDay(9, 55), "5000"), aStatistic(onTheDay(9, 5), "1000")},
			barOpen: onTheDay(9, 0), expectedOpenInterest: 5000,
		},
		{
			name:    "a stretch with no statistics at all carries zero",
			request: hourlyRequest(9, 10), contractKCandles: oneCandleAtEachHour(9),
			barOpen: onTheDay(9, 0), expectedOpenInterest: 0,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			bars := newContractCalculationUnderTest(t).barsHandedToTheScript(
				t, testCase.request, testCase.contractKCandles, nil, testCase.statistics)

			assert.Equal(t, testCase.expectedOpenInterest, barOpeningAt(t, bars, testCase.barOpen).OpenInterest)
		})
	}
}

func TestContractIndicatorCalculationUseCase_ContractCalculationCarriesEveryFigureOfThePositionStatistic(t *testing.T) {
	statistic := contractmarketdata.ContractPositionStatistic{
		Symbol: "BTCUSDT", StatisticTime: onTheDay(9, 55),
		OpenInterest: decimal.RequireFromString("5000"), OpenInterestValue: decimal.RequireFromString("450000000"),
		AccountLongShare: decimal.RequireFromString("0.47"), AccountShortShare: decimal.RequireFromString("0.53"),
		AccountLongShortRatio:      decimal.RequireFromString("0.89"),
		TopTraderPositionLongShare: decimal.RequireFromString("0.6"), TopTraderPositionShortShare: decimal.RequireFromString("0.4"),
		TopTraderPositionLongShortRatio: decimal.RequireFromString("1.5"),
	}

	bars := newContractCalculationUnderTest(t).barsHandedToTheScript(
		t, hourlyRequest(9, 10), oneCandleAtEachHour(9), nil, []contractmarketdata.ContractPositionStatistic{statistic})

	require.Len(t, bars, 1)
	assert.Equal(t, 5000.0, bars[0].OpenInterest)
	assert.Equal(t, 450000000.0, bars[0].OpenInterestValue)
	assert.Equal(t, 0.47, bars[0].AccountLongShare)
	assert.Equal(t, 0.53, bars[0].AccountShortShare)
	assert.Equal(t, 0.89, bars[0].AccountLongShortRatio)
	assert.Equal(t, 0.6, bars[0].TopTraderPositionLongShare)
	assert.Equal(t, 0.4, bars[0].TopTraderPositionShortShare)
	assert.Equal(t, 1.5, bars[0].TopTraderPositionLongShortRatio)
}

func TestContractIndicatorCalculationUseCase_ContractCalculationReadsFundingAndPositioningOverTheStretchTheBarsCover(t *testing.T) {
	fixture := newContractCalculationUnderTest(t)
	fixture.holdContractCandles(oneCandleAtEachHour(10, 11))
	fixture.contractFundingRateSettlementRepository.EXPECT().
		ListInRange(mock.Anything, mock.Anything, 3).
		RunAndReturn(func(_ context.Context, query kcandle.KCandleQueryDomain, _ int) ([]contractmarketdata.ContractFundingRateSettlement, error) {
			// From the first bar's open to the last bar's close; the rate already in force is read separately.
			assert.Equal(t, onTheDay(10, 0), query.StartTime())
			assert.Equal(t, onTheDay(12, 0), query.EndTime())
			assert.Equal(t, "BTCUSDT", query.Symbol())
			return nil, nil
		}).Once()
	fixture.contractFundingRateSettlementRepository.EXPECT().
		FindLatestBefore(mock.Anything, "BTCUSDT", onTheDay(10, 0)).
		Return(contractmarketdata.ContractFundingRateSettlement{}, false, nil).Once()
	fixture.contractPositionStatisticRepository.EXPECT().
		ListStatisticTimesInRange(mock.Anything, mock.Anything, 26).
		RunAndReturn(func(_ context.Context, query kcandle.KCandleQueryDomain, _ int) ([]time.Time, error) {
			assert.Equal(t, onTheDay(9, 55), query.StartTime())
			assert.Equal(t, onTheDay(12, 0), query.EndTime())
			return []time.Time{onTheDay(9, 55), onTheDay(10, 30), onTheDay(10, 55), onTheDay(11, 55), onTheDay(12, 0)}, nil
		}).Once()
	fixture.contractPositionStatisticRepository.EXPECT().
		ListAtTimes(mock.Anything, "BTCUSDT", []time.Time{onTheDay(10, 55), onTheDay(11, 55)}).
		Return(nil, nil).Once()
	fixture.contractIndicatorScriptProxy.EXPECT().
		Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(map[string]IndicatorValueVo{}, nil).Once()

	_, err := fixture.contractIndicatorCalculationUseCase.Calculate(t.Context(), hourlyRequest(10, 12))

	require.NoError(t, err)
}

func TestContractIndicatorCalculationUseCase_ContractCalculationNeverReadsTheBucketStillRunning(t *testing.T) {
	// At 09:30 the 09:00 hour is unfinished, so the read stops there and the last bar is 08:00.
	fixture := newContractCalculationUnderTest(t)
	fixture.holdContractCandles(append(oneCandleAtEachHour(9, 8, 7), aStoredContractCandle(onTheDay(9, 25))))
	fixture.holdSettlements(nil)
	fixture.holdStatistics(nil)
	fixture.contractIndicatorScriptProxy.EXPECT().
		Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain,
			contractKCandleVos []contractkcandle.ContractKCandleVo, _ strategyscript.StrategyScriptParametersDomain,
		) (map[string]IndicatorValueVo, error) {
			assert.Equal(t, onTheDay(8, 0).Unix(), contractKCandleVos[len(contractKCandleVos)-1].OpenTimeUnixSeconds)
			return map[string]IndicatorValueVo{}, nil
		}).Once()
	requestDto := hourlyRequest(7, 9)
	requestDto.EndTime = onTheDay(9, 30)

	_, err := fixture.contractIndicatorCalculationUseCase.Calculate(t.Context(), requestDto)

	require.NoError(t, err)
}

func TestContractIndicatorCalculationUseCase_ContractCalculationRefusesAStretchTooThinForOneValue(t *testing.T) {
	testCases := []struct {
		name              string
		contractKCandles  []contractkcandle.ContractKCandle
		parameters        []strategyscript.StrategyScriptParameterWriteDto
		expectedAvailable int
		expectedMinimum   int
	}{
		{
			name:             "twelve bars for a look-back of twenty",
			contractKCandles: oneCandleAtEachHour(0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11),
			parameters: []strategyscript.StrategyScriptParameterWriteDto{
				{Name: "期數", Kind: "lookbackCount", DefaultValue: 20}},
			expectedAvailable: 12, expectedMinimum: 20,
		},
		{
			name:              "a symbol with no contract candles stored at all",
			contractKCandles:  nil,
			expectedAvailable: 0, expectedMinimum: 1,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newContractCalculationUnderTest(t)
			fixture.holdContractCandles(testCase.contractKCandles)
			requestDto := hourlyRequest(0, 12)
			requestDto.Parameters = testCase.parameters

			_, err := fixture.contractIndicatorCalculationUseCase.Calculate(t.Context(), requestDto)

			availableCandleCount, minimumCandleCount, isTooThin := CandleCoverageShortfall(err)
			require.True(t, isTooThin)
			assert.Equal(t, testCase.expectedAvailable, availableCandleCount)
			assert.Equal(t, testCase.expectedMinimum, minimumCandleCount)
		})
	}
}

func TestContractIndicatorCalculationUseCase_ContractCalculationAnswersInTheSpotCalculationsShape(t *testing.T) {
	t.Run("a signal comes back as the result itself, with both counts", func(t *testing.T) {
		fixture := newContractCalculationUnderTest(t)
		fixture.holdContractCandles(oneCandleAtEachHour(9, 10))
		fixture.holdSettlements(nil)
		fixture.holdStatistics(nil)
		fixture.contractIndicatorScriptProxy.EXPECT().
			Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(map[string]IndicatorValueVo{position.SignalIndicatorKey: {Signal: position.SignalBuy}}, nil).Once()
		requestDto := hourlyRequest(8, 11)
		requestDto.ResultType = "signal"

		resultDto, err := fixture.contractIndicatorCalculationUseCase.Calculate(t.Context(), requestDto)

		require.NoError(t, err)
		assert.Equal(t, "buy", resultDto.Signal)
		assert.Equal(t, "signal", resultDto.ResultType)
		assert.Equal(t, 3, resultDto.RequiredCandleCount)
		assert.Equal(t, 2, resultDto.UsedCandleCount)
		assert.Equal(t, []time.Time{onTheDay(9, 0), onTheDay(10, 0)}, resultDto.OpenTimes)
		assert.Equal(t, "1h", resultDto.Interval)
		assert.Equal(t, "BTCUSDT", resultDto.Symbol)
	})

	t.Run("an interval left out is one minute", func(t *testing.T) {
		fixture := newContractCalculationUnderTest(t)
		fixture.holdContractCandles([]contractkcandle.ContractKCandle{aStoredContractCandle(onTheDay(9, 5))})
		fixture.holdSettlements(nil)
		fixture.holdStatistics(nil)
		fixture.contractIndicatorScriptProxy.EXPECT().
			Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(map[string]IndicatorValueVo{"ma": {Numbers: []float64{100}}}, nil).Once()
		requestDto := IndicatorCalculationRequestDto{
			Symbol: "BTCUSDT", StartTime: onTheDay(9, 0), EndTime: onTheDay(9, 10), Script: "the script",
		}

		resultDto, err := fixture.contractIndicatorCalculationUseCase.Calculate(t.Context(), requestDto)

		require.NoError(t, err)
		assert.Equal(t, "1m", resultDto.Interval)
		assert.Equal(t, []float64{100}, resultDto.Values["ma"].Numbers)
	})
}

func TestContractIndicatorCalculationUseCase_ContractCalculationPassesOnWhatWentWrong(t *testing.T) {
	storageDown := errors.New("storage will not answer")

	t.Run("a request that breaks a rule is refused before anything is read", func(t *testing.T) {
		fixture := newContractCalculationUnderTest(t)
		requestDto := hourlyRequest(8, 11)
		requestDto.AggregationInterval = "2h"

		_, err := fixture.contractIndicatorCalculationUseCase.Calculate(t.Context(), requestDto)

		require.ErrorIs(t, err, ErrIndicatorCalculationValidation)
	})

	t.Run("candles that cannot be read", func(t *testing.T) {
		fixture := newContractCalculationUnderTest(t)
		fixture.contractKCandleRepository.EXPECT().
			ListInRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, storageDown).Once()

		_, err := fixture.contractIndicatorCalculationUseCase.Calculate(t.Context(), hourlyRequest(8, 11))

		require.ErrorIs(t, err, storageDown)
	})

	t.Run("an earlier candle that cannot be looked for", func(t *testing.T) {
		fixture := newContractCalculationUnderTest(t)
		fixture.contractKCandleRepository.EXPECT().
			ListInRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Once()
		fixture.contractKCandleRepository.EXPECT().
			ListLatestBefore(mock.Anything, "BTCUSDT", onTheDay(8, 0), 1).Return(nil, storageDown).Once()

		_, err := fixture.contractIndicatorCalculationUseCase.Calculate(t.Context(), hourlyRequest(8, 11))

		require.ErrorIs(t, err, storageDown)
	})

	t.Run("settlements that cannot be read", func(t *testing.T) {
		fixture := newContractCalculationUnderTest(t)
		fixture.holdContractCandles(oneCandleAtEachHour(9))
		fixture.contractFundingRateSettlementRepository.EXPECT().
			ListInRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, storageDown).Once()
		fixture.holdSettlements(nil)
		fixture.holdStatistics(nil)

		_, err := fixture.contractIndicatorCalculationUseCase.Calculate(t.Context(), hourlyRequest(8, 11))

		require.ErrorIs(t, err, storageDown)
	})

	t.Run("the settlement in force before the stretch that cannot be read", func(t *testing.T) {
		fixture := newContractCalculationUnderTest(t)
		fixture.holdContractCandles(oneCandleAtEachHour(9))
		fixture.contractFundingRateSettlementRepository.EXPECT().
			ListInRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Once()
		fixture.contractFundingRateSettlementRepository.EXPECT().
			FindLatestBefore(mock.Anything, mock.Anything, mock.Anything).
			Return(contractmarketdata.ContractFundingRateSettlement{}, false, storageDown).Once()
		fixture.holdStatistics(nil)

		_, err := fixture.contractIndicatorCalculationUseCase.Calculate(t.Context(), hourlyRequest(8, 11))

		require.ErrorIs(t, err, storageDown)
	})

	t.Run("statistics that cannot be read", func(t *testing.T) {
		fixture := newContractCalculationUnderTest(t)
		fixture.holdContractCandles(oneCandleAtEachHour(9))
		fixture.holdSettlements(nil)
		fixture.contractPositionStatisticRepository.EXPECT().
			ListStatisticTimesInRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, storageDown).Once()

		_, err := fixture.contractIndicatorCalculationUseCase.Calculate(t.Context(), hourlyRequest(8, 11))

		require.ErrorIs(t, err, storageDown)
	})

	t.Run("the statistics picked for the bars that cannot be read", func(t *testing.T) {
		fixture := newContractCalculationUnderTest(t)
		fixture.holdContractCandles(oneCandleAtEachHour(9))
		fixture.holdSettlements(nil)
		fixture.contractPositionStatisticRepository.EXPECT().
			ListStatisticTimesInRange(mock.Anything, mock.Anything, mock.Anything).Return([]time.Time{onTheDay(9, 55)}, nil).Once()
		fixture.contractPositionStatisticRepository.EXPECT().
			ListAtTimes(mock.Anything, mock.Anything, mock.Anything).Return(nil, storageDown).Once()

		_, err := fixture.contractIndicatorCalculationUseCase.Calculate(t.Context(), hourlyRequest(8, 11))

		require.ErrorIs(t, err, storageDown)
	})

	t.Run("a script that fails", func(t *testing.T) {
		fixture := newContractCalculationUnderTest(t)
		fixture.holdContractCandles(oneCandleAtEachHour(9))
		fixture.holdSettlements(nil)
		fixture.holdStatistics(nil)
		fixture.contractIndicatorScriptProxy.EXPECT().
			Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(nil, strategyscript.ErrIndicatorScriptFailed).Once()

		_, err := fixture.contractIndicatorCalculationUseCase.Calculate(t.Context(), hourlyRequest(8, 11))

		require.ErrorIs(t, err, strategyscript.ErrIndicatorScriptFailed)
	})
}

func TestContractIndicatorCalculationUseCase_ContractCalculationCarriesTheRateInForceHoweverLongAgoItWasSettled(t *testing.T) {
	// Settlement fetching stopped for two days; the last stored one is still the rate in force until the next arrives.
	twoDaysEarlier := onTheDay(8, 0).Add(-48 * time.Hour)

	bars := newContractCalculationUnderTest(t).barsHandedToTheScript(
		t, hourlyRequest(10, 12), oneCandleAtEachHour(10, 11),
		[]contractmarketdata.ContractFundingRateSettlement{aSettlement(twoDaysEarlier, "0.0004")}, nil)

	require.Len(t, bars, 2)
	for _, bar := range bars {
		assert.Equal(t, 0.0004, bar.FundingRate)
		assert.False(t, bar.FundingSettledInBar)
	}
}

func TestContractIndicatorCalculationUseCase_ContractCalculationCarriesTheEarlierRateOnEveryBarBetweenTwoSettlements(t *testing.T) {
	bars := newContractCalculationUnderTest(t).barsHandedToTheScript(
		t, hourlyRequest(8, 17), oneCandleAtEachHour(8, 9, 10, 11, 12, 13, 14, 15, 16),
		[]contractmarketdata.ContractFundingRateSettlement{
			aSettlement(onTheDay(8, 0), "0.0001"), aSettlement(onTheDay(16, 0), "0.0005")}, nil)

	for hour := 9; hour <= 15; hour++ {
		bar := barOpeningAt(t, bars, onTheDay(hour, 0))
		assert.Equal(t, 0.0001, bar.FundingRate, "the %02d:00 bar", hour)
		assert.False(t, bar.FundingSettledInBar, "the %02d:00 bar", hour)
	}
}

func TestContractIndicatorCalculationUseCase_ContractCalculationLeavesASettlementAtTheCloseToTheNextBar(t *testing.T) {
	bars := newContractCalculationUnderTest(t).barsHandedToTheScript(
		t, hourlyRequest(7, 9), oneCandleAtEachHour(7, 8),
		[]contractmarketdata.ContractFundingRateSettlement{
			aSettlement(onTheDay(0, 0), "0.0001"), aSettlement(onTheDay(8, 0), "0.0002")}, nil)

	sevenOClock := barOpeningAt(t, bars, onTheDay(7, 0))
	assert.Equal(t, 0.0001, sevenOClock.FundingRate)
	assert.False(t, sevenOClock.FundingSettledInBar)
	eightOClock := barOpeningAt(t, bars, onTheDay(8, 0))
	assert.Equal(t, 0.0002, eightOClock.FundingRate)
	assert.True(t, eightOClock.FundingSettledInBar)
}

// everyStatisticFigure has all eight figures non-zero, so a bar carrying zeros was handed none of them.
func everyStatisticFigure(statisticTime time.Time) contractmarketdata.ContractPositionStatistic {
	return contractmarketdata.ContractPositionStatistic{
		Symbol: "BTCUSDT", StatisticTime: statisticTime,
		OpenInterest: decimal.RequireFromString("5000"), OpenInterestValue: decimal.RequireFromString("450000000"),
		AccountLongShare: decimal.RequireFromString("0.47"), AccountShortShare: decimal.RequireFromString("0.53"),
		AccountLongShortRatio:      decimal.RequireFromString("0.89"),
		TopTraderPositionLongShare: decimal.RequireFromString("0.6"), TopTraderPositionShortShare: decimal.RequireFromString("0.4"),
		TopTraderPositionLongShortRatio: decimal.RequireFromString("1.5"),
	}
}

func assertCarriesNoPositionStatistic(t *testing.T, bar contractkcandle.ContractKCandleVo) {
	t.Helper()
	assert.Zero(t, bar.OpenInterest)
	assert.Zero(t, bar.OpenInterestValue)
	assert.Zero(t, bar.AccountLongShare)
	assert.Zero(t, bar.AccountShortShare)
	assert.Zero(t, bar.AccountLongShortRatio)
	assert.Zero(t, bar.TopTraderPositionLongShare)
	assert.Zero(t, bar.TopTraderPositionShortShare)
	assert.Zero(t, bar.TopTraderPositionLongShortRatio)
}

func TestContractIndicatorCalculationUseCase_ContractCalculationCarriesAllZerosForAStatisticThatIsNotRecentEnough(t *testing.T) {
	t.Run("a one-minute bar whose latest statistic is older than five minutes", func(t *testing.T) {
		requestDto := IndicatorCalculationRequestDto{
			Symbol: "BTCUSDT", AggregationInterval: "1m",
			StartTime: onTheDay(9, 5), EndTime: onTheDay(9, 6), Script: "the script",
		}

		bars := newContractCalculationUnderTest(t).barsHandedToTheScript(
			t, requestDto, []contractkcandle.ContractKCandle{aStoredContractCandle(onTheDay(9, 5))},
			nil, []contractmarketdata.ContractPositionStatistic{everyStatisticFigure(onTheDay(9, 0))})

		assertCarriesNoPositionStatistic(t, barOpeningAt(t, bars, onTheDay(9, 5)))
	})

	t.Run("an hour bar whose latest statistic is from before it", func(t *testing.T) {
		bars := newContractCalculationUnderTest(t).barsHandedToTheScript(
			t, hourlyRequest(9, 10), oneCandleAtEachHour(9),
			nil, []contractmarketdata.ContractPositionStatistic{everyStatisticFigure(onTheDay(8, 55))})

		assertCarriesNoPositionStatistic(t, barOpeningAt(t, bars, onTheDay(9, 0)))
	})
}

func TestContractIndicatorCalculationUseCase_ContractCalculationAnswersAStretchBeforeStatisticsWereRecordedWithFundingAndPricesIntact(t *testing.T) {
	bars := newContractCalculationUnderTest(t).barsHandedToTheScript(
		t, hourlyRequest(9, 10), oneCandleAtEachHour(9),
		[]contractmarketdata.ContractFundingRateSettlement{aSettlement(onTheDay(8, 0), "0.0001")}, nil)

	require.Len(t, bars, 1)
	assertCarriesNoPositionStatistic(t, bars[0])
	assert.Equal(t, 0.0001, bars[0].FundingRate)
	assert.Equal(t, 100.0, bars[0].Close)
	assert.Equal(t, 1.0, bars[0].Volume)
}

func TestContractIndicatorCalculationUseCase_ContractCalculationMergesPricesAndVolumesAsUsualBesideAnOldCandle(t *testing.T) {
	sixtyMinutes := make([]contractkcandle.ContractKCandle, 0, 60)
	for minute := range 60 {
		sixtyMinutes = append(sixtyMinutes, aStoredContractCandle(onTheDay(9, minute)))
	}
	sixtyMinutes[0].Open = decimal.RequireFromString("98")
	sixtyMinutes[59].Close = decimal.RequireFromString("103")
	sixtyMinutes[10].IndexOpen = decimal.NullDecimal{}
	sixtyMinutes[10].PremiumIndexClose = decimal.NullDecimal{}

	bars := newContractCalculationUnderTest(t).barsHandedToTheScript(
		t, hourlyRequest(9, 10), sixtyMinutes, nil, nil)

	require.Len(t, bars, 1)
	assert.Equal(t, 98.0, bars[0].Open)
	assert.Equal(t, 103.0, bars[0].Close)
	assert.Equal(t, 60.0, bars[0].Volume)
	assert.Equal(t, 6000.0, bars[0].QuoteVolume)
	assert.Equal(t, int64(12000), bars[0].TradeCount)
	assert.Equal(t, contractkcandle.PriceLineVo{}, bars[0].Index)
	assert.Equal(t, contractkcandle.PriceLineVo{}, bars[0].PremiumIndex)
}

func TestContractIndicatorCalculationUseCase_ContractCalculationReachesPastAHaltUntilEnoughDaysAreFound(t *testing.T) {
	dailyRequest := IndicatorCalculationRequestDto{
		Symbol: "BTCUSDT", AggregationInterval: "1d",
		StartTime: time.Date(2026, 8, 26, 0, 0, 0, 0, time.UTC), EndTime: onTheDay(0, 0), Script: "the script",
	}
	held := []contractkcandle.ContractKCandle{
		aStoredContractCandle(time.Date(2026, 8, 29, 1, 0, 0, 0, time.UTC)),
		aStoredContractCandle(time.Date(2026, 8, 28, 1, 0, 0, 0, time.UTC)),
		aStoredContractCandle(time.Date(2026, 8, 5, 1, 0, 0, 0, time.UTC)),
		aStoredContractCandle(time.Date(2026, 8, 4, 1, 0, 0, 0, time.UTC)),
		aStoredContractCandle(time.Date(2026, 8, 3, 1, 0, 0, 0, time.UTC)),
	}

	bars := newContractCalculationUnderTest(t).barsHandedToTheScript(t, dailyRequest, held, nil, nil)

	require.Len(t, bars, 3)
	assert.Equal(t, time.Date(2026, 8, 4, 0, 0, 0, 0, time.UTC).Unix(), bars[0].OpenTimeUnixSeconds)
	assert.Equal(t, time.Date(2026, 8, 5, 0, 0, 0, 0, time.UTC).Unix(), bars[1].OpenTimeUnixSeconds)
	assert.Equal(t, time.Date(2026, 8, 28, 0, 0, 0, 0, time.UTC).Unix(), bars[2].OpenTimeUnixSeconds)
}

func TestContractIndicatorCalculationUseCase_ContractCalculationTakesFinishedDaysFromTheirSummaries(t *testing.T) {
	fixture := newContractCalculationUnderTest(t)
	theDay := time.Date(2026, 8, 28, 0, 0, 0, 0, time.UTC)
	minutes := []contractkcandle.ContractKCandle{aStoredContractCandle(theDay.Add(time.Hour)), aStoredContractCandle(theDay.Add(2 * time.Hour))}
	minutes[1].Close = decimal.RequireFromString("120")
	fixture.contractKCandleSummaryDayRepository.EXPECT().
		ListDaysInRange(mock.Anything, "BTCUSDT", market.AggregationIntervalOneDay, theDay, theDay.Add(24*time.Hour)).
		RunAndReturn(func(context.Context, string, market.AggregationIntervalVo, time.Time, time.Time) ([]contractkcandle.ContractKCandleSummaryDay, error) {
			summaryDay := contractkcandle.NewContractKCandleSummaryDayDomain("BTCUSDT", theDay, 1, minutes).ToEntity()
			dailySummaries := []contractkcandle.ContractKCandleSummary{}
			for _, summary := range summaryDay.Summaries {
				if summary.Interval == string(market.AggregationIntervalOneDay) {
					dailySummaries = append(dailySummaries, summary)
				}
			}
			summaryDay.Summaries = dailySummaries
			return []contractkcandle.ContractKCandleSummaryDay{summaryDay}, nil
		}).Once()
	fixture.holdSettlements(nil)
	fixture.holdStatistics(nil)
	handedBars := []contractkcandle.ContractKCandleVo{}
	fixture.contractIndicatorScriptProxy.EXPECT().
		Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain,
			contractKCandleVos []contractkcandle.ContractKCandleVo, _ strategyscript.StrategyScriptParametersDomain,
		) (map[string]IndicatorValueVo, error) {
			handedBars = contractKCandleVos
			return map[string]IndicatorValueVo{}, nil
		}).Once()

	_, err := fixture.contractIndicatorCalculationUseCase.Calculate(t.Context(), IndicatorCalculationRequestDto{
		Symbol: "BTCUSDT", AggregationInterval: "1d", StartTime: theDay, EndTime: onTheDay(0, 0), Script: "the script",
	})

	require.NoError(t, err)
	require.Len(t, handedBars, 1)
	assert.Equal(t, theDay.Unix(), handedBars[0].OpenTimeUnixSeconds)
	assert.Equal(t, 120.0, handedBars[0].Close)
	assert.Equal(t, int64(400), handedBars[0].TradeCount)
}

// The strategy scripts the contract calculation may run, one per kind under test.
const (
	ownSpotStrategyScriptID              = uint(20)
	ownContractStrategyScriptID          = uint(21)
	strangersUnpublishedContractScriptID = uint(22)
	unrecognisedKindStrategyScriptID     = uint(23)
)

type contractIndicatorUnderTest struct {
	indicatorCalculationUseCase  *IndicatorCalculationUseCase
	kCandleRepository            *kcandle.MockKCandleRepository
	indicatorScriptProxy         *MockIndicatorScriptProxy
	contractKCandleRepository    *contractkcandle.MockContractKCandleRepository
	contractIndicatorScriptProxy *MockContractIndicatorScriptProxy
}

// newContractIndicatorUnderTest mocks only storage, the clock and the two script runners.
func newContractIndicatorUnderTest(t *testing.T) contractIndicatorUnderTest {
	now := func() time.Time { return indicatorNow }
	marketCatalog := market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}})

	strategyScriptRepository := strategyscript.NewMockStrategyScriptRepository(t)
	for _, strategyScript := range []strategyscript.StrategyScript{
		{ID: ownSpotStrategyScriptID, OwnerID: indicatorViewerID, Script: "the spot script", MarketDataKind: "kCandle"},
		{ID: ownContractStrategyScriptID, OwnerID: indicatorViewerID, Script: "the contract script",
			ResultType: "signal", MarketDataKind: "contractKCandle"},
		{ID: strangersUnpublishedContractScriptID, OwnerID: indicatorViewerID + 1, Script: "somebody else's",
			MarketDataKind: "contractKCandle"},
		{ID: unrecognisedKindStrategyScriptID, OwnerID: indicatorViewerID, Script: "a stored oddity",
			MarketDataKind: "選擇權"},
	} {
		strategyScriptRepository.EXPECT().FindByID(mock.Anything, strategyScript.ID).Return(strategyScript, nil).Maybe()
	}
	publishedStrategyScriptRepository := strategyscript.NewMockPublishedStrategyScriptRepository(t)
	publishedStrategyScriptRepository.EXPECT().FindByStrategyScript(mock.Anything, mock.Anything).
		Return(strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished).Maybe()

	kCandleRepository := kcandle.NewMockKCandleRepository(t)
	tradingSymbolReader := NewMockTradingSymbolReader(t)
	tradingSymbolReader.EXPECT().FindBySymbol(mock.Anything, mock.Anything).
		Return(tradingsymbol.TradingSymbol{Market: string(market.MarketCrypto)}, true, nil).Maybe()
	indicatorScriptProxy := NewMockIndicatorScriptProxy(t)

	contractKCandleRepository := contractkcandle.NewMockContractKCandleRepository(t)
	contractFundingRateSettlementRepository := contractmarketdata.NewMockContractFundingRateSettlementRepository(t)
	contractFundingRateSettlementRepository.EXPECT().ListInRange(mock.Anything, mock.Anything, mock.Anything).
		Return(nil, nil).Maybe()
	contractFundingRateSettlementRepository.EXPECT().FindLatestBefore(mock.Anything, mock.Anything, mock.Anything).
		Return(contractmarketdata.ContractFundingRateSettlement{}, false, nil).Maybe()
	contractPositionStatisticRepository := contractmarketdata.NewMockContractPositionStatisticRepository(t)
	contractPositionStatisticRepository.EXPECT().ListStatisticTimesInRange(mock.Anything, mock.Anything, mock.Anything).
		Return(nil, nil).Maybe()
	contractPositionStatisticRepository.EXPECT().ListAtTimes(mock.Anything, mock.Anything, mock.Anything).
		Return(nil, nil).Maybe()
	contractIndicatorScriptProxy := NewMockContractIndicatorScriptProxy(t)

	return contractIndicatorUnderTest{
		indicatorCalculationUseCase: NewIndicatorCalculationUseCase(
			strategyscript.NewStrategyScriptAccessUseCase(strategyScriptRepository, publishedStrategyScriptRepository),
			NewSpotIndicatorCalculationUseCase(
				kCandleRepository, kcandle.NewMockKCandleSummaryDayRepository(t), tradingSymbolReader, indicatorScriptProxy, now, marketCatalog,
				queryMaxResults, nil),
			NewContractIndicatorCalculationUseCase(
				contractKCandleRepository, contractkcandle.NewMockContractKCandleSummaryDayRepository(t), contractFundingRateSettlementRepository, contractPositionStatisticRepository,
				contractIndicatorScriptProxy, contractorderflowtest.NoOrderFlow(t), now, marketCatalog, queryMaxResults, nil)),
		kCandleRepository:            kCandleRepository,
		indicatorScriptProxy:         indicatorScriptProxy,
		contractKCandleRepository:    contractKCandleRepository,
		contractIndicatorScriptProxy: contractIndicatorScriptProxy,
	}
}

func TestIndicatorCalculationUseCase_ContractIndicatorCalculationRunsANamedContractScriptOverContractBars(t *testing.T) {
	fixture := newContractIndicatorUnderTest(t)
	fixture.contractKCandleRepository.EXPECT().
		ListLatestBefore(mock.Anything, "BTCUSDT", indicatorCutoff, mock.Anything).
		Return(contractkcandletest.StoredAt(at(9, 14), at(9, 13)), nil).Once()
	fixture.contractIndicatorScriptProxy.EXPECT().
		Execute(mock.Anything, "the contract script", mock.Anything, mock.MatchedBy(func(items []contractkcandle.ContractKCandleVo) bool { return len(items) == 2 }), mock.Anything).
		Return(map[string]IndicatorValueVo{position.SignalIndicatorKey: {Signal: position.SignalSell}}, nil).Once()

	resultDto, err := fixture.indicatorCalculationUseCase.CalculateContract(
		t.Context(), indicatorViewerID, namingStrategyScript(ownContractStrategyScriptID), indicatorRequest(2))

	require.NoError(t, err)
	assert.Equal(t, "sell", resultDto.Signal)
	assert.Equal(t, 2, resultDto.RequiredCandleCount)
	assert.Equal(t, 2, resultDto.UsedCandleCount)
}

func TestIndicatorCalculationUseCase_ContractIndicatorCalculationRunsTheCallersOwnAlgorithmAsAContractScript(t *testing.T) {
	fixture := newContractIndicatorUnderTest(t)
	fixture.contractKCandleRepository.EXPECT().
		ListLatestBefore(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(contractkcandletest.StoredAt(at(9, 14)), nil).Once()
	fixture.contractIndicatorScriptProxy.EXPECT().
		Execute(mock.Anything, "my own contract script", mock.Anything, mock.Anything, mock.Anything).
		Return(map[string]IndicatorValueVo{"funding": {Numbers: []float64{0.0001}}}, nil).Once()

	resultDto, err := fixture.indicatorCalculationUseCase.CalculateContract(
		t.Context(), indicatorViewerID, carrying("my own contract script"), indicatorRequest(1))

	require.NoError(t, err)
	assert.Equal(t, []float64{0.0001}, resultDto.Values["funding"].Numbers)
}

func TestIndicatorCalculationUseCase_RefusesAScriptNamedForTheOtherKindOfMarket(t *testing.T) {
	// Nothing is stubbed on storage or either script runner: a refusal that still
	// read the market or ran the script would fail here.
	t.Run("a spot script named for a contract calculation", func(t *testing.T) {
		fixture := newContractIndicatorUnderTest(t)

		_, err := fixture.indicatorCalculationUseCase.CalculateContract(
			t.Context(), indicatorViewerID, namingStrategyScript(ownSpotStrategyScriptID), indicatorRequest(2))

		require.ErrorIs(t, err, strategyscript.ErrStrategyScriptMarketDataKindMismatch)
		assert.Contains(t, err.Error(), "這支策略腳本吃的是 K 線")
	})

	t.Run("a contract script named for a spot calculation", func(t *testing.T) {
		fixture := newContractIndicatorUnderTest(t)

		_, err := fixture.indicatorCalculationUseCase.Calculate(
			t.Context(), indicatorViewerID, namingStrategyScript(ownContractStrategyScriptID), indicatorRequest(2))

		require.ErrorIs(t, err, strategyscript.ErrStrategyScriptMarketDataKindMismatch)
		assert.Contains(t, err.Error(), "這支策略腳本吃的是合約行情")
	})
}

func TestIndicatorCalculationUseCase_StillRunsASpotScriptOverSpotCandles(t *testing.T) {
	fixture := newContractIndicatorUnderTest(t)
	fixture.kCandleRepository.EXPECT().
		ListLatestBefore(mock.Anything, "BTCUSDT", indicatorCutoff, mock.Anything).
		Return([]kcandle.KCandle{kCandleAt(at(9, 14), "100")}, nil).Once()
	fixture.indicatorScriptProxy.EXPECT().
		Execute(mock.Anything, "the spot script", mock.Anything, mock.Anything, mock.Anything).
		Return(map[string]IndicatorValueVo{"ma": {Numbers: []float64{100}}}, nil).Once()

	resultDto, err := fixture.indicatorCalculationUseCase.Calculate(
		t.Context(), indicatorViewerID, namingStrategyScript(ownSpotStrategyScriptID), indicatorRequest(1))

	require.NoError(t, err)
	assert.Equal(t, []float64{100}, resultDto.Values["ma"].Numbers)
}

func TestIndicatorCalculationUseCase_ContractIndicatorCalculationAnswersAStrangersUnpublishedScriptAsNotThere(t *testing.T) {
	fixture := newContractIndicatorUnderTest(t)

	_, err := fixture.indicatorCalculationUseCase.CalculateContract(
		t.Context(), indicatorViewerID, namingStrategyScript(strangersUnpublishedContractScriptID),
		IndicatorCalculationRequestDto{Symbol: "BTCUSDT", StartTime: indicatorNow.Add(-time.Minute)})

	require.ErrorIs(t, err, strategyscript.ErrStrategyScriptNotFound)
	assert.NotErrorIs(t, err, strategyscript.ErrStrategyScriptMarketDataKindMismatch)
}

func TestIndicatorCalculationUseCase_ContractIndicatorCalculationRefusesToGuessAStoredKindOfMarketItDoesNotKnow(t *testing.T) {
	fixture := newContractIndicatorUnderTest(t)

	_, err := fixture.indicatorCalculationUseCase.CalculateContract(
		t.Context(), indicatorViewerID, namingStrategyScript(unrecognisedKindStrategyScriptID), indicatorRequest(1))

	require.Error(t, err)
	assert.Contains(t, err.Error(), "行情種類只能是")
}

// orderFlowToday is just past 09:15 on 2026-10-14, after the 09:14 minute's trades have settled on the live venue; the
// day before has ended, and its archive may or may not be out.
var orderFlowToday = time.Date(2026, 10, 14, 9, 15, 5, 0, time.UTC)

func orderFlowDay(month time.Month, day int) time.Time {
	return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC)
}

type orderFlowUnderTest struct {
	indicatorCalculationUseCase  *IndicatorCalculationUseCase
	contractKCandleRepository    *contractkcandle.MockContractKCandleRepository
	summaryDayRepository         *contractkcandle.MockContractKCandleSummaryDayRepository
	contractIndicatorScriptProxy *MockContractIndicatorScriptProxy
	tradeHistoryProxy            *contractorderflow.MockContractTradeHistoryProxy
	now                          *time.Time
	lock                         *sync.Mutex
	// footprintsSeen holds the footprints of every bar handed to the script, one list per run.
	footprintsSeen *[][]contractkcandle.OrderFlowFootprintVo
}

// newOrderFlowUnderTest wires the real contract calculation and order flow services; only storage, the clock, the
// script runner and the trade history are mocked.
func newOrderFlowUnderTest(t *testing.T, memoryBudgetBytes int64) orderFlowUnderTest {
	now := orderFlowToday
	fixture := orderFlowUnderTest{
		contractKCandleRepository:    contractkcandle.NewMockContractKCandleRepository(t),
		summaryDayRepository:         contractkcandle.NewMockContractKCandleSummaryDayRepository(t),
		contractIndicatorScriptProxy: NewMockContractIndicatorScriptProxy(t),
		tradeHistoryProxy:            contractorderflow.NewMockContractTradeHistoryProxy(t),
		now:                          &now,
		lock:                         &sync.Mutex{},
		footprintsSeen:               &[][]contractkcandle.OrderFlowFootprintVo{},
	}
	readsTime := func() time.Time {
		fixture.lock.Lock()
		defer fixture.lock.Unlock()

		return *fixture.now
	}

	settlementRepository := contractmarketdata.NewMockContractFundingRateSettlementRepository(t)
	settlementRepository.EXPECT().ListInRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Maybe()
	settlementRepository.EXPECT().FindLatestBefore(mock.Anything, mock.Anything, mock.Anything).
		Return(contractmarketdata.ContractFundingRateSettlement{}, false, nil).Maybe()
	statisticRepository := contractmarketdata.NewMockContractPositionStatisticRepository(t)
	statisticRepository.EXPECT().ListStatisticTimesInRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Maybe()
	statisticRepository.EXPECT().ListAtTimes(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Maybe()
	fixture.contractIndicatorScriptProxy.EXPECT().
		Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain, bars []contractkcandle.ContractKCandleVo,
			_ strategyscript.StrategyScriptParametersDomain) (map[string]IndicatorValueVo, error) {
			footprints := make([]contractkcandle.OrderFlowFootprintVo, 0, len(bars))
			for _, bar := range bars {
				footprints = append(footprints, bar.Footprint)
			}
			fixture.lock.Lock()
			defer fixture.lock.Unlock()
			*fixture.footprintsSeen = append(*fixture.footprintsSeen, footprints)

			return map[string]IndicatorValueVo{"seen": {Numbers: []float64{1}}}, nil
		}).Maybe()

	marketCatalog := market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}})
	fixture.indicatorCalculationUseCase = NewIndicatorCalculationUseCase(
		strategyscript.NewStrategyScriptAccessUseCase(strategyscript.NewMockStrategyScriptRepository(t),
			strategyscript.NewMockPublishedStrategyScriptRepository(t)),
		nil,
		NewContractIndicatorCalculationUseCase(
			fixture.contractKCandleRepository, fixture.summaryDayRepository, settlementRepository, statisticRepository,
			fixture.contractIndicatorScriptProxy,
			contractorderflow.NewContractOrderFlowUseCase(fixture.tradeHistoryProxy, readsTime,
				contractorderflow.NewContractOrderFlowMemory(memoryBudgetBytes)),
			readsTime, marketCatalog, 100_000, nil))

	return fixture
}

func (o orderFlowUnderTest) setNow(moment time.Time) {
	o.lock.Lock()
	defer o.lock.Unlock()
	*o.now = moment
}

// storesContractCandles answers every read from the stored contract K candles at those moments.
func (o orderFlowUnderTest) storesContractCandles(openTimes ...time.Time) {
	contractkcandletest.HoldingCandles(o.contractKCandleRepository, o.summaryDayRepository, "BTCUSDT",
		contractkcandletest.StoredAt(openTimes...))
}

func (o orderFlowUnderTest) lastFootprints() []contractkcandle.OrderFlowFootprintVo {
	o.lock.Lock()
	defer o.lock.Unlock()

	return (*o.footprintsSeen)[len(*o.footprintsSeen)-1]
}

// carryingOrderFlow is an unsaved contract algorithm declaring an order flow price step.
func carryingOrderFlow(priceStep float64) strategyscript.RunSubjectDto {
	return strategyscript.RunSubjectDto{Script: "order flow script", Parameters: []strategyscript.StrategyScriptParameterWriteDto{
		{Name: "寬", Kind: "orderFlowPriceStep", DefaultValue: priceStep},
	}}
}

func orderFlowRequest(interval string, start time.Time, end time.Time) IndicatorCalculationRequestDto {
	return IndicatorCalculationRequestDto{Symbol: "BTCUSDT", AggregationInterval: interval, StartTime: start, EndTime: end}
}

type tradeVisit = func(contractorderflow.ContractAggregatedTradeVo)

func buyerTrade(at time.Time, price int64) contractorderflow.ContractAggregatedTradeVo {
	return contractorderflow.ContractAggregatedTradeVo{Price: decimal.NewFromInt(price), Quantity: 1, TradeCount: 1, TradeTime: at, BuyerIsTaker: true}
}

func archiveHolding(trades ...contractorderflow.ContractAggregatedTradeVo) func(context.Context, string, time.Time, tradeVisit) (bool, error) {
	return func(_ context.Context, _ string, _ time.Time, visit tradeVisit) (bool, error) {
		for _, trade := range trades {
			visit(trade)
		}

		return true, nil
	}
}

func liveHolding(trades ...contractorderflow.ContractAggregatedTradeVo) func(context.Context, string, time.Time, time.Time, tradeVisit) error {
	return func(_ context.Context, _ string, _ time.Time, _ time.Time, visit tradeVisit) error {
		for _, trade := range trades {
			visit(trade)
		}

		return nil
	}
}

func TestIndicatorCalculationUseCase_TodaysBarsCarryFootprintsAtThisRunsPriceStep(t *testing.T) {
	fixture := newOrderFlowUnderTest(t, 1<<20)
	fixture.storesContractCandles(at14(9, 13), at14(9, 14))
	fixture.tradeHistoryProxy.EXPECT().
		VisitTradesBetween(mock.Anything, "BTCUSDT", orderFlowDay(10, 14), at14(9, 15), mock.Anything).
		RunAndReturn(liveHolding(buyerTrade(at14(9, 13).Add(10*time.Second), 84160))).Once()
	requestDto := orderFlowRequest("1m", at14(9, 13), orderFlowToday)
	requestDto.ParameterValues = []strategyscript.StrategyScriptParameterValueDto{{Name: "寬", Value: 25}}

	_, err := fixture.indicatorCalculationUseCase.CalculateContract(
		t.Context(), indicatorViewerID, carryingOrderFlow(10), requestDto)

	require.NoError(t, err)
	assert.Equal(t, []contractkcandle.OrderFlowFootprintVo{
		{PriceStep: 25, Levels: []contractkcandle.OrderFlowPriceLevelVo{{Price: 84150, BuyVolume: 1, TradeCount: 1}}, Delta: 1, PointOfControl: 84150},
		{PriceStep: 25, Levels: []contractkcandle.OrderFlowPriceLevelVo{}},
	}, fixture.lastFootprints())
}

func TestIndicatorCalculationUseCase_AScriptWithoutAnOrderFlowPriceStepAsksForNoTrades(t *testing.T) {
	fixture := newOrderFlowUnderTest(t, 1<<20)
	fixture.storesContractCandles(at14(9, 14))

	_, err := fixture.indicatorCalculationUseCase.CalculateContract(
		t.Context(), indicatorViewerID, carrying("no order flow"), orderFlowRequest("1m", at14(9, 14), orderFlowToday))

	require.NoError(t, err)
	assert.Equal(t, []contractkcandle.OrderFlowFootprintVo{{}}, fixture.lastFootprints())
}

func TestIndicatorCalculationUseCase_EndedDaysComeFromTheirArchive(t *testing.T) {
	fixture := newOrderFlowUnderTest(t, 1<<20)
	days := make([]time.Time, 0, 10)
	for day := 1; day <= 10; day++ {
		days = append(days, orderFlowDay(10, day))
		fixture.tradeHistoryProxy.EXPECT().VisitDailyTrades(mock.Anything, "BTCUSDT", orderFlowDay(10, day), mock.Anything).
			RunAndReturn(archiveHolding(buyerTrade(orderFlowDay(10, day).Add(time.Hour), int64(100*day)))).Once()
	}
	fixture.storesContractCandles(days...)

	_, err := fixture.indicatorCalculationUseCase.CalculateContract(
		t.Context(), indicatorViewerID, carryingOrderFlow(10), orderFlowRequest("1d", orderFlowDay(10, 1), orderFlowDay(10, 11)))

	require.NoError(t, err)
	footprints := fixture.lastFootprints()
	require.Len(t, footprints, 10)
	assert.Equal(t, 100.0, footprints[0].PointOfControl)
	assert.Equal(t, 1000.0, footprints[9].PointOfControl)
}

func TestIndicatorCalculationUseCase_YesterdayWithoutItsArchiveYetIsReadLive(t *testing.T) {
	fixture := newOrderFlowUnderTest(t, 1<<20)
	lateYesterday := orderFlowDay(10, 13).Add(23 * time.Hour)
	fixture.storesContractCandles(lateYesterday)
	fixture.tradeHistoryProxy.EXPECT().VisitDailyTrades(mock.Anything, "BTCUSDT", orderFlowDay(10, 13), mock.Anything).
		Return(false, nil).Once()
	fixture.tradeHistoryProxy.EXPECT().
		VisitTradesBetween(mock.Anything, "BTCUSDT", orderFlowDay(10, 13), orderFlowDay(10, 14), mock.Anything).
		RunAndReturn(liveHolding(buyerTrade(lateYesterday.Add(time.Minute), 84160))).Once()

	_, err := fixture.indicatorCalculationUseCase.CalculateContract(
		t.Context(), indicatorViewerID, carryingOrderFlow(10), orderFlowRequest("1h", lateYesterday, orderFlowDay(10, 14)))

	require.NoError(t, err)
	assert.Equal(t, 84160.0, fixture.lastFootprints()[0].PointOfControl)
}

func TestIndicatorCalculationUseCase_AnOlderDayWithoutAnArchiveCannotBeRead(t *testing.T) {
	fixture := newOrderFlowUnderTest(t, 1<<20)
	fixture.storesContractCandles(orderFlowDay(10, 11).Add(22 * time.Hour))
	fixture.tradeHistoryProxy.EXPECT().VisitDailyTrades(mock.Anything, "BTCUSDT", orderFlowDay(10, 11), mock.Anything).
		Return(false, nil).Once()

	_, err := fixture.indicatorCalculationUseCase.CalculateContract(
		t.Context(), indicatorViewerID, carryingOrderFlow(10),
		orderFlowRequest("1h", orderFlowDay(10, 11).Add(22*time.Hour), orderFlowDay(10, 11).Add(23*time.Hour)))

	require.ErrorIs(t, err, contractorderflow.ErrContractOrderFlowUnavailable)
	assert.Contains(t, err.Error(), "讀不到訂單流：BTCUSDT 的 2026-10-11 歷史檔不存在")
}

func TestIndicatorCalculationUseCase_ATradeHistoryThatWillNotAnswerFailsTheWholeCalculation(t *testing.T) {
	fixture := newOrderFlowUnderTest(t, 1<<20)
	fixture.storesContractCandles(orderFlowDay(10, 12))
	fixture.tradeHistoryProxy.EXPECT().VisitDailyTrades(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(false, errors.New("archive answered 503")).Once()

	_, err := fixture.indicatorCalculationUseCase.CalculateContract(
		t.Context(), indicatorViewerID, carryingOrderFlow(10), orderFlowRequest("1h", orderFlowDay(10, 12), orderFlowDay(10, 12).Add(time.Hour)))

	require.ErrorIs(t, err, contractorderflow.ErrContractOrderFlowUnavailable)
	assert.Contains(t, err.Error(), "讀不到訂單流：archive answered 503")
	assert.Empty(t, *fixture.footprintsSeen, "算式一次都沒有執行")
}

func TestIndicatorCalculationUseCase_OrderFlowPastThirtyOneDaysIsRefusedBeforeAskingForAnyTrade(t *testing.T) {
	fixture := newOrderFlowUnderTest(t, 1<<20)
	days := make([]time.Time, 0, 32)
	for offset := range 32 {
		days = append(days, orderFlowDay(9, 1).AddDate(0, 0, offset))
	}
	fixture.storesContractCandles(days...)

	_, err := fixture.indicatorCalculationUseCase.CalculateContract(
		t.Context(), indicatorViewerID, carryingOrderFlow(10), orderFlowRequest("1d", orderFlowDay(9, 1), orderFlowDay(10, 3)))

	require.ErrorIs(t, err, contractorderflow.ErrContractOrderFlowRefused)
	assert.Contains(t, err.Error(), "訂單流一次至多涵蓋 31 天")
}

func TestIndicatorCalculationUseCase_ARememberedDayIsNotFetchedAgainUnlessThePriceStepChanges(t *testing.T) {
	fixture := newOrderFlowUnderTest(t, 1<<20)
	fixture.storesContractCandles(orderFlowDay(10, 12))
	fixture.tradeHistoryProxy.EXPECT().VisitDailyTrades(mock.Anything, "BTCUSDT", orderFlowDay(10, 12), mock.Anything).
		RunAndReturn(archiveHolding(buyerTrade(orderFlowDay(10, 12), 84160))).Times(2)
	requestDto := orderFlowRequest("1h", orderFlowDay(10, 12), orderFlowDay(10, 12).Add(time.Hour))

	for range 2 {
		_, err := fixture.indicatorCalculationUseCase.CalculateContract(
			t.Context(), indicatorViewerID, carryingOrderFlow(10), requestDto)
		require.NoError(t, err)
	}
	first := (*fixture.footprintsSeen)[0]
	second := (*fixture.footprintsSeen)[1]
	_, err := fixture.indicatorCalculationUseCase.CalculateContract(
		t.Context(), indicatorViewerID, carryingOrderFlow(25), requestDto)

	require.NoError(t, err)
	assert.Equal(t, first, second)
	assert.Equal(t, 84150.0, fixture.lastFootprints()[0].PointOfControl)
}

func TestIndicatorCalculationUseCase_TodayOnlyAsksForTheMinutesNotYetRemembered(t *testing.T) {
	fixture := newOrderFlowUnderTest(t, 1<<20)
	fixture.storesContractCandles(at14(9, 10), at14(9, 14), at14(9, 19))
	mock.InOrder(
		fixture.tradeHistoryProxy.EXPECT().
			VisitTradesBetween(mock.Anything, "BTCUSDT", orderFlowDay(10, 14), at14(9, 15), mock.Anything).
			RunAndReturn(liveHolding(buyerTrade(at14(9, 10), 100))).Once(),
		fixture.tradeHistoryProxy.EXPECT().
			VisitTradesBetween(mock.Anything, "BTCUSDT", at14(9, 15), at14(9, 20), mock.Anything).
			RunAndReturn(liveHolding(buyerTrade(at14(9, 19), 200))).Once(),
	)

	_, firstError := fixture.indicatorCalculationUseCase.CalculateContract(
		t.Context(), indicatorViewerID, carryingOrderFlow(10), orderFlowRequest("5m", at14(9, 10), at14(9, 15)))
	fixture.setNow(at14(9, 20).Add(5 * time.Second))
	_, secondError := fixture.indicatorCalculationUseCase.CalculateContract(
		t.Context(), indicatorViewerID, carryingOrderFlow(10), orderFlowRequest("5m", at14(9, 10), at14(9, 20)))

	require.NoError(t, firstError)
	require.NoError(t, secondError)
	footprints := fixture.lastFootprints()
	require.Len(t, footprints, 2)
	assert.Equal(t, 100.0, footprints[0].PointOfControl)
	assert.Equal(t, 200.0, footprints[1].PointOfControl)
}

func TestIndicatorCalculationUseCase_OrderFlowNotGatheredInTimeIsNotReadyAndKeepsItsWholeMinutes(t *testing.T) {
	fixture := newOrderFlowUnderTest(t, 1<<20)
	fixture.storesContractCandles(at14(9, 14))
	mock.InOrder(
		fixture.tradeHistoryProxy.EXPECT().
			VisitTradesBetween(mock.Anything, "BTCUSDT", orderFlowDay(10, 14), at14(9, 15), mock.Anything).
			RunAndReturn(func(ctx context.Context, _ string, _ time.Time, _ time.Time, visit tradeVisit) error {
				visit(buyerTrade(at14(0, 0).Add(30*time.Second), 100))
				visit(buyerTrade(at14(0, 5).Add(10*time.Second), 100))
				<-ctx.Done()

				return ctx.Err()
			}).Once(),
		// 00:05 had only begun when time ran out, so it is asked for again.
		fixture.tradeHistoryProxy.EXPECT().
			VisitTradesBetween(mock.Anything, "BTCUSDT", at14(0, 5), at14(9, 15), mock.Anything).
			Return(nil).Once(),
	)
	requestDto := orderFlowRequest("1m", at14(9, 14), orderFlowToday)
	requestDto.OrderFlowPreparationAllowance = 50 * time.Millisecond

	_, notReadyError := fixture.indicatorCalculationUseCase.CalculateContract(
		t.Context(), indicatorViewerID, carryingOrderFlow(10), requestDto)
	_, laterError := fixture.indicatorCalculationUseCase.CalculateContract(
		t.Context(), indicatorViewerID, carryingOrderFlow(10), requestDto)

	require.ErrorIs(t, notReadyError, contractorderflow.ErrContractOrderFlowNotReady)
	assert.Contains(t, notReadyError.Error(), "訂單流還沒備齊：50ms 內沒能備齊")
	assert.NoError(t, laterError)
}

func TestIndicatorCalculationUseCase_ACallerThatStopsWaitingIsToldSoNotThatOrderFlowIsLate(t *testing.T) {
	fixture := newOrderFlowUnderTest(t, 1<<20)
	fixture.storesContractCandles(at14(9, 14))
	ctx, stopCalling := context.WithCancel(t.Context())
	fixture.tradeHistoryProxy.EXPECT().VisitTradesBetween(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(executionContext context.Context, _ string, _ time.Time, _ time.Time, _ tradeVisit) error {
			stopCalling()
			<-executionContext.Done()

			return executionContext.Err()
		}).Once()
	requestDto := orderFlowRequest("1m", at14(9, 14), orderFlowToday)
	requestDto.OrderFlowPreparationAllowance = time.Minute

	_, err := fixture.indicatorCalculationUseCase.CalculateContract(
		ctx, indicatorViewerID, carryingOrderFlow(10), requestDto)

	require.ErrorIs(t, err, context.Canceled)
	assert.NotErrorIs(t, err, contractorderflow.ErrContractOrderFlowNotReady)
}

func TestIndicatorCalculationUseCase_TwoRunsNeedingTheSameDayFetchItOnce(t *testing.T) {
	fixture := newOrderFlowUnderTest(t, 1<<20)
	fixture.storesContractCandles(orderFlowDay(10, 12))
	fixture.tradeHistoryProxy.EXPECT().VisitDailyTrades(mock.Anything, "BTCUSDT", orderFlowDay(10, 12), mock.Anything).
		RunAndReturn(func(_ context.Context, _ string, _ time.Time, visit tradeVisit) (bool, error) {
			time.Sleep(50 * time.Millisecond)
			visit(buyerTrade(orderFlowDay(10, 12), 100))

			return true, nil
		}).Once()
	requestDto := orderFlowRequest("1h", orderFlowDay(10, 12), orderFlowDay(10, 12).Add(time.Hour))

	waitGroup := sync.WaitGroup{}
	errs := make([]error, 2)
	for runIndex := range 2 {
		waitGroup.Go(func() {
			_, errs[runIndex] = fixture.indicatorCalculationUseCase.CalculateContract(
				context.Background(), indicatorViewerID, carryingOrderFlow(10), requestDto)
		})
	}
	waitGroup.Wait()

	assert.NoError(t, errs[0])
	assert.NoError(t, errs[1])
}

func TestIndicatorCalculationUseCase_TheLeastRecentlyUsedDayIsForgottenWhenMemoryIsFull(t *testing.T) {
	// Room for two days holding one traded minute each, not three.
	fixture := newOrderFlowUnderTest(t, 450)
	first, second, third := orderFlowDay(10, 10), orderFlowDay(10, 11), orderFlowDay(10, 12)
	fixture.storesContractCandles(first, second, third)
	fetches := map[time.Time]int{}
	fixture.tradeHistoryProxy.EXPECT().VisitDailyTrades(mock.Anything, "BTCUSDT", mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _ string, day time.Time, visit tradeVisit) (bool, error) {
			fetches[day]++
			visit(buyerTrade(day, 100))

			return true, nil
		}).Maybe()

	// The first day is used again just before the third arrives, so the second is the one forgotten.
	for _, day := range []time.Time{first, second, first, third, first, second} {
		_, err := fixture.indicatorCalculationUseCase.CalculateContract(
			t.Context(), indicatorViewerID, carryingOrderFlow(10), orderFlowRequest("1h", day, day.Add(time.Hour)))
		require.NoError(t, err)
	}

	assert.Equal(t, map[time.Time]int{first: 1, second: 2, third: 1}, fetches)
}

func TestIndicatorCalculationUseCase_ADayLargerThanTheWholeMemoryIsNeverKept(t *testing.T) {
	fixture := newOrderFlowUnderTest(t, 100)
	fixture.storesContractCandles(orderFlowDay(10, 12))
	fixture.tradeHistoryProxy.EXPECT().VisitDailyTrades(mock.Anything, "BTCUSDT", orderFlowDay(10, 12), mock.Anything).
		RunAndReturn(archiveHolding(buyerTrade(orderFlowDay(10, 12), 100))).Times(2)
	requestDto := orderFlowRequest("1h", orderFlowDay(10, 12), orderFlowDay(10, 12).Add(time.Hour))

	for range 2 {
		_, err := fixture.indicatorCalculationUseCase.CalculateContract(
			t.Context(), indicatorViewerID, carryingOrderFlow(10), requestDto)
		require.NoError(t, err)
	}
}

func at14(hour int, minute int) time.Time {
	return time.Date(2026, 10, 14, hour, minute, 0, 0, time.UTC)
}

func TestIndicatorCalculationUseCase_ADayWhoseArchiveBreaksHalfwayIsNotRemembered(t *testing.T) {
	fixture := newOrderFlowUnderTest(t, 1<<20)
	fixture.storesContractCandles(orderFlowDay(10, 12))
	mock.InOrder(
		fixture.tradeHistoryProxy.EXPECT().VisitDailyTrades(mock.Anything, "BTCUSDT", orderFlowDay(10, 12), mock.Anything).
			RunAndReturn(func(_ context.Context, _ string, _ time.Time, visit tradeVisit) (bool, error) {
				visit(buyerTrade(orderFlowDay(10, 12), 100))

				return false, errors.New("connection reset halfway through the file")
			}).Once(),
		fixture.tradeHistoryProxy.EXPECT().VisitDailyTrades(mock.Anything, "BTCUSDT", orderFlowDay(10, 12), mock.Anything).
			RunAndReturn(archiveHolding(buyerTrade(orderFlowDay(10, 12), 200))).Once(),
	)
	requestDto := orderFlowRequest("1h", orderFlowDay(10, 12), orderFlowDay(10, 12).Add(time.Hour))

	_, brokenError := fixture.indicatorCalculationUseCase.CalculateContract(
		t.Context(), indicatorViewerID, carryingOrderFlow(10), requestDto)
	_, laterError := fixture.indicatorCalculationUseCase.CalculateContract(
		t.Context(), indicatorViewerID, carryingOrderFlow(10), requestDto)

	require.ErrorIs(t, brokenError, contractorderflow.ErrContractOrderFlowUnavailable)
	require.NoError(t, laterError)
	assert.Equal(t, 200.0, fixture.lastFootprints()[0].PointOfControl, "第二次整份重拿，半份不留")
}

func TestIndicatorCalculationUseCase_ARunWaitingBehindAnotherForTheSameDayStillStopsWhenItsOwnTimeRunsOut(t *testing.T) {
	fixture := newOrderFlowUnderTest(t, 1<<20)
	fixture.storesContractCandles(orderFlowDay(10, 12))
	releaseFirst := make(chan struct{})
	firstStarted := make(chan struct{})
	fixture.tradeHistoryProxy.EXPECT().VisitDailyTrades(mock.Anything, "BTCUSDT", orderFlowDay(10, 12), mock.Anything).
		RunAndReturn(func(_ context.Context, _ string, _ time.Time, _ tradeVisit) (bool, error) {
			close(firstStarted)
			<-releaseFirst

			return true, nil
		}).Once()
	requestDto := orderFlowRequest("1h", orderFlowDay(10, 12), orderFlowDay(10, 12).Add(time.Hour))
	firstDone := make(chan struct{})
	go func() {
		defer close(firstDone)
		_, _ = fixture.indicatorCalculationUseCase.CalculateContract(
			context.Background(), indicatorViewerID, carryingOrderFlow(10), requestDto)
	}()
	<-firstStarted

	boundedRequest := requestDto
	boundedRequest.OrderFlowPreparationAllowance = 50 * time.Millisecond
	startedAt := time.Now()
	_, err := fixture.indicatorCalculationUseCase.CalculateContract(
		t.Context(), indicatorViewerID, carryingOrderFlow(10), boundedRequest)
	close(releaseFirst)
	<-firstDone

	require.ErrorIs(t, err, contractorderflow.ErrContractOrderFlowNotReady)
	assert.Less(t, time.Since(startedAt), 2*time.Second)
}

func TestIndicatorCalculationUseCase_TheLastMinuteIsNotReadBeforeItsTradesHaveSettled(t *testing.T) {
	fixture := newOrderFlowUnderTest(t, 1<<20)
	// Right on the close of 09:14: its last instant's trades may not be on the live venue yet.
	fixture.setNow(at14(9, 15))
	fixture.storesContractCandles(at14(9, 14))
	requestDto := orderFlowRequest("1m", at14(9, 14), at14(9, 15))
	requestDto.OrderFlowPreparationAllowance = 50 * time.Millisecond

	_, err := fixture.indicatorCalculationUseCase.CalculateContract(
		t.Context(), indicatorViewerID, carryingOrderFlow(10), requestDto)

	// The trade history mock expects nothing: being asked before the trades settled fails the test.
	require.ErrorIs(t, err, contractorderflow.ErrContractOrderFlowNotReady)
}

func TestIndicatorCalculationUseCase_AVenueConnectionTimingOutIsTheVenueFailingNotTheAllowance(t *testing.T) {
	fixture := newOrderFlowUnderTest(t, 1<<20)
	fixture.storesContractCandles(orderFlowDay(10, 12))
	fixture.tradeHistoryProxy.EXPECT().VisitDailyTrades(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(false, fmt.Errorf("read trade archive: %w", context.DeadlineExceeded)).Once()
	requestDto := orderFlowRequest("1h", orderFlowDay(10, 12), orderFlowDay(10, 12).Add(time.Hour))
	requestDto.OrderFlowPreparationAllowance = time.Minute

	_, err := fixture.indicatorCalculationUseCase.CalculateContract(
		t.Context(), indicatorViewerID, carryingOrderFlow(10), requestDto)

	require.ErrorIs(t, err, contractorderflow.ErrContractOrderFlowUnavailable)
	assert.NotErrorIs(t, err, contractorderflow.ErrContractOrderFlowNotReady)
}
