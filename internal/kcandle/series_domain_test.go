package kcandle

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
)

func TestNewKCandleQueryDomain(t *testing.T) {
	startTime := time.Date(2026, 8, 29, 9, 1, 0, 0, time.UTC)
	endTime := time.Date(2026, 8, 29, 9, 9, 0, 0, time.UTC)

	testCases := []struct {
		name           string
		queryDto       KCandleQueryDto
		expectedReason string
	}{
		{
			name:           "no trading symbol",
			queryDto:       KCandleQueryDto{Symbol: "", StartTime: startTime, EndTime: endTime},
			expectedReason: "必須指定交易標的",
		},
		{
			name:           "end time earlier than start time",
			queryDto:       KCandleQueryDto{Symbol: "BTCUSDT", StartTime: endTime, EndTime: startTime},
			expectedReason: "結束時間不得早於開始時間",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := NewKCandleQueryDomain(testCase.queryDto)

			assert.ErrorIs(t, err, ErrKCandleValidation)
			assert.Contains(t, err.Error(), testCase.expectedReason)
		})
	}
}

func TestKCandleQueryDomain_AcceptsValidQueries(t *testing.T) {
	testCases := []struct {
		name      string
		startTime time.Time
		endTime   time.Time
	}{
		{
			name:      "start and end off the five minute mark",
			startTime: time.Date(2026, 8, 29, 9, 1, 0, 0, time.UTC),
			endTime:   time.Date(2026, 8, 29, 9, 9, 0, 0, time.UTC),
		},
		{
			name:      "start and end at the same moment",
			startTime: time.Date(2026, 8, 29, 9, 5, 0, 0, time.UTC),
			endTime:   time.Date(2026, 8, 29, 9, 5, 0, 0, time.UTC),
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			queryDomain, err := NewKCandleQueryDomain(KCandleQueryDto{
				Symbol: "BTCUSDT", StartTime: testCase.startTime, EndTime: testCase.endTime,
			})

			assert.NoError(t, err)
			assert.Equal(t, "BTCUSDT", queryDomain.Symbol())
			assert.Equal(t, testCase.startTime, queryDomain.StartTime())
			assert.Equal(t, testCase.endTime, queryDomain.EndTime())
		})
	}
}

// Reads normalise the symbol through the same model as writes, so a bot stored as BTCUSDT is found however it was
// typed.
func TestKCandleQueryDomain_AsksInOneCase(t *testing.T) {
	startTime := time.Date(2026, 8, 29, 9, 1, 0, 0, time.UTC)
	endTime := time.Date(2026, 8, 29, 9, 9, 0, 0, time.UTC)

	testCases := []struct {
		name           string
		askedSymbol    string
		expectedSymbol string
	}{
		{name: "已經是大寫的原樣去問", askedSymbol: "BTCUSDT", expectedSymbol: "BTCUSDT"},
		{name: "小寫的改成大寫去問", askedSymbol: "btcusdt", expectedSymbol: "BTCUSDT"},
		{name: "大小寫混著的也改成大寫去問", askedSymbol: "BtcUsdt", expectedSymbol: "BTCUSDT"},
		{name: "沒有大小寫之分的台股代號原樣去問", askedSymbol: "0050", expectedSymbol: "0050"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			queryDomain, err := NewKCandleQueryDomain(KCandleQueryDto{
				Symbol: testCase.askedSymbol, StartTime: startTime, EndTime: endTime,
			})

			assert.NoError(t, err)
			assert.Equal(t, testCase.expectedSymbol, queryDomain.Symbol())
		})
	}
}

const seriesQueryMaxBucketCount = 1000

func TestKCandleSeriesQueryDomain_AcceptsARangeThatFitsTheLimit(t *testing.T) {
	testCases := []struct {
		name                      string
		startTime                 string
		endTime                   string
		interval                  string
		expectedSourceCandleLimit int
	}{
		{
			name:      "a range cut into exactly as many buckets as one query may answer with",
			startTime: "2026-09-02T00:00:00Z", endTime: "2026-09-05T11:15:00Z", interval: "5m",
			expectedSourceCandleLimit: 1000 * 5,
		},
		{
			name:      "the same start and end is one bucket",
			startTime: "2026-09-02T10:00:00Z", endTime: "2026-09-02T10:00:00Z", interval: "1h",
			expectedSourceCandleLimit: 2 * 60,
		},
		{
			name:      "a range too wide for five minutes fits comfortably at a day",
			startTime: "2026-09-02T00:00:00Z", endTime: "2026-09-05T11:20:00Z", interval: "1d",
			expectedSourceCandleLimit: 4 * 1440,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			seriesQueryDomain, err := NewKCandleSeriesQueryDomain(KCandleSeriesQueryDto{
				Symbol:    "BTCUSDT",
				StartTime: testsupport.MustParseTime(t, testCase.startTime),
				EndTime:   testsupport.MustParseTime(t, testCase.endTime),
				Interval:  testCase.interval,
			}, testsupport.CryptoMarket(), seriesQueryMaxBucketCount)

			require.NoError(t, err)
			assert.Equal(t, "BTCUSDT", seriesQueryDomain.RangeQuery().Symbol())
			assert.Equal(t, testsupport.MustParseTime(t, testCase.startTime), seriesQueryDomain.RangeQuery().StartTime())
			assert.Equal(t, testsupport.MustParseTime(t, testCase.endTime), seriesQueryDomain.RangeQuery().EndTime())
			assert.Equal(t, testCase.expectedSourceCandleLimit, seriesQueryDomain.SourceCandleLimit())
		})
	}
}

func TestKCandleSeriesQueryDomain_RefusesAnIntervalThatCannotCutTheRange(t *testing.T) {
	testCases := []struct {
		name        string
		startTime   string
		endTime     string
		interval    string
		wantMessage string
	}{
		{
			name:        "too many buckets",
			startTime:   "2026-09-02T00:00:00Z",
			endTime:     "2026-09-05T11:25:00Z",
			interval:    "5m",
			wantMessage: "時間區間過大，請縮小區間；若指定了彙總刻度，也可以改用更長的一種（單次最多 1000 根）",
		},
		{
			name:        "an interval nobody offers",
			startTime:   "2026-09-02T10:00:00Z",
			endTime:     "2026-09-02T11:00:00Z",
			interval:    "7m",
			wantMessage: "彙總刻度只能是",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := NewKCandleSeriesQueryDomain(KCandleSeriesQueryDto{
				Symbol:    "BTCUSDT",
				StartTime: testsupport.MustParseTime(t, testCase.startTime),
				EndTime:   testsupport.MustParseTime(t, testCase.endTime),
				Interval:  testCase.interval,
			}, testsupport.CryptoMarket(), seriesQueryMaxBucketCount)

			require.ErrorIs(t, err, ErrKCandleValidation)
			assert.Contains(t, err.Error(), testCase.wantMessage)
		})
	}
}

