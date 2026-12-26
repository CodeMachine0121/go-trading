package contractmarketdata

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var statisticCurrentTime = time.Date(2026, 9, 23, 10, 0, 0, 0, time.UTC)

func reportedStatistic() ContractPositionStatisticVo {
	return ContractPositionStatisticVo{
		Symbol:                          "BTCUSDT",
		StatisticTime:                   time.Date(2026, 9, 23, 9, 5, 0, 0, time.UTC),
		OpenInterest:                    decimal.RequireFromString("106479.865"),
		OpenInterestValue:               decimal.RequireFromString("9262820059.48"),
		AccountLongShare:                figure("0.47"),
		AccountShortShare:               figure("0.53"),
		AccountLongShortRatio:           figure("0.89"),
		TopTraderPositionLongShare:      figure("0.6688"),
		TopTraderPositionShortShare:     figure("0.3312"),
		TopTraderPositionLongShortRatio: figure("2.0189"),
	}
}

func TestNewContractPositionStatisticDomainKeepsALawfulStatistic(t *testing.T) {
	testCases := []struct {
		name          string
		adjust        func(statistic *ContractPositionStatisticVo)
		expectedLong  string
		expectedShort string
	}{
		{name: "一般的一筆", adjust: func(*ContractPositionStatisticVo) {},
			expectedLong: "0.47", expectedShort: "0.53"},
		{name: "一面倒", adjust: func(statistic *ContractPositionStatisticVo) {
			statistic.AccountLongShare = figure("1")
			statistic.AccountShortShare = figure("0")
		}, expectedLong: "1", expectedShort: "0"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			statistic := reportedStatistic()
			testCase.adjust(&statistic)

			statisticDomain, buildError := NewContractPositionStatisticDomain(statistic, statisticCurrentTime)

			require.NoError(t, buildError)
			stored := statisticDomain.ToEntity()
			assert.Equal(t, "BTCUSDT", stored.Symbol)
			assert.Equal(t, time.Date(2026, 9, 23, 9, 5, 0, 0, time.UTC), stored.StatisticTime)
			assert.True(t, decimal.RequireFromString("106479.865").Equal(stored.OpenInterest))
			assert.True(t, decimal.RequireFromString("9262820059.48").Equal(stored.OpenInterestValue))
			assert.True(t, decimal.RequireFromString(testCase.expectedLong).Equal(stored.AccountLongShare))
			assert.True(t, decimal.RequireFromString(testCase.expectedShort).Equal(stored.AccountShortShare))
			assert.True(t, decimal.RequireFromString("0.89").Equal(stored.AccountLongShortRatio))
			assert.True(t, decimal.RequireFromString("0.6688").Equal(stored.TopTraderPositionLongShare))
			assert.True(t, decimal.RequireFromString("0.3312").Equal(stored.TopTraderPositionShortShare))
			assert.True(t, decimal.RequireFromString("2.0189").Equal(stored.TopTraderPositionLongShortRatio))
		})
	}
}

