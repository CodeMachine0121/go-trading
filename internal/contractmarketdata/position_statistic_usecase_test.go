package contractmarketdata

import (
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

var statisticRoundTime = time.Date(2026, 9, 23, 10, 0, 30, 0, time.UTC)

func statisticMoment(hour int, minute int) time.Time {
	return time.Date(2026, 9, 23, hour, minute, 0, 0, time.UTC)
}

func present(value string) decimal.NullDecimal {
	return decimal.NewNullDecimal(decimal.RequireFromString(value))
}

func venueStatistic(symbol string, statisticTime time.Time) ContractPositionStatisticVo {
	return ContractPositionStatisticVo{
		Symbol:                          symbol,
		StatisticTime:                   statisticTime,
		OpenInterest:                    decimal.RequireFromString("100"),
		OpenInterestValue:               decimal.RequireFromString("8700000"),
		AccountLongShare:                present("0.47"),
		AccountShortShare:               present("0.53"),
		AccountLongShortRatio:           present("0.89"),
		TopTraderPositionLongShare:      present("0.6"),
		TopTraderPositionShortShare:     present("0.4"),
		TopTraderPositionLongShortRatio: present("1.5"),
	}
}

type positionStatisticServiceUnderTest struct {
	service             *ContractPositionStatisticService
	statisticRepository *MockContractPositionStatisticRepository
	symbolRepository    *tradingsymbol.MockContractTradingSymbolRepository
	statisticProxy      *MockContractPositionStatisticProxy
}

func newPositionStatisticServiceUnderTest(t *testing.T) positionStatisticServiceUnderTest {
	t.Helper()

	mockController := gomock.NewController(t)
	statisticRepository := NewMockContractPositionStatisticRepository(mockController)
	symbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(mockController)
	statisticProxy := NewMockContractPositionStatisticProxy(mockController)
	now := func() time.Time { return statisticRoundTime }

	return positionStatisticServiceUnderTest{
		service: NewContractPositionStatisticService(
			statisticRepository, symbolRepository, statisticProxy,
			NewMockContractPositionStatisticArchiveProxy(mockController), now, 3),
		statisticRepository: statisticRepository,
		symbolRepository:    symbolRepository,
		statisticProxy:      statisticProxy,
	}
}

func (underTest positionStatisticServiceUnderTest) watching(symbols ...string) {
	watchedSymbols := make([]tradingsymbol.ContractTradingSymbol, 0, len(symbols))
	for _, symbol := range symbols {
		watchedSymbols = append(watchedSymbols, tradingsymbol.ContractTradingSymbol{Symbol: symbol, IsWatched: true})
	}
	underTest.symbolRepository.EXPECT().FindWatched(gomock.Any()).Return(watchedSymbols, nil)
}

func (underTest positionStatisticServiceUnderTest) latestHeld(symbol string, statisticTime time.Time) {
	underTest.statisticRepository.EXPECT().FindLatest(gomock.Any(), symbol).Return(
		ContractPositionStatistic{Symbol: symbol, StatisticTime: statisticTime}, true, nil)
}

func TestPositionStatisticRoundAsksFromAnHourBehindTheLastHeldStatisticToNow(t *testing.T) {
	underTest := newPositionStatisticServiceUnderTest(t)
	underTest.watching("BTCUSDT")
	underTest.latestHeld("BTCUSDT", statisticMoment(9, 5))
	underTest.statisticProxy.EXPECT().FetchPositionStatistics(
		gomock.Any(), "BTCUSDT", statisticMoment(8, 10), statisticMoment(10, 0)).
		Return([]ContractPositionStatisticVo{venueStatistic("BTCUSDT", statisticMoment(9, 10))}, nil)
	underTest.statisticRepository.EXPECT().SaveAllIfAbsent(gomock.Any(), gomock.Len(1)).Return(1, nil)

	report, roundError := underTest.service.RunRound(t.Context())

	require.NoError(t, roundError)
	require.Len(t, report.SymbolReports, 1)
	assert.Equal(t, 1, report.SymbolReports[0].StoredCount)
	assert.Empty(t, report.SymbolReports[0].FetchFailureReason)
}

func TestPositionStatisticRoundStartsThirtyDaysBackForAContractNeverRecorded(t *testing.T) {
	underTest := newPositionStatisticServiceUnderTest(t)
	underTest.watching("BTCUSDT")
	underTest.statisticRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT").
		Return(ContractPositionStatistic{}, false, nil)
	underTest.statisticProxy.EXPECT().FetchPositionStatistics(
		gomock.Any(), "BTCUSDT", time.Date(2026, 8, 24, 10, 10, 0, 0, time.UTC), statisticMoment(10, 0)).
		Return(nil, nil)
	underTest.statisticRepository.EXPECT().SaveAllIfAbsent(gomock.Any(), gomock.Len(0)).Return(0, nil)

	report, roundError := underTest.service.RunRound(t.Context())

	require.NoError(t, roundError)
	assert.Equal(t, 0, report.SymbolReports[0].StoredCount)
	assert.Empty(t, report.SymbolReports[0].FetchFailureReason)
}

func TestPositionStatisticRoundAsksNothingWhenNothingCanBeAskedAboutYet(t *testing.T) {
	// Only a latest statistic later than now — a clock set back — leaves no stretch.
	underTest := newPositionStatisticServiceUnderTest(t)
	underTest.watching("BTCUSDT")
	underTest.latestHeld("BTCUSDT", statisticMoment(12, 0))

	report, roundError := underTest.service.RunRound(t.Context())

	require.NoError(t, roundError)
	assert.Equal(t, 0, report.SymbolReports[0].StoredCount)
	assert.Empty(t, report.SymbolReports[0].FetchFailureReason)
}

func TestPositionStatisticRoundSkipsTheMomentMissingASplitAndStoresTheRest(t *testing.T) {
	underTest := newPositionStatisticServiceUnderTest(t)
	underTest.watching("BTCUSDT")
	underTest.latestHeld("BTCUSDT", statisticMoment(9, 0))
	withoutTopTraderSplit := venueStatistic("BTCUSDT", statisticMoment(9, 5))
	withoutTopTraderSplit.TopTraderPositionLongShare = decimal.NullDecimal{}
	underTest.statisticProxy.EXPECT().FetchPositionStatistics(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return([]ContractPositionStatisticVo{withoutTopTraderSplit, venueStatistic("BTCUSDT", statisticMoment(9, 10))}, nil)
	underTest.statisticRepository.EXPECT().SaveAllIfAbsent(gomock.Any(), gomock.Len(1)).Return(1, nil)

	report, roundError := underTest.service.RunRound(t.Context())

	require.NoError(t, roundError)
	symbolReport := report.SymbolReports[0]
	assert.Equal(t, 1, symbolReport.StoredCount)
	require.Len(t, symbolReport.SkippedRecords, 1)
	assert.Equal(t, statisticMoment(9, 5), symbolReport.SkippedRecords[0].RecordTime)
	assert.Contains(t, symbolReport.SkippedRecords[0].Reason, "缺大戶多空持倉比")
}

func TestPositionStatisticRoundLeavesOneContractsFailureToItself(t *testing.T) {
	underTest := newPositionStatisticServiceUnderTest(t)
	underTest.watching("BTCUSDT", "ETHUSDT")
	underTest.latestHeld("BTCUSDT", statisticMoment(9, 55))
	underTest.latestHeld("ETHUSDT", statisticMoment(9, 55))
	underTest.statisticProxy.EXPECT().FetchPositionStatistics(gomock.Any(), "BTCUSDT", gomock.Any(), gomock.Any()).
		Return(nil, errors.New("venue unreachable"))
	underTest.statisticProxy.EXPECT().FetchPositionStatistics(gomock.Any(), "ETHUSDT", gomock.Any(), gomock.Any()).
		Return([]ContractPositionStatisticVo{venueStatistic("ETHUSDT", statisticMoment(10, 0))}, nil)
	underTest.statisticRepository.EXPECT().SaveAllIfAbsent(gomock.Any(), gomock.Len(1)).Return(1, nil)

	report, roundError := underTest.service.RunRound(t.Context())

	require.NoError(t, roundError)
	require.Len(t, report.SymbolReports, 2)
	assert.Contains(t, report.SymbolReports[0].FetchFailureReason, "venue unreachable")
	assert.Equal(t, 0, report.SymbolReports[0].StoredCount)
	assert.Equal(t, 1, report.SymbolReports[1].StoredCount)
}

func TestPositionStatisticRoundReportsStorageFailingForThatContract(t *testing.T) {
	testCases := []struct {
		name    string
		arrange func(underTest positionStatisticServiceUnderTest)
	}{
		{name: "讀不到上一次存到哪", arrange: func(underTest positionStatisticServiceUnderTest) {
			underTest.statisticRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT").
				Return(ContractPositionStatistic{}, false, errors.New("storage unreachable"))
		}},
		{name: "存不進去", arrange: func(underTest positionStatisticServiceUnderTest) {
			underTest.latestHeld("BTCUSDT", statisticMoment(9, 55))
			underTest.statisticProxy.EXPECT().FetchPositionStatistics(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
				Return([]ContractPositionStatisticVo{venueStatistic("BTCUSDT", statisticMoment(10, 0))}, nil)
			underTest.statisticRepository.EXPECT().SaveAllIfAbsent(gomock.Any(), gomock.Any()).
				Return(0, errors.New("storage unreachable"))
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newPositionStatisticServiceUnderTest(t)
			underTest.watching("BTCUSDT")
			testCase.arrange(underTest)

			report, roundError := underTest.service.RunRound(t.Context())

			require.NoError(t, roundError)
			assert.Contains(t, report.SymbolReports[0].FetchFailureReason, "storage unreachable")
		})
	}
}

func TestPositionStatisticRoundAsksNothingOfAnEmptyWatchlist(t *testing.T) {
	underTest := newPositionStatisticServiceUnderTest(t)
	underTest.watching()

	report, roundError := underTest.service.RunRound(t.Context())

	require.NoError(t, roundError)
	assert.Empty(t, report.SymbolReports)
}

func TestPositionStatisticRoundDoesNotRunWhenTheWatchlistCannotBeRead(t *testing.T) {
	underTest := newPositionStatisticServiceUnderTest(t)
	underTest.symbolRepository.EXPECT().FindWatched(gomock.Any()).Return(nil, errors.New("storage unreachable"))

	_, roundError := underTest.service.RunRound(t.Context())

	assert.ErrorContains(t, roundError, "storage unreachable")
}

func TestPositionStatisticRoundForOneContract(t *testing.T) {
	testCases := []struct {
		name           string
		symbol         string
		arrange        func(underTest positionStatisticServiceUnderTest)
		expectedError  error
		expectedStored int
	}{
		{name: "登錄過的那一檔", symbol: " btcusdt ", arrange: func(underTest positionStatisticServiceUnderTest) {
			underTest.symbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
				Return(tradingsymbol.ContractTradingSymbol{Symbol: "BTCUSDT"}, true, nil)
			underTest.latestHeld("BTCUSDT", statisticMoment(9, 55))
			underTest.statisticProxy.EXPECT().FetchPositionStatistics(gomock.Any(), "BTCUSDT", gomock.Any(), gomock.Any()).
				Return([]ContractPositionStatisticVo{venueStatistic("BTCUSDT", statisticMoment(10, 0))}, nil)
			underTest.statisticRepository.EXPECT().SaveAllIfAbsent(gomock.Any(), gomock.Len(1)).Return(1, nil)
		}, expectedStored: 1},
		{name: "沒有代號", symbol: "", arrange: func(positionStatisticServiceUnderTest) {},
			expectedError: tradingsymbol.ErrTradingSymbolNamed},
		{name: "沒有登錄", symbol: "BTCUSDT", arrange: func(underTest positionStatisticServiceUnderTest) {
			underTest.symbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
				Return(tradingsymbol.ContractTradingSymbol{}, false, nil)
		}, expectedError: tradingsymbol.ErrTradingSymbolNotRegistered},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newPositionStatisticServiceUnderTest(t)
			testCase.arrange(underTest)

			symbolReport, catchUpError := underTest.service.RunRoundFor(t.Context(), testCase.symbol)

			if testCase.expectedError != nil {
				assert.ErrorIs(t, catchUpError, testCase.expectedError)

				return
			}
			require.NoError(t, catchUpError)
			assert.Equal(t, testCase.expectedStored, symbolReport.StoredCount)
		})
	}
}

func TestPositionStatisticRoundForOneContractPassesAStorageFailureOn(t *testing.T) {
	underTest := newPositionStatisticServiceUnderTest(t)
	underTest.symbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
		Return(tradingsymbol.ContractTradingSymbol{}, false, errors.New("storage unreachable"))

	_, catchUpError := underTest.service.RunRoundFor(t.Context(), "BTCUSDT")

	assert.ErrorContains(t, catchUpError, "storage unreachable")
}

func TestPositionStatisticsReadBack(t *testing.T) {
	testCases := []struct {
		name            string
		queryDto        kcandle.KCandleQueryDto
		held            []ContractPositionStatistic
		heldError       error
		expectedCount   int
		expectedMessage string
		isValidation    bool
	}{
		{name: "由早到晚", queryDto: kcandle.KCandleQueryDto{Symbol: "BTCUSDT", StartTime: statisticMoment(9, 0), EndTime: statisticMoment(9, 5)},
			held: []ContractPositionStatistic{
				{Symbol: "BTCUSDT", StatisticTime: statisticMoment(9, 0)},
				{Symbol: "BTCUSDT", StatisticTime: statisticMoment(9, 5)},
			}, expectedCount: 2},
		{name: "沒指定合約標的", queryDto: kcandle.KCandleQueryDto{StartTime: statisticMoment(9, 0), EndTime: statisticMoment(9, 5)},
			expectedMessage: "必須指定交易標的", isValidation: true},
		{name: "超過上限", queryDto: kcandle.KCandleQueryDto{Symbol: "BTCUSDT", StartTime: statisticMoment(9, 0), EndTime: statisticMoment(9, 5)},
			held: make([]ContractPositionStatistic, 4), expectedMessage: "單次最多 3 筆", isValidation: true},
		{name: "讀不到", queryDto: kcandle.KCandleQueryDto{Symbol: "BTCUSDT", StartTime: statisticMoment(9, 0), EndTime: statisticMoment(9, 5)},
			heldError: errors.New("storage unreachable"), expectedMessage: "storage unreachable"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newPositionStatisticServiceUnderTest(t)
			if testCase.queryDto.Symbol != "" {
				underTest.statisticRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), 4).
					Return(testCase.held, testCase.heldError)
			}

			statistics, findError := underTest.service.FindStatisticsInRange(t.Context(), testCase.queryDto)

			if testCase.expectedMessage != "" {
				assert.ErrorContains(t, findError, testCase.expectedMessage)
				assert.Equal(t, testCase.isValidation, errors.Is(findError, ErrContractPositionStatisticValidation))

				return
			}
			require.NoError(t, findError)
			require.Len(t, statistics, testCase.expectedCount)
			assert.Equal(t, statisticMoment(9, 0), statistics[0].StatisticTime)
			assert.Equal(t, statisticMoment(9, 5), statistics[1].StatisticTime)
		})
	}
}