func TestKCandleSeriesQueryDomain_RefusesWhatTheRangeQueryAlreadyRefuses(t *testing.T) {
	testCases := []struct {
		name                    string
		symbol                  string
		startTime               string
		endTime                 string
		expectedMessageFragment string
	}{
		{
			name: "no trading symbol", symbol: "",
			startTime: "2026-09-02T10:00:00Z", endTime: "2026-09-02T11:00:00Z",
			expectedMessageFragment: "必須指定交易標的",
		},
		{
			name: "ending before it starts", symbol: "BTCUSDT",
			startTime: "2026-09-02T10:00:00Z", endTime: "2026-09-02T09:00:00Z",
			expectedMessageFragment: "結束時間不得早於開始時間",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := NewKCandleSeriesQueryDomain(KCandleSeriesQueryDto{
				Symbol:    testCase.symbol,
				StartTime: testsupport.MustParseTime(t, testCase.startTime),
				EndTime:   testsupport.MustParseTime(t, testCase.endTime),
				Interval:  "1h",
			}, testsupport.CryptoMarket(), seriesQueryMaxBucketCount)

			require.ErrorIs(t, err, ErrKCandleValidation)
			assert.Contains(t, err.Error(), testCase.expectedMessageFragment)
		})
	}
}

func TestKCandleSeriesQueryDomain_DeclaringNoIntervalMeansOneMinute(t *testing.T) {
	seriesQueryDomain, err := NewKCandleSeriesQueryDomain(KCandleSeriesQueryDto{
		Symbol:    "BTCUSDT",
		StartTime: testsupport.MustParseTime(t, "2026-09-02T10:00:00Z"),
		EndTime:   testsupport.MustParseTime(t, "2026-09-02T10:55:00Z"),
	}, testsupport.CryptoMarket(), seriesQueryMaxBucketCount)

	require.NoError(t, err)
	assert.Equal(t, "1m", seriesQueryDomain.SeriesOf(nil).ToDto().Interval)
	// 55 one-minute buckets plus the spare bucket every read keeps so a tight limit never drops the newest bar.
	assert.Equal(t, 55+1, seriesQueryDomain.SourceCandleLimit())
}

func displayableCandleCountOf(displayableCandleCount int) *int {
	return &displayableCandleCount
}

// 09:00–13:30 in Taipei is 01:00–05:30 UTC.
// 2026-09-07 is a Monday and 09-12 a Saturday.
func TestKCandleSeriesQueryDomain_PicksTheFinestIntervalTheCallerCanDisplay(t *testing.T) {
	testCases := []struct {
		name                   string
		market                 market.MarketDomain
		startTime              string
		endTime                string
		displayableCandleCount int
		expectedInterval       string
	}{
		{
			name:   "台股看一整天：那二十四小時裡只有 390 分鐘有交易",
			market: testsupport.TaiwanStockMarket(),
			// From the previous trading day's close (05:30Z) to two hours after today's open (03:00Z): 270 + 120
			// minutes.
			startTime: "2026-09-07T03:00:00Z", endTime: "2026-09-08T03:00:00Z",
			displayableCandleCount: 400, expectedInterval: "1m",
		},
		{
			name:      "加密貨幣看同樣的一整天：1440 分鐘都在成交",
			market:    testsupport.CryptoMarket(),
			startTime: "2026-09-07T03:00:00Z", endTime: "2026-09-08T03:00:00Z",
			displayableCandleCount: 400, expectedInterval: "5m",
		},
		{
			name:      "台股看一個完整交易日：270 分鐘",
			market:    testsupport.TaiwanStockMarket(),
			startTime: "2026-09-07T01:00:00Z", endTime: "2026-09-07T05:30:00Z",
			displayableCandleCount: 400, expectedInterval: "1m",
		},
		{
			name:      "台股看五個交易日：1350 分鐘，一分鐘擺不下",
			market:    testsupport.TaiwanStockMarket(),
			startTime: "2026-09-07T01:00:00Z", endTime: "2026-09-11T05:30:00Z",
			displayableCandleCount: 400, expectedInterval: "5m",
		},
		{
			// A whole day of a market that never closes takes six four-hour candles; only the one-day interval fits it
			// in one.
			name:      "邊界：只擺得下一根",
			market:    testsupport.CryptoMarket(),
			startTime: "2026-09-07T00:00:00Z", endTime: "2026-09-08T00:00:00Z",
			displayableCandleCount: 1, expectedInterval: "1d",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			seriesQueryDomain, err := NewKCandleSeriesQueryDomain(
				KCandleSeriesQueryDto{
					Symbol:                 "2330",
					StartTime:              testsupport.MustParseTime(t, testCase.startTime),
					EndTime:                testsupport.MustParseTime(t, testCase.endTime),
					DisplayableCandleCount: displayableCandleCountOf(testCase.displayableCandleCount),
				}, testCase.market, seriesQueryMaxBucketCount)

			require.NoError(t, err)
			assert.Equal(t, testCase.expectedInterval, seriesQueryDomain.SeriesOf(nil).ToDto().Interval)
		})
	}
}

func TestKCandleSeriesQueryDomain_RefusesBothWaysOfAskingAtOnce(t *testing.T) {
	_, err := NewKCandleSeriesQueryDomain(KCandleSeriesQueryDto{
		Symbol:                 "BTCUSDT",
		StartTime:              testsupport.MustParseTime(t, "2026-09-07T01:00:00Z"),
		EndTime:                testsupport.MustParseTime(t, "2026-09-07T05:30:00Z"),
		Interval:               "5m",
		DisplayableCandleCount: displayableCandleCountOf(400),
	}, testsupport.CryptoMarket(), seriesQueryMaxBucketCount)

	require.ErrorIs(t, err, ErrKCandleValidation)
	assert.Contains(t, err.Error(), "只能挑一種")
}