func TestNewContractPositionStatisticDomainRefusesAnUnlawfulStatistic(t *testing.T) {
	testCases := []struct {
		name            string
		breakStatistic  func(statistic *ContractPositionStatisticVo)
		expectedMessage string
	}{
		{name: "佔比超過一", breakStatistic: func(statistic *ContractPositionStatisticVo) {
			statistic.AccountLongShare = figure("1.2")
		}, expectedMessage: "佔比必須介於零與一之間"},
		{name: "空方佔比為負", breakStatistic: func(statistic *ContractPositionStatisticVo) {
			statistic.TopTraderPositionShortShare = figure("-0.1")
		}, expectedMessage: "大戶多空持倉比的佔比必須介於零與一之間"},
		{name: "比值為負", breakStatistic: func(statistic *ContractPositionStatisticVo) {
			statistic.TopTraderPositionLongShortRatio = figure("-1")
		}, expectedMessage: "大戶多空持倉比的比值不得為負"},
		{name: "持倉量為負", breakStatistic: func(statistic *ContractPositionStatisticVo) {
			statistic.OpenInterest = decimal.RequireFromString("-1")
		}, expectedMessage: "持倉量不得為負"},
		{name: "持倉價值為負", breakStatistic: func(statistic *ContractPositionStatisticVo) {
			statistic.OpenInterestValue = decimal.RequireFromString("-1")
		}, expectedMessage: "持倉價值不得為負"},
		{name: "不在五分鐘刻度", breakStatistic: func(statistic *ContractPositionStatisticVo) {
			statistic.StatisticTime = time.Date(2026, 9, 23, 9, 3, 0, 0, time.UTC)
		}, expectedMessage: "統計時間必須落在五分鐘刻度"},
		{name: "指向未來", breakStatistic: func(statistic *ContractPositionStatisticVo) {
			statistic.StatisticTime = statisticCurrentTime.Add(5 * time.Minute)
		}, expectedMessage: "統計時間不得指向未來"},
		{name: "缺大戶多空持倉比", breakStatistic: func(statistic *ContractPositionStatisticVo) {
			statistic.TopTraderPositionLongShortRatio = decimal.NullDecimal{}
		}, expectedMessage: "缺大戶多空持倉比"},
		{name: "缺多空人數比", breakStatistic: func(statistic *ContractPositionStatisticVo) {
			statistic.AccountShortShare = decimal.NullDecimal{}
		}, expectedMessage: "缺多空人數比"},
		{name: "沒有代號", breakStatistic: func(statistic *ContractPositionStatisticVo) {
			statistic.Symbol = ""
		}, expectedMessage: "必須指定交易標的"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			statistic := reportedStatistic()
			testCase.breakStatistic(&statistic)

			_, buildError := NewContractPositionStatisticDomain(statistic, statisticCurrentTime)

			assert.ErrorIs(t, buildError, ErrContractPositionStatisticValidation)
			assert.ErrorContains(t, buildError, testCase.expectedMessage)
		})
	}
}

func TestContractPositionStatisticWindowReachesAnHourBehindTheLastHeldStatistic(t *testing.T) {
	now := time.Date(2026, 9, 23, 10, 0, 0, 0, time.UTC)
	thirtyDaysAgo := now.Add(-30 * 24 * time.Hour)
	testCases := []struct {
		name          string
		currentTime   time.Time
		latestHeld    time.Time
		hasLatest     bool
		expectedStart time.Time
		expectedEnd   time.Time
		expectedEmpty bool
	}{
		{name: "接著上一次,並重問它前面那一小時", currentTime: now, latestHeld: time.Date(2026, 9, 23, 9, 5, 0, 0, time.UTC), hasLatest: true,
			expectedStart: time.Date(2026, 9, 23, 8, 10, 0, 0, time.UTC), expectedEnd: now},
		{name: "重問那一小時也不越過三十天", currentTime: now, latestHeld: thirtyDaysAgo.Add(15 * time.Minute), hasLatest: true,
			expectedStart: thirtyDaysAgo.Add(10 * time.Minute), expectedEnd: now},
		{name: "從沒存過就從三十天內第一格開始", currentTime: now, hasLatest: false,
			expectedStart: thirtyDaysAgo.Add(10 * time.Minute), expectedEnd: now},
		{name: "上一次早於三十天也一樣", currentTime: now, latestHeld: thirtyDaysAgo.Add(-10 * 24 * time.Hour), hasLatest: true,
			expectedStart: thirtyDaysAgo.Add(10 * time.Minute), expectedEnd: now},
		{name: "現在不在刻度上時終點退回上一格", currentTime: now.Add(2 * time.Minute),
			latestHeld: time.Date(2026, 9, 23, 9, 5, 0, 0, time.UTC), hasLatest: true,
			expectedStart: time.Date(2026, 9, 23, 8, 10, 0, 0, time.UTC), expectedEnd: now},
		{name: "已經存到最新那一格仍重問最近一小時", currentTime: now.Add(2 * time.Minute), latestHeld: now, hasLatest: true,
			expectedStart: now.Add(-55 * time.Minute), expectedEnd: now},
		{name: "還沒有任何一格能問", currentTime: now, latestHeld: now.Add(2 * time.Hour), hasLatest: true,
			expectedStart: now.Add(65 * time.Minute), expectedEnd: now, expectedEmpty: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			window := NewContractPositionStatisticWindowDomain(
				testCase.currentTime, testCase.latestHeld, testCase.hasLatest)

			assert.Equal(t, testCase.expectedStart, window.StartTime())
			assert.Equal(t, testCase.expectedEnd, window.EndTime())
			assert.Equal(t, testCase.expectedEmpty, window.IsEmpty())
		})
	}
}

