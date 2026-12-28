package contractkcandle

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

var (
	statisticSyncAt      = time.Date(2026, 9, 25, 10, 0, 0, 0, time.UTC)
	statisticDayOne      = time.Date(2026, 9, 24, 0, 0, 0, 0, time.UTC)
	statisticDayTwo      = time.Date(2026, 9, 25, 0, 0, 0, 0, time.UTC)
	errArchiveUnreadable = errors.New("position statistic archive answered 500")
	errStatisticsBroken  = errors.New("statistics storage went away")
)

func archivedAt(statisticTime time.Time) contractmarketdata.ContractPositionStatisticArchiveVo {
	return contractmarketdata.ContractPositionStatisticArchiveVo{
		Symbol:                          "BTCUSDT",
		StatisticTime:                   statisticTime,
		OpenInterest:                    decimal.NewNullDecimal(decimal.RequireFromString("106479.865")),
		OpenInterestValue:               decimal.NewNullDecimal(decimal.RequireFromString("9262820059.48")),
		AccountLongShortRatio:           decimal.NewNullDecimal(decimal.RequireFromString("3")),
		TopTraderPositionLongShortRatio: decimal.NewNullDecimal(decimal.RequireFromString("1")),
	}
}

func archivedWholeDay(day time.Time) []contractmarketdata.ContractPositionStatisticArchiveVo {
	statistics := make([]contractmarketdata.ContractPositionStatisticArchiveVo, 0, 288)
	for index := range 288 {
		statistics = append(statistics, archivedAt(day.Add(time.Duration(index)*5*time.Minute)))
	}

	return statistics
}

// contractSyncRunWrites records every run write in order, so a case can inspect what the run said mid-walk.
type contractSyncRunWrites struct {
	lock   *sync.Mutex
	writes *[]ContractKCandleHistorySyncRun
	ended  chan ContractKCandleHistorySyncRun
}

func (c contractIngestionUnderTest) keepsEveryContractSyncRunWrite() contractSyncRunWrites {
	runWrites := contractSyncRunWrites{
		lock:   &sync.Mutex{},
		writes: &[]ContractKCandleHistorySyncRun{},
		ended:  make(chan ContractKCandleHistorySyncRun, 1),
	}
	c.syncRunRepository.EXPECT().Save(mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ context.Context, syncRun ContractKCandleHistorySyncRun,
		) (ContractKCandleHistorySyncRun, error) {
			if syncRun.ID == 0 {
				syncRun.ID = 1
			}
			runWrites.lock.Lock()
			*runWrites.writes = append(*runWrites.writes, syncRun)
			runWrites.lock.Unlock()
			if syncRun.FinishedAt != nil {
				runWrites.ended <- syncRun
			}

			return syncRun, nil
		}).Maybe()

	return runWrites
}

func (c contractSyncRunWrites) latest() ContractKCandleHistorySyncRun {
	c.lock.Lock()
	defer c.lock.Unlock()

	return (*c.writes)[len(*c.writes)-1]
}

func (c contractSyncRunWrites) first() ContractKCandleHistorySyncRun {
	c.lock.Lock()
	defer c.lock.Unlock()

	return (*c.writes)[0]
}

func (c contractSyncRunWrites) awaitEnding(t *testing.T) ContractKCandleHistorySyncRun {
	t.Helper()

	select {
	case endedRun := <-c.ended:
		return endedRun
	case <-time.After(5 * time.Second):
		t.Fatal("合約歷史同步沒有收尾")

		return ContractKCandleHistorySyncRun{}
	}
}