// Zero is not the same as saying nothing: when nothing is said, the system picks the interval.
func TestKCandleSeriesQueryDomain_RefusesADisplayThatHoldsNothing(t *testing.T) {
	testCases := []struct {
		name                   string
		displayableCandleCount int
	}{
		{name: "零", displayableCandleCount: 0},
		{name: "負數", displayableCandleCount: -5},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := NewKCandleSeriesQueryDomain(KCandleSeriesQueryDto{
				Symbol:                 "BTCUSDT",
				StartTime:              testsupport.MustParseTime(t, "2026-09-07T01:00:00Z"),
				EndTime:                testsupport.MustParseTime(t, "2026-09-07T05:30:00Z"),
				DisplayableCandleCount: displayableCandleCountOf(testCase.displayableCandleCount),
			}, testsupport.CryptoMarket(), seriesQueryMaxBucketCount)

			require.ErrorIs(t, err, ErrKCandleValidation)
			assert.Contains(t, err.Error(), "可顯示根數必須大於零")
		})
	}
}

// An interval the system picked is never refused by the system's own limit on one read.
func TestKCandleSeriesQueryDomain_AChosenIntervalIsNeverRefusedByTheSystemsOwnCeiling(t *testing.T) {
	// The caller has room for 5000 and the system answers 1000 at most: the stricter one counts.
	// Ten days around the clock: 14400 one-minute candles, 2880 of five minutes, 960 of fifteen, which is within 1000.
	seriesQueryDomain, err := NewKCandleSeriesQueryDomain(
		KCandleSeriesQueryDto{
			Symbol:                 "BTCUSDT",
			StartTime:              testsupport.MustParseTime(t, "2026-09-01T00:00:00Z"),
			EndTime:                testsupport.MustParseTime(t, "2026-09-11T00:00:00Z"),
			DisplayableCandleCount: displayableCandleCountOf(5000),
		}, testsupport.CryptoMarket(), seriesQueryMaxBucketCount)

	require.NoError(t, err)
	assert.Equal(t, "15m", seriesQueryDomain.SeriesOf(nil).ToDto().Interval)
}

// The limit counts trading buckets too, or the system would refuse the interval it picked itself.
func TestKCandleSeriesQueryDomain_TheCeilingCountsTheBucketsThatHoldTrading(t *testing.T) {
	t.Run("台股明確指定一分鐘看一整天：271 格，答得出來", func(t *testing.T) {
		seriesQueryDomain, err := NewKCandleSeriesQueryDomain(
			KCandleSeriesQueryDto{
				Symbol:    "2330",
				StartTime: testsupport.MustParseTime(t, "2026-09-07T03:00:00Z"),
				EndTime:   testsupport.MustParseTime(t, "2026-09-08T03:00:00Z"),
				Interval:  "1m",
			}, testsupport.TaiwanStockMarket(), seriesQueryMaxBucketCount)

		require.NoError(t, err)
		// 150 buckets from Monday 03:00 to the close plus 121 from Tuesday's open to 03:00 make 271, plus one in
		// reserve.
		assert.Equal(t, 272, seriesQueryDomain.SourceCandleLimit())
	})

	t.Run("加密貨幣同一段一分鐘：1440 根，仍然要太多", func(t *testing.T) {
		_, err := NewKCandleSeriesQueryDomain(
			KCandleSeriesQueryDto{
				Symbol:    "BTCUSDT",
				StartTime: testsupport.MustParseTime(t, "2026-09-07T03:00:00Z"),
				EndTime:   testsupport.MustParseTime(t, "2026-09-08T03:00:00Z"),
				Interval:  "1m",
			}, testsupport.CryptoMarket(), seriesQueryMaxBucketCount)

		require.ErrorIs(t, err, ErrKCandleValidation)
		assert.Contains(t, err.Error(), "時間區間過大")
	})
}

// A stretch without any trading is not an error; the answer is that there is nothing to draw.
func TestKCandleSeriesQueryDomain_AStretchWithNoTradingIsNotRefused(t *testing.T) {
	testCases := []struct {
		name      string
		startTime string
		endTime   string
	}{
		{name: "整個週六", startTime: "2026-09-11T16:00:00Z", endTime: "2026-09-12T16:00:00Z"},
		{name: "整段落在收盤之後", startTime: "2026-09-07T06:00:00Z", endTime: "2026-09-07T08:00:00Z"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			seriesQueryDomain, err := NewKCandleSeriesQueryDomain(
				KCandleSeriesQueryDto{
					Symbol:                 "2330",
					StartTime:              testsupport.MustParseTime(t, testCase.startTime),
					EndTime:                testsupport.MustParseTime(t, testCase.endTime),
					DisplayableCandleCount: displayableCandleCountOf(400),
				}, testsupport.TaiwanStockMarket(), seriesQueryMaxBucketCount)

			require.NoError(t, err)
			assert.Empty(t, seriesQueryDomain.SeriesOf(nil).ToDto().KCandles)
		})
	}
}

// Picking an interval looks only at trading hours, not at a list of holidays; Monday 2026-09-07 to Wednesday 09-09 has
// three sessions.
func TestKCandleSeriesQueryDomain_DoesNotDeductHolidaysWhenPickingTheInterval(t *testing.T) {
	displayableCandleCount := 200

	seriesQueryDomain, err := NewKCandleSeriesQueryDomain(
		KCandleSeriesQueryDto{
			Symbol:                 "2330",
			StartTime:              testsupport.MustParseTime(t, "2026-09-07T01:00:00Z"),
			EndTime:                testsupport.MustParseTime(t, "2026-09-09T05:30:00Z"),
			DisplayableCandleCount: &displayableCandleCount,
		}, testsupport.TaiwanStockMarket(), seriesQueryMaxBucketCount)

	require.NoError(t, err)
	// Three trading days of 54 buckets are 162, which fit in 200 places even when one of the days did not trade at all.
	assert.Equal(t, "5m", seriesQueryDomain.SeriesOf(nil).ToDto().Interval)
	assert.Equal(t, (162+1)*5, seriesQueryDomain.SourceCandleLimit())
}

