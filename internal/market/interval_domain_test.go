package market

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func mustParseTime(t *testing.T, value string) time.Time {
	t.Helper()

	parsedTime, err := time.Parse(time.RFC3339, value)
	require.NoError(t, err)

	return parsedTime
}

func TestNewAggregationIntervalDomain_ReadsWhatWasDeclared(t *testing.T) {
	testCases := []struct {
		name          string
		declared      string
		expectedValue AggregationIntervalVo
	}{
		{name: "one minute", declared: "1m", expectedValue: AggregationIntervalOneMinute},
		{name: "five minutes", declared: "5m", expectedValue: AggregationIntervalFiveMinutes},
		{name: "fifteen minutes", declared: "15m", expectedValue: AggregationIntervalFifteenMinutes},
		{name: "one hour", declared: "1h", expectedValue: AggregationIntervalOneHour},
		{name: "four hours", declared: "4h", expectedValue: AggregationIntervalFourHours},
		{name: "one day", declared: "1d", expectedValue: AggregationIntervalOneDay},
		{name: "surrounding blanks and letter case", declared: "  1H ", expectedValue: AggregationIntervalOneHour},
		{
			name: "declaring nothing means one minute", declared: "",
			expectedValue: AggregationIntervalOneMinute,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			intervalDomain, err := NewAggregationIntervalDomain(testCase.declared)

			require.NoError(t, err)
			assert.Equal(t, testCase.expectedValue, intervalDomain.Value())
		})
	}
}

func TestNewAggregationIntervalDomain_RefusesAnythingElse(t *testing.T) {
	testCases := []struct {
		name     string
		declared string
	}{
		{name: "a length nobody offers", declared: "7m"},
		{name: "a length that would not divide a day", declared: "7h"},
		{name: "not a length at all", declared: "hourly"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := NewAggregationIntervalDomain(testCase.declared)

			// The wrapping sentinel is asserted by the callers that wrap this error.
			require.Error(t, err)
			assert.Contains(t, err.Error(), "彙總刻度只能是 1m、5m、15m、1h、4h、1d 其中之一")
		})
	}
}

func TestAggregationIntervalDomain_BucketStartCutsFromMidnight(t *testing.T) {
	testCases := []struct {
		name                string
		declared            string
		moment              string
		expectedBucketStart string
	}{
		{
			name: "five minutes leaves an aligned moment where it is", declared: "5m",
			moment: "2026-09-02T10:05:00Z", expectedBucketStart: "2026-09-02T10:05:00Z",
		},
		{
			name: "an hour swallows the minutes", declared: "1h",
			moment: "2026-09-02T10:35:00Z", expectedBucketStart: "2026-09-02T10:00:00Z",
		},
		{
			name: "the last five minutes of an hour still belong to that hour", declared: "1h",
			moment: "2026-09-02T10:55:00Z", expectedBucketStart: "2026-09-02T10:00:00Z",
		},
		{
			name: "a quarter of an hour", declared: "15m",
			moment: "2026-09-02T10:44:00Z", expectedBucketStart: "2026-09-02T10:30:00Z",
		},
		{
			name: "four hours are cut from midnight, not from the hour asked about", declared: "4h",
			moment: "2026-09-02T02:03:00Z", expectedBucketStart: "2026-09-02T00:00:00Z",
		},
		{
			name: "four hours later in the day", declared: "4h",
			moment: "2026-09-02T23:57:00Z", expectedBucketStart: "2026-09-02T20:00:00Z",
		},
		{
			name: "a day ends at midnight in universal time", declared: "1d",
			moment: "2026-09-02T23:55:00Z", expectedBucketStart: "2026-09-02T00:00:00Z",
		},
		{
			name: "the next day starts its own bucket", declared: "1d",
			moment: "2026-09-03T00:00:00Z", expectedBucketStart: "2026-09-03T00:00:00Z",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			intervalDomain, err := NewAggregationIntervalDomain(testCase.declared)
			require.NoError(t, err)

			bucketStart := intervalDomain.BucketStart(mustParseTime(t, testCase.moment))

			assert.Equal(t, mustParseTime(t, testCase.expectedBucketStart), bucketStart)
		})
	}
}

