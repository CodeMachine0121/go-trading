package domains_test

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/market"
)

const backfillLookback = 24 * time.Hour

func roundAt(hour int, minute int, second int) time.Time {
	return time.Date(2026, 8, 30, hour, minute, second, 0, time.UTC)
}

func ingestionDomain(t *testing.T, currentTime time.Time, roundCandleCount int) domains.KCandleIngestionDomain {
	t.Helper()

	ingestionDomain, buildError := domains.NewKCandleIngestionDomain(
		currentTime, roundCandleCount, backfillLookback)
	require.NoError(t, buildError)

	return ingestionDomain
}

func TestLatestClosedOpenTimeExcludesTheCandleStillRunning(t *testing.T) {
	testCases := []struct {
		name                 string
		currentTime          time.Time
		expectedLatestClosed time.Time
	}{
		{
			name:                 "part way through an interval",
			currentTime:          roundAt(9, 7, 20),
			expectedLatestClosed: roundAt(9, 6, 0),
		},
		{
			name:                 "one second before the interval finishes",
			currentTime:          roundAt(9, 7, 59),
			expectedLatestClosed: roundAt(9, 6, 0),
		},
		{
			name:                 "exactly on the mark, so the interval just finished",
			currentTime:          roundAt(9, 8, 0),
			expectedLatestClosed: roundAt(9, 7, 0),
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			latestClosed := ingestionDomain(t, testCase.currentTime, 5).LatestClosedOpenTime()

			assert.Equal(t, testCase.expectedLatestClosed, latestClosed)
		})
	}
}

func TestScheduledWindowCoversTheNewestClosedCandlesBackwards(t *testing.T) {
	testCases := []struct {
		name              string
		roundCandleCount  int
		expectedStartTime time.Time
		expectedEndTime   time.Time
	}{
		{
			name:              "five candles",
			roundCandleCount:  5,
			expectedStartTime: roundAt(9, 2, 0),
			expectedEndTime:   roundAt(9, 6, 0),
		},
		{
			name:              "a single candle",
			roundCandleCount:  1,
			expectedStartTime: roundAt(9, 6, 0),
			expectedEndTime:   roundAt(9, 6, 0),
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			window := ingestionDomain(t, roundAt(9, 7, 0), testCase.roundCandleCount).
				ScheduledWindow("BTCUSDT", market.MarketCrypto)

			assert.Equal(t, "BTCUSDT", window.Symbol)
			assert.Equal(t, testCase.expectedStartTime, window.StartTime)
			assert.Equal(t, testCase.expectedEndTime, window.EndTime)
			assert.False(t, window.IsEmpty())
		})
	}
}

func TestBackfillWindowStartsAfterTheStoredCandleOrAtTheEdgeTheLookbackReaches(t *testing.T) {
	testCases := []struct {
		name                 string
		latestStoredOpenTime time.Time
		expectedStartTime    time.Time
		expectedEmpty        bool
	}{
		{
			name:                 "gap inside the lookback starts right after the stored candle",
			latestStoredOpenTime: roundAt(7, 0, 0),
			expectedStartTime:    roundAt(7, 1, 0),
		},
		{
			// The lookback lands at 08-29 09:07, mid-bucket for every coarseness above a minute, so it starts at that day's edge.
			name:                 "gap wider than the lookback starts at the edge of the day it reaches",
			latestStoredOpenTime: time.Date(2026, 8, 27, 9, 0, 0, 0, time.UTC),
			expectedStartTime:    time.Date(2026, 8, 29, 0, 0, 0, 0, time.UTC),
		},
		{
			name:                 "never held a candle starts at the edge of the day the lookback reaches",
			latestStoredOpenTime: time.Time{},
			expectedStartTime:    time.Date(2026, 8, 29, 0, 0, 0, 0, time.UTC),
		},
		{
			name:                 "a gap of exactly one candle",
			latestStoredOpenTime: roundAt(9, 5, 0),
			expectedStartTime:    roundAt(9, 6, 0),
		},
		{
			name:                 "no gap at all comes back empty",
			latestStoredOpenTime: roundAt(9, 6, 0),
			expectedStartTime:    roundAt(9, 7, 0),
			expectedEmpty:        true,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			window := ingestionDomain(t, roundAt(9, 7, 0), 5).
				BackfillWindow("BTCUSDT", market.MarketCrypto, testCase.latestStoredOpenTime)

			assert.Equal(t, "BTCUSDT", window.Symbol)
			assert.Equal(t, testCase.expectedStartTime, window.StartTime)
			assert.Equal(t, roundAt(9, 6, 0), window.EndTime)
			assert.Equal(t, testCase.expectedEmpty, window.IsEmpty())
		})
	}
}

