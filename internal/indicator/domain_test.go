package indicator

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
)

const maxCandleCount = 1000

// calculationNow is 37 minutes into an hour so the still-running bucket is visible.
var calculationNow = time.Date(2026, 9, 3, 8, 37, 0, 0, time.UTC)

func momentAt(clockReading string) time.Time {
	moment, err := time.Parse(time.RFC3339, clockReading)
	if err != nil {
		panic(err)
	}

	return moment.UTC()
}

// storedCandlesNewestFirst mirrors storage order; only open times matter to grouping.
func storedCandlesNewestFirst(openTimes ...string) []kcandle.KCandle {
	kCandles := make([]kcandle.KCandle, 0, len(openTimes))
	for _, openTime := range openTimes {
		kCandles = append(kCandles, kcandle.KCandle{
			Symbol:   "BTCUSDT",
			OpenTime: momentAt(openTime),
			Close:    decimal.RequireFromString("100"),
		})
	}

	return kCandles
}

// fullBucketsNewestFirst fills whole hours with twelve five-minute candles so a read's limit lands exactly on a bucket
// boundary.
func fullBucketsNewestFirst(hours ...string) []kcandle.KCandle {
	kCandles := make([]kcandle.KCandle, 0, len(hours)*12)
	for _, hour := range hours {
		hourStart := momentAt(hour)
		for minute := 55; minute >= 0; minute -= 5 {
			kCandles = append(kCandles, kcandle.KCandle{
				Symbol:   "BTCUSDT",
				OpenTime: hourStart.Add(time.Duration(minute) * time.Minute),
				Close:    decimal.RequireFromString("100"),
			})
		}
	}

	return kCandles
}

// calculationRequest spans exactly that many slots; for a round-the-clock market slots and stretch length agree.
func calculationRequest(
	declaredInterval string, candleCount int, endTime time.Time,
) IndicatorCalculationRequestDto {
	settledEndTime := endTime
	if settledEndTime.IsZero() || settledEndTime.After(calculationNow) {
		settledEndTime = calculationNow
	}

	return IndicatorCalculationRequestDto{
		Symbol:              "BTCUSDT",
		AggregationInterval: declaredInterval,
		StartTime:           settledEndTime.Add(-slotSpan(declaredInterval, candleCount)),
		EndTime:             endTime,
		Script:              "irrelevant",
	}
}

// slotSpan measures unknown intervals in minutes, which is never read because the interval is refused first.
func slotSpan(declaredInterval string, slotCount int) time.Duration {
	interval, err := market.NewAggregationIntervalDomain(declaredInterval)
	if err != nil {
		return time.Duration(slotCount) * time.Minute
	}

	return time.Duration(slotCount*interval.SourceCandleCount(1)) * market.KCandleInterval
}

func calculationFor(
	t *testing.T, declaredInterval string, candleCount int,
) IndicatorCalculationDomain {
	t.Helper()

	calculationDomain, err := NewIndicatorCalculationDomain(
		calculationRequest(declaredInterval, candleCount, time.Time{}),
		testsupport.CryptoMarket(), maxCandleCount, calculationNow)
	require.NoError(t, err)

	return calculationDomain
}

// hourlyOpenTimesEndingBefore lists finished hours newest first, skipping the named ones so a span can have holes
// (distinguishing "no market that hour" from a shorter stretch).
func hourlyOpenTimesEndingBefore(hoursBackLimit int, untradedHoursBack ...int) []string {
	skipped := make(map[int]bool, len(untradedHoursBack))
	for _, hoursBack := range untradedHoursBack {
		skipped[hoursBack] = true
	}

	openTimes := make([]string, 0, hoursBackLimit)
	for hoursBack := 1; hoursBack <= hoursBackLimit; hoursBack++ {
		if skipped[hoursBack] {
			continue
		}
		openTimes = append(openTimes, calculationNow.
			Truncate(time.Hour).
			Add(-time.Duration(hoursBack)*time.Hour).
			Format(time.RFC3339))
	}

	return openTimes
}

// calculationWithLookback declares one look-back parameter (none when zero), the only thing that moves the floor.
func calculationWithLookback(
	t *testing.T, requestedSpan int, lookbackCount float64,
) IndicatorCalculationDomain {
	t.Helper()

	requestDto := calculationRequest("1h", requestedSpan, time.Time{})
	if lookbackCount > 0 {
		requestDto.Parameters = []strategyscript.StrategyScriptParameterWriteDto{
			{Name: "期數", Kind: "lookbackCount", DefaultValue: lookbackCount}}
	}

	calculationDomain, err := NewIndicatorCalculationDomain(
		requestDto, testsupport.CryptoMarket(), maxCandleCount, calculationNow)
	require.NoError(t, err)

	return calculationDomain
}

func bucketOpenTimesOf(kCandleVos []kcandle.KCandleVo) []time.Time {
	openTimes := make([]time.Time, 0, len(kCandleVos))
	for _, kCandleVo := range kCandleVos {
		openTimes = append(openTimes, time.Unix(kCandleVo.OpenTimeUnixSeconds, 0).UTC())
	}

	return openTimes
}

func TestIndicatorCalculationDomain_RejectsBrokenRequests(t *testing.T) {
	testCases := []struct {
		name             string
		symbol           string
		declaredInterval string
		candleCount      int
		expectedReason   string
	}{
		{
			name: "no trading symbol", symbol: "", candleCount: 30,
			expectedReason: "必須指定交易標的",
		},
		{
			name: "a stretch of no length", symbol: "BTCUSDT", candleCount: 0,
			expectedReason: "起點必須早於終點",
		},
		{
			name: "a stretch that ends before it starts", symbol: "BTCUSDT", candleCount: -5,
			expectedReason: "起點必須早於終點",
		},
		{
			name: "more candles than a single call allows", symbol: "BTCUSDT", candleCount: 1001,
			expectedReason: "超過單次可用的最大根數",
		},
		{
			name: "an interval nobody offers", symbol: "BTCUSDT", candleCount: 30,
			declaredInterval: "7m",
			expectedReason:   "彙總刻度只能是 1m、5m、15m、1h、4h、1d 其中之一",
		},
		{
			name: "an interval that would not divide a day", symbol: "BTCUSDT", candleCount: 30,
			declaredInterval: "1w",
			expectedReason:   "彙總刻度只能是 1m、5m、15m、1h、4h、1d 其中之一",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			requestDto := calculationRequest(testCase.declaredInterval, testCase.candleCount, time.Time{})
			requestDto.Symbol = testCase.symbol

			_, err := NewIndicatorCalculationDomain(
				requestDto, testsupport.CryptoMarket(), maxCandleCount, calculationNow)

			assert.ErrorIs(t, err, ErrIndicatorCalculationValidation)
			assert.Contains(t, err.Error(), testCase.expectedReason)
		})
	}
}

