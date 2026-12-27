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
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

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
func aStoredContractCandle(openTime time.Time) contractkcandle.KCandleContract {
	figure := decimal.RequireFromString("100")
	return contractkcandle.KCandleContract{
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
func oneCandleAtEachHour(hours ...int) []contractkcandle.KCandleContract {
	kCandleContracts := make([]contractkcandle.KCandleContract, 0, len(hours))
	for _, hour := range hours {
		kCandleContracts = append(kCandleContracts, aStoredContractCandle(onTheDay(hour, 0)))
	}

	return kCandleContracts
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
	contractIndicatorCalculationService     *ContractIndicatorCalculationService
	kCandleContractRepository               *contractkcandle.MockKCandleContractRepository
	kCandleContractSummaryDayRepository     *contractkcandle.MockKCandleContractSummaryDayRepository
	contractFundingRateSettlementRepository *contractmarketdata.MockContractFundingRateSettlementRepository
	contractPositionStatisticRepository     *contractmarketdata.MockContractPositionStatisticRepository
	contractIndicatorScriptProxy            *MockContractIndicatorScriptProxy
}

func newContractCalculationUnderTest(t *testing.T) contractCalculationUnderTest {
	controller := gomock.NewController(t)
	kCandleContractRepository := contractkcandle.NewMockKCandleContractRepository(controller)
	kCandleContractSummaryDayRepository := contractkcandle.NewMockKCandleContractSummaryDayRepository(controller)
	contractFundingRateSettlementRepository := contractmarketdata.NewMockContractFundingRateSettlementRepository(controller)
	contractPositionStatisticRepository := contractmarketdata.NewMockContractPositionStatisticRepository(controller)
	contractIndicatorScriptProxy := NewMockContractIndicatorScriptProxy(controller)
	now := func() time.Time { return contractCalculationNow }

	return contractCalculationUnderTest{
		contractIndicatorCalculationService: NewContractIndicatorCalculationService(
			kCandleContractRepository, kCandleContractSummaryDayRepository, contractFundingRateSettlementRepository, contractPositionStatisticRepository,
			contractIndicatorScriptProxy, contractorderflowtest.NoOrderFlow(t), now,
			market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}), serviceMaxCandleCount, nil),
		kCandleContractRepository:               kCandleContractRepository,
		kCandleContractSummaryDayRepository:     kCandleContractSummaryDayRepository,
		contractFundingRateSettlementRepository: contractFundingRateSettlementRepository,
		contractPositionStatisticRepository:     contractPositionStatisticRepository,
		contractIndicatorScriptProxy:            contractIndicatorScriptProxy,
	}
}

// barsHandedToTheScript returns the bars the script received, where every alignment rule becomes visible.
func (fixture contractCalculationUnderTest) barsHandedToTheScript(
	t *testing.T,
	requestDto IndicatorCalculationRequestDto,
	kCandleContracts []contractkcandle.KCandleContract,
	settlements []contractmarketdata.ContractFundingRateSettlement,
	statistics []contractmarketdata.ContractPositionStatistic,
) []contractkcandle.ContractKCandleVo {
	t.Helper()
	fixture.holdContractCandles(kCandleContracts)
	fixture.holdSettlements(settlements)
	fixture.holdStatistics(statistics)
	handedBars := []contractkcandle.ContractKCandleVo{}
	fixture.contractIndicatorScriptProxy.EXPECT().
		Execute(gomock.Any(), "the script", gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			_ context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain,
			contractKCandleVos []contractkcandle.ContractKCandleVo, _ strategyscript.StrategyScriptParametersDomain,
		) (map[string]IndicatorValueVo, error) {
			handedBars = contractKCandleVos
			return map[string]IndicatorValueVo{}, nil
		})

	_, err := fixture.contractIndicatorCalculationService.CalculateContractIndicator(t.Context(), requestDto)
	require.NoError(t, err)

	return handedBars
}

// holdContractCandles stubs storage holding exactly these minutes and no summarized day yet, so every read path answers from them.
func (fixture contractCalculationUnderTest) holdContractCandles(kCandleContracts []contractkcandle.KCandleContract) {
	fixture.kCandleContractRepository.EXPECT().
		FindLatestBefore(gomock.Any(), "BTCUSDT", gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, _ string, cutoffTime time.Time, limit int) ([]contractkcandle.KCandleContract, error) {
			newestFirst := []contractkcandle.KCandleContract{}
			for _, kCandleContract := range kCandleContracts {
				if kCandleContract.OpenTime.Before(cutoffTime) {
					newestFirst = append(newestFirst, kCandleContract)
				}
			}
			slices.SortFunc(newestFirst, func(former, latter contractkcandle.KCandleContract) int {
				return latter.OpenTime.Compare(former.OpenTime)
			})
			return newestFirst[:min(limit, len(newestFirst))], nil
		}).AnyTimes()
	fixture.kCandleContractRepository.EXPECT().
		FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, query kcandle.KCandleQueryDomain, limit int) ([]contractkcandle.KCandleContract, error) {
			earliestFirst := []contractkcandle.KCandleContract{}
			for _, kCandleContract := range kCandleContracts {
				if !kCandleContract.OpenTime.Before(query.StartTime()) && !kCandleContract.OpenTime.After(query.EndTime()) {
					earliestFirst = append(earliestFirst, kCandleContract)
				}
			}
			slices.SortFunc(earliestFirst, func(former, latter contractkcandle.KCandleContract) int {
				return former.OpenTime.Compare(latter.OpenTime)
			})
			return earliestFirst[:min(limit, len(earliestFirst))], nil
		}).AnyTimes()
	fixture.kCandleContractSummaryDayRepository.EXPECT().
		FindDaysInRange(gomock.Any(), "BTCUSDT", gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, nil).AnyTimes()
	fixture.kCandleContractSummaryDayRepository.EXPECT().
		SaveSummarized(gomock.Any(), gomock.Any()).Return(true, nil).AnyTimes()
}

// holdStatistics stubs the statistic times inside a stretch and the statistics stamped at the times asked for.
func (fixture contractCalculationUnderTest) holdStatistics(statistics []contractmarketdata.ContractPositionStatistic) {
	fixture.contractPositionStatisticRepository.EXPECT().
		FindStatisticTimesInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, query kcandle.KCandleQueryDomain, _ int) ([]time.Time, error) {
			statisticTimes := []time.Time{}
			for _, statistic := range statistics {
				if !statistic.StatisticTime.Before(query.StartTime()) && !statistic.StatisticTime.After(query.EndTime()) {
					statisticTimes = append(statisticTimes, statistic.StatisticTime)
				}
			}
			return statisticTimes, nil
		}).AnyTimes()
	fixture.contractPositionStatisticRepository.EXPECT().
		FindAtTimes(gomock.Any(), "BTCUSDT", gomock.Any()).
		DoAndReturn(func(_ context.Context, _ string, statisticTimes []time.Time) ([]contractmarketdata.ContractPositionStatistic, error) {
			found := []contractmarketdata.ContractPositionStatistic{}
			for _, statistic := range statistics {
				if slices.ContainsFunc(statisticTimes, statistic.StatisticTime.Equal) {
					found = append(found, statistic)
				}
			}
			return found, nil
		}).AnyTimes()
}

// holdSettlements stubs the range read with the settlements inside the stretch and the lead-in read with the latest one before the cut-off.
func (fixture contractCalculationUnderTest) holdSettlements(settlements []contractmarketdata.ContractFundingRateSettlement) {
	fixture.contractFundingRateSettlementRepository.EXPECT().
		FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, query kcandle.KCandleQueryDomain, _ int) ([]contractmarketdata.ContractFundingRateSettlement, error) {
			inside := []contractmarketdata.ContractFundingRateSettlement{}
			for _, settlement := range settlements {
				if !settlement.SettlementTime.Before(query.StartTime()) && !settlement.SettlementTime.After(query.EndTime()) {
					inside = append(inside, settlement)
				}
			}
			return inside, nil
		}).AnyTimes()
	fixture.contractFundingRateSettlementRepository.EXPECT().
		FindLatestBefore(gomock.Any(), "BTCUSDT", gomock.Any()).
		DoAndReturn(func(_ context.Context, _ string, cutoffTime time.Time) (contractmarketdata.ContractFundingRateSettlement, bool, error) {
			latest, found := contractmarketdata.ContractFundingRateSettlement{}, false
			for _, settlement := range settlements {
				if settlement.SettlementTime.Before(cutoffTime) && (!found || settlement.SettlementTime.After(latest.SettlementTime)) {
					latest, found = settlement, true
				}
			}
			return latest, found, nil
		}).AnyTimes()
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