func TestBackfillReachesBackToABucketEdgeWhateverTimeItIsAsked(t *testing.T) {
	// Starting mid-bucket would merge a partial oldest bucket as if whole, so every case reaches back 24h and aligns down to that day's edge.
	testCases := []struct {
		name        string
		currentTime time.Time
	}{
		{
			name:        "asked part way through the day",
			currentTime: time.Date(2026, 8, 30, 14, 3, 0, 0, time.UTC),
		},
		{
			name:        "asked exactly on the edge, which moves nothing",
			currentTime: time.Date(2026, 8, 30, 0, 0, 0, 0, time.UTC),
		},
		{
			name:        "asked in the last minute of the day, reaching back furthest",
			currentTime: time.Date(2026, 8, 30, 23, 59, 0, 0, time.UTC),
		},
		{
			name:        "asked in the first minute of the day, reaching back least",
			currentTime: time.Date(2026, 8, 30, 0, 1, 0, 0, time.UTC),
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			window := ingestionDomain(t, testCase.currentTime, 5).
				BackfillWindow("BTCUSDT", market.MarketCrypto, time.Time{})

			assert.Equal(t,
				time.Date(2026, 8, 29, 0, 0, 0, 0, time.UTC), window.StartTime)
		})
	}
}

func TestBackfillNeverReachesBackMoreThanOneBucketBeyondTheLookback(t *testing.T) {
	// Aligning down loosens the lookback, so the extra span is bounded by one bucket of the coarsest interval.
	testCases := []struct {
		name              string
		currentTime       time.Time
		expectedExtraSpan time.Duration
	}{
		{
			name:              "part way through the day",
			currentTime:       time.Date(2026, 8, 30, 14, 3, 0, 0, time.UTC),
			expectedExtraSpan: 14*time.Hour + 3*time.Minute,
		},
		{
			name:              "the last minute of the day is the worst case",
			currentTime:       time.Date(2026, 8, 30, 23, 59, 0, 0, time.UTC),
			expectedExtraSpan: 23*time.Hour + 59*time.Minute,
		},
		{
			name:              "on the edge nothing extra is fetched",
			currentTime:       time.Date(2026, 8, 30, 0, 0, 0, 0, time.UTC),
			expectedExtraSpan: 0,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			window := ingestionDomain(t, testCase.currentTime, 5).
				BackfillWindow("BTCUSDT", market.MarketCrypto, time.Time{})

			unalignedStart := testCase.currentTime.Add(-backfillLookback)

			// The bound is the spec's number, not derived from the code, so adding a coarser interval would fail this.
			assert.Equal(t, testCase.expectedExtraSpan, unalignedStart.Sub(window.StartTime))
			assert.Less(t, unalignedStart.Sub(window.StartTime), 24*time.Hour,
				"多抓的量不會達到一整天——回補上限的原始目的（避免第一輪暴衝）靠這個上界成立")
		})
	}
}

func TestBackfillLeavesAStartTakenFromStoredDataAlone(t *testing.T) {
	// A start already on a minute edge abutting stored candles must not be aligned back over them.
	window := ingestionDomain(t, time.Date(2026, 8, 30, 14, 3, 0, 0, time.UTC), 5).
		BackfillWindow("BTCUSDT", market.MarketCrypto,
			time.Date(2026, 8, 30, 12, 30, 0, 0, time.UTC))

	assert.Equal(t, time.Date(2026, 8, 30, 12, 31, 0, 0, time.UTC), window.StartTime,
		"接在已存那一根之後，沒有被拉回當天零點")
}