func TestKCandleSeriesQueryDomain_ChoosesACoarsenessWhenTheCallerSaysNothing(t *testing.T) {
	// Callers naming neither interval nor display budget get the finest interval that fits instead of a refusal.
	testCases := []struct {
		name             string
		market           market.MarketDomain
		startTime        string
		endTime          string
		expectedInterval string
	}{
		{
			name:   "a round-the-clock week is fifteen minutes",
			market: testsupport.CryptoMarket(),
			// 10080 minutes of trading: a minute needs 10080 places and five minutes
			// 2016, both past the ceiling; fifteen needs 672.
			startTime: "2026-09-01T00:00:00Z", endTime: "2026-09-08T00:00:00Z",
			expectedInterval: "15m",
		},
		{
			name:   "the same week of a market that shuts is five minutes",
			market: testsupport.TaiwanStockMarket(),
			// The same seven days hold five sessions of 270 minutes: a minute needs
			// 1350 places, five minutes 270.
			startTime: "2026-08-31T00:00:00Z", endTime: "2026-09-07T00:00:00Z",
			expectedInterval: "5m",
		},
		{
			name:      "half an hour is still the finest there is",
			market:    testsupport.CryptoMarket(),
			startTime: "2026-09-01T00:00:00Z", endTime: "2026-09-01T00:30:00Z",
			expectedInterval: "1m",
		},
		{
			// 1,000 trading minutes fit the ceiling by slot count though the inclusive stretch holds one more candle,
			// so the case pins the interval rather than the count.
			name:      "a stretch holding exactly as many minutes of trading as the ceiling allows",
			market:    testsupport.CryptoMarket(),
			startTime: "2026-09-01T00:00:00Z", endTime: "2026-09-01T16:40:00Z",
			expectedInterval: "1m",
		},
		{
			name:      "one minute more than the ceiling allows steps to the next coarseness",
			market:    testsupport.CryptoMarket(),
			startTime: "2026-09-01T00:00:00Z", endTime: "2026-09-01T16:41:00Z",
			expectedInterval: "5m",
		},
		{
			name:      "a year is a day a candle, and is answered rather than refused",
			market:    testsupport.CryptoMarket(),
			startTime: "2026-01-01T00:00:00Z", endTime: "2026-12-31T00:00:00Z",
			expectedInterval: "1d",
		},
		{
			// A no-trading stretch settles on the finest interval and answers empty rather than being refused.
			name:      "a Saturday of a market that shuts settles on the finest and answers empty",
			market:    testsupport.TaiwanStockMarket(),
			startTime: "2026-09-05T00:00:00Z", endTime: "2026-09-05T23:59:00Z",
			expectedInterval: "1m",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			seriesQueryDomain, err := NewKCandleSeriesQueryDomain(KCandleSeriesQueryDto{
				Symbol:    "BTCUSDT",
				StartTime: testsupport.MustParseTime(t, testCase.startTime),
				EndTime:   testsupport.MustParseTime(t, testCase.endTime),
			}, testCase.market, seriesQueryMaxBucketCount)

			require.NoError(t, err)
			assert.Equal(
				t, testCase.expectedInterval, seriesQueryDomain.SeriesOf(nil).ToDto().Interval)
		})
	}
}

func TestKCandleSeriesQueryDomain_StillRefusesWhatNoCoarsenessCanHold(t *testing.T) {
	// The ceiling still refuses what no interval can fit: ten years needs 3650 daily candles.
	_, err := NewKCandleSeriesQueryDomain(KCandleSeriesQueryDto{
		Symbol:    "BTCUSDT",
		StartTime: testsupport.MustParseTime(t, "2016-01-01T00:00:00Z"),
		EndTime:   testsupport.MustParseTime(t, "2026-01-01T00:00:00Z"),
	}, testsupport.CryptoMarket(), seriesQueryMaxBucketCount)

	require.Error(t, err)
	assert.ErrorIs(t, err, ErrKCandleValidation)
	assert.Contains(t, err.Error(), "時間區間過大")
}

func TestKCandleSeriesQueryDomain_KeepsRefusingACoarsenessTheCallerNamedItself(t *testing.T) {
	// An explicitly named interval is still refused when too wide; only unspecified callers get flexibility.
	_, err := NewKCandleSeriesQueryDomain(KCandleSeriesQueryDto{
		Symbol:    "BTCUSDT",
		StartTime: testsupport.MustParseTime(t, "2026-01-01T00:00:00Z"),
		EndTime:   testsupport.MustParseTime(t, "2026-12-31T00:00:00Z"),
		Interval:  "1m",
	}, testsupport.CryptoMarket(), seriesQueryMaxBucketCount)

	require.Error(t, err)
	assert.ErrorIs(t, err, ErrKCandleValidation)
	assert.Contains(t, err.Error(), "時間區間過大")
}

func TestKCandleSeriesQueryDomain_StillHonoursADisplayBudgetWhenOneIsNamed(t *testing.T) {
	// A named display budget wins over the ceiling when tighter: 672 buckets fit 1000 but not 400, so it steps one
	// coarser.
	seriesQueryDomain, err := NewKCandleSeriesQueryDomain(KCandleSeriesQueryDto{
		Symbol:                 "BTCUSDT",
		StartTime:              testsupport.MustParseTime(t, "2026-09-01T00:00:00Z"),
		EndTime:                testsupport.MustParseTime(t, "2026-09-08T00:00:00Z"),
		DisplayableCandleCount: displayableCandleCountOf(400),
	}, testsupport.CryptoMarket(), seriesQueryMaxBucketCount)

	require.NoError(t, err)
	assert.Equal(t, "1h", seriesQueryDomain.SeriesOf(nil).ToDto().Interval)
}

func TestKCandleSeriesQueryDomain_TaiwanYearsAreRefusedNowThatTheBucketsAreCounted(t *testing.T) {
	// Five years of a Taiwan stock are 1304 one-day buckets. Dividing trading time by the interval gives only 244 and
	// would let more than the maximum through.
	testCases := []struct {
		name     string
		queryDto KCandleSeriesQueryDto
	}{
		{
			name: "什麼都不說：挑到最粗的一天,而一天一根仍然切太多格",
			queryDto: KCandleSeriesQueryDto{
				Symbol:    "2330",
				StartTime: testsupport.MustParseTime(t, "2021-01-01T00:00:00Z"),
				EndTime:   testsupport.MustParseTime(t, "2026-01-01T00:00:00Z"),
			},
		},
		{
			name: "自己指定一天:照原樣拒絕",
			queryDto: KCandleSeriesQueryDto{
				Symbol:    "2330",
				StartTime: testsupport.MustParseTime(t, "2021-01-01T00:00:00Z"),
				EndTime:   testsupport.MustParseTime(t, "2026-01-01T00:00:00Z"),
				Interval:  "1d",
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := NewKCandleSeriesQueryDomain(
				testCase.queryDto, testsupport.TaiwanStockMarket(), seriesQueryMaxBucketCount)

			require.Error(t, err)
			assert.ErrorIs(t, err, ErrKCandleValidation)
			assert.Contains(t, err.Error(), "時間區間過大")
		})
	}
}