func TestPositionStatisticRoundAsksAgainAboutAMomentSkippedBehindOnesThatWereStored(t *testing.T) {
	// 09:05 was skipped last round for a missing split while 09:10 was stored; now complete, 09:05 must be asked about and stored.
	underTest := newPositionStatisticServiceUnderTest(t)
	underTest.watching("BTCUSDT")
	underTest.latestHeld("BTCUSDT", statisticMoment(9, 10))
	underTest.statisticProxy.EXPECT().FetchPositionStatistics(
		gomock.Any(), "BTCUSDT", statisticMoment(8, 15), statisticMoment(10, 0)).
		Return([]ContractPositionStatisticVo{
			venueStatistic("BTCUSDT", statisticMoment(9, 5)),
			venueStatistic("BTCUSDT", statisticMoment(9, 10)),
		}, nil)
	underTest.statisticRepository.EXPECT().SaveAllIfAbsent(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ any, statistics []ContractPositionStatistic) (int, error) {
			require.Len(t, statistics, 2)
			assert.Equal(t, statisticMoment(9, 5), statistics[0].StatisticTime)

			// 09:10 is already held and left as it was; 09:05 is the one stored.
			return 1, nil
		})

	report, roundError := underTest.service.RunRound(t.Context())

	require.NoError(t, roundError)
	assert.Equal(t, 1, report.SymbolReports[0].StoredCount)
}