func TestABackfillStartedAtAnEdgeProducesAWholeOldestBucket(t *testing.T) {
	// Joins the window start and the series merge: the oldest daily bucket's open must really be the day's open.
	window := ingestionDomain(t, time.Date(2026, 8, 30, 14, 3, 0, 0, time.UTC), 5).
		BackfillWindow("BTCUSDT", market.MarketCrypto, time.Time{})
	require.Equal(t, time.Date(2026, 8, 29, 0, 0, 0, 0, time.UTC), window.StartTime)

	// The source returns newest first; the day opens at the window's own start.
	dayOpeningPrice := decimal.NewFromInt(100)
	storedKCandles := []entities.KCandle{
		{
			Symbol: "BTCUSDT", OpenTime: window.StartTime.Add(time.Hour),
			Open: decimal.NewFromInt(300), High: decimal.NewFromInt(300),
			Low: decimal.NewFromInt(300), Close: decimal.NewFromInt(300),
			Volume: decimal.NewFromInt(1),
		},
		{
			Symbol: "BTCUSDT", OpenTime: window.StartTime,
			Open: dayOpeningPrice, High: decimal.NewFromInt(100),
			Low: decimal.NewFromInt(100), Close: decimal.NewFromInt(100),
			Volume: decimal.NewFromInt(1),
		},
	}

	dailyInterval, intervalError := market.NewAggregationIntervalDomain("1d")
	require.NoError(t, intervalError)
	buckets := domains.NewKCandleSeriesDomain("BTCUSDT", dailyInterval, storedKCandles).Buckets()

	require.Len(t, buckets, 1)
	assert.Equal(t, window.StartTime, buckets[0].OpenTime(),
		"最舊那一格從當天第一分鐘算起")
	assert.True(t, buckets[0].ToDto().Open.Equal(dayOpeningPrice),
		"它的開盤價是那一天第一分鐘的開盤價，不是後來某一刻的")
}

func TestABucketIsWholeEvenWhenTheMarketOnlyTradedPartOfTheDay(t *testing.T) {
	// A partly traded day (fresh listing, short session) still forms a whole-day bucket; alignment only controls where fetching starts.
	window := ingestionDomain(t, time.Date(2026, 8, 30, 14, 3, 0, 0, time.UTC), 5).
		BackfillWindow("BTCUSDT", market.MarketCrypto, time.Time{})
	dayStart := window.StartTime
	firstTradeOfTheDay := dayStart.Add(3 * time.Hour)
	storedKCandles := []entities.KCandle{
		{
			Symbol: "BTCUSDT", OpenTime: firstTradeOfTheDay.Add(time.Minute),
			Open: decimal.NewFromInt(210), High: decimal.NewFromInt(210),
			Low: decimal.NewFromInt(210), Close: decimal.NewFromInt(210),
			Volume: decimal.NewFromInt(1),
		},
		{
			Symbol: "BTCUSDT", OpenTime: firstTradeOfTheDay,
			Open: decimal.NewFromInt(200), High: decimal.NewFromInt(200),
			Low: decimal.NewFromInt(200), Close: decimal.NewFromInt(200),
			Volume: decimal.NewFromInt(1),
		},
	}

	dailyInterval, intervalError := market.NewAggregationIntervalDomain("1d")
	require.NoError(t, intervalError)
	buckets := domains.NewKCandleSeriesDomain("BTCUSDT", dailyInterval, storedKCandles).Buckets()

	require.Len(t, buckets, 1)
	assert.Equal(t, dayStart, buckets[0].OpenTime(),
		"那一格仍然屬於一整天，起始時間是當天零點")
	assert.True(t, buckets[0].ToDto().Volume.Equal(decimal.NewFromInt(2)),
		"當天成交的每一根都在裡面，一根都沒少")
}