func TestIndicatorCalculationDomain_TheCeilingAcceptsExactlyItsOwnLimit(t *testing.T) {
	// The accepted side of the ceiling; an off-by-one would refuse the widest allowed stretch unnoticed.
	calculationDomain := calculationFor(t, "1m", maxCandleCount)

	assert.Equal(t, maxCandleCount, calculationDomain.CandleCount())
}

func TestIndicatorCalculationDomain_CountsAggregatedCandlesNotStoredOnes(t *testing.T) {
	// The ceiling limits candles handed to the script, so coarse and fine intervals are equally allowed.
	testCases := []struct {
		declaredInterval string
		candleCount      int
	}{
		{declaredInterval: "5m", candleCount: maxCandleCount},
		{declaredInterval: "1h", candleCount: maxCandleCount},
		{declaredInterval: "1d", candleCount: maxCandleCount},
		{declaredInterval: "1d", candleCount: 1},
	}

	for _, testCase := range testCases {
		t.Run(testCase.declaredInterval, func(t *testing.T) {
			_, err := NewIndicatorCalculationDomain(
				calculationRequest(testCase.declaredInterval, testCase.candleCount, time.Time{}),
				testsupport.CryptoMarket(), maxCandleCount, calculationNow)

			assert.NoError(t, err)
		})
	}
}

func TestIndicatorCalculationDomain_ReadsTheDeclaredInterval(t *testing.T) {
	testCases := []struct {
		name             string
		declaredInterval string
		expectedInterval market.AggregationIntervalVo
	}{
		{
			name:             "the declared one is kept for the rest of the calculation",
			declaredInterval: "1h", expectedInterval: market.AggregationIntervalOneHour,
		},
		{
			name:             "declaring nothing means the coarseness a stored candle already has",
			declaredInterval: "", expectedInterval: market.AggregationIntervalOneMinute,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			calculationDomain := calculationFor(t, testCase.declaredInterval, 3)

			assert.Equal(t, testCase.expectedInterval, calculationDomain.Interval().Value())
		})
	}
}

func TestIndicatorCalculationDomain_ReadCutoffStopsBeforeTheBucketStillRunning(t *testing.T) {
	// Only finished buckets are read, since a running bucket's value would change on its own.
	testCases := []struct {
		name             string
		declaredInterval string
		endTime          time.Time
		expectedCutoff   string
		expectedLastUsed string
	}{
		{
			name:             "an hour that is 37 minutes old is not read at all",
			declaredInterval: "1h", endTime: time.Time{},
			expectedCutoff: "2026-09-03T08:00:00Z", expectedLastUsed: "07:00",
		},
		{
			name:             "an end time on a bucket edge takes the bucket that ends there",
			declaredInterval: "1h", endTime: momentAt("2026-09-03T08:00:00Z"),
			expectedCutoff: "2026-09-03T08:00:00Z", expectedLastUsed: "07:00",
		},
		{
			name:             "at five minutes this is the old rule of leaving out the newest candle",
			declaredInterval: "5m", endTime: time.Time{},
			expectedCutoff: "2026-09-03T08:35:00Z", expectedLastUsed: "08:30",
		},
		{
			name:             "an end time long past is judged exactly the same way",
			declaredInterval: "1h", endTime: momentAt("2025-03-01T14:30:00Z"),
			expectedCutoff: "2025-03-01T14:00:00Z", expectedLastUsed: "13:00",
		},
		{
			name:             "a day still being lived through is not read",
			declaredInterval: "1d", endTime: time.Time{},
			expectedCutoff: "2026-09-03T00:00:00Z", expectedLastUsed: "09-02",
		},
		{
			name:             "naming no end time means now",
			declaredInterval: "15m", endTime: time.Time{},
			expectedCutoff: "2026-09-03T08:30:00Z", expectedLastUsed: "08:15",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			calculationDomain, err := NewIndicatorCalculationDomain(
				calculationRequest(testCase.declaredInterval, 3, testCase.endTime),
				testsupport.CryptoMarket(), maxCandleCount, calculationNow)

			require.NoError(t, err)
			assert.Equal(t, momentAt(testCase.expectedCutoff), calculationDomain.ReadCutoff(),
				"最後採用的應該是 %s 那一格", testCase.expectedLastUsed)
		})
	}
}

func TestIndicatorCalculationDomain_ReadCutoffTreatsAnEndTimeThatHasNotArrivedAsNow(t *testing.T) {
	// Asking about the future (e.g. a chart scrolled past its edge) is answered as asking about now, not refused.
	testCases := []struct {
		name    string
		endTime time.Time
	}{
		{name: "a moment later today", endTime: calculationNow.Add(time.Hour)},
		{name: "tomorrow", endTime: calculationNow.Add(24 * time.Hour)},
		{name: "one second from now", endTime: calculationNow.Add(time.Second)},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			calculationDomain, err := NewIndicatorCalculationDomain(
				calculationRequest("1h", 3, testCase.endTime), testsupport.CryptoMarket(), maxCandleCount, calculationNow)

			require.NoError(t, err)
			assert.Equal(t, momentAt("2026-09-03T08:00:00Z"), calculationDomain.ReadCutoff())
		})
	}
}

func TestIndicatorCalculationDomain_SourceCandleLimitCoversTheBucketsAskedForPlusOneSpare(t *testing.T) {
	// The spare bucket covers a read that stops partway through the earliest bucket.
	testCases := []struct {
		declaredInterval string
		candleCount      int
		expectedLimit    int
	}{
		{declaredInterval: "1m", candleCount: 3, expectedLimit: 4},
		{declaredInterval: "5m", candleCount: 3, expectedLimit: 20},
		{declaredInterval: "15m", candleCount: 3, expectedLimit: 60},
		{declaredInterval: "1h", candleCount: 24, expectedLimit: 1500},
		{declaredInterval: "1d", candleCount: 1, expectedLimit: 2880},
	}

	for _, testCase := range testCases {
		t.Run(testCase.declaredInterval, func(t *testing.T) {
			calculationDomain := calculationFor(t, testCase.declaredInterval, testCase.candleCount)

			assert.Equal(t, testCase.expectedLimit, calculationDomain.SourceCandleLimit())
		})
	}
}

func TestIndicatorCalculationDomain_SelectInputCandlesHandsTheScriptOneCandlePerFinishedBucket(t *testing.T) {
	calculationDomain := calculationFor(t, "1h", 3)

	kCandleVos, err := calculationDomain.SelectInputCandles(storedCandlesNewestFirst(
		"2026-09-03T07:00:00Z", "2026-09-03T06:05:00Z", "2026-09-03T06:00:00Z",
		"2026-09-03T05:00:00Z"))

	require.NoError(t, err)
	assert.Equal(t, []time.Time{
		momentAt("2026-09-03T05:00:00Z"), momentAt("2026-09-03T06:00:00Z"), momentAt("2026-09-03T07:00:00Z"),
	}, bucketOpenTimesOf(kCandleVos), "由早到晚，每一格一根，起始時間是那一格的起點")
}