func TestContractPositionStatisticApplicationRecordsContractsThroughToStorage(t *testing.T) {
	roundTime := time.Date(2026, 9, 23, 10, 0, 30, 0, time.UTC)
	share := func(value string) decimal.NullDecimal {
		return decimal.NewNullDecimal(decimal.RequireFromString(value))
	}
	statistic := ContractPositionStatisticVo{
		Symbol: "BTCUSDT", StatisticTime: time.Date(2026, 9, 23, 10, 0, 0, 0, time.UTC),
		OpenInterest: decimal.RequireFromString("100"), OpenInterestValue: decimal.RequireFromString("8700000"),
		AccountLongShare: share("0.5"), AccountShortShare: share("0.5"), AccountLongShortRatio: share("1"),
		TopTraderPositionLongShare: share("0.5"), TopTraderPositionShortShare: share("0.5"),
		TopTraderPositionLongShortRatio: share("1"),
	}
	testCases := []struct {
		name string
		act  func(statisticApplication *ContractPositionStatisticApplication) (int, error)
	}{
		{name: "名單上每一檔", act: func(statisticApplication *ContractPositionStatisticApplication) (int, error) {
			report, roundError := statisticApplication.RunRound(t.Context())
			if roundError != nil {
				return 0, roundError
			}
			require.Len(t, report.SymbolReports, 1)

			return report.SymbolReports[0].StoredCount, nil
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			mockController := gomock.NewController(t)
			statisticRepository := NewMockContractPositionStatisticRepository(mockController)
			symbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(mockController)
			statisticProxy := NewMockContractPositionStatisticProxy(mockController)
			now := func() time.Time { return roundTime }
			watched := tradingsymbol.ContractTradingSymbol{Symbol: "BTCUSDT", IsWatched: true}
			symbolRepository.EXPECT().FindWatched(gomock.Any()).Return([]tradingsymbol.ContractTradingSymbol{watched}, nil).AnyTimes()
			symbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").Return(watched, true, nil).AnyTimes()
			statisticRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT").
				Return(ContractPositionStatistic{}, false, nil)
			statisticProxy.EXPECT().FetchPositionStatistics(gomock.Any(), "BTCUSDT", gomock.Any(), gomock.Any()).
				Return([]ContractPositionStatisticVo{statistic}, nil)
			statisticRepository.EXPECT().SaveAllIfAbsent(gomock.Any(), gomock.Len(1)).Return(1, nil)
			statisticApplication := NewContractPositionStatisticApplication(
				NewContractPositionStatisticService(
					statisticRepository, symbolRepository, statisticProxy,
					NewMockContractPositionStatisticArchiveProxy(mockController), now, 1000))

			storedCount, actError := testCase.act(statisticApplication)

			require.NoError(t, actError)
			assert.Equal(t, 1, storedCount)
		})
	}
}