func TestKCandleSeriesQueryDomain_TaiwanAYearAnswersAtAFinerCoarsenessThanBefore(t *testing.T) {
	// Counting buckets also gives some requests a finer interval: a year of a Taiwan stock is 500 four-hour buckets and
	// fits, where division would give 1467 and fall back to one day.
	seriesQueryDomain, err := NewKCandleSeriesQueryDomain(
		KCandleSeriesQueryDto{
			Symbol:    "2330",
			StartTime: testsupport.MustParseTime(t, "2026-01-01T00:00:00Z"),
			EndTime:   testsupport.MustParseTime(t, "2026-12-31T00:00:00Z"),
		}, testsupport.TaiwanStockMarket(), seriesQueryMaxBucketCount)

	require.NoError(t, err)
	assert.Equal(t, "4h", seriesQueryDomain.SeriesOf(nil).ToDto().Interval)
}

// buildBucketKCandle fills unread figures with values that can't be mistaken for ones under test.
func buildBucketKCandle(
	t *testing.T, openTime string, open string, high string, low string, closePrice string, volume string,
) KCandle {
	t.Helper()

	return KCandle{
		Symbol:              "BTCUSDT",
		OpenTime:            testsupport.MustParseTime(t, openTime),
		Open:                decimal.RequireFromString(open),
		High:                decimal.RequireFromString(high),
		Low:                 decimal.RequireFromString(low),
		Close:               decimal.RequireFromString(closePrice),
		Volume:              decimal.RequireFromString(volume),
		QuoteVolume:         decimal.NewNullDecimal(decimal.RequireFromString(volume).Mul(decimal.NewFromInt(10))),
		TakerBuyBaseVolume:  decimal.NewNullDecimal(decimal.RequireFromString(volume).Div(decimal.NewFromInt(2))),
		TakerBuyQuoteVolume: decimal.NewNullDecimal(decimal.RequireFromString(volume).Mul(decimal.NewFromInt(5))),
	}
}

func TestKCandleBucketDomain_MergesTheCandlesItHolds(t *testing.T) {
	bucketStart := testsupport.MustParseTime(t, "2026-09-02T10:00:00Z")
	bucketDomain := NewKCandleBucketDomain(bucketStart, []KCandle{
		buildBucketKCandle(t, "2026-09-02T10:00:00Z", "100", "130", "95", "120", "3"),
		buildBucketKCandle(t, "2026-09-02T10:05:00Z", "120", "140", "90", "110", "7"),
	})

	mergedKCandle := bucketDomain.ToDto()

	assert.Equal(t, "BTCUSDT", mergedKCandle.Symbol)
	assert.Equal(t, bucketStart, mergedKCandle.OpenTime)
	assert.True(t, decimal.RequireFromString("100").Equal(mergedKCandle.Open), "open comes from the earliest candle")
	assert.True(t, decimal.RequireFromString("140").Equal(mergedKCandle.High), "high is the highest high")
	assert.True(t, decimal.RequireFromString("90").Equal(mergedKCandle.Low), "low is the lowest low")
	assert.True(t, decimal.RequireFromString("110").Equal(mergedKCandle.Close), "close comes from the latest candle")
	assert.True(t, decimal.RequireFromString("10").Equal(mergedKCandle.Volume), "volume is the sum")
	assert.True(t, decimal.RequireFromString("100").Equal(mergedKCandle.QuoteVolume.Decimal))
	assert.True(t, decimal.RequireFromString("5").Equal(mergedKCandle.TakerBuyBaseVolume.Decimal))
	assert.True(t, decimal.RequireFromString("50").Equal(mergedKCandle.TakerBuyQuoteVolume.Decimal))
}

func TestKCandleBucketDomain_KeepsUnreportedFiguresUnreported(t *testing.T) {
	// A market without turnover must merge to absent turnover, not a confident zero.
	unreportingKCandle := func(openTime string, volume string) KCandle {
		kCandle := buildBucketKCandle(t, openTime, "100", "130", "95", "120", volume)
		kCandle.QuoteVolume = decimal.NullDecimal{}
		kCandle.TakerBuyBaseVolume = decimal.NullDecimal{}
		kCandle.TakerBuyQuoteVolume = decimal.NullDecimal{}

		return kCandle
	}

	bucketDomain := NewKCandleBucketDomain(
		testsupport.MustParseTime(t, "2026-09-02T10:00:00Z"),
		[]KCandle{
			unreportingKCandle("2026-09-02T10:00:00Z", "3"),
			unreportingKCandle("2026-09-02T10:05:00Z", "7"),
		})

	mergedKCandle := bucketDomain.ToDto()

	assert.False(t, mergedKCandle.QuoteVolume.Valid)
	assert.False(t, mergedKCandle.TakerBuyBaseVolume.Valid)
	assert.False(t, mergedKCandle.TakerBuyQuoteVolume.Valid)
	assert.True(t, decimal.RequireFromString("10").Equal(mergedKCandle.Volume))
}

func TestKCandleBucketDomain_DecidesOpenAndCloseByOpenTimeNotByPosition(t *testing.T) {
	bucketDomain := NewKCandleBucketDomain(
		testsupport.MustParseTime(t, "2026-09-02T10:00:00Z"),
		[]KCandle{
			buildBucketKCandle(t, "2026-09-02T10:05:00Z", "120", "140", "90", "110", "7"),
			buildBucketKCandle(t, "2026-09-02T10:00:00Z", "100", "130", "95", "120", "3"),
		})

	mergedKCandle := bucketDomain.ToDto()

	assert.True(t, decimal.RequireFromString("100").Equal(mergedKCandle.Open))
	assert.True(t, decimal.RequireFromString("110").Equal(mergedKCandle.Close))
}