// everyDeclarableInterval reads the declarable set from the refusal message, so the invariant check can't drift from
// the real set.
func everyDeclarableInterval(t *testing.T) []string {
	t.Helper()

	_, refusal := NewAggregationIntervalDomain("彙總刻度不可能是這個")
	require.Error(t, refusal)

	_, listed, found := strings.Cut(refusal.Error(), "彙總刻度只能是 ")
	require.True(t, found, "拒絕的說法變了，這個 helper 要跟著改")
	spellings, _, found := strings.Cut(listed, " 其中之一")
	require.True(t, found, "拒絕的說法變了，這個 helper 要跟著改")

	return strings.Split(spellings, "、")
}

func TestAggregationIntervalDomain_TheCoarsestIntervalIsADayAndItsEdgesServeEveryOtherInterval(t *testing.T) {
	// One day-aligned edge serves every interval only because each declarable length divides a day.
	t.Run("it is a day", func(t *testing.T) {
		assert.Equal(t, AggregationIntervalOneDay,
			NewCoarsestAggregationIntervalDomain().Value())
	})

	t.Run("its edge is also an edge for each of the six on offer", func(t *testing.T) {
		coarsestEdge := NewCoarsestAggregationIntervalDomain().BucketStart(
			time.Date(2026, 9, 7, 14, 3, 0, 0, time.UTC))
		require.Equal(t, time.Date(2026, 9, 7, 0, 0, 0, 0, time.UTC), coarsestEdge)

		declarableSpellings := everyDeclarableInterval(t)
		require.Len(t, declarableSpellings, 6, "六種——多一種就要回來讀這條不變量")

		for _, declared := range declarableSpellings {
			intervalDomain, err := NewAggregationIntervalDomain(declared)
			require.NoError(t, err)

			assert.Equal(t, coarsestEdge, intervalDomain.BucketStart(coarsestEdge),
				"最粗那一種的邊界必須也是 %s 的邊界", declared)
		}
	})
}

func TestAggregationIntervalDomain_BucketCountIncludesBothEnds(t *testing.T) {
	testCases := []struct {
		name                string
		declared            string
		startTime           string
		endTime             string
		expectedBucketCount int
	}{
		{
			name: "one moment is one bucket", declared: "1h",
			startTime: "2026-09-02T10:00:00Z", endTime: "2026-09-02T10:00:00Z", expectedBucketCount: 1,
		},
		{
			name: "a range inside one bucket is still one bucket", declared: "1h",
			startTime: "2026-09-02T10:32:00Z", endTime: "2026-09-02T10:47:00Z", expectedBucketCount: 1,
		},
		{
			name: "crossing an edge makes it two", declared: "1h",
			startTime: "2026-09-02T09:58:00Z", endTime: "2026-09-02T10:30:00Z", expectedBucketCount: 2,
		},
		{
			name: "five minutes over a day", declared: "5m",
			startTime: "2026-09-02T00:00:00Z", endTime: "2026-09-02T23:55:00Z", expectedBucketCount: 288,
		},
		{
			name: "the same day at one day is one bucket", declared: "1d",
			startTime: "2026-09-02T00:00:00Z", endTime: "2026-09-02T23:55:00Z", expectedBucketCount: 1,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			intervalDomain, err := NewAggregationIntervalDomain(testCase.declared)
			require.NoError(t, err)

			bucketCount := intervalDomain.BucketCount(
				mustParseTime(t, testCase.startTime), mustParseTime(t, testCase.endTime))

			assert.Equal(t, testCase.expectedBucketCount, bucketCount)
		})
	}
}

func TestAggregationIntervalDomain_SourceCandleCountBoundsWhatABucketCanHold(t *testing.T) {
	testCases := []struct {
		name                      string
		declared                  string
		bucketCount               int
		expectedSourceCandleCount int
	}{
		{name: "one minute holds one candle per bucket", declared: "1m", bucketCount: 1000, expectedSourceCandleCount: 1000},
		{name: "five minutes holds five", declared: "5m", bucketCount: 100, expectedSourceCandleCount: 500},
		{name: "a quarter of an hour holds fifteen", declared: "15m", bucketCount: 10, expectedSourceCandleCount: 150},
		{name: "an hour holds sixty", declared: "1h", bucketCount: 24, expectedSourceCandleCount: 1440},
		{name: "a day holds one thousand four hundred and forty", declared: "1d", bucketCount: 2, expectedSourceCandleCount: 2880},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			intervalDomain, err := NewAggregationIntervalDomain(testCase.declared)
			require.NoError(t, err)

			assert.Equal(t,
				testCase.expectedSourceCandleCount,
				intervalDomain.SourceCandleCount(testCase.bucketCount))
		})
	}
}