func TestContractPositionStatisticWindowNeverReachesTheVenuesEdgeExactly(t *testing.T) {
	now := time.Date(2026, 9, 23, 10, 2, 0, 0, time.UTC)

	window := NewContractPositionStatisticWindowDomain(now, time.Time{}, false)

	// 30 days before 10:02 is 08-24 10:02; two grid steps past it is 10:10, at least five minutes inside the edge.
	assert.Equal(t, time.Date(2026, 8, 24, 10, 10, 0, 0, time.UTC), window.StartTime())
	assert.Equal(t, time.Date(2026, 9, 23, 10, 0, 0, 0, time.UTC), window.EndTime())
}

func TestContractPositionStatisticWindowStaysMinutesInsideTheVenuesEdgeWhereverTheClockFalls(t *testing.T) {
	// The venue refuses a start past its moving edge, so the start must leave a full step of room wherever the clock sits.
	for _, currentTime := range []time.Time{
		time.Date(2026, 9, 23, 10, 0, 0, 0, time.UTC),
		time.Date(2026, 9, 23, 10, 2, 30, 0, time.UTC),
		time.Date(2026, 9, 23, 10, 4, 59, 0, time.UTC),
	} {
		window := NewContractPositionStatisticWindowDomain(currentTime, time.Time{}, false)

		room := window.StartTime().Sub(currentTime.Add(-30 * 24 * time.Hour))
		assert.GreaterOrEqual(t, room, 5*time.Minute, "現在是 %s", currentTime)
		assert.LessOrEqual(t, room, 10*time.Minute, "現在是 %s", currentTime)
	}
}

var archiveJudgedAt = time.Date(2026, 9, 25, 0, 0, 0, 0, time.UTC)

func archivedStatistic() ContractPositionStatisticArchiveVo {
	return ContractPositionStatisticArchiveVo{
		Symbol:                          "ETHUSDT",
		StatisticTime:                   time.Date(2026, 3, 1, 9, 5, 0, 0, time.UTC),
		OpenInterest:                    figure("1794474.325"),
		OpenInterestValue:               figure("3528901866.675849"),
		AccountLongShortRatio:           figure("3"),
		TopTraderPositionLongShortRatio: figure("1"),
	}
}