// candlesAlreadyWhole makes the candle half ask nothing, so a case is only about the statistics.
func (c contractIngestionUnderTest) candlesAlreadyWhole() {
	c.contractKCandleRepository.EXPECT().
		CountInRange(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(1000000, nil).Maybe()
}

func (c contractIngestionUnderTest) holdingStatistics(day time.Time, heldCount int) {
	c.statisticRepository.EXPECT().
		CountInRange(mock.Anything, "BTCUSDT", day, day.Add(23*time.Hour+55*time.Minute)).
		Return(heldCount, nil).Maybe()
}

func (c contractIngestionUnderTest) archiveAnswers(
	day time.Time, statistics []contractmarketdata.ContractPositionStatisticArchiveVo, found bool, err error,
) {
	c.archiveProxy.EXPECT().
		FetchDailyPositionStatistics(mock.Anything, "BTCUSDT", day).Return(statistics, found, err).Once()
}

func (c contractIngestionUnderTest) startSyncing(t *testing.T, lookbackDays int) ContractKCandleHistorySyncRunDto {
	t.Helper()

	startedRun, err := c.useCase.StartSymbolHistorySync(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: lookbackDays},
		contractHistoryCeilingDays)
	require.NoError(t, err)

	return startedRun
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncSaysHowManyDaysOfStatisticsItWillWalk(t *testing.T) {
	testCases := []struct {
		name             string
		lookbackDays     int
		expectedDayCount int
	}{
		{name: "回溯 180 天", lookbackDays: 180, expectedDayCount: 181},
		{name: "回溯 1 天", lookbackDays: 1, expectedDayCount: 2},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newContractIngestionUnderTest(t, statisticSyncAt)
			underTest.registered("BTCUSDT")
			underTest.candlesAlreadyWhole()
			runWrites := underTest.keepsEveryContractSyncRunWrite()

			startedRun := underTest.startSyncing(t, testCase.lookbackDays)

			assert.Equal(t, testCase.expectedDayCount, startedRun.PositionStatistic.TotalDays)
			assert.Equal(t, testCase.expectedDayCount, runWrites.first().PositionStatisticTotalDays)
			endedRun := runWrites.awaitEnding(t)
			assert.Equal(t, testCase.expectedDayCount, endedRun.PositionStatisticTotalDays)
		})
	}
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncFillsADayOfStatisticsInFromTheArchive(t *testing.T) {
	underTest := newContractHistorySyncUnderTest(t, statisticSyncAt)
	underTest.registered("BTCUSDT")
	underTest.candlesAlreadyWhole()
	runWrites := underTest.keepsEveryContractSyncRunWrite()
	underTest.holdingStatistics(statisticDayOne, 0)
	underTest.holdingStatistics(statisticDayTwo, 0)
	underTest.archiveAnswers(statisticDayOne, archivedWholeDay(statisticDayOne), true, nil)
	underTest.archiveAnswers(statisticDayTwo, nil, false, nil)
	savedStatistics := make([]contractmarketdata.ContractPositionStatistic, 0)
	underTest.statisticRepository.EXPECT().SaveAllIfAbsent(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, statistics []contractmarketdata.ContractPositionStatistic) (int, error) {
			savedStatistics = append(savedStatistics, statistics...)

			return len(statistics), nil
		}).Once()

	underTest.startSyncing(t, 1)

	endedRun := runWrites.awaitEnding(t)
	assert.Equal(t, string(kcandle.KCandleHistorySyncSucceeded), endedRun.Status)
	require.Len(t, savedStatistics, 288)
	assert.Equal(t, statisticDayOne, savedStatistics[0].StatisticTime)
	// A ratio of 3 is three parts long in every four, and 1 is half and half.
	assert.True(t, decimal.RequireFromString("0.75").Equal(savedStatistics[0].AccountLongShare))
	assert.True(t, decimal.RequireFromString("0.25").Equal(savedStatistics[0].AccountShortShare))
	assert.True(t, decimal.RequireFromString("0.5").Equal(savedStatistics[0].TopTraderPositionLongShare))
	assert.Equal(t, 288, endedRun.PositionStatisticStoredCount)
	assert.Equal(t, 0, endedRun.PositionStatisticSkippedCount)
	assert.Equal(t, 2, endedRun.PositionStatisticCompletedDays)
	assert.Empty(t, endedRun.PositionStatisticFetchFailureReason)
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncDoesNotAskTheArchiveAboutADayItHoldsWhole(t *testing.T) {
	underTest := newContractHistorySyncUnderTest(t, statisticSyncAt)
	underTest.registered("BTCUSDT")
	underTest.candlesAlreadyWhole()
	runWrites := underTest.keepsEveryContractSyncRunWrite()
	underTest.holdingStatistics(statisticDayOne, 288)
	underTest.holdingStatistics(statisticDayTwo, 0)
	underTest.archiveAnswers(statisticDayTwo, nil, false, nil)

	underTest.startSyncing(t, 1)

	endedRun := runWrites.awaitEnding(t)
	assert.Equal(t, 2, endedRun.PositionStatisticCompletedDays)
	assert.Equal(t, 0, endedRun.PositionStatisticStoredCount)
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncStoresOnlyTheStatisticsADayIsMissing(t *testing.T) {
	underTest := newContractHistorySyncUnderTest(t, statisticSyncAt)
	underTest.registered("BTCUSDT")
	underTest.candlesAlreadyWhole()
	runWrites := underTest.keepsEveryContractSyncRunWrite()
	underTest.holdingStatistics(statisticDayOne, 287)
	underTest.holdingStatistics(statisticDayTwo, 288)
	underTest.archiveAnswers(statisticDayOne, archivedWholeDay(statisticDayOne), true, nil)
	// Storage keeps what it already holds and says how many it added: the one missing.
	underTest.statisticRepository.EXPECT().SaveAllIfAbsent(mock.Anything, mock.MatchedBy(func(contractPositionStatistics []contractmarketdata.ContractPositionStatistic) bool {
		return len(contractPositionStatistics) == 288
	})).Return(1, nil).Once()

	underTest.startSyncing(t, 1)

	endedRun := runWrites.awaitEnding(t)
	assert.Equal(t, 1, endedRun.PositionStatisticStoredCount)
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncSkipsTheArchivedStatisticsThatBreakARule(t *testing.T) {
	negativeRatio := archivedAt(statisticDayOne.Add(5 * time.Minute))
	negativeRatio.AccountLongShortRatio = decimal.NewNullDecimal(decimal.RequireFromString("-1"))
	missingTopTrader := archivedAt(statisticDayOne.Add(10 * time.Minute))
	missingTopTrader.TopTraderPositionLongShortRatio = decimal.NullDecimal{}
	negativeOpenInterest := archivedAt(statisticDayOne.Add(15 * time.Minute))
	negativeOpenInterest.OpenInterest = decimal.NewNullDecimal(decimal.RequireFromString("-1"))
	offTheGrid := archivedAt(statisticDayOne.Add(18 * time.Minute))

	underTest := newContractHistorySyncUnderTest(t, statisticSyncAt)
	underTest.registered("BTCUSDT")
	underTest.candlesAlreadyWhole()
	runWrites := underTest.keepsEveryContractSyncRunWrite()
	underTest.holdingStatistics(statisticDayOne, 0)
	underTest.holdingStatistics(statisticDayTwo, 288)
	underTest.archiveAnswers(statisticDayOne, []contractmarketdata.ContractPositionStatisticArchiveVo{
		archivedAt(statisticDayOne), negativeRatio, missingTopTrader, negativeOpenInterest, offTheGrid,
	}, true, nil)
	underTest.statisticRepository.EXPECT().SaveAllIfAbsent(mock.Anything, mock.MatchedBy(func(contractPositionStatistics []contractmarketdata.ContractPositionStatistic) bool {
		return len(contractPositionStatistics) == 1
	})).Return(1, nil).Once()

	underTest.startSyncing(t, 1)

	endedRun := runWrites.awaitEnding(t)
	assert.Equal(t, string(kcandle.KCandleHistorySyncSucceeded), endedRun.Status)
	assert.Equal(t, 1, endedRun.PositionStatisticStoredCount)
	assert.Equal(t, 4, endedRun.PositionStatisticSkippedCount)
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncPassesTheDaysTheArchiveHasNoFileFor(t *testing.T) {
	underTest := newContractHistorySyncUnderTest(t, statisticSyncAt)
	underTest.registered("BTCUSDT")
	underTest.candlesAlreadyWhole()
	runWrites := underTest.keepsEveryContractSyncRunWrite()
	underTest.holdingStatistics(statisticDayOne, 0)
	underTest.holdingStatistics(statisticDayTwo, 0)
	underTest.archiveAnswers(statisticDayOne, nil, false, nil)
	underTest.archiveAnswers(statisticDayTwo, nil, false, nil)

	underTest.startSyncing(t, 1)

	endedRun := runWrites.awaitEnding(t)
	assert.Equal(t, string(kcandle.KCandleHistorySyncSucceeded), endedRun.Status)
	assert.Equal(t, 0, endedRun.PositionStatisticStoredCount)
	assert.Equal(t, 2, endedRun.PositionStatisticCompletedDays)
	assert.Empty(t, endedRun.PositionStatisticFetchFailureReason)
	assert.Empty(t, endedRun.FailureReason)
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncStopsTheStatisticsWhenTheArchiveRefusesWithoutFailingTheRun(t *testing.T) {
	underTest := newContractHistorySyncUnderTest(t, statisticSyncAt)
	underTest.registered("BTCUSDT")
	underTest.candlesAlreadyWhole()
	runWrites := underTest.keepsEveryContractSyncRunWrite()
	days := make([]time.Time, 0, 5)
	for dayIndex := range 5 {
		day := time.Date(2026, 9, 21+dayIndex, 0, 0, 0, 0, time.UTC)
		days = append(days, day)
		underTest.holdingStatistics(day, 0)
	}
	underTest.archiveAnswers(days[0], nil, false, nil)
	underTest.archiveAnswers(days[1], nil, false, nil)
	underTest.archiveAnswers(days[2], nil, false, errArchiveUnreadable)

	underTest.startSyncing(t, 4)

	endedRun := runWrites.awaitEnding(t)
	assert.Equal(t, string(kcandle.KCandleHistorySyncSucceeded), endedRun.Status)
	assert.Empty(t, endedRun.FailureReason)
	assert.Equal(t, 5, endedRun.PositionStatisticTotalDays)
	assert.Equal(t, 2, endedRun.PositionStatisticCompletedDays)
	assert.Contains(t, endedRun.PositionStatisticFetchFailureReason, errArchiveUnreadable.Error())
	assert.Empty(t, endedRun.FetchFailureReason)
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncStillFillsTheStatisticsInWhenTheCandleSourceRefuses(t *testing.T) {
	underTest := newContractHistorySyncUnderTest(t, statisticSyncAt)
	underTest.registered("BTCUSDT")
	runWrites := underTest.keepsEveryContractSyncRunWrite()
	underTest.contractKCandleRepository.EXPECT().
		CountInRange(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(0, nil).Maybe()
	underTest.marketDataProxy.EXPECT().FetchKCandles(mock.Anything, mock.Anything).
		Return(nil, errSourceUnreachable).Maybe()
	underTest.holdingStatistics(statisticDayOne, 0)
	underTest.holdingStatistics(statisticDayTwo, 0)
	underTest.archiveAnswers(statisticDayOne, nil, false, nil)
	underTest.archiveAnswers(statisticDayTwo, nil, false, nil)

	underTest.startSyncing(t, 1)

	endedRun := runWrites.awaitEnding(t)
	assert.Equal(t, string(kcandle.KCandleHistorySyncSucceeded), endedRun.Status)
	assert.Contains(t, endedRun.FetchFailureReason, errSourceUnreachable.Error())
	assert.Equal(t, 2, endedRun.PositionStatisticCompletedDays)
	assert.Empty(t, endedRun.PositionStatisticFetchFailureReason)
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncKeepsTheTwoSourcesRefusalsApart(t *testing.T) {
	underTest := newContractHistorySyncUnderTest(t, statisticSyncAt)
	underTest.registered("BTCUSDT")
	runWrites := underTest.keepsEveryContractSyncRunWrite()
	underTest.contractKCandleRepository.EXPECT().
		CountInRange(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(0, nil).Maybe()
	underTest.marketDataProxy.EXPECT().FetchKCandles(mock.Anything, mock.Anything).
		Return(nil, errSourceUnreachable).Maybe()
	underTest.holdingStatistics(statisticDayOne, 0)
	underTest.archiveAnswers(statisticDayOne, nil, false, errArchiveUnreadable)

	underTest.startSyncing(t, 1)

	endedRun := runWrites.awaitEnding(t)
	assert.Equal(t, string(kcandle.KCandleHistorySyncSucceeded), endedRun.Status)
	assert.Contains(t, endedRun.FetchFailureReason, errSourceUnreachable.Error())
	assert.NotContains(t, endedRun.FetchFailureReason, errArchiveUnreadable.Error())
	assert.Contains(t, endedRun.PositionStatisticFetchFailureReason, errArchiveUnreadable.Error())
	assert.NotContains(t, endedRun.PositionStatisticFetchFailureReason, errSourceUnreachable.Error())
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncFailsTheRunWhenStatisticStorageBreaks(t *testing.T) {
	testCases := []struct {
		name    string
		arrange func(underTest contractIngestionUnderTest)
	}{
		{name: "存不進去", arrange: func(underTest contractIngestionUnderTest) {
			underTest.holdingStatistics(statisticDayOne, 0)
			underTest.archiveAnswers(statisticDayOne, archivedWholeDay(statisticDayOne), true, nil)
			underTest.statisticRepository.EXPECT().SaveAllIfAbsent(mock.Anything, mock.Anything).
				Return(0, errStatisticsBroken).Once()
		}},
		{name: "讀不到自己存了幾筆", arrange: func(underTest contractIngestionUnderTest) {
			underTest.statisticRepository.EXPECT().
				CountInRange(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(0, errStatisticsBroken).Once()
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newContractHistorySyncUnderTest(t, statisticSyncAt)
			underTest.registered("BTCUSDT")
			underTest.candlesAlreadyWhole()
			runWrites := underTest.keepsEveryContractSyncRunWrite()
			testCase.arrange(underTest)

			underTest.startSyncing(t, 1)

			endedRun := runWrites.awaitEnding(t)
			assert.Equal(t, string(kcandle.KCandleHistorySyncFailed), endedRun.Status)
			assert.Contains(t, endedRun.FailureReason, errStatisticsBroken.Error())
		})
	}
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncDoesNotReachTheStatisticsWhenTheCandlesBrokeTheSystem(t *testing.T) {
	underTest := newContractHistorySyncUnderTest(t, statisticSyncAt)
	underTest.registered("BTCUSDT")
	runWrites := underTest.keepsEveryContractSyncRunWrite()
	underTest.contractKCandleRepository.EXPECT().
		CountInRange(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(0, errStatisticsBroken).Once()

	underTest.startSyncing(t, 1)

	endedRun := runWrites.awaitEnding(t)
	assert.Equal(t, string(kcandle.KCandleHistorySyncFailed), endedRun.Status)
	assert.Equal(t, 0, endedRun.PositionStatisticCompletedDays)
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncWalksTheStatisticsOnlyOnceTheCandlesAreDone(t *testing.T) {
	underTest := newContractHistorySyncUnderTest(t, statisticSyncAt)
	underTest.registered("BTCUSDT")
	runWrites := underTest.keepsEveryContractSyncRunWrite()
	underTest.candlesAlreadyWhole()
	underTest.holdingStatistics(statisticDayOne, 0)
	underTest.holdingStatistics(statisticDayTwo, 0)
	candleChunksDoneAtFirstArchiveQuestion := make([]bool, 0, 2)
	askedArchive := func(_ context.Context, _ string, _ time.Time) ([]contractmarketdata.ContractPositionStatisticArchiveVo, bool, error) {
		latest := runWrites.latest()
		candleChunksDoneAtFirstArchiveQuestion = append(candleChunksDoneAtFirstArchiveQuestion,
			latest.CompletedChunks == latest.TotalChunks)

		return nil, false, nil
	}
	underTest.archiveProxy.EXPECT().FetchDailyPositionStatistics(mock.Anything, "BTCUSDT", statisticDayOne).
		RunAndReturn(askedArchive).Once()
	underTest.archiveProxy.EXPECT().FetchDailyPositionStatistics(mock.Anything, "BTCUSDT", statisticDayTwo).
		RunAndReturn(askedArchive).Once()

	underTest.startSyncing(t, 1)

	runWrites.awaitEnding(t)
	assert.Equal(t, []bool{true, true}, candleChunksDoneAtFirstArchiveQuestion)
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncWritesHowManyDaysAreBehindItBeforeAskingAboutTheNext(t *testing.T) {
	underTest := newContractHistorySyncUnderTest(t, statisticSyncAt)
	underTest.registered("BTCUSDT")
	runWrites := underTest.keepsEveryContractSyncRunWrite()
	underTest.candlesAlreadyWhole()
	underTest.holdingStatistics(statisticDayOne, 0)
	underTest.holdingStatistics(statisticDayTwo, 0)
	underTest.archiveAnswers(statisticDayOne, archivedWholeDay(statisticDayOne), true, nil)
	underTest.statisticRepository.EXPECT().SaveAllIfAbsent(mock.Anything, mock.Anything).Return(288, nil).Once()
	progressWhenAskingAboutDayTwo := contractmarketdata.ContractPositionStatisticSyncProgressDto{}
	underTest.archiveProxy.EXPECT().FetchDailyPositionStatistics(mock.Anything, "BTCUSDT", statisticDayTwo).RunAndReturn(
		func(_ context.Context, _ string, _ time.Time) ([]contractmarketdata.ContractPositionStatisticArchiveVo, bool, error) {
			latest := runWrites.latest()
			progressWhenAskingAboutDayTwo = contractmarketdata.ContractPositionStatisticSyncProgressDto{
				CompletedDays: latest.PositionStatisticCompletedDays,
				StoredCount:   latest.PositionStatisticStoredCount,
			}

			return nil, false, nil
		}).Once()

	underTest.startSyncing(t, 1)

	runWrites.awaitEnding(t)
	assert.Equal(t, 1, progressWhenAskingAboutDayTwo.CompletedDays)
	assert.Equal(t, 288, progressWhenAskingAboutDayTwo.StoredCount)
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncRefusingALookbackAsksTheArchiveNothing(t *testing.T) {
	underTest := newContractHistorySyncUnderTest(t, statisticSyncAt)

	_, err := underTest.useCase.StartSymbolHistorySync(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: contractHistoryCeilingDays + 1},
		contractHistoryCeilingDays)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "3650")
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncRunReadsBackWithBothGroupsApart(t *testing.T) {
	underTest := newContractHistorySyncUnderTest(t, statisticSyncAt)
	underTest.syncRunRepository.EXPECT().FindByID(mock.Anything, uint(7)).Return(
		ContractKCandleHistorySyncRun{
			ID: 7, Symbol: "BTCUSDT", Status: string(kcandle.KCandleHistorySyncRunning),
			StoredCount: 1000, SkippedCount: 2, FetchFailureReason: "candles refused",
			PositionStatisticTotalDays: 181, PositionStatisticCompletedDays: 20,
			PositionStatisticStoredCount: 500, PositionStatisticSkippedCount: 3,
			PositionStatisticFetchFailureReason: "archive refused",
		}, true, nil).Once()

	readRun, err := underTest.useCase.GetSymbolHistorySync(t.Context(), 7)

	require.NoError(t, err)
	assert.Equal(t, 1000, readRun.StoredCount)
	assert.Equal(t, 2, readRun.SkippedCount)
	assert.Equal(t, "candles refused", readRun.FetchFailureReason)
	assert.Equal(t, contractmarketdata.ContractPositionStatisticSyncProgressDto{
		TotalDays: 181, CompletedDays: 20, StoredCount: 500, SkippedCount: 3,
		FetchFailureReason: "archive refused",
	}, readRun.PositionStatistic)
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncRunCannotBeReadWhenStorageBreaks(t *testing.T) {
	underTest := newContractHistorySyncUnderTest(t, statisticSyncAt)
	underTest.syncRunRepository.EXPECT().FindByID(mock.Anything, uint(7)).
		Return(ContractKCandleHistorySyncRun{}, false, errStatisticsBroken).Once()

	_, err := underTest.useCase.GetSymbolHistorySync(t.Context(), 7)

	assert.ErrorIs(t, err, errStatisticsBroken)
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncStoresNothingWhenEveryDayIsAlreadyWhole(t *testing.T) {
	underTest := newContractHistorySyncUnderTest(t, statisticSyncAt)
	underTest.registered("BTCUSDT")
	underTest.candlesAlreadyWhole()
	runWrites := underTest.keepsEveryContractSyncRunWrite()
	underTest.holdingStatistics(statisticDayOne, 288)
	underTest.holdingStatistics(statisticDayTwo, 288)

	underTest.startSyncing(t, 1)

	endedRun := runWrites.awaitEnding(t)
	assert.Equal(t, string(kcandle.KCandleHistorySyncSucceeded), endedRun.Status)
	assert.Equal(t, 0, endedRun.PositionStatisticStoredCount)
	assert.Equal(t, 2, endedRun.PositionStatisticCompletedDays)
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncStoresEachDayOnItsOwnBeforeReadingTheNext(t *testing.T) {
	underTest := newContractHistorySyncUnderTest(t, statisticSyncAt)
	underTest.registered("BTCUSDT")
	underTest.candlesAlreadyWhole()
	runWrites := underTest.keepsEveryContractSyncRunWrite()
	underTest.holdingStatistics(statisticDayOne, 0)
	underTest.holdingStatistics(statisticDayTwo, 0)
	events := make([]string, 0, 4)
	for _, day := range []time.Time{statisticDayOne, statisticDayTwo} {
		underTest.archiveProxy.EXPECT().FetchDailyPositionStatistics(mock.Anything, "BTCUSDT", day).RunAndReturn(
			func(_ context.Context, _ string, askedDay time.Time) ([]contractmarketdata.ContractPositionStatisticArchiveVo, bool, error) {
				events = append(events, "read "+askedDay.Format("01-02"))

				return archivedWholeDay(askedDay), true, nil
			}).Once()
	}
	underTest.statisticRepository.EXPECT().SaveAllIfAbsent(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, statistics []contractmarketdata.ContractPositionStatistic) (int, error) {
			events = append(events, "store "+statistics[0].StatisticTime.Format("01-02"))

			return len(statistics), nil
		}).Times(2)

	underTest.startSyncing(t, 1)

	endedRun := runWrites.awaitEnding(t)
	assert.Equal(t, []string{"read 09-24", "store 09-24", "read 09-25", "store 09-25"}, events)
	// Yesterday whole and today up to the sync's 10:00; the rest of today is in the future and refused.
	assert.Equal(t, 288+121, endedRun.PositionStatisticStoredCount)
	assert.Equal(t, 288-121, endedRun.PositionStatisticSkippedCount)
}

// newRegisteredContractSyncUnderTest knows BTCUSDT and holds no statistics of it.
func newRegisteredContractSyncUnderTest(t *testing.T) contractIngestionUnderTest {
	t.Helper()

	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.registered("BTCUSDT")

	return underTest
}

func startContractHistorySync(t *testing.T, underTest contractIngestionUnderTest) error {
	t.Helper()
	_, err := underTest.useCase.StartSymbolHistorySync(t.Context(),
		kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 2}, contractHistoryCeilingDays)

	return err
}

// writtenDuring is every version of the run a sync writes until it is closed, after the first one that starts it.
func writtenDuring(t *testing.T, underTest contractIngestionUnderTest, start func() error) []ContractKCandleHistorySyncRun {
	t.Helper()

	written := make([]ContractKCandleHistorySyncRun, 0)
	closed := make(chan struct{})
	underTest.syncRunRepository.EXPECT().Save(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, syncRun ContractKCandleHistorySyncRun) (ContractKCandleHistorySyncRun, error) {
			if syncRun.ID == 0 {
				syncRun.ID = 41

				return syncRun, nil
			}
			written = append(written, syncRun)
			if syncRun.FinishedAt != nil {
				close(closed)
			}

			return syncRun, nil
		}).Maybe()

	require.NoError(t, start())
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("the history sync was never closed")
	}

	return written
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncWritesEveryStepOfARefusedWalk(t *testing.T) {
	underTest := newRegisteredContractSyncUnderTest(t)
	underTest.contractKCandleRepository.EXPECT().CountInRange(mock.Anything, "BTCUSDT", mock.Anything, mock.Anything).
		Return(0, nil).Times(2)
	stillRunning := ingestionAt(9, 7, 0)
	mock.InOrder(
		underTest.marketDataProxy.EXPECT().FetchKCandles(mock.Anything, mock.Anything).
			Return([]ContractMarketKCandleVo{reportedContractCandle(ingestionAt(0, 1, 0).AddDate(0, 0, -2)), reportedContractCandle(stillRunning)}, nil).Once(),
		underTest.contractKCandleRepository.EXPECT().SaveAllIfAbsent(mock.Anything, mock.MatchedBy(func(contractKCandles []ContractKCandle) bool {
			return len(contractKCandles) == 1
		})).Return(1, nil).Once(),
		underTest.marketDataProxy.EXPECT().FetchKCandles(mock.Anything, mock.Anything).Return(nil, errSourceUnreachable).Once(),
	)

	written := writtenDuring(t, underTest, func() error { return startContractHistorySync(t, underTest) })

	finishedAt := ingestionAt(9, 7, 30)
	stepOf := func(completedChunks int, storedCount int, fetchFailureReason string) ContractKCandleHistorySyncRun {
		return ContractKCandleHistorySyncRun{ID: 41, Symbol: "BTCUSDT", LookbackDays: 2, Status: "running",
			ReplicaName: "replica-under-test", TotalChunks: 3, CompletedChunks: completedChunks, StoredCount: storedCount,
			FetchFailureReason: fetchFailureReason, StartedAt: finishedAt, PositionStatisticTotalDays: 3}
	}
	daysOfStatistics := func(completedDays int) ContractKCandleHistorySyncRun {
		step := stepOf(1, 1, "market source unreachable")
		step.PositionStatisticCompletedDays = completedDays

		return step
	}
	closed := daysOfStatistics(3)
	closed.Status = "succeeded"
	closed.FinishedAt = &finishedAt
	assert.Equal(t, []ContractKCandleHistorySyncRun{
		stepOf(0, 0, ""), stepOf(1, 1, ""), stepOf(1, 1, "market source unreachable"),
		daysOfStatistics(0), daysOfStatistics(1), daysOfStatistics(2), daysOfStatistics(3), closed,
	}, written)
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncThatPanicsIsLoggedAndClosedAsFailed(t *testing.T) {
	logged := captureLog(t)
	underTest := newRegisteredContractSyncUnderTest(t)
	underTest.contractKCandleRepository.EXPECT().CountInRange(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(context.Context, string, time.Time, time.Time) (int, error) {
			panic("storage went away mid-walk")
		}).Once()

	written := writtenDuring(t, underTest, func() error { return startContractHistorySync(t, underTest) })

	closed := written[len(written)-1]
	assert.Equal(t, "failed", closed.Status)
	assert.Equal(t, "contract k candle history sync broke down", closed.FailureReason)
	assert.Contains(t, logged.String(), " contract k candle history sync 41 panicked: storage went away mid-walk\ngoroutine ")
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncWritesProgressOnceAndTheEndingUpToThreeTimes(t *testing.T) {
	logged := captureLog(t)
	underTest := newRegisteredContractSyncUnderTest(t)
	underTest.contractKCandleRepository.EXPECT().CountInRange(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(0, errSourceUnreachable).Once()
	closingAttempts, closed := 0, make(chan struct{})
	underTest.syncRunRepository.EXPECT().Save(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, syncRun ContractKCandleHistorySyncRun) (ContractKCandleHistorySyncRun, error) {
			switch {
			case syncRun.ID == 0:
				syncRun.ID = 41

				return syncRun, nil
			case syncRun.FinishedAt == nil:
				return ContractKCandleHistorySyncRun{}, errors.New("progress not written")
			}
			closingAttempts++
			if closingAttempts == 3 {
				close(closed)

				return syncRun, nil
			}

			return ContractKCandleHistorySyncRun{}, errors.New("ending not written")
		}).Maybe()

	require.NoError(t, startContractHistorySync(t, underTest))
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("the history sync was never closed")
	}

	assert.Equal(t, []time.Duration{2 * time.Second, 2 * time.Second}, *underTest.waits)
	line := " contract k candle history sync 41 could not be brought up to date: "
	assert.Equal(t, 2, strings.Count(logged.String(), line+"progress not written\n"))
	assert.Equal(t, 2, strings.Count(logged.String(), line+"ending not written\n"))
}

// captureLog collects what is logged until the test ends.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()

	logged, previousOutput := &bytes.Buffer{}, log.Writer()
	log.SetOutput(logged)
	t.Cleanup(func() { log.SetOutput(previousOutput) })

	return logged
}