// Buckets are counted rather than trading time divided by the interval: one that holds any trading time counts, so a
// trading day of a Taiwan stock is two four-hour buckets (it crosses 04:00 UTC).
func TestAggregationIntervalDomain_TradingSlotCountCountsTheBucketsThatHoldTrading(t *testing.T) {
	testCases := []struct {
		name              string
		market            MarketDomain
		startTime         string
		endTime           string
		declared          string
		expectedSlotCount int
	}{
		{
			name:      "台股一個交易日、一分鐘：兩百七十格（與除法相同）",
			market:    taiwanStockMarket(),
			startTime: "2026-09-01T00:00:00Z", endTime: "2026-09-01T23:59:00Z",
			declared: "1m", expectedSlotCount: 270,
		},
		{
			name:      "台股一個交易日、五分鐘：五十四格（與除法相同）",
			market:    taiwanStockMarket(),
			startTime: "2026-09-01T00:00:00Z", endTime: "2026-09-01T23:59:00Z",
			declared: "5m", expectedSlotCount: 54,
		},
		{
			name:      "台股一個交易日、十五分鐘：十八格（與除法相同）",
			market:    taiwanStockMarket(),
			startTime: "2026-09-01T00:00:00Z", endTime: "2026-09-01T23:59:00Z",
			declared: "15m", expectedSlotCount: 18,
		},
		{
			name:      "台股一個交易日、一小時：**五**格，除法會說四",
			market:    taiwanStockMarket(),
			startTime: "2026-09-01T00:00:00Z", endTime: "2026-09-01T23:59:00Z",
			declared: "1h", expectedSlotCount: 5,
		},
		{
			name:      "台股一個交易日、四小時：**兩**格，除法會說一",
			market:    taiwanStockMarket(),
			startTime: "2026-09-01T00:00:00Z", endTime: "2026-09-01T23:59:00Z",
			declared: "4h", expectedSlotCount: 2,
		},
		{
			name:      "台股一個交易日、一天：一格",
			market:    taiwanStockMarket(),
			startTime: "2026-09-01T00:00:00Z", endTime: "2026-09-01T23:59:00Z",
			declared: "1d", expectedSlotCount: 1,
		},
		{
			name:      "台股五個交易日、一天：**五**格，除法會說一",
			market:    taiwanStockMarket(),
			startTime: "2026-08-31T00:00:00Z", endTime: "2026-09-07T00:00:00Z",
			declared: "1d", expectedSlotCount: 5,
		},
		{
			name:      "台股五個交易日、四小時：**十**格，除法會說五",
			market:    taiwanStockMarket(),
			startTime: "2026-08-31T00:00:00Z", endTime: "2026-09-07T00:00:00Z",
			declared: "4h", expectedSlotCount: 10,
		},
		{
			name:      "台股五個交易日、一分鐘：一千三百五十格（與除法相同）",
			market:    taiwanStockMarket(),
			startTime: "2026-08-31T00:00:00Z", endTime: "2026-09-07T00:00:00Z",
			declared: "1m", expectedSlotCount: 1350,
		},
		{
			name:      "只裝得到一分鐘交易的一天也算一整格",
			market:    taiwanStockMarket(),
			startTime: "2026-09-01T01:00:00Z", endTime: "2026-09-01T01:00:00Z",
			declared: "1d", expectedSlotCount: 1,
		},
		{
			name:      "全天候市場的二十四小時、一小時：二十四格（與除法相同）",
			market:    cryptoMarket(),
			startTime: "2026-09-01T00:00:00Z", endTime: "2026-09-02T00:00:00Z",
			declared: "1h", expectedSlotCount: 24,
		},
		{
			name:      "全天候市場的二十四小時、一分鐘：一千四百四十格（與除法相同）",
			market:    cryptoMarket(),
			startTime: "2026-09-01T00:00:00Z", endTime: "2026-09-02T00:00:00Z",
			declared: "1m", expectedSlotCount: 1440,
		},
		{
			name:      "全天候市場的一年、一天：三百六十五格（與除法相同）",
			market:    cryptoMarket(),
			startTime: "2026-01-01T00:00:00Z", endTime: "2027-01-01T00:00:00Z",
			declared: "1d", expectedSlotCount: 365,
		},
		{
			name:      "整段落在週末：一格——看週末是使用者做得到的事，答案是一張空的圖",
			market:    taiwanStockMarket(),
			startTime: "2026-09-05T00:00:00Z", endTime: "2026-09-05T23:59:00Z",
			declared: "1m", expectedSlotCount: 1,
		},
		{
			name:      "整段落在收盤之後：一格",
			market:    taiwanStockMarket(),
			startTime: "2026-09-01T06:00:00Z", endTime: "2026-09-01T23:00:00Z",
			declared: "1m", expectedSlotCount: 1,
		},
		{
			name:      "短到不滿一格的全天候市場：一格",
			market:    cryptoMarket(),
			startTime: "2026-09-01T00:00:00Z", endTime: "2026-09-01T00:03:00Z",
			declared: "5m", expectedSlotCount: 1,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			interval, err := NewAggregationIntervalDomain(testCase.declared)
			require.NoError(t, err)

			assert.Equal(t, testCase.expectedSlotCount, interval.TradingSlotCount(
				testCase.market,
				mustParseIntervalTime(t, testCase.startTime),
				mustParseIntervalTime(t, testCase.endTime)))
		})
	}
}