func TestContractPositionStatisticArchiveDomainWorksTheSharesOutOfTheRatio(t *testing.T) {
	ratios := []struct {
		name          string
		ratio         string
		expectedLong  string
		expectedShort string
	}{
		{name: "比值 3 是四份裡多方佔三份", ratio: "3", expectedLong: "0.75", expectedShort: "0.25"},
		{name: "比值 1 是各佔一半", ratio: "1", expectedLong: "0.5", expectedShort: "0.5"},
		{name: "比值 0 是一面倒做空", ratio: "0", expectedLong: "0", expectedShort: "1"},
	}
	sides := []struct {
		name     string
		setRatio func(archived *ContractPositionStatisticArchiveVo, ratio decimal.NullDecimal)
		storedOf func(stored ContractPositionStatistic) (longShare, shortShare, ratio decimal.Decimal)
	}{
		{name: "多空人數比",
			setRatio: func(archived *ContractPositionStatisticArchiveVo, ratio decimal.NullDecimal) {
				archived.AccountLongShortRatio = ratio
			},
			storedOf: func(stored ContractPositionStatistic) (decimal.Decimal, decimal.Decimal, decimal.Decimal) {
				return stored.AccountLongShare, stored.AccountShortShare, stored.AccountLongShortRatio
			}},
		{name: "大戶多空持倉比",
			setRatio: func(archived *ContractPositionStatisticArchiveVo, ratio decimal.NullDecimal) {
				archived.TopTraderPositionLongShortRatio = ratio
			},
			storedOf: func(stored ContractPositionStatistic) (decimal.Decimal, decimal.Decimal, decimal.Decimal) {
				return stored.TopTraderPositionLongShare, stored.TopTraderPositionShortShare,
					stored.TopTraderPositionLongShortRatio
			}},
	}

	for _, ratioCase := range ratios {
		for _, side := range sides {
			t.Run(ratioCase.name+"／"+side.name, func(t *testing.T) {
				archived := archivedStatistic()
				side.setRatio(&archived, figure(ratioCase.ratio))

				archiveDomain, buildError := NewContractPositionStatisticArchiveDomain(archived, archiveJudgedAt)

				require.NoError(t, buildError)
				longShare, shortShare, longShortRatio := side.storedOf(archiveDomain.ToEntity())
				assert.True(t, decimal.RequireFromString(ratioCase.expectedLong).Equal(longShare), "多方佔比 %s", longShare)
				assert.True(t, decimal.RequireFromString(ratioCase.expectedShort).Equal(shortShare), "空方佔比 %s", shortShare)
				assert.True(t, decimal.RequireFromString(ratioCase.ratio).Equal(longShortRatio), "比值 %s", longShortRatio)
			})
		}
	}
}

func TestContractPositionStatisticArchiveDomainKeepsWhatItDoesNotWorkOut(t *testing.T) {
	archiveDomain, buildError := NewContractPositionStatisticArchiveDomain(archivedStatistic(), archiveJudgedAt)

	require.NoError(t, buildError)
	stored := archiveDomain.ToEntity()
	assert.Equal(t, "ETHUSDT", stored.Symbol)
	assert.Equal(t, time.Date(2026, 3, 1, 9, 5, 0, 0, time.UTC), stored.StatisticTime)
	assert.True(t, decimal.RequireFromString("1794474.325").Equal(stored.OpenInterest))
	assert.True(t, decimal.RequireFromString("3528901866.675849").Equal(stored.OpenInterestValue))
}

func TestContractPositionStatisticArchiveDomainRefusesAReadingItCannotWorkWith(t *testing.T) {
	testCases := []struct {
		name            string
		adjust          func(archived *ContractPositionStatisticArchiveVo)
		expectedMessage string
	}{
		{name: "全體帳戶比值為負", adjust: func(archived *ContractPositionStatisticArchiveVo) {
			archived.AccountLongShortRatio = figure("-1")
		}, expectedMessage: "多空人數比的比值不得為負"},
		{name: "大戶比值為負", adjust: func(archived *ContractPositionStatisticArchiveVo) {
			archived.TopTraderPositionLongShortRatio = figure("-0.5")
		}, expectedMessage: "大戶多空持倉比的比值不得為負"},
		{name: "缺持倉量", adjust: func(archived *ContractPositionStatisticArchiveVo) {
			archived.OpenInterest = decimal.NullDecimal{}
		}, expectedMessage: "缺持倉量"},
		{name: "缺持倉價值", adjust: func(archived *ContractPositionStatisticArchiveVo) {
			archived.OpenInterestValue = decimal.NullDecimal{}
		}, expectedMessage: "缺持倉價值"},
		// The rest are the live rules, applied to the worked-out reading unchanged.
		{name: "缺大戶比值", adjust: func(archived *ContractPositionStatisticArchiveVo) {
			archived.TopTraderPositionLongShortRatio = decimal.NullDecimal{}
		}, expectedMessage: "缺大戶多空持倉比"},
		{name: "缺全體帳戶比值", adjust: func(archived *ContractPositionStatisticArchiveVo) {
			archived.AccountLongShortRatio = decimal.NullDecimal{}
		}, expectedMessage: "缺多空人數比"},
		{name: "持倉量為負", adjust: func(archived *ContractPositionStatisticArchiveVo) {
			archived.OpenInterest = figure("-1")
		}, expectedMessage: "持倉量不得為負"},
		{name: "統計時間不在五分鐘刻度", adjust: func(archived *ContractPositionStatisticArchiveVo) {
			archived.StatisticTime = time.Date(2026, 3, 1, 9, 3, 0, 0, time.UTC)
		}, expectedMessage: "五分鐘刻度"},
		{name: "統計時間指向未來", adjust: func(archived *ContractPositionStatisticArchiveVo) {
			archived.StatisticTime = archiveJudgedAt.Add(5 * time.Minute)
		}, expectedMessage: "未來"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			archived := archivedStatistic()
			testCase.adjust(&archived)

			_, buildError := NewContractPositionStatisticArchiveDomain(archived, archiveJudgedAt)

			require.ErrorIs(t, buildError, ErrContractPositionStatisticValidation)
			assert.Contains(t, buildError.Error(), testCase.expectedMessage)
		})
	}
}