func TestKCandleBucketDomain_HoldingOneCandleKeepsItsFiguresAsTheyAre(t *testing.T) {
	bucketStart := testsupport.MustParseTime(t, "2026-09-02T10:00:00Z")
	bucketDomain := NewKCandleBucketDomain(bucketStart, []KCandle{
		buildBucketKCandle(t, "2026-09-02T10:35:00Z", "100", "110", "90", "105", "4"),
	})

	mergedKCandle := bucketDomain.ToDto()

	assert.Equal(t, bucketStart, mergedKCandle.OpenTime, "the bucket's start, not the candle's")
	assert.True(t, decimal.RequireFromString("100").Equal(mergedKCandle.Open))
	assert.True(t, decimal.RequireFromString("110").Equal(mergedKCandle.High))
	assert.True(t, decimal.RequireFromString("90").Equal(mergedKCandle.Low))
	assert.True(t, decimal.RequireFromString("105").Equal(mergedKCandle.Close))
	assert.True(t, decimal.RequireFromString("4").Equal(mergedKCandle.Volume))
}

func TestKCandleBucketDomain_ToVoIsTheSameMergeInTheShapeAScriptSees(t *testing.T) {
	bucketStart := testsupport.MustParseTime(t, "2026-09-02T10:00:00Z")
	bucketDomain := NewKCandleBucketDomain(bucketStart, []KCandle{
		buildBucketKCandle(t, "2026-09-02T10:00:00Z", "100", "130", "95", "120", "3"),
		buildBucketKCandle(t, "2026-09-02T10:05:00Z", "120", "140", "90", "110", "7"),
	})

	kCandleVo := bucketDomain.ToVo()

	assert.Equal(t, "BTCUSDT", kCandleVo.Symbol)
	assert.InDelta(t, 100.0, kCandleVo.Open, 0.0001, "open comes from the earliest candle")
	assert.InDelta(t, 140.0, kCandleVo.High, 0.0001, "high is the highest high")
	assert.InDelta(t, 90.0, kCandleVo.Low, 0.0001, "low is the lowest low")
	assert.InDelta(t, 110.0, kCandleVo.Close, 0.0001, "close comes from the latest candle")
	assert.InDelta(t, 10.0, kCandleVo.Volume, 0.0001, "volume is the sum")
	assert.InDelta(t, 100.0, kCandleVo.QuoteVolume, 0.0001)
	assert.InDelta(t, 5.0, kCandleVo.TakerBuyBaseVolume, 0.0001)
	assert.InDelta(t, 50.0, kCandleVo.TakerBuyQuoteVolume, 0.0001)
}

func TestKCandleBucketDomain_ToVoCarriesTheBucketsOpenTimeAsSeconds(t *testing.T) {
	// Scripts get the bucket's start as seconds so they can't reach the clock through a time value.
	bucketStart := testsupport.MustParseTime(t, "2026-09-02T10:00:00Z")
	bucketDomain := NewKCandleBucketDomain(bucketStart, []KCandle{
		buildBucketKCandle(t, "2026-09-02T10:35:00Z", "100", "110", "90", "105", "1"),
	})

	assert.Equal(t, bucketStart.Unix(), bucketDomain.ToVo().OpenTimeUnixSeconds)
}

func buildSeriesKCandle(t *testing.T, openTime string, closePrice string) KCandle {
	t.Helper()

	return KCandle{
		Symbol:              "BTCUSDT",
		OpenTime:            testsupport.MustParseTime(t, openTime),
		Open:                decimal.NewFromInt(100),
		High:                decimal.NewFromInt(110),
		Low:                 decimal.NewFromInt(90),
		Close:               decimal.RequireFromString(closePrice),
		Volume:              decimal.NewFromInt(1),
		QuoteVolume:         decimal.NewNullDecimal(decimal.NewFromInt(1)),
		TakerBuyBaseVolume:  decimal.NewNullDecimal(decimal.NewFromInt(1)),
		TakerBuyQuoteVolume: decimal.NewNullDecimal(decimal.NewFromInt(1)),
	}
}

func buildSeriesDomain(t *testing.T, declaredInterval string, kCandles []KCandle) KCandleSeriesDomain {
	t.Helper()

	intervalDomain, err := market.NewAggregationIntervalDomain(declaredInterval)
	require.NoError(t, err)

	return NewKCandleSeriesDomain("BTCUSDT", intervalDomain, kCandles)
}

func TestKCandleSeriesDomain_PutsEachCandleInItsOwnBucket(t *testing.T) {
	testCases := []struct {
		name                 string
		declaredInterval     string
		openTimes            []string
		expectedBucketStarts []string
	}{
		{
			name: "candles either side of an hour edge become two candles", declaredInterval: "1h",
			openTimes:            []string{"2026-09-02T10:55:00Z", "2026-09-02T11:00:00Z"},
			expectedBucketStarts: []string{"2026-09-02T10:00:00Z", "2026-09-02T11:00:00Z"},
		},
		{
			name: "five minutes leaves every candle as its own", declaredInterval: "5m",
			openTimes: []string{"2026-09-02T10:00:00Z", "2026-09-02T10:05:00Z", "2026-09-02T10:10:00Z"},
			expectedBucketStarts: []string{
				"2026-09-02T10:00:00Z", "2026-09-02T10:05:00Z", "2026-09-02T10:10:00Z",
			},
		},
		{
			name: "candles either side of midnight become two days", declaredInterval: "1d",
			openTimes:            []string{"2026-09-02T23:55:00Z", "2026-09-03T00:00:00Z"},
			expectedBucketStarts: []string{"2026-09-02T00:00:00Z", "2026-09-03T00:00:00Z"},
		},
		{
			name: "a bucket nothing fell into is absent from the series", declaredInterval: "1h",
			openTimes:            []string{"2026-09-02T10:05:00Z", "2026-09-02T12:30:00Z"},
			expectedBucketStarts: []string{"2026-09-02T10:00:00Z", "2026-09-02T12:00:00Z"},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			kCandles := make([]KCandle, 0, len(testCase.openTimes))
			for _, openTime := range testCase.openTimes {
				kCandles = append(kCandles, buildSeriesKCandle(t, openTime, "105"))
			}

			seriesDto := buildSeriesDomain(t, testCase.declaredInterval, kCandles).ToDto()

			actualBucketStarts := make([]string, 0, len(seriesDto.KCandles))
			for _, aggregatedKCandle := range seriesDto.KCandles {
				actualBucketStarts = append(actualBucketStarts, aggregatedKCandle.OpenTime.Format("2006-01-02T15:04:05Z"))
			}
			assert.Equal(t, testCase.expectedBucketStarts, actualBucketStarts)
		})
	}
}