func TestIndicatorCalculationDomain_SelectInputCandlesTakesTheOnesNearestTheEndTime(t *testing.T) {
	calculationDomain := calculationFor(t, "1h", 2)

	kCandleVos, err := calculationDomain.SelectInputCandles(storedCandlesNewestFirst(
		"2026-09-03T07:00:00Z", "2026-09-03T06:00:00Z",
		"2026-09-03T05:00:00Z", "2026-09-03T04:00:00Z"))

	require.NoError(t, err)
	assert.Equal(t, []time.Time{momentAt("2026-09-03T06:00:00Z"), momentAt("2026-09-03T07:00:00Z")},
		bucketOpenTimesOf(kCandleVos))
}

func TestIndicatorCalculationDomain_SelectInputCandlesSkipsTheStretchesWithNoMarketInThem(t *testing.T) {
	// Reading a count of candles simply reaches further back over a missing hour; nothing is invented.
	calculationDomain := calculationFor(t, "1h", 2)

	kCandleVos, err := calculationDomain.SelectInputCandles(storedCandlesNewestFirst(
		"2026-09-03T07:00:00Z", "2026-09-03T05:00:00Z"))

	require.NoError(t, err)
	assert.Equal(t, []time.Time{momentAt("2026-09-03T05:00:00Z"), momentAt("2026-09-03T07:00:00Z")},
		bucketOpenTimesOf(kCandleVos))
}

func TestIndicatorCalculationDomain_SelectInputCandlesCountsABucketHoldingOneCandle(t *testing.T) {
	// A bucket need not be full.
	calculationDomain := calculationFor(t, "1h", 1)

	kCandleVos, err := calculationDomain.SelectInputCandles(
		storedCandlesNewestFirst("2026-09-03T07:35:00Z"))

	require.NoError(t, err)
	require.Len(t, kCandleVos, 1)
	assert.Equal(t, momentAt("2026-09-03T07:00:00Z").Unix(), kCandleVos[0].OpenTimeUnixSeconds,
		"起始時間是那一格的起點，不是那根 K 線自己的")
}

func TestIndicatorCalculationDomain_SelectInputCandlesNeverHandsOverABucketTheReadCutInHalf(t *testing.T) {
	// A read limit stopping mid-bucket (here half of 06:00) would understate that bucket; reading one spare bucket and
	// keeping the latest ones leaves it out.
	calculationDomain := calculationFor(t, "1h", 2)
	require.Equal(t, 180, calculationDomain.SourceCandleLimit())

	readToTheLimit := make([]kcandle.KCandle, 0, 180)
	readToTheLimit = append(readToTheLimit, fullBucketsNewestFirst(
		"2026-09-03T08:00:00Z", "2026-09-03T07:00:00Z")...)
	for minute := 55; minute >= 0; minute -= 5 {
		if len(readToTheLimit) == 36 {
			break
		}
		readToTheLimit = append(readToTheLimit, kcandle.KCandle{
			Symbol:   "BTCUSDT",
			OpenTime: momentAt("2026-09-03T06:00:00Z").Add(time.Duration(minute) * time.Minute),
			Close:    decimal.RequireFromString("100"),
		})
	}
	require.Len(t, readToTheLimit, 36)

	kCandleVos, err := calculationDomain.SelectInputCandles(readToTheLimit)

	require.NoError(t, err)
	assert.Equal(t,
		[]time.Time{momentAt("2026-09-03T07:00:00Z"), momentAt("2026-09-03T08:00:00Z")},
		bucketOpenTimesOf(kCandleVos),
		"只讀到一半的 06:00 那一格不在其中")
}

func TestIndicatorCalculationDomain_SelectInputCandlesKeepsEveryBucketAReadThatCameUpShortFound(t *testing.T) {
	// Far below the limit, the read reached the end of storage, so the earliest bucket is whole.
	calculationDomain := calculationFor(t, "1h", 3)

	kCandleVos, err := calculationDomain.SelectInputCandles(storedCandlesNewestFirst(
		"2026-09-03T07:00:00Z", "2026-09-03T06:00:00Z", "2026-09-03T05:00:00Z"))

	require.NoError(t, err)
	assert.Len(t, kCandleVos, 3)
}

func TestIndicatorCalculationDomain_SelectInputCandlesAnswersOverWhateverIsThere(t *testing.T) {
	// Coming up short of storage returns a shorter answer rather than a refusal, since the count derives from the
	// viewed stretch.
	testCases := []struct {
		name                    string
		candleCount             int
		storedOpenTimes         []string
		expectedBucketOpenTimes []time.Time
	}{
		{
			name: "exactly as many as were asked for", candleCount: 3,
			storedOpenTimes: []string{
				"2026-09-03T07:00:00Z", "2026-09-03T06:00:00Z", "2026-09-03T05:00:00Z"},
			expectedBucketOpenTimes: []time.Time{
				momentAt("2026-09-03T05:00:00Z"),
				momentAt("2026-09-03T06:00:00Z"),
				momentAt("2026-09-03T07:00:00Z")},
		},
		{
			name: "fewer than were asked for, so all of them", candleCount: 30,
			storedOpenTimes: []string{
				"2026-09-03T07:00:00Z", "2026-09-03T06:00:00Z", "2026-09-03T05:00:00Z"},
			expectedBucketOpenTimes: []time.Time{
				momentAt("2026-09-03T05:00:00Z"),
				momentAt("2026-09-03T06:00:00Z"),
				momentAt("2026-09-03T07:00:00Z")},
		},
		{
			name: "short by one", candleCount: 3,
			storedOpenTimes: []string{"2026-09-03T07:00:00Z", "2026-09-03T06:00:00Z"},
			expectedBucketOpenTimes: []time.Time{
				momentAt("2026-09-03T06:00:00Z"),
				momentAt("2026-09-03T07:00:00Z")},
		},
		{
			name: "a single bucket against a wide request", candleCount: 100,
			storedOpenTimes:         []string{"2026-09-03T07:00:00Z"},
			expectedBucketOpenTimes: []time.Time{momentAt("2026-09-03T07:00:00Z")},
		},
		{
			name:        "more than were asked for still hands over the latest ones",
			candleCount: 2,
			storedOpenTimes: []string{
				"2026-09-03T07:00:00Z", "2026-09-03T06:00:00Z", "2026-09-03T05:00:00Z"},
			expectedBucketOpenTimes: []time.Time{
				momentAt("2026-09-03T06:00:00Z"),
				momentAt("2026-09-03T07:00:00Z")},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			calculationDomain := calculationFor(t, "1h", testCase.candleCount)

			kCandleVos, err := calculationDomain.SelectInputCandles(
				storedCandlesNewestFirst(testCase.storedOpenTimes...))

			require.NoError(t, err)
			assert.Equal(t, testCase.expectedBucketOpenTimes, bucketOpenTimesOf(kCandleVos),
				"由早到晚，而且是最靠近截止時間的那幾格")
		})
	}
}