// Each case syncs 21 to 23 September; a day already holding 288 statistics is complete.
func TestAStatisticHistorySyncWalksTheArchiveDayByDay(t *testing.T) {
	errDatabase := errors.New("database unreachable")
	archived := func(statisticTime time.Time, openInterest decimal.NullDecimal) ContractPositionStatisticArchiveVo {
		return ContractPositionStatisticArchiveVo{
			Symbol: "BTCUSDT", StatisticTime: statisticTime, OpenInterest: openInterest, OpenInterestValue: present("8700000"),
			AccountLongShortRatio: present("1"), TopTraderPositionLongShortRatio: present("1"),
		}
	}
	type archiveDay struct {
		held       int
		countError error
		statistics []ContractPositionStatisticArchiveVo
		found      bool
		fetchError error
		saveError  error
	}
	progress := func(completedDays int, storedCount int, skippedCount int, failure string) ContractPositionStatisticSyncProgressDto {
		return ContractPositionStatisticSyncProgressDto{TotalDays: 3, CompletedDays: completedDays,
			StoredCount: storedCount, SkippedCount: skippedCount, FetchFailureReason: failure}
	}
	usable := []ContractPositionStatisticArchiveVo{archived(statisticMoment(0, 0).AddDate(0, 0, -1), present("100"))}

	testCases := []struct {
		name             string
		days             []archiveDay
		expectedProgress []ContractPositionStatisticSyncProgressDto
		expectedError    error
	}{
		{
			name: "complete days and missing files are passed over, broken statistics skipped",
			days: []archiveDay{{held: 288}, {found: true, statistics: append(usable,
				archived(statisticMoment(0, 5).AddDate(0, 0, -1), decimal.NullDecimal{}))}, {held: 287}},
			expectedProgress: []ContractPositionStatisticSyncProgressDto{
				progress(0, 0, 0, ""), progress(1, 0, 0, ""), progress(2, 1, 1, ""), progress(3, 1, 1, "")},
		},
		{
			name: "a refusing archive ends the walk without failing the sync",
			days: []archiveDay{{found: true, statistics: usable}, {fetchError: errors.New("archive refused")}},
			expectedProgress: []ContractPositionStatisticSyncProgressDto{
				progress(0, 0, 0, ""), progress(1, 1, 0, ""), progress(1, 1, 0, "archive refused")},
		},
		{
			name:             "a day that cannot be counted fails the sync",
			days:             []archiveDay{{countError: errDatabase}},
			expectedProgress: []ContractPositionStatisticSyncProgressDto{progress(0, 0, 0, "")},
			expectedError:    errDatabase,
		},
		{
			name:             "a day that cannot be stored fails the sync",
			days:             []archiveDay{{found: true, statistics: usable, saveError: errDatabase}},
			expectedProgress: []ContractPositionStatisticSyncProgressDto{progress(0, 0, 0, "")},
			expectedError:    errDatabase,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			mockController := gomock.NewController(t)
			statistics := NewMockContractPositionStatisticRepository(mockController)
			archive := NewMockContractPositionStatisticArchiveProxy(mockController)
			expectedCalls := []any{}
			for dayIndex, day := range testCase.days {
				dayStart := time.Date(2026, 9, 21+dayIndex, 0, 0, 0, 0, time.UTC)
				expectedCalls = append(expectedCalls, statistics.EXPECT().CountInRange(
					gomock.Any(), "BTCUSDT", dayStart, dayStart.Add(23*time.Hour+55*time.Minute)).Return(day.held, day.countError))
				if day.countError != nil || day.held == 288 {
					continue
				}
				expectedCalls = append(expectedCalls, archive.EXPECT().FetchDailyPositionStatistics(
					gomock.Any(), "BTCUSDT", dayStart).Return(day.statistics, day.found, day.fetchError))
				if day.found {
					expectedCalls = append(expectedCalls, statistics.EXPECT().SaveAllIfAbsent(gomock.Any(), gomock.Len(1)).
						Return(1, day.saveError))
				}
			}
			gomock.InOrder(expectedCalls...)
			service := NewContractPositionStatisticService(statistics,
				tradingsymbol.NewMockContractTradingSymbolRepository(mockController),
				NewMockContractPositionStatisticProxy(mockController), archive,
				func() time.Time { return statisticRoundTime }, 3)
			recorded := []ContractPositionStatisticSyncProgressDto{}

			syncError := service.SyncHistory(t.Context(), "BTCUSDT",
				NewContractPositionStatisticHistoryDomain(statisticRoundTime, 48*time.Hour),
				func(progress ContractPositionStatisticSyncProgressDto) { recorded = append(recorded, progress) })

			require.ErrorIs(t, syncError, testCase.expectedError)
			assert.Equal(t, testCase.expectedProgress, recorded)
		})
	}
}