func TestKCandleSeriesDomain_RunsEarliestFirstWhateverOrderItRead(t *testing.T) {
	seriesDto := buildSeriesDomain(t, "1h", []KCandle{
		buildSeriesKCandle(t, "2026-09-02T12:00:00Z", "105"),
		buildSeriesKCandle(t, "2026-09-02T10:00:00Z", "105"),
		buildSeriesKCandle(t, "2026-09-02T11:00:00Z", "105"),
	}).ToDto()

	assert.Equal(t,
		[]string{"2026-09-02T10:00:00Z", "2026-09-02T11:00:00Z", "2026-09-02T12:00:00Z"},
		[]string{
			seriesDto.KCandles[0].OpenTime.Format("2006-01-02T15:04:05Z"),
			seriesDto.KCandles[1].OpenTime.Format("2006-01-02T15:04:05Z"),
			seriesDto.KCandles[2].OpenTime.Format("2006-01-02T15:04:05Z"),
		})
}

func TestKCandleSeriesDomain_MergesEveryCandleThatSharesABucket(t *testing.T) {
	seriesDto := buildSeriesDomain(t, "1h", []KCandle{
		buildSeriesKCandle(t, "2026-09-02T10:00:00Z", "120"),
		buildSeriesKCandle(t, "2026-09-02T10:05:00Z", "110"),
	}).ToDto()

	require.Len(t, seriesDto.KCandles, 1)
	assert.True(t, decimal.NewFromInt(110).Equal(seriesDto.KCandles[0].Close),
		"the bucket closes where its latest candle closed")
	assert.True(t, decimal.NewFromInt(2).Equal(seriesDto.KCandles[0].Volume),
		"the bucket traded what both candles traded")
}

func TestKCandleSeriesDomain_ReadingNothingIsAnEmptySeries(t *testing.T) {
	seriesDto := buildSeriesDomain(t, "1h", []KCandle{}).ToDto()

	assert.Empty(t, seriesDto.KCandles)
	assert.Equal(t, "BTCUSDT", seriesDto.Symbol)
	assert.Equal(t, "1h", seriesDto.Interval)
}

func TestKCandleSeriesDomain_NamesTheIntervalItWasCutAt(t *testing.T) {
	seriesDto := buildSeriesDomain(t, "", []KCandle{
		buildSeriesKCandle(t, "2026-09-02T10:00:00Z", "105"),
	}).ToDto()

	assert.Equal(t, "1m", seriesDto.Interval, "declaring nothing means one minute")
}

func TestKCandleSeriesDomain_BucketsAreHandedOutEarliestFirst(t *testing.T) {
	// Consumers rely on the series guaranteeing time order regardless of read order.
	seriesDomain := buildSeriesDomain(t, "1h", []KCandle{
		buildSeriesKCandle(t, "2026-09-02T12:00:00Z", "120"),
		buildSeriesKCandle(t, "2026-09-02T10:00:00Z", "100"),
		buildSeriesKCandle(t, "2026-09-02T11:00:00Z", "110"),
	})

	buckets := seriesDomain.Buckets()

	require.Len(t, buckets, 3)
	assert.Equal(t, testsupport.MustParseTime(t, "2026-09-02T10:00:00Z"), buckets[0].ToDto().OpenTime)
	assert.Equal(t, testsupport.MustParseTime(t, "2026-09-02T11:00:00Z"), buckets[1].ToDto().OpenTime)
	assert.Equal(t, testsupport.MustParseTime(t, "2026-09-02T12:00:00Z"), buckets[2].ToDto().OpenTime)
}

func TestKCandleSeriesDomain_BucketsLeaveOutTheStretchesNothingFellInto(t *testing.T) {
	// No candle is invented for a missing hour, since it would look real and imply flat trading.
	seriesDomain := buildSeriesDomain(t, "1h", []KCandle{
		buildSeriesKCandle(t, "2026-09-02T10:00:00Z", "100"),
		buildSeriesKCandle(t, "2026-09-02T12:00:00Z", "120"),
	})

	buckets := seriesDomain.Buckets()

	require.Len(t, buckets, 2)
	assert.Equal(t, testsupport.MustParseTime(t, "2026-09-02T10:00:00Z"), buckets[0].ToDto().OpenTime)
	assert.Equal(t, testsupport.MustParseTime(t, "2026-09-02T12:00:00Z"), buckets[1].ToDto().OpenTime)
}

func TestKCandleSeriesDomain_BucketsGatherEveryCandleOfTheSameStretch(t *testing.T) {
	seriesDomain := buildSeriesDomain(t, "1h", []KCandle{
		buildSeriesKCandle(t, "2026-09-02T10:00:00Z", "100"),
		buildSeriesKCandle(t, "2026-09-02T10:05:00Z", "105"),
		buildSeriesKCandle(t, "2026-09-02T10:55:00Z", "155"),
	})

	buckets := seriesDomain.Buckets()

	require.Len(t, buckets, 1)
	assert.True(t, decimal.RequireFromString("155").Equal(buckets[0].ToDto().Close),
		"三根都併進同一格，收盤價來自最晚那一根")
}

func TestKCandleSeriesDomain_BucketsOfNoCandlesIsEmptyRatherThanNothing(t *testing.T) {
	seriesDomain := buildSeriesDomain(t, "1h", []KCandle{})

	buckets := seriesDomain.Buckets()

	assert.NotNil(t, buckets)
	assert.Empty(t, buckets)
}

func priceLimitedMarket() market.MarketDomain {
	rules := testsupport.TaiwanStockRules()
	rules.DailyPriceLimitRate = decimal.RequireFromString("0.1")

	return market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketTaiwanStock: rules}).
		MarketOf(string(market.MarketTaiwanStock))
}

// pricedBar is a stored candle flat at one price, with 100 units traded, 40 of them bought by takers for 4000.
type pricedBar struct {
	at    string
	price string
}

// barMoment reads a day, or a minute of a day.
func barMoment(t *testing.T, written string) time.Time {
	t.Helper()

	layout := time.DateOnly
	if len(written) > len(time.DateOnly) {
		layout = "2006-01-02T15:04"
	}
	moment, err := time.Parse(layout, written)
	require.NoError(t, err)

	return moment
}