func TestIndicatorCalculationDomain_SelectInputCandlesRefusesAStretchTooThinToYieldOneValue(t *testing.T) {
	// Below the floor (enough for one value) it is still refused, naming both counts.
	testCases := []struct {
		name              string
		lookbackCount     float64
		storedOpenTimes   []string
		expectedAvailable int
		expectedMinimum   int
	}{
		{
			name: "one bucket short of the declared look-back", lookbackCount: 3,
			storedOpenTimes:   []string{"2026-09-03T07:00:00Z", "2026-09-03T06:00:00Z"},
			expectedAvailable: 2, expectedMinimum: 3,
		},
		{
			name: "nowhere near the declared look-back", lookbackCount: 20,
			storedOpenTimes:   []string{"2026-09-03T07:00:00Z"},
			expectedAvailable: 1, expectedMinimum: 20,
		},
		{
			name: "no candles at all, with nothing declared", lookbackCount: 0,
			storedOpenTimes:   nil,
			expectedAvailable: 0, expectedMinimum: 1,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			calculationDomain := calculationWithLookback(t, 5, testCase.lookbackCount)

			kCandleVos, err := calculationDomain.SelectInputCandles(
				storedCandlesNewestFirst(testCase.storedOpenTimes...))

			assert.ErrorIs(t, err,
				ErrIndicatorCalculationCandleCoverageTooThin)
			assert.ErrorIs(t, err, ErrIndicatorCalculationValidation,
				"它仍然是一種呼叫端弄錯的請求")
			availableCandleCount, minimumCandleCount, isTooThin :=
				CandleCoverageShortfall(err)
			require.True(t, isTooThin)
			assert.Equal(t, testCase.expectedAvailable, availableCandleCount)
			assert.Equal(t, testCase.expectedMinimum, minimumCandleCount)
			assert.Nil(t, kCandleVos, "不回傳任何部分結果")
		})
	}
}

func TestIndicatorCalculationDomain_SelectInputCandlesAnswersAtExactlyTheFloor(t *testing.T) {
	// Inclusive: a twenty look-back yields its first value on the twentieth candle.
	calculationDomain := calculationWithLookback(t, 100, 3)

	kCandleVos, err := calculationDomain.SelectInputCandles(
		storedCandlesNewestFirst(
			"2026-09-03T07:00:00Z", "2026-09-03T06:00:00Z", "2026-09-03T05:00:00Z"))

	require.NoError(t, err)
	assert.Len(t, kCandleVos, 3)
}

func TestIndicatorCalculationDomain_TheFloorIsTheHungriestDeclaredLookback(t *testing.T) {
	// The floor follows the declared look-back and is pinned through the refusal and the count it names.
	testCases := []struct {
		name            string
		parameters      []strategyscript.StrategyScriptParameterWriteDto
		availableHours  int
		expectedMinimum int
	}{
		{
			name: "several declared look-backs take the hungriest",
			parameters: []strategyscript.StrategyScriptParameterWriteDto{
				{Name: "短期", Kind: "lookbackCount", DefaultValue: 5},
				{Name: "長期", Kind: "lookbackCount", DefaultValue: 60},
			},
			availableHours: 59, expectedMinimum: 60,
		},
		{
			name: "a plain number declares no reach at all, so one candle is enough",
			parameters: []strategyscript.StrategyScriptParameterWriteDto{
				{Name: "倍數", Kind: "number", DefaultValue: 60},
			},
			availableHours: 0, expectedMinimum: 1,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			requestDto := calculationRequest("1h", 100, time.Time{})
			requestDto.Parameters = testCase.parameters
			calculationDomain, err := NewIndicatorCalculationDomain(
				requestDto, testsupport.CryptoMarket(), maxCandleCount, calculationNow)
			require.NoError(t, err)

			_, err = calculationDomain.SelectInputCandles(
				storedCandlesNewestFirst(hourlyOpenTimesEndingBefore(testCase.availableHours)...))

			require.ErrorIs(t, err,
				ErrIndicatorCalculationCandleCoverageTooThin)
			_, minimumCandleCount, _ := CandleCoverageShortfall(err)
			assert.Equal(t, testCase.expectedMinimum, minimumCandleCount)
		})
	}
}

func TestIndicatorCalculationDomain_TheFloorCountsOnlyBucketsThatHoldSomething(t *testing.T) {
	// One untraded hour mid-span isn't a bucket, so 60 hours give 59; only a hole inside the span would break if empty
	// buckets were filled in.
	requestDto := calculationRequest("1h", 100, time.Time{})
	requestDto.Parameters = []strategyscript.StrategyScriptParameterWriteDto{
		{Name: "期數", Kind: "lookbackCount", DefaultValue: 60}}
	calculationDomain, err := NewIndicatorCalculationDomain(
		requestDto, testsupport.CryptoMarket(), maxCandleCount, calculationNow)
	require.NoError(t, err)

	storedOpenTimes := hourlyOpenTimesEndingBefore(60, 31)
	require.Len(t, storedOpenTimes, 59, "六十小時的跨度，中間缺一小時")

	_, err = calculationDomain.SelectInputCandles(
		storedCandlesNewestFirst(storedOpenTimes...))

	availableCandleCount, minimumCandleCount, isTooThin :=
		CandleCoverageShortfall(err)
	require.True(t, isTooThin)
	assert.Equal(t, 59, availableCandleCount, "空的那一格不算一格")
	assert.Equal(t, 60, minimumCandleCount)
}

func TestIndicatorCalculationDomain_CandleCountIsWhatAFullAnswerWouldHaveTaken(t *testing.T) {
	t.Run("the span plus what the look-back reaches back over", func(t *testing.T) {
		calculationDomain := calculationWithLookback(t, 100, 20)

		assert.Equal(t, 119, calculationDomain.CandleCount())
	})

	t.Run("no look-back costs nothing extra", func(t *testing.T) {
		calculationDomain := calculationFor(t, "1h", 100)

		assert.Equal(t, 100, calculationDomain.CandleCount())
	})
}

func TestIndicatorCalculationDomain_SelectInputCandlesMergesEachBucketBeforeHandingItOver(t *testing.T) {
	// The script sees one merged candle per bucket.
	calculationDomain := calculationFor(t, "1h", 1)

	kCandleVos, err := calculationDomain.SelectInputCandles([]kcandle.KCandle{
		{
			Symbol: "BTCUSDT", OpenTime: momentAt("2026-09-03T07:05:00Z"),
			Open:  decimal.RequireFromString("120"),
			High:  decimal.RequireFromString("140"),
			Low:   decimal.RequireFromString("90"),
			Close: decimal.RequireFromString("110"),
		},
		{
			Symbol: "BTCUSDT", OpenTime: momentAt("2026-09-03T07:00:00Z"),
			Open:  decimal.RequireFromString("100"),
			High:  decimal.RequireFromString("130"),
			Low:   decimal.RequireFromString("95"),
			Close: decimal.RequireFromString("120"),
		},
	})

	require.NoError(t, err)
	require.Len(t, kCandleVos, 1)
	assert.InDelta(t, 100.0, kCandleVos[0].Open, 0.0001)
	assert.InDelta(t, 140.0, kCandleVos[0].High, 0.0001)
	assert.InDelta(t, 90.0, kCandleVos[0].Low, 0.0001)
	assert.InDelta(t, 110.0, kCandleVos[0].Close, 0.0001)
}