func mustParseIntervalTime(t *testing.T, value string) time.Time {
	t.Helper()

	parsed, err := time.Parse(time.RFC3339, value)
	require.NoError(t, err)

	return parsed
}

// Judged by buckets rather than trading time, so a market that closes gets the larger answer at coarser intervals.
func TestAggregationIntervalDomain_FittingAggregationIntervalIsTheFinestThatFits(t *testing.T) {
	testCases := []struct {
		name                   string
		market                 MarketDomain
		startTime              string
		endTime                string
		displayableCandleCount int
		expectedInterval       AggregationIntervalVo
	}{
		{
			name:      "台股一個交易日：270 格擺得進 400 格",
			market:    taiwanStockMarket(),
			startTime: "2026-09-01T00:00:00Z", endTime: "2026-09-01T23:59:00Z",
			displayableCandleCount: 400,
			expectedInterval:       AggregationIntervalOneMinute,
		},
		{
			name:      "全天候市場的同一段二十四小時：1440 格擺不下，退到五分鐘",
			market:    cryptoMarket(),
			startTime: "2026-09-01T00:00:00Z", endTime: "2026-09-02T00:00:00Z",
			displayableCandleCount: 400,
			expectedInterval:       AggregationIntervalFiveMinutes,
		},
		{
			name:      "邊界：剛好 400 格",
			market:    cryptoMarket(),
			startTime: "2026-09-01T00:00:00Z", endTime: "2026-09-01T06:40:00Z",
			displayableCandleCount: 400,
			expectedInterval:       AggregationIntervalOneMinute,
		},
		{
			name:      "邊界：多一格就擺不下",
			market:    cryptoMarket(),
			startTime: "2026-09-01T00:00:00Z", endTime: "2026-09-01T06:41:00Z",
			displayableCandleCount: 400,
			expectedInterval:       AggregationIntervalFiveMinutes,
		},
		{
			name:      "台股五個交易日：一分鐘 1350 格擺不下、五分鐘 270 格擺得下",
			market:    taiwanStockMarket(),
			startTime: "2026-08-31T00:00:00Z", endTime: "2026-09-07T00:00:00Z",
			displayableCandleCount: 400,
			expectedInterval:       AggregationIntervalFiveMinutes,
		},
		{
			name:      "長到連一天一根都擺不下：取最粗的那一種",
			market:    cryptoMarket(),
			startTime: "2020-01-01T00:00:00Z", endTime: "2026-01-01T00:00:00Z",
			displayableCandleCount: 400,
			expectedInterval:       AggregationIntervalOneDay,
		},
		{
			name:      "邊界：只擺得下一根",
			market:    cryptoMarket(),
			startTime: "2026-09-01T00:00:00Z", endTime: "2026-09-02T00:00:00Z",
			displayableCandleCount: 1,
			expectedInterval:       AggregationIntervalOneDay,
		},
		{
			name:      "邊界：一段短到不滿一格，最細的那一種就擺得下",
			market:    cryptoMarket(),
			startTime: "2026-09-01T00:00:00Z", endTime: "2026-09-01T00:00:30Z",
			displayableCandleCount: 400,
			expectedInterval:       AggregationIntervalOneMinute,
		},
		{
			name:      "完全沒有交易的一段：最細的那一種——沒有任何一根會超過任何上限",
			market:    taiwanStockMarket(),
			startTime: "2026-09-05T00:00:00Z", endTime: "2026-09-05T23:59:00Z",
			displayableCandleCount: 400,
			expectedInterval:       AggregationIntervalOneMinute,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fittingInterval := NewFittingAggregationIntervalDomain(
				testCase.market,
				mustParseIntervalTime(t, testCase.startTime),
				mustParseIntervalTime(t, testCase.endTime),
				testCase.displayableCandleCount)

			assert.Equal(t, testCase.expectedInterval, fittingInterval.Value())
		})
	}
}