func storedBars(t *testing.T, bars []pricedBar) []KCandle {
	t.Helper()

	kCandles := make([]KCandle, 0, len(bars))
	for _, bar := range bars {
		price := decimal.RequireFromString(bar.price)
		kCandles = append(kCandles, KCandle{
			Symbol: "0050", OpenTime: barMoment(t, bar.at), Open: price, High: price, Low: price, Close: price,
			Volume:              decimal.NewFromInt(100),
			QuoteVolume:         decimal.NewNullDecimal(decimal.NewFromInt(10000)),
			TakerBuyBaseVolume:  decimal.NewNullDecimal(decimal.NewFromInt(40)),
			TakerBuyQuoteVolume: decimal.NewNullDecimal(decimal.NewFromInt(4000)),
		})
	}

	return kCandles
}

func TestPriceAdjustmentDomain_SplitsAreRestored(t *testing.T) {
	testCases := []struct {
		name     string
		bars     []pricedBar
		expected []string
		// expectedVolume is the first candle's.
		expectedVolume string
	}{
		{"1 for 4", []pricedBar{{"2025-06-10", "188"}, {"2025-06-18", "47"}, {"2025-06-19", "48"}},
			[]string{"47", "47", "48"}, "400"},
		{"1 for 3 divides evenly", []pricedBar{{"2025-06-17", "300"}, {"2025-06-18", "100"}}, []string{"100", "100"}, "300"},
		{"5 into 1", []pricedBar{{"2025-06-17", "10"}, {"2025-06-18", "50"}}, []string{"50", "50"}, "20"},
		{"two splits multiply", []pricedBar{{"2025-06-16", "800"}, {"2025-06-17", "400"}, {"2025-06-18", "100"}},
			[]string{"100", "100", "100"}, "800"},
		{"two reverse splits multiply", []pricedBar{{"2025-06-16", "10"}, {"2025-06-17", "20"}, {"2025-06-18", "60"}},
			[]string{"60", "60", "60"}, "16.6666666666666667"},
		{"a split and its reverse cancel out", []pricedBar{{"2025-06-16", "50"}, {"2025-06-17", "100"}, {"2025-06-18", "50"}},
			[]string{"50", "50", "50"}, "100"},
		{"a tenth below the ratio is still a split", []pricedBar{{"2025-06-17", "180"}, {"2025-06-18", "100"}},
			[]string{"90", "100"}, "200"},
		{"a tenth above the ratio is still a split", []pricedBar{{"2025-06-17", "220"}, {"2025-06-18", "100"}},
			[]string{"110", "100"}, "200"},
		{"fifteen days apart", []pricedBar{{"2025-06-03", "200"}, {"2025-06-18", "100"}}, []string{"100", "100"}, "200"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			stored := storedBars(t, testCase.bars)

			adjusted := NewPriceAdjustmentDomain(priceLimitedMarket()).Adjusted(stored)

			require.Len(t, adjusted, len(testCase.expected))
			for candleIndex, expected := range testCase.expected {
				assertDecimalEqual(t, expected, adjusted[candleIndex].Open)
				assertDecimalEqual(t, expected, adjusted[candleIndex].High)
				assertDecimalEqual(t, expected, adjusted[candleIndex].Low)
				assertDecimalEqual(t, expected, adjusted[candleIndex].Close)
			}
			assertDecimalEqual(t, testCase.expectedVolume, adjusted[0].Volume)
			// Takers bought 40 of every 100 units before the split, and still did after it.
			assert.Equal(t, decimal.RequireFromString(testCase.expectedVolume).Mul(decimal.RequireFromString("0.4")).StringFixed(8),
				adjusted[0].TakerBuyBaseVolume.Decimal.StringFixed(8))
			assertDecimalEqual(t, "10000", adjusted[0].QuoteVolume.Decimal)
			assertDecimalEqual(t, "4000", adjusted[0].TakerBuyQuoteVolume.Decimal)
			assert.Equal(t, storedBars(t, testCase.bars), stored, "what was read must stay as it was stored")
		})
	}
}

func TestPriceAdjustmentDomain_PricesThatNeverSplitAreLeftAlone(t *testing.T) {
	testCases := []struct {
		name   string
		market market.MarketDomain
		bars   []pricedBar
	}{
		{"nothing read", priceLimitedMarket(), nil},
		{"a crypto pair that halves overnight", testsupport.CryptoMarket(), []pricedBar{{"2025-06-17", "200"}, {"2025-06-18", "100"}}},
		{"a limit-down day", priceLimitedMarket(), []pricedBar{{"2025-06-17", "100"}, {"2025-06-18", "90"}}},
		{"a jump far from any whole ratio", priceLimitedMarket(), []pricedBar{{"2025-06-17", "150"}, {"2025-06-18", "100"}}},
		{"just under a tenth below the ratio", priceLimitedMarket(), []pricedBar{{"2025-06-17", "179.9"}, {"2025-06-18", "100"}}},
		{"just over a tenth above the ratio", priceLimitedMarket(), []pricedBar{{"2025-06-17", "220.1"}, {"2025-06-18", "100"}}},
		{"sixteen days apart", priceLimitedMarket(), []pricedBar{{"2025-06-02", "200"}, {"2025-06-18", "100"}}},
		{"a fall within one day", priceLimitedMarket(), []pricedBar{{"2025-06-18T01:00", "200"}, {"2025-06-18T02:00", "100"}}},
		{"a price of zero", priceLimitedMarket(), []pricedBar{{"2025-06-17", "0"}, {"2025-06-18", "100"}}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			adjusted := NewPriceAdjustmentDomain(testCase.market).Adjusted(storedBars(t, testCase.bars))

			assert.Equal(t, storedBars(t, testCase.bars), adjusted)
		})
	}
}

func TestPriceAdjustmentDomain_ASplitIsReadBetweenTheLastCloseAndTheFirstOpen(t *testing.T) {
	stored := storedBars(t, []pricedBar{{"2025-06-17", "150"}, {"2025-06-18", "60"}})
	stored[0].Close = decimal.NewFromInt(188)
	stored[1].Open = decimal.NewFromInt(47)

	adjusted := NewPriceAdjustmentDomain(priceLimitedMarket()).Adjusted(stored)

	assertDecimalEqual(t, "37.5", adjusted[0].Open)
	assertDecimalEqual(t, "47", adjusted[0].Close)
	assertDecimalEqual(t, "47", adjusted[1].Open)
}