func TestContractPositionStatisticHistoryDomainWalksFromTheDayTheLookbackReachesThroughToday(t *testing.T) {
	testCases := []struct {
		name             string
		lookbackDays     int
		expectedDayCount int
		expectedFirstDay time.Time
		expectedFinalDay time.Time
	}{
		{name: "回溯 180 天", lookbackDays: 180, expectedDayCount: 181,
			expectedFirstDay: time.Date(2026, 3, 29, 0, 0, 0, 0, time.UTC),
			expectedFinalDay: time.Date(2026, 9, 25, 0, 0, 0, 0, time.UTC)},
		{name: "回溯 1 天是昨天與今天", lookbackDays: 1, expectedDayCount: 2,
			expectedFirstDay: time.Date(2026, 9, 24, 0, 0, 0, 0, time.UTC),
			expectedFinalDay: time.Date(2026, 9, 25, 0, 0, 0, 0, time.UTC)},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			historyDomain := NewContractPositionStatisticHistoryDomain(
				time.Date(2026, 9, 25, 10, 0, 0, 0, time.UTC),
				time.Duration(testCase.lookbackDays)*24*time.Hour)

			days := historyDomain.Days()

			require.Len(t, days, testCase.expectedDayCount)
			assert.Equal(t, testCase.expectedFirstDay, days[0].Day)
			assert.Equal(t, testCase.expectedFinalDay, days[len(days)-1].Day)
		})
	}
}

func TestContractPositionStatisticHistoryDomainCoversADayFromMidnightToItsLastFiveMinutes(t *testing.T) {
	historyDomain := NewContractPositionStatisticHistoryDomain(
		time.Date(2026, 9, 25, 10, 0, 0, 0, time.UTC), 24*time.Hour)

	firstDay := historyDomain.Days()[0]

	assert.Equal(t, time.Date(2026, 9, 24, 0, 0, 0, 0, time.UTC), firstDay.FirstStatisticTime)
	assert.Equal(t, time.Date(2026, 9, 24, 23, 55, 0, 0, time.UTC), firstDay.LastStatisticTime)
}

func TestContractPositionStatisticHistoryDomainCallsADayWholeAtOneStatisticEveryFiveMinutes(t *testing.T) {
	historyDomain := NewContractPositionStatisticHistoryDomain(
		time.Date(2026, 9, 25, 10, 0, 0, 0, time.UTC), 24*time.Hour)

	testCases := []struct {
		heldCount int
		expected  bool
	}{
		{heldCount: 288, expected: true},
		{heldCount: 287, expected: false},
		{heldCount: 289, expected: true},
		{heldCount: 0, expected: false},
	}

	for _, testCase := range testCases {
		assert.Equal(t, testCase.expected, historyDomain.IsDayComplete(testCase.heldCount),
			"已存 %d 筆", testCase.heldCount)
	}
}