func TestALookbackShorterThanOneBucketIsRaisedToIt(t *testing.T) {
	// A lookback shorter than one bucket is raised to one, since aligning an hour's lookback could otherwise reach back a day and a half.
	oneHourLookback := time.Hour
	ingestionDomain, buildError := domains.NewKCandleIngestionDomain(
		time.Date(2026, 8, 30, 0, 30, 0, 0, time.UTC), 5, oneHourLookback)
	require.NoError(t, buildError)

	window := ingestionDomain.BackfillWindow("BTCUSDT", market.MarketCrypto, time.Time{})

	assert.Equal(t, time.Date(2026, 8, 29, 0, 0, 0, 0, time.UTC), window.StartTime,
		"回補上限被提高到一整格，所以起點是前一天的零點，而不是今天的")
}

func TestTheReachIsNeverMoreThanTwiceTheLookback(t *testing.T) {
	// Holds only because sub-bucket lookbacks are raised: at the floor alignment can nearly double the span.
	for _, declaredLookback := range []time.Duration{
		time.Minute, time.Hour, 24 * time.Hour, 72 * time.Hour,
	} {
		currentTime := time.Date(2026, 8, 30, 23, 59, 0, 0, time.UTC)
		ingestionDomain, buildError := domains.NewKCandleIngestionDomain(
			currentTime, 5, declaredLookback)
		require.NoError(t, buildError)

		window := ingestionDomain.BackfillWindow("BTCUSDT", market.MarketCrypto, time.Time{})
		reach := currentTime.Sub(window.StartTime)
		effectiveLookback := max(declaredLookback, 24*time.Hour)

		assert.GreaterOrEqual(t, reach, effectiveLookback,
			"至少往回這麼久：宣告 %s", declaredLookback)
		assert.Less(t, reach, 2*effectiveLookback,
			"但絕不到兩倍：宣告 %s", declaredLookback)
	}
}

func TestALookbackOfNoDistanceAtAllIsRefused(t *testing.T) {
	// Zero or negative lookbacks are refused, since aligning zero would fetch a whole day for every empty symbol.
	for _, declaredLookback := range []time.Duration{0, -time.Hour} {
		_, buildError := domains.NewKCandleIngestionDomain(
			time.Date(2026, 8, 30, 14, 3, 0, 0, time.UTC), 5, declaredLookback)

		assert.ErrorIs(t, buildError, domains.ErrKCandleIngestionValidation)
		assert.Contains(t, buildError.Error(), "回補上限必須大於零")
	}
}

func TestSelectClosedDropsTheCandleStillRunning(t *testing.T) {
	reported := []vo.MarketKCandleVo{
		{Symbol: "BTCUSDT", OpenTime: roundAt(9, 5, 0)},
		{Symbol: "BTCUSDT", OpenTime: roundAt(9, 6, 0)},
		{Symbol: "BTCUSDT", OpenTime: roundAt(9, 7, 0)},
	}

	closed := ingestionDomain(t, roundAt(9, 7, 20), 5).SelectClosed(reported)

	assert.Equal(t, []time.Time{roundAt(9, 5, 0), roundAt(9, 6, 0)}, openTimesOf(closed))
}

func TestSelectClosedKeepsEveryCandleWhenAllHaveFinished(t *testing.T) {
	reported := []vo.MarketKCandleVo{
		{Symbol: "BTCUSDT", OpenTime: roundAt(9, 5, 0)},
		{Symbol: "BTCUSDT", OpenTime: roundAt(9, 6, 0)},
	}

	closed := ingestionDomain(t, roundAt(9, 7, 20), 5).SelectClosed(reported)

	assert.Equal(t, []time.Time{roundAt(9, 5, 0), roundAt(9, 6, 0)}, openTimesOf(closed))
}

func TestNewKCandleIngestionDomainRejectsACandleCountOfZeroOrLess(t *testing.T) {
	_, buildError := domains.NewKCandleIngestionDomain(roundAt(9, 7, 0), 0, backfillLookback)

	require.ErrorIs(t, buildError, domains.ErrKCandleIngestionValidation)
	assert.Contains(t, buildError.Error(), "單輪取回根數必須大於零")
}