func TestIndicatorCalculationDomain_ReadsTheDeclaredResultType(t *testing.T) {
	t.Run("keeps the declared kind for the rest of the calculation", func(t *testing.T) {
		requestDto := calculationRequest("1h", 3, time.Time{})
		requestDto.ResultType = "boolList"

		calculationDomain, err := NewIndicatorCalculationDomain(
			requestDto, testsupport.CryptoMarket(), maxCandleCount, calculationNow)

		require.NoError(t, err)
		assert.Equal(t, strategyscript.IndicatorResultTypeBoolList, calculationDomain.ResultType().Value())
	})

	t.Run("declaring nothing means one number per indicator", func(t *testing.T) {
		calculationDomain := calculationFor(t, "1h", 3)

		assert.Equal(t, strategyscript.IndicatorResultTypeFloat, calculationDomain.ResultType().Value())
	})

	t.Run("refuses a kind that is not on offer", func(t *testing.T) {
		requestDto := calculationRequest("1h", 3, time.Time{})
		requestDto.ResultType = "string"

		_, err := NewIndicatorCalculationDomain(
			requestDto, testsupport.CryptoMarket(), maxCandleCount, calculationNow)

		assert.ErrorIs(t, err, ErrIndicatorCalculationValidation)
		assert.Contains(t, err.Error(), "指標值種類只能是")
	})

	t.Run("a stretch of no length is still reported first", func(t *testing.T) {
		requestDto := calculationRequest("1h", 0, time.Time{})
		requestDto.ResultType = "string"

		_, err := NewIndicatorCalculationDomain(
			requestDto, testsupport.CryptoMarket(), maxCandleCount, calculationNow)

		assert.ErrorIs(t, err, ErrIndicatorCalculationValidation)
		assert.Contains(t, err.Error(), "起點必須早於終點")
	})
}

func TestIndicatorCalculationDomain_SelectInputCandlesHandsOverExactlyWhatWasAskedForAndNeverGuessesAMinimum(t *testing.T) {
	// No minimum candle count is invented: the calculation never sees the script, so it can't derive one.
	for _, candleCount := range []int{1, 3, 10} {
		calculationDomain := calculationFor(t, "1h", candleCount)
		storedOpenTimes := make([]string, 0, 20)
		for hour := 20; hour > 0; hour-- {
			storedOpenTimes = append(storedOpenTimes,
				momentAt("2026-09-02T00:00:00Z").Add(time.Duration(hour)*time.Hour).Format(time.RFC3339))
		}

		kCandleVos, err := calculationDomain.SelectInputCandles(
			storedCandlesNewestFirst(storedOpenTimes...))

		require.NoError(t, err)
		assert.Len(t, kCandleVos, candleCount,
			"要幾根就給幾根——系統不替算式猜它至少需要幾根")
	}
}

// `N + L − 1` holds only with a look-back; without one it would read a candle too few.
func TestIndicatorCalculationDomain_InputCandleCountIsDerivedFromTheLookbackCounts(t *testing.T) {
	testCases := []struct {
		name          string
		requestedSpan int
		parameters    []strategyscript.StrategyScriptParameterWriteDto
		expectedInput int
	}{
		{
			name:          "要看 12 格、最大回看 20 → 拿 31 根",
			requestedSpan: 12,
			parameters: []strategyscript.StrategyScriptParameterWriteDto{
				{Name: "期數", Kind: "lookbackCount", DefaultValue: 20}},
			expectedInput: 31,
		},
		{
			name:          "一個回看根數都沒有 → 就是要看的那幾格，不多不少",
			requestedSpan: 12,
			parameters:    nil,
			expectedInput: 12,
		},
		{
			name:          "只有數值也一樣——數值跟拿幾根無關",
			requestedSpan: 12,
			parameters: []strategyscript.StrategyScriptParameterWriteDto{
				{Name: "倍數", Kind: "number", DefaultValue: 2}},
			expectedInput: 12,
		},
		{
			name:          "好幾個回看根數只看最大的",
			requestedSpan: 12,
			parameters: []strategyscript.StrategyScriptParameterWriteDto{
				{Name: "快線", Kind: "lookbackCount", DefaultValue: 20},
				{Name: "中線", Kind: "lookbackCount", DefaultValue: 50},
				{Name: "慢線", Kind: "lookbackCount", DefaultValue: 100}},
			expectedInput: 111,
		},
		{
			name:          "只看一格也拿滿回看所需",
			requestedSpan: 1,
			parameters: []strategyscript.StrategyScriptParameterWriteDto{
				{Name: "期數", Kind: "lookbackCount", DefaultValue: 100}},
			expectedInput: 100,
		},
		{
			name:          "回看一根不多花任何一根",
			requestedSpan: 12,
			parameters: []strategyscript.StrategyScriptParameterWriteDto{
				{Name: "期數", Kind: "lookbackCount", DefaultValue: 1}},
			expectedInput: 12,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			calculationDomain, err := NewIndicatorCalculationDomain(
				IndicatorCalculationRequestDto{
					Symbol: "BTCUSDT",
					StartTime: time.Date(2026, 9, 4, 12, 0, 0, 0, time.UTC).
						Add(-time.Duration(testCase.requestedSpan) * time.Minute),
					// At one minute a bucket is one candle, so the read limit is the input count plus the spare bucket.
					AggregationInterval: "1m",
					ResultType:          "float",
					Parameters:          testCase.parameters,
				}, testsupport.CryptoMarket(), 1000, time.Date(2026, 9, 4, 12, 0, 0, 0, time.UTC))

			require.NoError(t, err)
			assert.Equal(t, testCase.expectedInput+1, calculationDomain.SourceCandleLimit())
		})
	}
}

// The limit is judged by the candles actually fed in, so a short stretch with a long look-back can exceed it too.
func TestIndicatorCalculationDomain_TheCeilingIsJudgedAgainstWhatWillActuallyBeFed(t *testing.T) {
	_, err := NewIndicatorCalculationDomain(
		IndicatorCalculationRequestDto{
			Symbol: "BTCUSDT",
			StartTime: time.Date(2026, 9, 4, 12, 0, 0, 0, time.UTC).
				Add(-10 * 5 * time.Minute),
			AggregationInterval: "5m",
			ResultType:          "float",
			Parameters: []strategyscript.StrategyScriptParameterWriteDto{
				{Name: "期數", Kind: "lookbackCount", DefaultValue: 100}},
		}, testsupport.CryptoMarket(), 50, time.Date(2026, 9, 4, 12, 0, 0, 0, time.UTC))

	require.ErrorIs(t, err, ErrIndicatorCalculationValidation)
	assert.Contains(t, err.Error(), "109")
}