func TestContractCalculationMergesABucketOfContractCandlesIntoOneBar(t *testing.T) {
	sixtyMinutes := make([]contractkcandle.KCandleContract, 0, 60)
	for minute := range 60 {
		kCandleContract := aStoredContractCandle(onTheDay(9, minute))
		sixtyMinutes = append(sixtyMinutes, kCandleContract)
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

func TestContractCalculationGivesZeroForLinesAnOldCandleNeverHad(t *testing.T) {
	sixtyMinutes := make([]contractkcandle.KCandleContract, 0, 60)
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

func TestContractCalculationFeedsTheLatestBarsWhenMoreAreStoredThanAskedFor(t *testing.T) {
	bars := newContractCalculationUnderTest(t).barsHandedToTheScript(
		t, hourlyRequest(10, 12), oneCandleAtEachHour(11, 10, 9), nil, nil)

	require.Len(t, bars, 2)
	assert.Equal(t, onTheDay(10, 0).Unix(), bars[0].OpenTimeUnixSeconds)
	assert.Equal(t, onTheDay(11, 0).Unix(), bars[1].OpenTimeUnixSeconds)
}

func TestContractCalculationHasNoBarWhereNoContractCandleWasStored(t *testing.T) {
	bars := newContractCalculationUnderTest(t).barsHandedToTheScript(
		t, hourlyRequest(8, 11), oneCandleAtEachHour(8, 10), nil,
		[]contractmarketdata.ContractPositionStatistic{aStatistic(onTheDay(9, 30), "5000")})

	require.Len(t, bars, 2)
	assert.Equal(t, onTheDay(8, 0).Unix(), bars[0].OpenTimeUnixSeconds)
	assert.Equal(t, onTheDay(10, 0).Unix(), bars[1].OpenTimeUnixSeconds)
}

func TestContractCalculationCarriesTheFundingRateInForceAtEachClose(t *testing.T) {
	testCases := []struct {
		name                string
		request             IndicatorCalculationRequestDto
		kCandleContracts    []contractkcandle.KCandleContract
		settlements         []contractmarketdata.ContractFundingRateSettlement
		barOpen             time.Time
		expectedFundingRate float64
		expectedSettled     bool
	}{
		{
			name:    "the bar a settlement falls in carries its rate and says it settled",
			request: hourlyRequest(7, 17), kCandleContracts: oneCandleAtEachHour(7, 8, 9, 10, 11, 12, 13, 14, 15, 16),
			settlements: []contractmarketdata.ContractFundingRateSettlement{
				aSettlement(onTheDay(8, 0), "0.0001"), aSettlement(onTheDay(16, 0), "0.0005")},
			barOpen: onTheDay(8, 0), expectedFundingRate: 0.0001, expectedSettled: true,
		},
		{
			name:    "a bar between two settlements inherits the earlier rate without settling",
			request: hourlyRequest(7, 17), kCandleContracts: oneCandleAtEachHour(7, 8, 9, 10, 11, 12, 13, 14, 15, 16),
			settlements: []contractmarketdata.ContractFundingRateSettlement{
				aSettlement(onTheDay(8, 0), "0.0001"), aSettlement(onTheDay(16, 0), "0.0005")},
			barOpen: onTheDay(15, 0), expectedFundingRate: 0.0001, expectedSettled: false,
		},
		{
			name:    "a settlement a millisecond past the hour is not in the bar before it",
			request: hourlyRequest(7, 9), kCandleContracts: oneCandleAtEachHour(7, 8),
			settlements: []contractmarketdata.ContractFundingRateSettlement{
				aSettlement(onTheDay(0, 0), "0.0001"), aSettlement(onTheDay(8, 0).Add(time.Millisecond), "0.0002")},
			barOpen: onTheDay(7, 0), expectedFundingRate: 0.0001, expectedSettled: false,
		},
		{
			name:    "a settlement a millisecond past the hour is in the bar it falls in",
			request: hourlyRequest(7, 9), kCandleContracts: oneCandleAtEachHour(7, 8),
			settlements: []contractmarketdata.ContractFundingRateSettlement{
				aSettlement(onTheDay(0, 0), "0.0001"), aSettlement(onTheDay(8, 0).Add(time.Millisecond), "0.0002")},
			barOpen: onTheDay(8, 0), expectedFundingRate: 0.0002, expectedSettled: true,
		},
		{
			name:    "a negative rate is carried as it is",
			request: hourlyRequest(8, 9), kCandleContracts: oneCandleAtEachHour(8),
			settlements: []contractmarketdata.ContractFundingRateSettlement{aSettlement(onTheDay(8, 0), "-0.00003")},
			barOpen:     onTheDay(8, 0), expectedFundingRate: -0.00003, expectedSettled: true,
		},
		{
			name:    "a bar before any settlement carries zero and did not settle",
			request: hourlyRequest(8, 9), kCandleContracts: oneCandleAtEachHour(8),
			barOpen: onTheDay(8, 0), expectedFundingRate: 0, expectedSettled: false,
		},
		{
			name:    "the last settlement before the window carries into the first bar",
			request: hourlyRequest(10, 11), kCandleContracts: oneCandleAtEachHour(10),
			settlements: []contractmarketdata.ContractFundingRateSettlement{aSettlement(onTheDay(8, 0), "0.0001")},
			barOpen:     onTheDay(10, 0), expectedFundingRate: 0.0001, expectedSettled: false,
		},
		{
			name:    "settlements arriving out of order are still read latest-last",
			request: hourlyRequest(8, 9), kCandleContracts: oneCandleAtEachHour(8),
			settlements: []contractmarketdata.ContractFundingRateSettlement{
				aSettlement(onTheDay(8, 0), "0.0003"), aSettlement(onTheDay(0, 0), "0.0001")},
			barOpen: onTheDay(8, 0), expectedFundingRate: 0.0003, expectedSettled: true,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			bars := newContractCalculationUnderTest(t).barsHandedToTheScript(
				t, testCase.request, testCase.kCandleContracts, testCase.settlements, nil)

			bar := barOpeningAt(t, bars, testCase.barOpen)
			assert.Equal(t, testCase.expectedFundingRate, bar.FundingRate)
			assert.Equal(t, testCase.expectedSettled, bar.FundingSettledInBar)
		})
	}
}

func TestContractCalculationTakesTheLastOfSeveralSettlementsInsideOneBar(t *testing.T) {
	dailyRequest := IndicatorCalculationRequestDto{
		Symbol: "BTCUSDT", AggregationInterval: "1d",
		StartTime: time.Date(2026, 8, 28, 0, 0, 0, 0, time.UTC), EndTime: onTheDay(0, 0), Script: "the script",
	}
	theDayBefore := []contractkcandle.KCandleContract{aStoredContractCandle(time.Date(2026, 8, 28, 12, 0, 0, 0, time.UTC))}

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

func TestContractCalculationCarriesTheLatestRecentEnoughPositionStatistic(t *testing.T) {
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
	oneCandleAtEachMinute := func(minutes ...int) []contractkcandle.KCandleContract {
		kCandleContracts := make([]contractkcandle.KCandleContract, 0, len(minutes))
		for _, minute := range minutes {
			kCandleContracts = append(kCandleContracts, aStoredContractCandle(onTheDay(9, minute)))
		}
		return kCandleContracts
	}

	testCases := []struct {
		name                 string
		request              IndicatorCalculationRequestDto
		kCandleContracts     []contractkcandle.KCandleContract
		statistics           []contractmarketdata.ContractPositionStatistic
		barOpen              time.Time
		expectedOpenInterest float64
	}{
		{
			name:    "of the twelve inside an hour bar, the latest",
			request: hourlyRequest(9, 10), kCandleContracts: oneCandleAtEachHour(9),
			statistics: everyFiveMinutesFromNine, barOpen: onTheDay(9, 0), expectedOpenInterest: 1055,
		},
		{
			name:    "a one-minute bar carries the statistic taken within five minutes of its close",
			request: oneMinuteRequest(0, 5), kCandleContracts: oneCandleAtEachMinute(0, 1, 2, 3, 4),
			statistics: []contractmarketdata.ContractPositionStatistic{aStatistic(onTheDay(9, 0), "5000")},
			barOpen:    onTheDay(9, 3), expectedOpenInterest: 5000,
		},
		{
			name:    "a one-minute bar whose latest statistic is older than five minutes carries zero",
			request: oneMinuteRequest(5, 6), kCandleContracts: oneCandleAtEachMinute(5),
			statistics: []contractmarketdata.ContractPositionStatistic{aStatistic(onTheDay(9, 0), "5000")},
			barOpen:    onTheDay(9, 5), expectedOpenInterest: 0,
		},
		{
			name:    "an hour bar with no statistic inside it carries zero rather than the one before",
			request: hourlyRequest(9, 10), kCandleContracts: oneCandleAtEachHour(9),
			statistics: []contractmarketdata.ContractPositionStatistic{aStatistic(onTheDay(8, 55), "5000")},
			barOpen:    onTheDay(9, 0), expectedOpenInterest: 0,
		},
		{
			name:    "a statistic taken at a bar's close belongs to the next bar, not this one",
			request: hourlyRequest(9, 11), kCandleContracts: oneCandleAtEachHour(9, 10),
			statistics: []contractmarketdata.ContractPositionStatistic{
				aStatistic(onTheDay(9, 50), "5000"), aStatistic(onTheDay(10, 0), "6000")},
			barOpen: onTheDay(9, 0), expectedOpenInterest: 5000,
		},
		{
			name:    "the next bar carries the statistic taken at its open",
			request: hourlyRequest(9, 11), kCandleContracts: oneCandleAtEachHour(9, 10),
			statistics: []contractmarketdata.ContractPositionStatistic{
				aStatistic(onTheDay(9, 50), "5000"), aStatistic(onTheDay(10, 0), "6000")},
			barOpen: onTheDay(10, 0), expectedOpenInterest: 6000,
		},
		{
			name:    "statistics arriving out of order are still read latest-last",
			request: hourlyRequest(9, 10), kCandleContracts: oneCandleAtEachHour(9),
			statistics: []contractmarketdata.ContractPositionStatistic{
				aStatistic(onTheDay(9, 55), "5000"), aStatistic(onTheDay(9, 5), "1000")},
			barOpen: onTheDay(9, 0), expectedOpenInterest: 5000,
		},
		{
			name:    "a stretch with no statistics at all carries zero",
			request: hourlyRequest(9, 10), kCandleContracts: oneCandleAtEachHour(9),
			barOpen: onTheDay(9, 0), expectedOpenInterest: 0,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			bars := newContractCalculationUnderTest(t).barsHandedToTheScript(
				t, testCase.request, testCase.kCandleContracts, nil, testCase.statistics)

			assert.Equal(t, testCase.expectedOpenInterest, barOpeningAt(t, bars, testCase.barOpen).OpenInterest)
		})
	}
}

func TestContractCalculationCarriesEveryFigureOfThePositionStatistic(t *testing.T) {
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

func TestContractCalculationReadsFundingAndPositioningOverTheStretchTheBarsCover(t *testing.T) {
	fixture := newContractCalculationUnderTest(t)
	fixture.holdContractCandles(oneCandleAtEachHour(10, 11))
	fixture.contractFundingRateSettlementRepository.EXPECT().
		FindInRange(gomock.Any(), gomock.Any(), 3).
		DoAndReturn(func(_ context.Context, query kcandle.KCandleQueryDomain, _ int) ([]contractmarketdata.ContractFundingRateSettlement, error) {
			// From the first bar's open to the last bar's close; the rate already in force is read separately.
			assert.Equal(t, onTheDay(10, 0), query.StartTime())
			assert.Equal(t, onTheDay(12, 0), query.EndTime())
			assert.Equal(t, "BTCUSDT", query.Symbol())
			return nil, nil
		})
	fixture.contractFundingRateSettlementRepository.EXPECT().
		FindLatestBefore(gomock.Any(), "BTCUSDT", onTheDay(10, 0)).
		Return(contractmarketdata.ContractFundingRateSettlement{}, false, nil)
	fixture.contractPositionStatisticRepository.EXPECT().
		FindStatisticTimesInRange(gomock.Any(), gomock.Any(), 26).
		DoAndReturn(func(_ context.Context, query kcandle.KCandleQueryDomain, _ int) ([]time.Time, error) {
			assert.Equal(t, onTheDay(9, 55), query.StartTime())
			assert.Equal(t, onTheDay(12, 0), query.EndTime())
			return []time.Time{onTheDay(9, 55), onTheDay(10, 30), onTheDay(10, 55), onTheDay(11, 55), onTheDay(12, 0)}, nil
		})
	fixture.contractPositionStatisticRepository.EXPECT().
		FindAtTimes(gomock.Any(), "BTCUSDT", []time.Time{onTheDay(10, 55), onTheDay(11, 55)}).
		Return(nil, nil)
	fixture.contractIndicatorScriptProxy.EXPECT().
		Execute(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(map[string]IndicatorValueVo{}, nil)

	_, err := fixture.contractIndicatorCalculationService.CalculateContractIndicator(t.Context(), hourlyRequest(10, 12))

	require.NoError(t, err)
}

func TestContractCalculationNeverReadsTheBucketStillRunning(t *testing.T) {
	// At 09:30 the 09:00 hour is unfinished, so the read stops there and the last bar is 08:00.
	fixture := newContractCalculationUnderTest(t)
	fixture.holdContractCandles(append(oneCandleAtEachHour(9, 8, 7), aStoredContractCandle(onTheDay(9, 25))))
	fixture.holdSettlements(nil)
	fixture.holdStatistics(nil)
	fixture.contractIndicatorScriptProxy.EXPECT().
		Execute(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			_ context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain,
			contractKCandleVos []contractkcandle.ContractKCandleVo, _ strategyscript.StrategyScriptParametersDomain,
		) (map[string]IndicatorValueVo, error) {
			assert.Equal(t, onTheDay(8, 0).Unix(), contractKCandleVos[len(contractKCandleVos)-1].OpenTimeUnixSeconds)
			return map[string]IndicatorValueVo{}, nil
		})
	requestDto := hourlyRequest(7, 9)
	requestDto.EndTime = onTheDay(9, 30)

	_, err := fixture.contractIndicatorCalculationService.CalculateContractIndicator(t.Context(), requestDto)

	require.NoError(t, err)
}

func TestContractCalculationRefusesAStretchTooThinForOneValue(t *testing.T) {
	testCases := []struct {
		name              string
		kCandleContracts  []contractkcandle.KCandleContract
		parameters        []strategyscript.StrategyScriptParameterWriteDto
		expectedAvailable int
		expectedMinimum   int
	}{
		{
			name:             "twelve bars for a look-back of twenty",
			kCandleContracts: oneCandleAtEachHour(0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11),
			parameters: []strategyscript.StrategyScriptParameterWriteDto{
				{Name: "期數", Kind: "lookbackCount", DefaultValue: 20}},
			expectedAvailable: 12, expectedMinimum: 20,
		},
		{
			name:              "a symbol with no contract candles stored at all",
			kCandleContracts:  nil,
			expectedAvailable: 0, expectedMinimum: 1,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newContractCalculationUnderTest(t)
			fixture.holdContractCandles(testCase.kCandleContracts)
			requestDto := hourlyRequest(0, 12)
			requestDto.Parameters = testCase.parameters

			_, err := fixture.contractIndicatorCalculationService.CalculateContractIndicator(t.Context(), requestDto)

			availableCandleCount, minimumCandleCount, isTooThin := CandleCoverageShortfall(err)
			require.True(t, isTooThin)
			assert.Equal(t, testCase.expectedAvailable, availableCandleCount)
			assert.Equal(t, testCase.expectedMinimum, minimumCandleCount)
		})
	}
}

func TestContractCalculationAnswersInTheSpotCalculationsShape(t *testing.T) {
	t.Run("a signal comes back as the result itself, with both counts", func(t *testing.T) {
		fixture := newContractCalculationUnderTest(t)
		fixture.holdContractCandles(oneCandleAtEachHour(9, 10))
		fixture.holdSettlements(nil)
		fixture.holdStatistics(nil)
		fixture.contractIndicatorScriptProxy.EXPECT().
			Execute(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
			Return(map[string]IndicatorValueVo{position.SignalIndicatorKey: {Signal: position.SignalBuy}}, nil)
		requestDto := hourlyRequest(8, 11)
		requestDto.ResultType = "signal"

		resultDto, err := fixture.contractIndicatorCalculationService.CalculateContractIndicator(t.Context(), requestDto)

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
		fixture.holdContractCandles([]contractkcandle.KCandleContract{aStoredContractCandle(onTheDay(9, 5))})
		fixture.holdSettlements(nil)
		fixture.holdStatistics(nil)
		fixture.contractIndicatorScriptProxy.EXPECT().
			Execute(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
			Return(map[string]IndicatorValueVo{"ma": {Numbers: []float64{100}}}, nil)
		requestDto := IndicatorCalculationRequestDto{
			Symbol: "BTCUSDT", StartTime: onTheDay(9, 0), EndTime: onTheDay(9, 10), Script: "the script",
		}

		resultDto, err := fixture.contractIndicatorCalculationService.CalculateContractIndicator(t.Context(), requestDto)

		require.NoError(t, err)
		assert.Equal(t, "1m", resultDto.Interval)
		assert.Equal(t, []float64{100}, resultDto.Values["ma"].Numbers)
	})
}

func TestContractCalculationPassesOnWhatWentWrong(t *testing.T) {
	storageDown := errors.New("storage will not answer")

	t.Run("a request that breaks a rule is refused before anything is read", func(t *testing.T) {
		fixture := newContractCalculationUnderTest(t)
		requestDto := hourlyRequest(8, 11)
		requestDto.AggregationInterval = "2h"

		_, err := fixture.contractIndicatorCalculationService.CalculateContractIndicator(t.Context(), requestDto)

		require.ErrorIs(t, err, ErrIndicatorCalculationValidation)
	})

	t.Run("candles that cannot be read", func(t *testing.T) {
		fixture := newContractCalculationUnderTest(t)
		fixture.kCandleContractRepository.EXPECT().
			FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, storageDown)

		_, err := fixture.contractIndicatorCalculationService.CalculateContractIndicator(t.Context(), hourlyRequest(8, 11))

		require.ErrorIs(t, err, storageDown)
	})

	t.Run("an earlier candle that cannot be looked for", func(t *testing.T) {
		fixture := newContractCalculationUnderTest(t)
		fixture.kCandleContractRepository.EXPECT().
			FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, nil)
		fixture.kCandleContractRepository.EXPECT().
			FindLatestBefore(gomock.Any(), "BTCUSDT", onTheDay(8, 0), 1).Return(nil, storageDown)

		_, err := fixture.contractIndicatorCalculationService.CalculateContractIndicator(t.Context(), hourlyRequest(8, 11))

		require.ErrorIs(t, err, storageDown)
	})

	t.Run("settlements that cannot be read", func(t *testing.T) {
		fixture := newContractCalculationUnderTest(t)
		fixture.holdContractCandles(oneCandleAtEachHour(9))
		fixture.contractFundingRateSettlementRepository.EXPECT().
			FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, storageDown)
		fixture.holdSettlements(nil)
		fixture.holdStatistics(nil)

		_, err := fixture.contractIndicatorCalculationService.CalculateContractIndicator(t.Context(), hourlyRequest(8, 11))

		require.ErrorIs(t, err, storageDown)
	})

	t.Run("the settlement in force before the stretch that cannot be read", func(t *testing.T) {
		fixture := newContractCalculationUnderTest(t)
		fixture.holdContractCandles(oneCandleAtEachHour(9))
		fixture.contractFundingRateSettlementRepository.EXPECT().
			FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, nil)
		fixture.contractFundingRateSettlementRepository.EXPECT().
			FindLatestBefore(gomock.Any(), gomock.Any(), gomock.Any()).
			Return(contractmarketdata.ContractFundingRateSettlement{}, false, storageDown)
		fixture.holdStatistics(nil)

		_, err := fixture.contractIndicatorCalculationService.CalculateContractIndicator(t.Context(), hourlyRequest(8, 11))

		require.ErrorIs(t, err, storageDown)
	})

	t.Run("statistics that cannot be read", func(t *testing.T) {
		fixture := newContractCalculationUnderTest(t)
		fixture.holdContractCandles(oneCandleAtEachHour(9))
		fixture.holdSettlements(nil)
		fixture.contractPositionStatisticRepository.EXPECT().
			FindStatisticTimesInRange(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, storageDown)

		_, err := fixture.contractIndicatorCalculationService.CalculateContractIndicator(t.Context(), hourlyRequest(8, 11))

		require.ErrorIs(t, err, storageDown)
	})

	t.Run("the statistics picked for the bars that cannot be read", func(t *testing.T) {
		fixture := newContractCalculationUnderTest(t)
		fixture.holdContractCandles(oneCandleAtEachHour(9))
		fixture.holdSettlements(nil)
		fixture.contractPositionStatisticRepository.EXPECT().
			FindStatisticTimesInRange(gomock.Any(), gomock.Any(), gomock.Any()).Return([]time.Time{onTheDay(9, 55)}, nil)
		fixture.contractPositionStatisticRepository.EXPECT().
			FindAtTimes(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, storageDown)

		_, err := fixture.contractIndicatorCalculationService.CalculateContractIndicator(t.Context(), hourlyRequest(8, 11))

		require.ErrorIs(t, err, storageDown)
	})

	t.Run("a script that fails", func(t *testing.T) {
		fixture := newContractCalculationUnderTest(t)
		fixture.holdContractCandles(oneCandleAtEachHour(9))
		fixture.holdSettlements(nil)
		fixture.holdStatistics(nil)
		fixture.contractIndicatorScriptProxy.EXPECT().
			Execute(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
			Return(nil, strategyscript.ErrIndicatorScriptFailed)

		_, err := fixture.contractIndicatorCalculationService.CalculateContractIndicator(t.Context(), hourlyRequest(8, 11))

		require.ErrorIs(t, err, strategyscript.ErrIndicatorScriptFailed)
	})
}

func TestContractCalculationCarriesTheRateInForceHoweverLongAgoItWasSettled(t *testing.T) {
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

func TestContractCalculationCarriesTheEarlierRateOnEveryBarBetweenTwoSettlements(t *testing.T) {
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

func TestContractCalculationLeavesASettlementAtTheCloseToTheNextBar(t *testing.T) {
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

func TestContractCalculationCarriesAllZerosForAStatisticThatIsNotRecentEnough(t *testing.T) {
	t.Run("a one-minute bar whose latest statistic is older than five minutes", func(t *testing.T) {
		requestDto := IndicatorCalculationRequestDto{
			Symbol: "BTCUSDT", AggregationInterval: "1m",
			StartTime: onTheDay(9, 5), EndTime: onTheDay(9, 6), Script: "the script",
		}

		bars := newContractCalculationUnderTest(t).barsHandedToTheScript(
			t, requestDto, []contractkcandle.KCandleContract{aStoredContractCandle(onTheDay(9, 5))},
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

func TestContractCalculationAnswersAStretchBeforeStatisticsWereRecordedWithFundingAndPricesIntact(t *testing.T) {
	bars := newContractCalculationUnderTest(t).barsHandedToTheScript(
		t, hourlyRequest(9, 10), oneCandleAtEachHour(9),
		[]contractmarketdata.ContractFundingRateSettlement{aSettlement(onTheDay(8, 0), "0.0001")}, nil)

	require.Len(t, bars, 1)
	assertCarriesNoPositionStatistic(t, bars[0])
	assert.Equal(t, 0.0001, bars[0].FundingRate)
	assert.Equal(t, 100.0, bars[0].Close)
	assert.Equal(t, 1.0, bars[0].Volume)
}

func TestContractCalculationMergesPricesAndVolumesAsUsualBesideAnOldCandle(t *testing.T) {
	sixtyMinutes := make([]contractkcandle.KCandleContract, 0, 60)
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

func TestContractCalculationReachesPastAHaltUntilEnoughDaysAreFound(t *testing.T) {
	dailyRequest := IndicatorCalculationRequestDto{
		Symbol: "BTCUSDT", AggregationInterval: "1d",
		StartTime: time.Date(2026, 8, 26, 0, 0, 0, 0, time.UTC), EndTime: onTheDay(0, 0), Script: "the script",
	}
	held := []contractkcandle.KCandleContract{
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

func TestContractCalculationTakesFinishedDaysFromTheirSummaries(t *testing.T) {
	fixture := newContractCalculationUnderTest(t)
	theDay := time.Date(2026, 8, 28, 0, 0, 0, 0, time.UTC)
	minutes := []contractkcandle.KCandleContract{aStoredContractCandle(theDay.Add(time.Hour)), aStoredContractCandle(theDay.Add(2 * time.Hour))}
	minutes[1].Close = decimal.RequireFromString("120")
	fixture.kCandleContractSummaryDayRepository.EXPECT().
		FindDaysInRange(gomock.Any(), "BTCUSDT", market.AggregationIntervalOneDay, theDay, theDay.Add(24*time.Hour)).
		DoAndReturn(func(context.Context, string, market.AggregationIntervalVo, time.Time, time.Time) ([]contractkcandle.KCandleContractSummaryDay, error) {
			summaryDay := contractkcandle.NewKCandleContractSummaryDayDomain("BTCUSDT", theDay, 1, minutes).ToEntity()
			dailySummaries := []contractkcandle.KCandleContractSummary{}
			for _, summary := range summaryDay.Summaries {
				if summary.Interval == string(market.AggregationIntervalOneDay) {
					dailySummaries = append(dailySummaries, summary)
				}
			}
			summaryDay.Summaries = dailySummaries
			return []contractkcandle.KCandleContractSummaryDay{summaryDay}, nil
		})
	fixture.holdSettlements(nil)
	fixture.holdStatistics(nil)
	handedBars := []contractkcandle.ContractKCandleVo{}
	fixture.contractIndicatorScriptProxy.EXPECT().
		Execute(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			_ context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain,
			contractKCandleVos []contractkcandle.ContractKCandleVo, _ strategyscript.StrategyScriptParametersDomain,
		) (map[string]IndicatorValueVo, error) {
			handedBars = contractKCandleVos
			return map[string]IndicatorValueVo{}, nil
		})

	_, err := fixture.contractIndicatorCalculationService.CalculateContractIndicator(t.Context(), IndicatorCalculationRequestDto{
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
	indicatorCalculationApplication *IndicatorCalculationApplication
	kCandleRepository               *kcandle.MockKCandleRepository
	indicatorScriptProxy            *MockIndicatorScriptProxy
	kCandleContractRepository       *contractkcandle.MockKCandleContractRepository
	contractIndicatorScriptProxy    *MockContractIndicatorScriptProxy
}

// newContractIndicatorUnderTest mocks only storage, the clock and the two script runners.
func newContractIndicatorUnderTest(t *testing.T) contractIndicatorUnderTest {
	controller := gomock.NewController(t)
	now := func() time.Time { return indicatorNow }
	marketCatalog := market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}})

	strategyScriptRepository := strategyscript.NewMockStrategyScriptRepository(controller)
	for _, strategyScript := range []strategyscript.StrategyScript{
		{ID: ownSpotStrategyScriptID, OwnerID: indicatorViewerID, Script: "the spot script", MarketDataKind: "kCandle"},
		{ID: ownContractStrategyScriptID, OwnerID: indicatorViewerID, Script: "the contract script",
			ResultType: "signal", MarketDataKind: "contractKCandle"},
		{ID: strangersUnpublishedContractScriptID, OwnerID: indicatorViewerID + 1, Script: "somebody else's",
			MarketDataKind: "contractKCandle"},
		{ID: unrecognisedKindStrategyScriptID, OwnerID: indicatorViewerID, Script: "a stored oddity",
			MarketDataKind: "選擇權"},
	} {
		strategyScriptRepository.EXPECT().FindOne(gomock.Any(), strategyScript.ID).Return(strategyScript, nil).AnyTimes()
	}
	publishedStrategyScriptRepository := strategyscript.NewMockPublishedStrategyScriptRepository(controller)
	publishedStrategyScriptRepository.EXPECT().FindOne(gomock.Any(), gomock.Any()).
		Return(strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished).AnyTimes()

	kCandleRepository := kcandle.NewMockKCandleRepository(controller)
	tradingSymbolReader := NewMockTradingSymbolReader(controller)
	tradingSymbolReader.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).
		Return(tradingsymbol.TradingSymbol{Market: string(market.MarketCrypto)}, true, nil).AnyTimes()
	indicatorScriptProxy := NewMockIndicatorScriptProxy(controller)

	kCandleContractRepository := contractkcandle.NewMockKCandleContractRepository(controller)
	contractFundingRateSettlementRepository := contractmarketdata.NewMockContractFundingRateSettlementRepository(controller)
	contractFundingRateSettlementRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, nil).AnyTimes()
	contractFundingRateSettlementRepository.EXPECT().FindLatestBefore(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(contractmarketdata.ContractFundingRateSettlement{}, false, nil).AnyTimes()
	contractPositionStatisticRepository := contractmarketdata.NewMockContractPositionStatisticRepository(controller)
	contractPositionStatisticRepository.EXPECT().FindStatisticTimesInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, nil).AnyTimes()
	contractPositionStatisticRepository.EXPECT().FindAtTimes(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, nil).AnyTimes()
	contractIndicatorScriptProxy := NewMockContractIndicatorScriptProxy(controller)

	return contractIndicatorUnderTest{
		indicatorCalculationApplication: NewIndicatorCalculationApplication(
			strategyscript.NewStrategyScriptAccessUseCase(strategyScriptRepository, publishedStrategyScriptRepository),
			NewIndicatorCalculationService(
				kCandleRepository, kcandle.NewMockKCandleSummaryDayRepository(controller), tradingSymbolReader, indicatorScriptProxy, now, marketCatalog,
				queryMaxResults, nil),
			NewContractIndicatorCalculationService(
				kCandleContractRepository, contractkcandle.NewMockKCandleContractSummaryDayRepository(controller), contractFundingRateSettlementRepository, contractPositionStatisticRepository,
				contractIndicatorScriptProxy, contractorderflowtest.NoOrderFlow(t), now, marketCatalog, queryMaxResults, nil)),
		kCandleRepository:            kCandleRepository,
		indicatorScriptProxy:         indicatorScriptProxy,
		kCandleContractRepository:    kCandleContractRepository,
		contractIndicatorScriptProxy: contractIndicatorScriptProxy,
	}
}

func TestContractIndicatorCalculationRunsANamedContractScriptOverContractBars(t *testing.T) {
	fixture := newContractIndicatorUnderTest(t)
	fixture.kCandleContractRepository.EXPECT().
		FindLatestBefore(gomock.Any(), "BTCUSDT", indicatorCutoff, gomock.Any()).
		Return(contractkcandletest.StoredAt(at(9, 14), at(9, 13)), nil)
	fixture.contractIndicatorScriptProxy.EXPECT().
		Execute(gomock.Any(), "the contract script", gomock.Any(), gomock.Len(2), gomock.Any()).
		Return(map[string]IndicatorValueVo{position.SignalIndicatorKey: {Signal: position.SignalSell}}, nil)

	resultDto, err := fixture.indicatorCalculationApplication.CalculateContractIndicator(
		t.Context(), indicatorViewerID, namingStrategyScript(t, ownContractStrategyScriptID), indicatorRequest(2))

	require.NoError(t, err)
	assert.Equal(t, "sell", resultDto.Signal)
	assert.Equal(t, 2, resultDto.RequiredCandleCount)
	assert.Equal(t, 2, resultDto.UsedCandleCount)
}

func TestContractIndicatorCalculationRunsTheCallersOwnAlgorithmAsAContractScript(t *testing.T) {
	fixture := newContractIndicatorUnderTest(t)
	fixture.kCandleContractRepository.EXPECT().
		FindLatestBefore(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(contractkcandletest.StoredAt(at(9, 14)), nil)
	fixture.contractIndicatorScriptProxy.EXPECT().
		Execute(gomock.Any(), "my own contract script", gomock.Any(), gomock.Any(), gomock.Any()).
		Return(map[string]IndicatorValueVo{"funding": {Numbers: []float64{0.0001}}}, nil)

	resultDto, err := fixture.indicatorCalculationApplication.CalculateContractIndicator(
		t.Context(), indicatorViewerID, carrying(t, "my own contract script"), indicatorRequest(1))

	require.NoError(t, err)
	assert.Equal(t, []float64{0.0001}, resultDto.Values["funding"].Numbers)
}

func TestIndicatorCalculationRefusesAScriptNamedForTheOtherKindOfMarket(t *testing.T) {
	// Nothing is stubbed on storage or either script runner: a refusal that still
	// read the market or ran the script would fail here.
	t.Run("a spot script named for a contract calculation", func(t *testing.T) {
		fixture := newContractIndicatorUnderTest(t)

		_, err := fixture.indicatorCalculationApplication.CalculateContractIndicator(
			t.Context(), indicatorViewerID, namingStrategyScript(t, ownSpotStrategyScriptID), indicatorRequest(2))

		require.ErrorIs(t, err, strategyscript.ErrStrategyScriptMarketDataKindMismatch)
		assert.Contains(t, err.Error(), "這支策略腳本吃的是 K 線")
	})

	t.Run("a contract script named for a spot calculation", func(t *testing.T) {
		fixture := newContractIndicatorUnderTest(t)

		_, err := fixture.indicatorCalculationApplication.CalculateIndicator(
			t.Context(), indicatorViewerID, namingStrategyScript(t, ownContractStrategyScriptID), indicatorRequest(2))

		require.ErrorIs(t, err, strategyscript.ErrStrategyScriptMarketDataKindMismatch)
		assert.Contains(t, err.Error(), "這支策略腳本吃的是合約行情")
	})
}

func TestIndicatorCalculationStillRunsASpotScriptOverSpotCandles(t *testing.T) {
	fixture := newContractIndicatorUnderTest(t)
	fixture.kCandleRepository.EXPECT().
		FindLatestBefore(gomock.Any(), "BTCUSDT", indicatorCutoff, gomock.Any()).
		Return([]kcandle.KCandle{kCandleAt(at(9, 14), "100")}, nil)
	fixture.indicatorScriptProxy.EXPECT().
		Execute(gomock.Any(), "the spot script", gomock.Any(), gomock.Any(), gomock.Any()).
		Return(map[string]IndicatorValueVo{"ma": {Numbers: []float64{100}}}, nil)

	resultDto, err := fixture.indicatorCalculationApplication.CalculateIndicator(
		t.Context(), indicatorViewerID, namingStrategyScript(t, ownSpotStrategyScriptID), indicatorRequest(1))

	require.NoError(t, err)
	assert.Equal(t, []float64{100}, resultDto.Values["ma"].Numbers)
}

func TestContractIndicatorCalculationAnswersAStrangersUnpublishedScriptAsNotThere(t *testing.T) {
	fixture := newContractIndicatorUnderTest(t)

	_, err := fixture.indicatorCalculationApplication.CalculateContractIndicator(
		t.Context(), indicatorViewerID, namingStrategyScript(t, strangersUnpublishedContractScriptID),
		IndicatorCalculationRequestDto{Symbol: "BTCUSDT", StartTime: indicatorNow.Add(-time.Minute)})

	require.ErrorIs(t, err, strategyscript.ErrStrategyScriptNotFound)
	assert.NotErrorIs(t, err, strategyscript.ErrStrategyScriptMarketDataKindMismatch)
}

func TestContractIndicatorCalculationRefusesToGuessAStoredKindOfMarketItDoesNotKnow(t *testing.T) {
	fixture := newContractIndicatorUnderTest(t)

	_, err := fixture.indicatorCalculationApplication.CalculateContractIndicator(
		t.Context(), indicatorViewerID, namingStrategyScript(t, unrecognisedKindStrategyScriptID), indicatorRequest(1))

	require.Error(t, err)
	assert.Contains(t, err.Error(), "行情種類只能是")
}

// orderFlowToday is just past 09:15 on 2026-10-14, after the 09:14 minute's trades have settled on the live venue; the day before has ended, and its archive may or may not be out.
var orderFlowToday = time.Date(2026, 10, 14, 9, 15, 5, 0, time.UTC)

func orderFlowDay(month time.Month, day int) time.Time {
	return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC)
}

type orderFlowUnderTest struct {
	indicatorCalculationApplication *IndicatorCalculationApplication
	kCandleContractRepository       *contractkcandle.MockKCandleContractRepository
	summaryDayRepository            *contractkcandle.MockKCandleContractSummaryDayRepository
	contractIndicatorScriptProxy    *MockContractIndicatorScriptProxy
	tradeHistoryProxy               *contractorderflow.MockContractTradeHistoryProxy
	now                             *time.Time
	lock                            *sync.Mutex
	// footprintsSeen holds the footprints of every bar handed to the script, one list per run.
	footprintsSeen *[][]contractkcandle.OrderFlowFootprintVo
}

// newOrderFlowUnderTest wires the real contract calculation and order flow services; only storage, the clock, the script runner and the trade history are mocked.
func newOrderFlowUnderTest(t *testing.T, memoryBudgetBytes int64) orderFlowUnderTest {
	controller := gomock.NewController(t)
	now := orderFlowToday
	fixture := orderFlowUnderTest{
		kCandleContractRepository:    contractkcandle.NewMockKCandleContractRepository(controller),
		summaryDayRepository:         contractkcandle.NewMockKCandleContractSummaryDayRepository(controller),
		contractIndicatorScriptProxy: NewMockContractIndicatorScriptProxy(controller),
		tradeHistoryProxy:            contractorderflow.NewMockContractTradeHistoryProxy(controller),
		now:                          &now,
		lock:                         &sync.Mutex{},
		footprintsSeen:               &[][]contractkcandle.OrderFlowFootprintVo{},
	}
	readsTime := func() time.Time {
		fixture.lock.Lock()
		defer fixture.lock.Unlock()

		return *fixture.now
	}

	settlementRepository := contractmarketdata.NewMockContractFundingRateSettlementRepository(controller)
	settlementRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	settlementRepository.EXPECT().FindLatestBefore(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(contractmarketdata.ContractFundingRateSettlement{}, false, nil).AnyTimes()
	statisticRepository := contractmarketdata.NewMockContractPositionStatisticRepository(controller)
	statisticRepository.EXPECT().FindStatisticTimesInRange(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	statisticRepository.EXPECT().FindAtTimes(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	fixture.contractIndicatorScriptProxy.EXPECT().
		Execute(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain, bars []contractkcandle.ContractKCandleVo,
			_ strategyscript.StrategyScriptParametersDomain) (map[string]IndicatorValueVo, error) {
			footprints := make([]contractkcandle.OrderFlowFootprintVo, 0, len(bars))
			for _, bar := range bars {
				footprints = append(footprints, bar.Footprint)
			}
			fixture.lock.Lock()
			defer fixture.lock.Unlock()
			*fixture.footprintsSeen = append(*fixture.footprintsSeen, footprints)

			return map[string]IndicatorValueVo{"seen": {Numbers: []float64{1}}}, nil
		}).AnyTimes()

	marketCatalog := market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}})
	fixture.indicatorCalculationApplication = NewIndicatorCalculationApplication(
		strategyscript.NewStrategyScriptAccessUseCase(strategyscript.NewMockStrategyScriptRepository(controller),
			strategyscript.NewMockPublishedStrategyScriptRepository(controller)),
		nil,
		NewContractIndicatorCalculationService(
			fixture.kCandleContractRepository, fixture.summaryDayRepository, settlementRepository, statisticRepository,
			fixture.contractIndicatorScriptProxy,
			contractorderflow.NewContractOrderFlowUseCase(fixture.tradeHistoryProxy, readsTime,
				contractorderflow.NewContractOrderFlowMemory(memoryBudgetBytes)),
			readsTime, marketCatalog, 100_000, nil))

	return fixture
}

func (fixture orderFlowUnderTest) setNow(moment time.Time) {
	fixture.lock.Lock()
	defer fixture.lock.Unlock()
	*fixture.now = moment
}

// storesContractCandles answers every read from the stored contract K candles at those moments.
func (fixture orderFlowUnderTest) storesContractCandles(openTimes ...time.Time) {
	contractkcandletest.HoldingCandles(fixture.kCandleContractRepository, fixture.summaryDayRepository, "BTCUSDT",
		contractkcandletest.StoredAt(openTimes...))
}

func (fixture orderFlowUnderTest) lastFootprints() []contractkcandle.OrderFlowFootprintVo {
	fixture.lock.Lock()
	defer fixture.lock.Unlock()

	return (*fixture.footprintsSeen)[len(*fixture.footprintsSeen)-1]
}

// carryingOrderFlow is an unsaved contract algorithm declaring an order flow price step.
func carryingOrderFlow(t *testing.T, priceStep float64) strategyscript.RunSubjectDomain {
	t.Helper()

	runSubjectDomain, subjectError := strategyscript.NewRunSubjectDomain(0, "order flow script", "", []strategyscript.StrategyScriptParameterWriteDto{
		{Name: "寬", Kind: "orderFlowPriceStep", DefaultValue: priceStep},
	})
	require.NoError(t, subjectError)

	return runSubjectDomain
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

func TestTodaysBarsCarryFootprintsAtThisRunsPriceStep(t *testing.T) {
	fixture := newOrderFlowUnderTest(t, 1<<20)
	fixture.storesContractCandles(at14(9, 13), at14(9, 14))
	fixture.tradeHistoryProxy.EXPECT().
		VisitTradesBetween(gomock.Any(), "BTCUSDT", orderFlowDay(10, 14), at14(9, 15), gomock.Any()).
		DoAndReturn(liveHolding(buyerTrade(at14(9, 13).Add(10*time.Second), 84160)))
	requestDto := orderFlowRequest("1m", at14(9, 13), orderFlowToday)
	requestDto.ParameterValues = []strategyscript.StrategyScriptParameterValueDto{{Name: "寬", Value: 25}}

	_, err := fixture.indicatorCalculationApplication.CalculateContractIndicator(
		t.Context(), indicatorViewerID, carryingOrderFlow(t, 10), requestDto)

	require.NoError(t, err)
	assert.Equal(t, []contractkcandle.OrderFlowFootprintVo{
		{PriceStep: 25, Levels: []contractkcandle.OrderFlowPriceLevelVo{{Price: 84150, BuyVolume: 1, TradeCount: 1}}, Delta: 1, PointOfControl: 84150},
		{PriceStep: 25, Levels: []contractkcandle.OrderFlowPriceLevelVo{}},
	}, fixture.lastFootprints())
}

func TestAScriptWithoutAnOrderFlowPriceStepAsksForNoTrades(t *testing.T) {
	fixture := newOrderFlowUnderTest(t, 1<<20)
	fixture.storesContractCandles(at14(9, 14))

	_, err := fixture.indicatorCalculationApplication.CalculateContractIndicator(
		t.Context(), indicatorViewerID, carrying(t, "no order flow"), orderFlowRequest("1m", at14(9, 14), orderFlowToday))

	require.NoError(t, err)
	assert.Equal(t, []contractkcandle.OrderFlowFootprintVo{{}}, fixture.lastFootprints())
}

func TestEndedDaysComeFromTheirArchive(t *testing.T) {
	fixture := newOrderFlowUnderTest(t, 1<<20)
	days := make([]time.Time, 0, 10)
	for day := 1; day <= 10; day++ {
		days = append(days, orderFlowDay(10, day))
		fixture.tradeHistoryProxy.EXPECT().VisitDailyTrades(gomock.Any(), "BTCUSDT", orderFlowDay(10, day), gomock.Any()).
			DoAndReturn(archiveHolding(buyerTrade(orderFlowDay(10, day).Add(time.Hour), int64(100*day))))
	}
	fixture.storesContractCandles(days...)

	_, err := fixture.indicatorCalculationApplication.CalculateContractIndicator(
		t.Context(), indicatorViewerID, carryingOrderFlow(t, 10), orderFlowRequest("1d", orderFlowDay(10, 1), orderFlowDay(10, 11)))

	require.NoError(t, err)
	footprints := fixture.lastFootprints()
	require.Len(t, footprints, 10)
	assert.Equal(t, 100.0, footprints[0].PointOfControl)
	assert.Equal(t, 1000.0, footprints[9].PointOfControl)
}

func TestYesterdayWithoutItsArchiveYetIsReadLive(t *testing.T) {
	fixture := newOrderFlowUnderTest(t, 1<<20)
	lateYesterday := orderFlowDay(10, 13).Add(23 * time.Hour)
	fixture.storesContractCandles(lateYesterday)
	fixture.tradeHistoryProxy.EXPECT().VisitDailyTrades(gomock.Any(), "BTCUSDT", orderFlowDay(10, 13), gomock.Any()).
		Return(false, nil)
	fixture.tradeHistoryProxy.EXPECT().
		VisitTradesBetween(gomock.Any(), "BTCUSDT", orderFlowDay(10, 13), orderFlowDay(10, 14), gomock.Any()).
		DoAndReturn(liveHolding(buyerTrade(lateYesterday.Add(time.Minute), 84160)))

	_, err := fixture.indicatorCalculationApplication.CalculateContractIndicator(
		t.Context(), indicatorViewerID, carryingOrderFlow(t, 10), orderFlowRequest("1h", lateYesterday, orderFlowDay(10, 14)))

	require.NoError(t, err)
	assert.Equal(t, 84160.0, fixture.lastFootprints()[0].PointOfControl)
}

func TestAnOlderDayWithoutAnArchiveCannotBeRead(t *testing.T) {
	fixture := newOrderFlowUnderTest(t, 1<<20)
	fixture.storesContractCandles(orderFlowDay(10, 11).Add(22 * time.Hour))
	fixture.tradeHistoryProxy.EXPECT().VisitDailyTrades(gomock.Any(), "BTCUSDT", orderFlowDay(10, 11), gomock.Any()).
		Return(false, nil)

	_, err := fixture.indicatorCalculationApplication.CalculateContractIndicator(
		t.Context(), indicatorViewerID, carryingOrderFlow(t, 10),
		orderFlowRequest("1h", orderFlowDay(10, 11).Add(22*time.Hour), orderFlowDay(10, 11).Add(23*time.Hour)))

	require.ErrorIs(t, err, contractorderflow.ErrContractOrderFlowUnavailable)
	assert.Contains(t, err.Error(), "讀不到訂單流：BTCUSDT 的 2026-10-11 歷史檔不存在")
}

func TestATradeHistoryThatWillNotAnswerFailsTheWholeCalculation(t *testing.T) {
	fixture := newOrderFlowUnderTest(t, 1<<20)
	fixture.storesContractCandles(orderFlowDay(10, 12))
	fixture.tradeHistoryProxy.EXPECT().VisitDailyTrades(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(false, errors.New("archive answered 503"))

	_, err := fixture.indicatorCalculationApplication.CalculateContractIndicator(
		t.Context(), indicatorViewerID, carryingOrderFlow(t, 10), orderFlowRequest("1h", orderFlowDay(10, 12), orderFlowDay(10, 12).Add(time.Hour)))

	require.ErrorIs(t, err, contractorderflow.ErrContractOrderFlowUnavailable)
	assert.Contains(t, err.Error(), "讀不到訂單流：archive answered 503")
	assert.Empty(t, *fixture.footprintsSeen, "算式一次都沒有執行")
}

func TestOrderFlowPastThirtyOneDaysIsRefusedBeforeAskingForAnyTrade(t *testing.T) {
	fixture := newOrderFlowUnderTest(t, 1<<20)
	days := make([]time.Time, 0, 32)
	for offset := range 32 {
		days = append(days, orderFlowDay(9, 1).AddDate(0, 0, offset))
	}
	fixture.storesContractCandles(days...)

	_, err := fixture.indicatorCalculationApplication.CalculateContractIndicator(
		t.Context(), indicatorViewerID, carryingOrderFlow(t, 10), orderFlowRequest("1d", orderFlowDay(9, 1), orderFlowDay(10, 3)))

	require.ErrorIs(t, err, contractorderflow.ErrContractOrderFlowRefused)
	assert.Contains(t, err.Error(), "訂單流一次至多涵蓋 31 天")
}

func TestARememberedDayIsNotFetchedAgainUnlessThePriceStepChanges(t *testing.T) {
	fixture := newOrderFlowUnderTest(t, 1<<20)
	fixture.storesContractCandles(orderFlowDay(10, 12))
	fixture.tradeHistoryProxy.EXPECT().VisitDailyTrades(gomock.Any(), "BTCUSDT", orderFlowDay(10, 12), gomock.Any()).
		DoAndReturn(archiveHolding(buyerTrade(orderFlowDay(10, 12), 84160))).Times(2)
	requestDto := orderFlowRequest("1h", orderFlowDay(10, 12), orderFlowDay(10, 12).Add(time.Hour))

	for range 2 {
		_, err := fixture.indicatorCalculationApplication.CalculateContractIndicator(
			t.Context(), indicatorViewerID, carryingOrderFlow(t, 10), requestDto)
		require.NoError(t, err)
	}
	first := (*fixture.footprintsSeen)[0]
	second := (*fixture.footprintsSeen)[1]
	_, err := fixture.indicatorCalculationApplication.CalculateContractIndicator(
		t.Context(), indicatorViewerID, carryingOrderFlow(t, 25), requestDto)

	require.NoError(t, err)
	assert.Equal(t, first, second)
	assert.Equal(t, 84150.0, fixture.lastFootprints()[0].PointOfControl)
}

func TestTodayOnlyAsksForTheMinutesNotYetRemembered(t *testing.T) {
	fixture := newOrderFlowUnderTest(t, 1<<20)
	fixture.storesContractCandles(at14(9, 10), at14(9, 14), at14(9, 19))
	gomock.InOrder(
		fixture.tradeHistoryProxy.EXPECT().
			VisitTradesBetween(gomock.Any(), "BTCUSDT", orderFlowDay(10, 14), at14(9, 15), gomock.Any()).
			DoAndReturn(liveHolding(buyerTrade(at14(9, 10), 100))),
		fixture.tradeHistoryProxy.EXPECT().
			VisitTradesBetween(gomock.Any(), "BTCUSDT", at14(9, 15), at14(9, 20), gomock.Any()).
			DoAndReturn(liveHolding(buyerTrade(at14(9, 19), 200))),
	)

	_, firstError := fixture.indicatorCalculationApplication.CalculateContractIndicator(
		t.Context(), indicatorViewerID, carryingOrderFlow(t, 10), orderFlowRequest("5m", at14(9, 10), at14(9, 15)))
	fixture.setNow(at14(9, 20).Add(5 * time.Second))
	_, secondError := fixture.indicatorCalculationApplication.CalculateContractIndicator(
		t.Context(), indicatorViewerID, carryingOrderFlow(t, 10), orderFlowRequest("5m", at14(9, 10), at14(9, 20)))

	require.NoError(t, firstError)
	require.NoError(t, secondError)
	footprints := fixture.lastFootprints()
	require.Len(t, footprints, 2)
	assert.Equal(t, 100.0, footprints[0].PointOfControl)
	assert.Equal(t, 200.0, footprints[1].PointOfControl)
}

func TestOrderFlowNotGatheredInTimeIsNotReadyAndKeepsItsWholeMinutes(t *testing.T) {
	fixture := newOrderFlowUnderTest(t, 1<<20)
	fixture.storesContractCandles(at14(9, 14))
	gomock.InOrder(
		fixture.tradeHistoryProxy.EXPECT().
			VisitTradesBetween(gomock.Any(), "BTCUSDT", orderFlowDay(10, 14), at14(9, 15), gomock.Any()).
			DoAndReturn(func(executionContext context.Context, _ string, _ time.Time, _ time.Time, visit tradeVisit) error {
				visit(buyerTrade(at14(0, 0).Add(30*time.Second), 100))
				visit(buyerTrade(at14(0, 5).Add(10*time.Second), 100))
				<-executionContext.Done()

				return executionContext.Err()
			}),
		// 00:05 had only begun when time ran out, so it is asked for again.
		fixture.tradeHistoryProxy.EXPECT().
			VisitTradesBetween(gomock.Any(), "BTCUSDT", at14(0, 5), at14(9, 15), gomock.Any()).
			Return(nil),
	)
	requestDto := orderFlowRequest("1m", at14(9, 14), orderFlowToday)
	requestDto.OrderFlowPreparationAllowance = 50 * time.Millisecond

	_, notReadyError := fixture.indicatorCalculationApplication.CalculateContractIndicator(
		t.Context(), indicatorViewerID, carryingOrderFlow(t, 10), requestDto)
	_, laterError := fixture.indicatorCalculationApplication.CalculateContractIndicator(
		t.Context(), indicatorViewerID, carryingOrderFlow(t, 10), requestDto)

	require.ErrorIs(t, notReadyError, contractorderflow.ErrContractOrderFlowNotReady)
	assert.Contains(t, notReadyError.Error(), "訂單流還沒備齊：50ms 內沒能備齊")
	assert.NoError(t, laterError)
}

func TestACallerThatStopsWaitingIsToldSoNotThatOrderFlowIsLate(t *testing.T) {
	fixture := newOrderFlowUnderTest(t, 1<<20)
	fixture.storesContractCandles(at14(9, 14))
	callerContext, stopCalling := context.WithCancel(t.Context())
	fixture.tradeHistoryProxy.EXPECT().VisitTradesBetween(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(executionContext context.Context, _ string, _ time.Time, _ time.Time, _ tradeVisit) error {
			stopCalling()
			<-executionContext.Done()

			return executionContext.Err()
		})
	requestDto := orderFlowRequest("1m", at14(9, 14), orderFlowToday)
	requestDto.OrderFlowPreparationAllowance = time.Minute

	_, err := fixture.indicatorCalculationApplication.CalculateContractIndicator(
		callerContext, indicatorViewerID, carryingOrderFlow(t, 10), requestDto)

	require.ErrorIs(t, err, context.Canceled)
	assert.NotErrorIs(t, err, contractorderflow.ErrContractOrderFlowNotReady)
}

func TestTwoRunsNeedingTheSameDayFetchItOnce(t *testing.T) {
	fixture := newOrderFlowUnderTest(t, 1<<20)
	fixture.storesContractCandles(orderFlowDay(10, 12))
	fixture.tradeHistoryProxy.EXPECT().VisitDailyTrades(gomock.Any(), "BTCUSDT", orderFlowDay(10, 12), gomock.Any()).
		DoAndReturn(func(_ context.Context, _ string, _ time.Time, visit tradeVisit) (bool, error) {
			time.Sleep(50 * time.Millisecond)
			visit(buyerTrade(orderFlowDay(10, 12), 100))

			return true, nil
		}).Times(1)
	requestDto := orderFlowRequest("1h", orderFlowDay(10, 12), orderFlowDay(10, 12).Add(time.Hour))

	waitGroup := sync.WaitGroup{}
	errs := make([]error, 2)
	for runIndex := range 2 {
		waitGroup.Go(func() {
			_, errs[runIndex] = fixture.indicatorCalculationApplication.CalculateContractIndicator(
				context.Background(), indicatorViewerID, carryingOrderFlow(t, 10), requestDto)
		})
	}
	waitGroup.Wait()

	assert.NoError(t, errs[0])
	assert.NoError(t, errs[1])
}

func TestTheLeastRecentlyUsedDayIsForgottenWhenMemoryIsFull(t *testing.T) {
	// Room for two days holding one traded minute each, not three.
	fixture := newOrderFlowUnderTest(t, 450)
	first, second, third := orderFlowDay(10, 10), orderFlowDay(10, 11), orderFlowDay(10, 12)
	fixture.storesContractCandles(first, second, third)
	fetches := map[time.Time]int{}
	fixture.tradeHistoryProxy.EXPECT().VisitDailyTrades(gomock.Any(), "BTCUSDT", gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, _ string, day time.Time, visit tradeVisit) (bool, error) {
			fetches[day]++
			visit(buyerTrade(day, 100))

			return true, nil
		}).AnyTimes()

	// The first day is used again just before the third arrives, so the second is the one forgotten.
	for _, day := range []time.Time{first, second, first, third, first, second} {
		_, err := fixture.indicatorCalculationApplication.CalculateContractIndicator(
			t.Context(), indicatorViewerID, carryingOrderFlow(t, 10), orderFlowRequest("1h", day, day.Add(time.Hour)))
		require.NoError(t, err)
	}

	assert.Equal(t, map[time.Time]int{first: 1, second: 2, third: 1}, fetches)
}

func TestADayLargerThanTheWholeMemoryIsNeverKept(t *testing.T) {
	fixture := newOrderFlowUnderTest(t, 100)
	fixture.storesContractCandles(orderFlowDay(10, 12))
	fixture.tradeHistoryProxy.EXPECT().VisitDailyTrades(gomock.Any(), "BTCUSDT", orderFlowDay(10, 12), gomock.Any()).
		DoAndReturn(archiveHolding(buyerTrade(orderFlowDay(10, 12), 100))).Times(2)
	requestDto := orderFlowRequest("1h", orderFlowDay(10, 12), orderFlowDay(10, 12).Add(time.Hour))

	for range 2 {
		_, err := fixture.indicatorCalculationApplication.CalculateContractIndicator(
			t.Context(), indicatorViewerID, carryingOrderFlow(t, 10), requestDto)
		require.NoError(t, err)
	}
}

func at14(hour int, minute int) time.Time {
	return time.Date(2026, 10, 14, hour, minute, 0, 0, time.UTC)
}

func TestADayWhoseArchiveBreaksHalfwayIsNotRemembered(t *testing.T) {
	fixture := newOrderFlowUnderTest(t, 1<<20)
	fixture.storesContractCandles(orderFlowDay(10, 12))
	gomock.InOrder(
		fixture.tradeHistoryProxy.EXPECT().VisitDailyTrades(gomock.Any(), "BTCUSDT", orderFlowDay(10, 12), gomock.Any()).
			DoAndReturn(func(_ context.Context, _ string, _ time.Time, visit tradeVisit) (bool, error) {
				visit(buyerTrade(orderFlowDay(10, 12), 100))

				return false, errors.New("connection reset halfway through the file")
			}),
		fixture.tradeHistoryProxy.EXPECT().VisitDailyTrades(gomock.Any(), "BTCUSDT", orderFlowDay(10, 12), gomock.Any()).
			DoAndReturn(archiveHolding(buyerTrade(orderFlowDay(10, 12), 200))),
	)
	requestDto := orderFlowRequest("1h", orderFlowDay(10, 12), orderFlowDay(10, 12).Add(time.Hour))

	_, brokenError := fixture.indicatorCalculationApplication.CalculateContractIndicator(
		t.Context(), indicatorViewerID, carryingOrderFlow(t, 10), requestDto)
	_, laterError := fixture.indicatorCalculationApplication.CalculateContractIndicator(
		t.Context(), indicatorViewerID, carryingOrderFlow(t, 10), requestDto)

	require.ErrorIs(t, brokenError, contractorderflow.ErrContractOrderFlowUnavailable)
	require.NoError(t, laterError)
	assert.Equal(t, 200.0, fixture.lastFootprints()[0].PointOfControl, "第二次整份重拿，半份不留")
}

func TestARunWaitingBehindAnotherForTheSameDayStillStopsWhenItsOwnTimeRunsOut(t *testing.T) {
	fixture := newOrderFlowUnderTest(t, 1<<20)
	fixture.storesContractCandles(orderFlowDay(10, 12))
	releaseFirst := make(chan struct{})
	firstStarted := make(chan struct{})
	fixture.tradeHistoryProxy.EXPECT().VisitDailyTrades(gomock.Any(), "BTCUSDT", orderFlowDay(10, 12), gomock.Any()).
		DoAndReturn(func(_ context.Context, _ string, _ time.Time, _ tradeVisit) (bool, error) {
			close(firstStarted)
			<-releaseFirst

			return true, nil
		}).Times(1)
	requestDto := orderFlowRequest("1h", orderFlowDay(10, 12), orderFlowDay(10, 12).Add(time.Hour))
	firstDone := make(chan struct{})
	go func() {
		defer close(firstDone)
		_, _ = fixture.indicatorCalculationApplication.CalculateContractIndicator(
			context.Background(), indicatorViewerID, carryingOrderFlow(t, 10), requestDto)
	}()
	<-firstStarted

	boundedRequest := requestDto
	boundedRequest.OrderFlowPreparationAllowance = 50 * time.Millisecond
	startedAt := time.Now()
	_, waitingError := fixture.indicatorCalculationApplication.CalculateContractIndicator(
		t.Context(), indicatorViewerID, carryingOrderFlow(t, 10), boundedRequest)
	close(releaseFirst)
	<-firstDone

	require.ErrorIs(t, waitingError, contractorderflow.ErrContractOrderFlowNotReady)
	assert.Less(t, time.Since(startedAt), 2*time.Second)
}

func TestTheLastMinuteIsNotReadBeforeItsTradesHaveSettled(t *testing.T) {
	fixture := newOrderFlowUnderTest(t, 1<<20)
	// Right on the close of 09:14: its last instant's trades may not be on the live venue yet.
	fixture.setNow(at14(9, 15))
	fixture.storesContractCandles(at14(9, 14))
	requestDto := orderFlowRequest("1m", at14(9, 14), at14(9, 15))
	requestDto.OrderFlowPreparationAllowance = 50 * time.Millisecond

	_, err := fixture.indicatorCalculationApplication.CalculateContractIndicator(
		t.Context(), indicatorViewerID, carryingOrderFlow(t, 10), requestDto)

	// The trade history mock expects nothing: being asked before the trades settled fails the test.
	require.ErrorIs(t, err, contractorderflow.ErrContractOrderFlowNotReady)
}

func TestAVenueConnectionTimingOutIsTheVenueFailingNotTheAllowance(t *testing.T) {
	fixture := newOrderFlowUnderTest(t, 1<<20)
	fixture.storesContractCandles(orderFlowDay(10, 12))
	fixture.tradeHistoryProxy.EXPECT().VisitDailyTrades(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(false, fmt.Errorf("read trade archive: %w", context.DeadlineExceeded))
	requestDto := orderFlowRequest("1h", orderFlowDay(10, 12), orderFlowDay(10, 12).Add(time.Hour))
	requestDto.OrderFlowPreparationAllowance = time.Minute

	_, err := fixture.indicatorCalculationApplication.CalculateContractIndicator(
		t.Context(), indicatorViewerID, carryingOrderFlow(t, 10), requestDto)

	require.ErrorIs(t, err, contractorderflow.ErrContractOrderFlowUnavailable)
	assert.NotErrorIs(t, err, contractorderflow.ErrContractOrderFlowNotReady)
}