func TestKCandleFetchWindowVoReportsWhetherItCoversAnything(t *testing.T) {
	testCases := []struct {
		name          string
		startTime     time.Time
		endTime       time.Time
		expectedEmpty bool
	}{
		{
			name:          "start after end covers nothing",
			startTime:     roundAt(9, 5, 0),
			endTime:       roundAt(9, 0, 0),
			expectedEmpty: true,
		},
		{
			name:          "start equal to end still covers one candle",
			startTime:     roundAt(9, 0, 0),
			endTime:       roundAt(9, 0, 0),
			expectedEmpty: false,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			window := market.NewKCandleFetchWindowVo("BTCUSDT", market.MarketCrypto, testCase.startTime, testCase.endTime)

			assert.Equal(t, testCase.expectedEmpty, window.IsEmpty())
		})
	}
}

func TestMarketKCandleVoCarriesEveryFigureIntoTheWriteShape(t *testing.T) {
	marketKCandle := vo.MarketKCandleVo{
		Symbol:              "BTCUSDT",
		OpenTime:            roundAt(9, 0, 0).In(time.FixedZone("UTC+8", 8*60*60)),
		Open:                decimal.RequireFromString("100"),
		High:                decimal.RequireFromString("120"),
		Low:                 decimal.RequireFromString("90"),
		Close:               decimal.RequireFromString("110"),
		Volume:              decimal.RequireFromString("11"),
		QuoteVolume:         decimal.NewNullDecimal(decimal.RequireFromString("1200")),
		TakerBuyBaseVolume:  decimal.NewNullDecimal(decimal.RequireFromString("5")),
		TakerBuyQuoteVolume: decimal.NewNullDecimal(decimal.RequireFromString("600")),
	}

	writeDto := marketKCandle.ToWriteDto()

	assert.Equal(t, "BTCUSDT", writeDto.Symbol)
	assert.Equal(t, roundAt(9, 0, 0), writeDto.OpenTime)
	assert.Equal(t, "100", writeDto.Open.String())
	assert.Equal(t, "120", writeDto.High.String())
	assert.Equal(t, "90", writeDto.Low.String())
	assert.Equal(t, "110", writeDto.Close.String())
	assert.Equal(t, "11", writeDto.Volume.String())
	assert.Equal(t, "1200", writeDto.QuoteVolume.Decimal.String())
	assert.Equal(t, "5", writeDto.TakerBuyBaseVolume.Decimal.String())
	assert.Equal(t, "600", writeDto.TakerBuyQuoteVolume.Decimal.String())
}

func openTimesOf(marketKCandles []vo.MarketKCandleVo) []time.Time {
	openTimes := make([]time.Time, 0, len(marketKCandles))
	for _, marketKCandle := range marketKCandles {
		openTimes = append(openTimes, marketKCandle.OpenTime)
	}

	return openTimes
}

func TestTheOldestBucketOfACoarseIntervalStartsWhereABackfillDid(t *testing.T) {
	// The edge must come from a real backfill; taken from BucketStart it would pass even with the alignment removed.
	ingestionDomain, ingestionError := domains.NewKCandleIngestionDomain(
		time.Date(2026, 9, 8, 14, 3, 0, 0, time.UTC), 5, 24*time.Hour)
	require.NoError(t, ingestionError)
	edge := ingestionDomain.
		BackfillWindow("BTCUSDT", market.MarketCrypto, time.Time{}).StartTime

	fourHourInterval, buildError := market.NewAggregationIntervalDomain("4h")
	require.NoError(t, buildError)

	buckets := domains.NewKCandleSeriesDomain("BTCUSDT", fourHourInterval,
		[]entities.KCandle{
			{
				Symbol: "BTCUSDT", OpenTime: edge.Add(time.Minute),
				Open: decimal.NewFromInt(110), High: decimal.NewFromInt(110),
				Low: decimal.NewFromInt(110), Close: decimal.NewFromInt(110),
				Volume: decimal.NewFromInt(1),
			},
			{
				Symbol: "BTCUSDT", OpenTime: edge,
				Open: decimal.NewFromInt(100), High: decimal.NewFromInt(100),
				Low: decimal.NewFromInt(100), Close: decimal.NewFromInt(100),
				Volume: decimal.NewFromInt(1),
			},
		}).Buckets()

	require.Len(t, buckets, 1)
	assert.Equal(t, edge, buckets[0].OpenTime())
}