// taiwanCalculationRequest uses Taipei clock times because slots and clock time diverge for a market that closes.
func taiwanCalculationRequest(
	t *testing.T, declaredInterval string, startTime string, endTime string,
	parameters []strategyscript.StrategyScriptParameterWriteDto,
) IndicatorCalculationRequestDto {
	t.Helper()

	return IndicatorCalculationRequestDto{
		Symbol:              "2330",
		AggregationInterval: declaredInterval,
		StartTime:           testsupport.MustParseTime(t, startTime),
		EndTime:             testsupport.MustParseTime(t, endTime),
		Script:              "irrelevant",
		Parameters:          parameters,
	}
}

// Buckets follow the market's own trading hours, so nights and weekends make none; 2026-09-07 is a Monday and 09-11 a
// Friday.
func TestIndicatorCalculationDomain_TheSlotsAskedForFollowTheMarketsOwnHours(t *testing.T) {
	// At one minute buckets are candles. Both ends count, so a full hour of a session is 61.
	testCases := []struct {
		name              string
		startTime         string
		endTime           string
		expectedSlotCount int
	}{
		{
			name:      "a whole session",
			startTime: "2026-09-07T09:00:00+08:00", endTime: "2026-09-07T13:30:00+08:00",
			expectedSlotCount: 270,
		},
		{
			name:      "a whole day holds one session, not a day of slots",
			startTime: "2026-09-06T13:30:00+08:00", endTime: "2026-09-07T13:30:00+08:00",
			expectedSlotCount: 270,
		},
		{
			name:      "wholly inside a session",
			startTime: "2026-09-07T11:00:00+08:00", endTime: "2026-09-07T12:00:00+08:00",
			expectedSlotCount: 61,
		},
		{
			name:      "across one close",
			startTime: "2026-09-07T13:00:00+08:00", endTime: "2026-09-08T10:00:00+08:00",
			expectedSlotCount: 91,
		},
		{
			name:      "across a weekend",
			startTime: "2026-09-11T12:00:00+08:00", endTime: "2026-09-14T10:00:00+08:00",
			expectedSlotCount: 151,
		},
		{
			name:      "a stretch shorter than one slot still holds one",
			startTime: "2026-09-07T10:00:00+08:00", endTime: "2026-09-07T10:00:30+08:00",
			expectedSlotCount: 1,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			calculationDomain, err := NewIndicatorCalculationDomain(
				taiwanCalculationRequest(t, "1m", testCase.startTime, testCase.endTime, nil),
				testsupport.TaiwanStockMarket(), maxCandleCount, testsupport.MustParseTime(t, "2026-09-14T23:00:00+08:00"))

			require.NoError(t, err)
			assert.Equal(t, testCase.expectedSlotCount+1, calculationDomain.SourceCandleLimit())
		})
	}
}

// A market that never closes misses no bucket.
func TestIndicatorCalculationDomain_AMarketThatNeverClosesStillHoldsEverySlotOfTheStretch(t *testing.T) {
	// A day is 288 five-minute buckets; the 1440 of one minute would exceed the limit of one call.
	requestDto := IndicatorCalculationRequestDto{
		Symbol:              "BTCUSDT",
		AggregationInterval: "5m",
		StartTime:           testsupport.MustParseTime(t, "2026-09-06T13:30:00+08:00"),
		EndTime:             testsupport.MustParseTime(t, "2026-09-07T13:30:00+08:00"),
		Script:              "irrelevant",
	}

	calculationDomain, err := NewIndicatorCalculationDomain(
		requestDto, testsupport.CryptoMarket(), maxCandleCount, testsupport.MustParseTime(t, "2026-09-14T23:00:00+08:00"))

	require.NoError(t, err)
	assert.Equal(t, (288+1)*5, calculationDomain.SourceCandleLimit())
}

// A look-back reaches past the close into earlier market data: the candles calculated on are the buckets plus the
// look-back minus one.
func TestIndicatorCalculationDomain_LookBackStillReachesBackPastTheClose(t *testing.T) {
	testCases := []struct {
		name                string
		startTime           string
		endTime             string
		parameters          []strategyscript.StrategyScriptParameterWriteDto
		expectedCandleCount int
	}{
		{
			name:      "a whole session with a twenty-bar look-back",
			startTime: "2026-09-07T09:00:00+08:00", endTime: "2026-09-07T13:30:00+08:00",
			parameters: []strategyscript.StrategyScriptParameterWriteDto{
				{Name: "期數", Kind: "lookbackCount", DefaultValue: 20}},
			expectedCandleCount: 54 + 19,
		},
		{
			// 09:00 to 10:00 is 13 five-minute buckets, both ends included.
			name:      "the first hour of a session with a twenty-bar look-back",
			startTime: "2026-09-07T09:00:00+08:00", endTime: "2026-09-07T10:00:00+08:00",
			parameters: []strategyscript.StrategyScriptParameterWriteDto{
				{Name: "期數", Kind: "lookbackCount", DefaultValue: 20}},
			expectedCandleCount: 13 + 19,
		},
		{
			name:      "no look-back declared costs nothing extra",
			startTime: "2026-09-07T09:00:00+08:00", endTime: "2026-09-07T13:30:00+08:00",
			parameters:          nil,
			expectedCandleCount: 54,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			calculationDomain, err := NewIndicatorCalculationDomain(
				taiwanCalculationRequest(
					t, "5m", testCase.startTime, testCase.endTime, testCase.parameters),
				testsupport.TaiwanStockMarket(), maxCandleCount, testsupport.MustParseTime(t, "2026-09-14T23:00:00+08:00"))

			require.NoError(t, err)
			// At five minutes a bucket is five candles: the read limit is (candles calculated on + one in reserve) ×
			// five.
			assert.Equal(t, (testCase.expectedCandleCount+1)*5, calculationDomain.SourceCandleLimit())
		})
	}
}

// A stretch in which the market never opens is refused in a way that can be recognised.
func TestIndicatorCalculationDomain_AStretchHoldingNoMarketIsRefusedAsItsOwnKind(t *testing.T) {
	testCases := []struct {
		name      string
		startTime string
		endTime   string
	}{
		{
			name:      "wholly after the close",
			startTime: "2026-09-07T14:00:00+08:00", endTime: "2026-09-07T16:00:00+08:00",
		},
		{
			name:      "a whole Saturday",
			startTime: "2026-09-12T00:00:00+08:00", endTime: "2026-09-13T00:00:00+08:00",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := NewIndicatorCalculationDomain(
				taiwanCalculationRequest(t, "5m", testCase.startTime, testCase.endTime, nil),
				testsupport.TaiwanStockMarket(), maxCandleCount, testsupport.MustParseTime(t, "2026-09-14T23:00:00+08:00"))

			require.ErrorIs(t, err, ErrObservationWindowHoldsNoTrading)
			// A refusal of its own, apart from too few candles to calculate on: the ways out differ.
			assert.NotErrorIs(t, err, ErrIndicatorCalculationCandleCoverageTooThin)
			assert.ErrorIs(t, err, ErrIndicatorCalculationValidation)
			assert.Contains(t, err.Error(), "沒有交易")
		})
	}
}