// windowNow pins "now" so windows don't depend on when the suite runs.
var windowNow = time.Date(2026, 9, 9, 10, 0, 0, 0, time.UTC)

func TestObservationWindowDomain_SettlesWhereTheStretchEnds(t *testing.T) {
	testCases := []struct {
		name            string
		declaredStart   time.Time
		declaredEnd     time.Time
		expectedEndTime time.Time
	}{
		{
			name:            "a moment already past is taken as it is",
			declaredStart:   windowNow.Add(-2 * time.Hour),
			declaredEnd:     windowNow.Add(-time.Hour),
			expectedEndTime: windowNow.Add(-time.Hour),
		},
		{
			name:            "no end named means now",
			declaredStart:   windowNow.Add(-2 * time.Hour),
			declaredEnd:     time.Time{},
			expectedEndTime: windowNow,
		},
		{
			name:            "an end that has not arrived means now",
			declaredStart:   windowNow.Add(-2 * time.Hour),
			declaredEnd:     windowNow.Add(time.Hour),
			expectedEndTime: windowNow,
		},
		{
			name:            "the boundary: an end exactly now is that moment",
			declaredStart:   windowNow.Add(-2 * time.Hour),
			declaredEnd:     windowNow,
			expectedEndTime: windowNow,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			observationWindow, err := NewObservationWindowDomain(
				testCase.declaredStart, testCase.declaredEnd, windowNow)

			require.NoError(t, err)
			assert.Equal(t, testCase.expectedEndTime, observationWindow.EndTime())
			assert.Equal(t, testCase.declaredStart.UTC(), observationWindow.StartTime())
		})
	}
}

func TestObservationWindowDomain_RefusesAStretchNobodyCouldLookAt(t *testing.T) {
	testCases := []struct {
		name           string
		declaredStart  time.Time
		declaredEnd    time.Time
		expectedReason string
	}{
		{
			name:           "no beginning named",
			declaredStart:  time.Time{},
			declaredEnd:    windowNow,
			expectedReason: "必須指定要看哪一段的起點",
		},
		{
			name:           "it ends before it begins",
			declaredStart:  windowNow.Add(-time.Hour),
			declaredEnd:    windowNow.Add(-2 * time.Hour),
			expectedReason: "起點必須早於終點",
		},
		{
			name:           "the boundary: it begins exactly where it ends",
			declaredStart:  windowNow.Add(-time.Hour),
			declaredEnd:    windowNow.Add(-time.Hour),
			expectedReason: "起點必須早於終點",
		},
		{
			name:           "a beginning later than now, which the end is pulled back to",
			declaredStart:  windowNow.Add(time.Hour),
			declaredEnd:    time.Time{},
			expectedReason: "起點必須早於終點",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := NewObservationWindowDomain(
				testCase.declaredStart, testCase.declaredEnd, windowNow)

			require.ErrorIs(t, err, ErrObservationWindowValidation)
			assert.Contains(t, err.Error(), testCase.expectedReason)
		})
	}
}