// Counting buckets looks only at trading hours, not at a list of holidays; Monday 2026-09-07 to Wednesday 09-09 has
// three sessions.
func TestIndicatorCalculationDomain_HolidaysAreNotDeductedFromTheSlotsAskedFor(t *testing.T) {
	calculationDomain, err := NewIndicatorCalculationDomain(
		taiwanCalculationRequest(
			t, "5m", "2026-09-07T09:00:00+08:00", "2026-09-09T13:30:00+08:00", nil),
		testsupport.TaiwanStockMarket(), maxCandleCount, testsupport.MustParseTime(t, "2026-09-14T23:00:00+08:00"))

	require.NoError(t, err)
	// Three trading days of 54 buckets are 162, even when one of the days did not trade at all.
	assert.Equal(t, (162+1)*5, calculationDomain.SourceCandleLimit())
}

// At coarser intervals a calculation and a chart of the same stretch get the same buckets. One minute is checked apart,
// since there dividing trading time by the interval happens to be right as well.
func TestIndicatorCalculationDomain_TheSlotsAskedForAtACoarserInterval(t *testing.T) {
	testCases := []struct {
		name              string
		declaredInterval  string
		startTime         string
		endTime           string
		expectedSlotCount int
	}{
		{
			// Four and a half hours touch five hourly buckets: 01, 02, 03, 04 and 05 UTC.
			name: "a whole session at one hour is five slots, not four", declaredInterval: "1h",
			startTime: "2026-09-07T09:00:00+08:00", endTime: "2026-09-07T13:30:00+08:00",
			expectedSlotCount: 5,
		},
		{
			// The same stretch crosses 04:00, so it is two buckets.
			name: "a whole session at four hours is two slots, not one", declaredInterval: "4h",
			startTime: "2026-09-07T09:00:00+08:00", endTime: "2026-09-07T13:30:00+08:00",
			expectedSlotCount: 2,
		},
		{
			name: "a whole session at one day is one slot", declaredInterval: "1d",
			startTime: "2026-09-07T09:00:00+08:00", endTime: "2026-09-07T13:30:00+08:00",
			expectedSlotCount: 1,
		},
		{
			// Division would say less than one bucket, while the user wants five places.
			name: "five sessions at one day are five slots", declaredInterval: "1d",
			startTime: "2026-09-07T00:00:00+08:00", endTime: "2026-09-12T00:00:00+08:00",
			expectedSlotCount: 5,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			calculationDomain, err := NewIndicatorCalculationDomain(
				taiwanCalculationRequest(
					t, testCase.declaredInterval, testCase.startTime, testCase.endTime, nil),
				testsupport.TaiwanStockMarket(), maxCandleCount, testsupport.MustParseTime(t, "2026-09-14T23:00:00+08:00"))

			require.NoError(t, err)
			// Without a look-back the candles calculated on are the buckets. The read limit is left out, since it
			// counts raw K candles.
			assert.Equal(t, testCase.expectedSlotCount, calculationDomain.CandleCount())
		})
	}
}

// A long stretch of a Taiwan stock at a coarser interval exceeds the limit by buckets, where division would count only
// some two hundred.
func TestIndicatorCalculationDomain_ACoarseTaiwanWindowIsRefusedNowThatTheSlotsAreCounted(t *testing.T) {
	_, err := NewIndicatorCalculationDomain(
		taiwanCalculationRequest(
			t, "1d", "2021-01-01T00:00:00+08:00", "2026-01-01T00:00:00+08:00", nil),
		testsupport.TaiwanStockMarket(), maxCandleCount, testsupport.MustParseTime(t, "2026-09-14T23:00:00+08:00"))

	require.Error(t, err)
	assert.ErrorIs(t, err, ErrIndicatorCalculationValidation)
}

// Less than one bucket of a market that never closes still trades; a count that rounds to zero must not read as no
// trading.
func TestIndicatorCalculationDomain_AStretchShorterThanOneSlotStillHoldsTradingOnAMarketThatNeverCloses(t *testing.T) {
	calculationDomain, err := NewIndicatorCalculationDomain(
		IndicatorCalculationRequestDto{
			Symbol:              "BTCUSDT",
			AggregationInterval: "1m",
			StartTime:           calculationNow.Add(-30 * time.Second),
			EndTime:             calculationNow,
			Script:              "irrelevant",
		},
		testsupport.CryptoMarket(), maxCandleCount, calculationNow)

	require.NoError(t, err)
	// One bucket at least: less than a whole one still gives one place a value.
	assert.Equal(t, 1, calculationDomain.CandleCount())
}

func TestIndicatorCalculationDomain_ASpotCalculationRefusesAnOrderFlowDeclaration(t *testing.T) {
	requestDto := IndicatorCalculationRequestDto{
		Symbol:              "BTCUSDT",
		StartTime:           momentAt("2026-09-03T06:00:00Z"),
		EndTime:             momentAt("2026-09-03T08:00:00Z"),
		AggregationInterval: "1h",
		Parameters:          []strategyscript.StrategyScriptParameterWriteDto{orderFlowPriceStepParameter("寬", 10)},
	}
	calculationDomain, err := NewIndicatorCalculationDomain(
		requestDto, testsupport.CryptoMarket(), maxCandleCount, calculationNow)
	require.NoError(t, err)

	err = calculationDomain.CheckSpotParameters()

	require.ErrorIs(t, err, ErrIndicatorCalculationValidation)
	assert.Contains(t, err.Error(), orderFlowOnlyForContracts)
}

func TestIndicatorCalculationDomain_ASpotCalculationWithoutOrderFlowPasses(t *testing.T) {
	requestDto := IndicatorCalculationRequestDto{
		Symbol:              "BTCUSDT",
		StartTime:           momentAt("2026-09-03T06:00:00Z"),
		EndTime:             momentAt("2026-09-03T08:00:00Z"),
		AggregationInterval: "1h",
		Parameters:          []strategyscript.StrategyScriptParameterWriteDto{numberParameter("倍數", 3)},
	}
	calculationDomain, err := NewIndicatorCalculationDomain(
		requestDto, testsupport.CryptoMarket(), maxCandleCount, calculationNow)
	require.NoError(t, err)

	assert.NoError(t, calculationDomain.CheckSpotParameters())
}

func reachStretch(reachDomain kcandle.IndicatorSourceReachDomain) [2]time.Time {
	rangeQuery := reachDomain.SeriesQuery().RangeQuery()

	return [2]time.Time{rangeQuery.StartTime(), rangeQuery.EndTime()}
}

func summaryRangeOf(startTime string, endTime string) [2]time.Time {
	return [2]time.Time{momentAt(startTime), momentAt(endTime)}
}

func contractCandlesAt(openTimes ...string) []contractkcandle.ContractKCandle {
	contractKCandles := make([]contractkcandle.ContractKCandle, 0, len(openTimes))
	for _, openTime := range openTimes {
		contractKCandles = append(contractKCandles, contractkcandle.ContractKCandle{Symbol: "BTCUSDT", OpenTime: momentAt(openTime)})
	}

	return contractKCandles
}

func momentsAt(moments ...string) []time.Time {
	openTimes := make([]time.Time, 0, len(moments))
	for _, moment := range moments {
		openTimes = append(openTimes, momentAt(moment))
	}

	return openTimes
}

func TestIndicatorCalculationDomain_SourceReachReadsSummariesOnlyForIntervalsThatHaveThem(t *testing.T) {
	testCases := []struct {
		declaredInterval string
		expected         bool
	}{
		{"1m", false}, {"5m", false}, {"15m", false}, {"1h", true}, {"4h", true}, {"1d", true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.declaredInterval, func(t *testing.T) {
			assert.Equal(t, testCase.expected, calculationFor(t, testCase.declaredInterval, 3).SourceReach().ReadsSummaries())
		})
	}
}

func TestIndicatorCalculationDomain_SourceReachKeepsTheCountedReadForIntervalsWithoutSummaries(t *testing.T) {
	calculationDomain := calculationFor(t, "15m", 3)

	reachDomain := calculationDomain.SourceReach()

	assert.Equal(t, "BTCUSDT", reachDomain.Symbol())
	assert.Equal(t, momentAt("2026-09-03T08:30:00Z"), reachDomain.Cutoff())
	assert.Equal(t, 60, reachDomain.SourceCandleLimit())
}

func TestIndicatorCalculationDomain_SourceReachStartsWithTheBucketsAskedForRightBeforeTheCutoff(t *testing.T) {
	testCases := []struct {
		name             string
		declaredInterval string
		candleCount      int
		expectedStretch  [2]time.Time
	}{
		{"three hours before the running hour", "1h", 3,
			summaryRangeOf("2026-09-03T05:00:00Z", "2026-09-03T07:59:59.999999Z")},
		{"two days before today", "1d", 2,
			summaryRangeOf("2026-09-01T00:00:00Z", "2026-09-02T23:59:59.999999Z")},
		{"two four hour buckets before the running one", "4h", 2,
			summaryRangeOf("2026-09-03T00:00:00Z", "2026-09-03T07:59:59.999999Z")},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			reachDomain := calculationFor(t, testCase.declaredInterval, testCase.candleCount).SourceReach()

			assert.Equal(t, testCase.expectedStretch, reachStretch(reachDomain))
		})
	}
}

func TestIndicatorCalculationDomain_SourceReachIsCoveredOnceEnoughBucketsHoldCandles(t *testing.T) {
	testCases := []struct {
		name      string
		openTimes []string
		expected  bool
	}{
		{"three minutes in two hours are two buckets", []string{
			"2026-09-03T07:59:00Z", "2026-09-03T07:00:00Z", "2026-09-03T05:30:00Z"}, false},
		{"one minute in each of three hours", []string{
			"2026-09-03T07:59:00Z", "2026-09-03T06:00:00Z", "2026-09-03T05:30:00Z"}, true},
		{"nothing read", []string{}, false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			reachDomain := calculationFor(t, "1h", 3).SourceReach().
				CountingOpenTimes(momentsAt(testCase.openTimes...))

			assert.Equal(t, testCase.expected, reachDomain.IsCovered())
		})
	}
}

func TestIndicatorCalculationDomain_SourceReachCountsOpenTimesTheSameWay(t *testing.T) {
	reachDomain := calculationFor(t, "1h", 3).SourceReach().
		CountingOpenTimes(momentsAt("2026-09-03T07:59:00Z", "2026-09-03T07:00:00Z", "2026-09-03T05:30:00Z"))

	assert.False(t, reachDomain.IsCovered())

	reachDomain = reachDomain.ReachingBackTo(momentAt("2026-09-03T02:17:00Z")).
		CountingOpenTimes(momentsAt("2026-09-03T02:17:00Z"))

	assert.True(t, reachDomain.IsCovered())
}

func TestIndicatorCalculationDomain_SourceReachLooksForEarlierCandlesBeforeEverythingRead(t *testing.T) {
	reachDomain := calculationFor(t, "1h", 3).SourceReach()

	assert.Equal(t, momentAt("2026-09-03T05:00:00Z"), reachDomain.EarlierCutoff())
}

func TestIndicatorCalculationDomain_SourceReachJumpsToTheEarlierCandlesBucketSizedByHowDenseTheLastStretchWas(t *testing.T) {
	testCases := []struct {
		name               string
		declaredInterval   string
		candleCount        int
		firstStretchOpens  []string
		earlierOpenTime    string
		expectedStretch    [2]time.Time
		expectedNextCutoff string
	}{
		{
			name: "two of three hours found leaves one, stretched by three over two", declaredInterval: "1h", candleCount: 3,
			firstStretchOpens:  []string{"2026-09-03T07:00:00Z", "2026-09-03T05:00:00Z"},
			earlierOpenTime:    "2026-09-03T02:17:00Z",
			expectedStretch:    summaryRangeOf("2026-09-03T01:00:00Z", "2026-09-03T02:59:59.999999Z"),
			expectedNextCutoff: "2026-09-03T01:00:00Z",
		},
		{
			name: "an empty stretch reaches back exactly the buckets still missing", declaredInterval: "1h", candleCount: 3,
			firstStretchOpens:  []string{},
			earlierOpenTime:    "2026-08-01T10:30:00Z",
			expectedStretch:    summaryRangeOf("2026-08-01T08:00:00Z", "2026-08-01T10:59:59.999999Z"),
			expectedNextCutoff: "2026-08-01T08:00:00Z",
		},
		{
			name: "a market closed on weekends reaches further than the days still missing", declaredInterval: "1d", candleCount: 10,
			firstStretchOpens: []string{
				"2026-09-02T01:00:00Z", "2026-09-01T01:00:00Z", "2026-08-31T01:00:00Z", "2026-08-28T01:00:00Z",
				"2026-08-27T01:00:00Z", "2026-08-26T01:00:00Z", "2026-08-25T01:00:00Z"},
			earlierOpenTime:    "2026-08-21T05:29:00Z",
			expectedStretch:    summaryRangeOf("2026-08-17T00:00:00Z", "2026-08-21T23:59:59.999999Z"),
			expectedNextCutoff: "2026-08-17T00:00:00Z",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			reachDomain := calculationFor(t, testCase.declaredInterval, testCase.candleCount).SourceReach().
				CountingOpenTimes(momentsAt(testCase.firstStretchOpens...)).
				ReachingBackTo(momentAt(testCase.earlierOpenTime))

			assert.Equal(t, testCase.expectedStretch, reachStretch(reachDomain))
			assert.Equal(t, momentAt(testCase.expectedNextCutoff), reachDomain.EarlierCutoff())
			assert.False(t, reachDomain.IsCovered())
		})
	}
}
