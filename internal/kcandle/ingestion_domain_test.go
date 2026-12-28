package kcandle

import (
	"slices"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

const backfillLookback = 24 * time.Hour

func ingestionDomain(t *testing.T, currentTime time.Time, roundCandleCount int) KCandleIngestionDomain {
	t.Helper()

	ingestionDomain, err := NewKCandleIngestionDomain(
		currentTime, roundCandleCount, backfillLookback)
	require.NoError(t, err)

	return ingestionDomain
}

func TestKCandleIngestionDomain_LatestClosedOpenTimeExcludesTheCandleStillRunning(t *testing.T) {
	testCases := []struct {
		name                 string
		currentTime          time.Time
		expectedLatestClosed time.Time
	}{
		{
			name:                 "part way through an interval",
			currentTime:          ingestionAt(9, 7, 20),
			expectedLatestClosed: ingestionAt(9, 6, 0),
		},
		{
			name:                 "one second before the interval finishes",
			currentTime:          ingestionAt(9, 7, 59),
			expectedLatestClosed: ingestionAt(9, 6, 0),
		},
		{
			name:                 "exactly on the mark, so the interval just finished",
			currentTime:          ingestionAt(9, 8, 0),
			expectedLatestClosed: ingestionAt(9, 7, 0),
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			latestClosed := ingestionDomain(t, testCase.currentTime, 5).LatestClosedOpenTime()

			assert.Equal(t, testCase.expectedLatestClosed, latestClosed)
		})
	}
}

func TestKCandleIngestionDomain_ScheduledWindowCoversTheNewestClosedCandlesBackwards(t *testing.T) {
	testCases := []struct {
		name              string
		roundCandleCount  int
		expectedStartTime time.Time
		expectedEndTime   time.Time
	}{
		{
			name:              "five candles",
			roundCandleCount:  5,
			expectedStartTime: ingestionAt(9, 2, 0),
			expectedEndTime:   ingestionAt(9, 6, 0),
		},
		{
			name:              "a single candle",
			roundCandleCount:  1,
			expectedStartTime: ingestionAt(9, 6, 0),
			expectedEndTime:   ingestionAt(9, 6, 0),
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			window := ingestionDomain(t, ingestionAt(9, 7, 0), testCase.roundCandleCount).
				ScheduledWindow("BTCUSDT", market.MarketCrypto)

			assert.Equal(t, "BTCUSDT", window.Symbol)
			assert.Equal(t, testCase.expectedStartTime, window.StartTime)
			assert.Equal(t, testCase.expectedEndTime, window.EndTime)
			assert.False(t, window.IsEmpty())
		})
	}
}

func TestKCandleIngestionDomain_BackfillWindowStartsAfterTheStoredCandleOrAtTheEdgeTheLookbackReaches(t *testing.T) {
	testCases := []struct {
		name                 string
		latestStoredOpenTime time.Time
		expectedStartTime    time.Time
		expectedEmpty        bool
	}{
		{
			name:                 "gap inside the lookback starts right after the stored candle",
			latestStoredOpenTime: ingestionAt(7, 0, 0),
			expectedStartTime:    ingestionAt(7, 1, 0),
		},
		{
			// The lookback lands at 08-29 09:07, mid-bucket for every coarseness above a minute, so it starts at that
			// day's edge.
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
			latestStoredOpenTime: ingestionAt(9, 5, 0),
			expectedStartTime:    ingestionAt(9, 6, 0),
		},
		{
			name:                 "no gap at all comes back empty",
			latestStoredOpenTime: ingestionAt(9, 6, 0),
			expectedStartTime:    ingestionAt(9, 7, 0),
			expectedEmpty:        true,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			window := ingestionDomain(t, ingestionAt(9, 7, 0), 5).
				BackfillWindow("BTCUSDT", market.MarketCrypto, testCase.latestStoredOpenTime)

			assert.Equal(t, "BTCUSDT", window.Symbol)
			assert.Equal(t, testCase.expectedStartTime, window.StartTime)
			assert.Equal(t, ingestionAt(9, 6, 0), window.EndTime)
			assert.Equal(t, testCase.expectedEmpty, window.IsEmpty())
		})
	}
}

func TestKCandleIngestionDomain_BackfillReachesBackToABucketEdgeWhateverTimeItIsAsked(t *testing.T) {
	// Starting mid-bucket would merge a partial oldest bucket as if whole, so every case reaches back 24h and aligns
	// down to that day's edge.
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

func TestKCandleIngestionDomain_BackfillNeverReachesBackMoreThanOneBucketBeyondTheLookback(t *testing.T) {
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

func TestKCandleIngestionDomain_BackfillLeavesAStartTakenFromStoredDataAlone(t *testing.T) {
	// A start already on a minute edge abutting stored candles must not be aligned back over them.
	window := ingestionDomain(t, time.Date(2026, 8, 30, 14, 3, 0, 0, time.UTC), 5).
		BackfillWindow("BTCUSDT", market.MarketCrypto,
			time.Date(2026, 8, 30, 12, 30, 0, 0, time.UTC))

	assert.Equal(t, time.Date(2026, 8, 30, 12, 31, 0, 0, time.UTC), window.StartTime,
		"接在已存那一根之後，沒有被拉回當天零點")
}

func TestKCandleBucketDomain_ABackfillStartedAtAnEdgeProducesAWholeOldestBucket(t *testing.T) {
	// Joins the window start and the series merge: the oldest daily bucket's open must really be the day's open.
	window := ingestionDomain(t, time.Date(2026, 8, 30, 14, 3, 0, 0, time.UTC), 5).
		BackfillWindow("BTCUSDT", market.MarketCrypto, time.Time{})
	require.Equal(t, time.Date(2026, 8, 29, 0, 0, 0, 0, time.UTC), window.StartTime)

	// The source returns newest first; the day opens at the window's own start.
	dayOpeningPrice := decimal.NewFromInt(100)
	storedKCandles := []KCandle{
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

	dailyInterval, err := market.NewAggregationIntervalDomain("1d")
	require.NoError(t, err)
	buckets := NewKCandleSeriesDomain("BTCUSDT", dailyInterval, storedKCandles).Buckets()

	require.Len(t, buckets, 1)
	assert.Equal(t, window.StartTime, buckets[0].OpenTime(),
		"最舊那一格從當天第一分鐘算起")
	assert.True(t, buckets[0].ToDto().Open.Equal(dayOpeningPrice),
		"它的開盤價是那一天第一分鐘的開盤價，不是後來某一刻的")
}

func TestKCandleBucketDomain_ABucketIsWholeEvenWhenTheMarketOnlyTradedPartOfTheDay(t *testing.T) {
	// A partly traded day (fresh listing, short session) still forms a whole-day bucket; alignment only controls where
	// fetching starts.
	window := ingestionDomain(t, time.Date(2026, 8, 30, 14, 3, 0, 0, time.UTC), 5).
		BackfillWindow("BTCUSDT", market.MarketCrypto, time.Time{})
	dayStart := window.StartTime
	firstTradeOfTheDay := dayStart.Add(3 * time.Hour)
	storedKCandles := []KCandle{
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

	dailyInterval, err := market.NewAggregationIntervalDomain("1d")
	require.NoError(t, err)
	buckets := NewKCandleSeriesDomain("BTCUSDT", dailyInterval, storedKCandles).Buckets()

	require.Len(t, buckets, 1)
	assert.Equal(t, dayStart, buckets[0].OpenTime(),
		"那一格仍然屬於一整天，起始時間是當天零點")
	assert.True(t, buckets[0].ToDto().Volume.Equal(decimal.NewFromInt(2)),
		"當天成交的每一根都在裡面，一根都沒少")
}

func TestKCandleIngestionDomain_ALookbackShorterThanOneBucketIsRaisedToIt(t *testing.T) {
	// A lookback shorter than one bucket is raised to one, since aligning an hour's lookback could otherwise reach back
	// a day and a half.
	oneHourLookback := time.Hour
	ingestionDomain, err := NewKCandleIngestionDomain(
		time.Date(2026, 8, 30, 0, 30, 0, 0, time.UTC), 5, oneHourLookback)
	require.NoError(t, err)

	window := ingestionDomain.BackfillWindow("BTCUSDT", market.MarketCrypto, time.Time{})

	assert.Equal(t, time.Date(2026, 8, 29, 0, 0, 0, 0, time.UTC), window.StartTime,
		"回補上限被提高到一整格，所以起點是前一天的零點，而不是今天的")
}

func TestKCandleIngestionDomain_TheReachIsNeverMoreThanTwiceTheLookback(t *testing.T) {
	// Holds only because sub-bucket lookbacks are raised: at the floor alignment can nearly double the span.
	for _, declaredLookback := range []time.Duration{
		time.Minute, time.Hour, 24 * time.Hour, 72 * time.Hour,
	} {
		currentTime := time.Date(2026, 8, 30, 23, 59, 0, 0, time.UTC)
		ingestionDomain, err := NewKCandleIngestionDomain(
			currentTime, 5, declaredLookback)
		require.NoError(t, err)

		window := ingestionDomain.BackfillWindow("BTCUSDT", market.MarketCrypto, time.Time{})
		reach := currentTime.Sub(window.StartTime)
		effectiveLookback := max(declaredLookback, 24*time.Hour)

		assert.GreaterOrEqual(t, reach, effectiveLookback,
			"至少往回這麼久：宣告 %s", declaredLookback)
		assert.Less(t, reach, 2*effectiveLookback,
			"但絕不到兩倍：宣告 %s", declaredLookback)
	}
}

func TestKCandleIngestionDomain_ALookbackOfNoDistanceAtAllIsRefused(t *testing.T) {
	// Zero or negative lookbacks are refused, since aligning zero would fetch a whole day for every empty symbol.
	for _, declaredLookback := range []time.Duration{0, -time.Hour} {
		_, err := NewKCandleIngestionDomain(
			time.Date(2026, 8, 30, 14, 3, 0, 0, time.UTC), 5, declaredLookback)

		assert.ErrorIs(t, err, ErrKCandleIngestionValidation)
		assert.Contains(t, err.Error(), "回補上限必須大於零")
	}
}

func TestKCandleIngestionDomain_ACandleStillRunningHasNotClosed(t *testing.T) {
	reported := []MarketKCandleVo{
		{Symbol: "BTCUSDT", OpenTime: ingestionAt(9, 5, 0)},
		{Symbol: "BTCUSDT", OpenTime: ingestionAt(9, 6, 0)},
		{Symbol: "BTCUSDT", OpenTime: ingestionAt(9, 7, 0)},
	}

	closed := closedAmong(ingestionDomain(t, ingestionAt(9, 7, 20), 5), reported)

	assert.Equal(t, []time.Time{ingestionAt(9, 5, 0), ingestionAt(9, 6, 0)}, openTimesOf(closed))
}

func TestKCandleIngestionDomain_EveryFinishedCandleHasClosed(t *testing.T) {
	reported := []MarketKCandleVo{
		{Symbol: "BTCUSDT", OpenTime: ingestionAt(9, 5, 0)},
		{Symbol: "BTCUSDT", OpenTime: ingestionAt(9, 6, 0)},
	}

	closed := closedAmong(ingestionDomain(t, ingestionAt(9, 7, 20), 5), reported)

	assert.Equal(t, []time.Time{ingestionAt(9, 5, 0), ingestionAt(9, 6, 0)}, openTimesOf(closed))
}

func TestKCandleIngestionDomain_RejectsACandleCountOfZeroOrLess(t *testing.T) {
	_, err := NewKCandleIngestionDomain(ingestionAt(9, 7, 0), 0, backfillLookback)

	require.ErrorIs(t, err, ErrKCandleIngestionValidation)
	assert.Contains(t, err.Error(), "單輪取回根數必須大於零")
}

func TestKCandle_FetchWindowVoReportsWhetherItCoversAnything(t *testing.T) {
	testCases := []struct {
		name          string
		startTime     time.Time
		endTime       time.Time
		expectedEmpty bool
	}{
		{
			name:          "start after end covers nothing",
			startTime:     ingestionAt(9, 5, 0),
			endTime:       ingestionAt(9, 0, 0),
			expectedEmpty: true,
		},
		{
			name:          "start equal to end still covers one candle",
			startTime:     ingestionAt(9, 0, 0),
			endTime:       ingestionAt(9, 0, 0),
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

func TestMarketKCandleVo_CarriesEveryFigureIntoTheWriteShape(t *testing.T) {
	marketKCandle := MarketKCandleVo{
		Symbol:              "BTCUSDT",
		OpenTime:            ingestionAt(9, 0, 0).In(time.FixedZone("UTC+8", 8*60*60)),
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
	assert.Equal(t, ingestionAt(9, 0, 0), writeDto.OpenTime)
	assert.Equal(t, "100", writeDto.Open.String())
	assert.Equal(t, "120", writeDto.High.String())
	assert.Equal(t, "90", writeDto.Low.String())
	assert.Equal(t, "110", writeDto.Close.String())
	assert.Equal(t, "11", writeDto.Volume.String())
	assert.Equal(t, "1200", writeDto.QuoteVolume.Decimal.String())
	assert.Equal(t, "5", writeDto.TakerBuyBaseVolume.Decimal.String())
	assert.Equal(t, "600", writeDto.TakerBuyQuoteVolume.Decimal.String())
}

func closedAmong(ingestionDomain KCandleIngestionDomain, marketKCandles []MarketKCandleVo) []MarketKCandleVo {
	return slices.DeleteFunc(marketKCandles, func(marketKCandle MarketKCandleVo) bool {
		return !ingestionDomain.HasClosed(marketKCandle.OpenedAt())
	})
}

func openTimesOf(marketKCandles []MarketKCandleVo) []time.Time {
	openTimes := make([]time.Time, 0, len(marketKCandles))
	for _, marketKCandle := range marketKCandles {
		openTimes = append(openTimes, marketKCandle.OpenTime)
	}

	return openTimes
}

func TestKCandleIngestionDomain_TheOldestBucketOfACoarseIntervalStartsWhereABackfillDid(t *testing.T) {
	// The edge must come from a real backfill; taken from BucketStart it would pass even with the alignment removed.
	ingestionDomain, err := NewKCandleIngestionDomain(
		time.Date(2026, 9, 8, 14, 3, 0, 0, time.UTC), 5, 24*time.Hour)
	require.NoError(t, err)
	edge := ingestionDomain.
		BackfillWindow("BTCUSDT", market.MarketCrypto, time.Time{}).StartTime

	fourHourInterval, err := market.NewAggregationIntervalDomain("4h")
	require.NoError(t, err)

	buckets := NewKCandleSeriesDomain("BTCUSDT", fourHourInterval,
		[]KCandle{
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

var historyTaipei = time.FixedZone("Asia/Taipei", 8*60*60)

func historyMarketCatalog() market.MarketCatalogDomain {
	return market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{
		market.MarketCrypto: {},
		market.MarketTaiwanStock: {
			TradingSession: market.TradingSessionVo{
				Location:   historyTaipei,
				DailyStart: 9 * time.Hour,
				DailyEnd:   13*time.Hour + 30*time.Minute,
				Weekdays: []time.Weekday{
					time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday,
				},
			},
		},
	})
}

func historyIngestionDomainAt(t *testing.T, currentTime time.Time) KCandleIngestionDomain {
	t.Helper()

	ingestionDomain, err := NewKCandleIngestionDomain(currentTime, 5, 24*time.Hour)
	require.NoError(t, err)

	return ingestionDomain
}

func TestKCandleIngestionDomain_HistoryChunksAreOneDayEachOldestFirst(t *testing.T) {
	// Chunks are one day each, oldest first, so a run that dies midway leaves the gap at the recent end where the
	// ordinary backfill closes it.
	ingestionDomain := historyIngestionDomainAt(t, time.Date(2026, 9, 17, 10, 30, 30, 0, time.UTC))

	chunks := ingestionDomain.HistoryChunks(
		"BTCUSDT", market.MarketCrypto, 3*24*time.Hour)

	require.Len(t, chunks, 4)
	assert.Equal(t, time.Date(2026, 9, 14, 0, 0, 0, 0, time.UTC), chunks[0].StartTime)
	assert.Equal(t, time.Date(2026, 9, 15, 0, 0, 0, 0, time.UTC), chunks[1].StartTime)
	assert.Equal(t, time.Date(2026, 9, 16, 0, 0, 0, 0, time.UTC), chunks[2].StartTime)
	assert.Equal(t, time.Date(2026, 9, 17, 0, 0, 0, 0, time.UTC), chunks[3].StartTime)

	// Each ends on the last open time of its own day…
	assert.Equal(t, time.Date(2026, 9, 14, 23, 59, 0, 0, time.UTC), chunks[0].EndTime)
	// …except the last, which stops at the last minute that has actually closed.
	assert.Equal(t, time.Date(2026, 9, 17, 10, 29, 0, 0, time.UTC), chunks[3].EndTime)
}

func TestKCandleIngestionDomain_HistoryChunksCoverExactlyTheStretchAndNothingMore(t *testing.T) {
	// Chunks must abut with no gap (a minute never fetched) and no overlap (a request paid twice).
	ingestionDomain := historyIngestionDomainAt(t, time.Date(2026, 9, 17, 10, 30, 30, 0, time.UTC))

	chunks := ingestionDomain.HistoryChunks("BTCUSDT", market.MarketCrypto, 5*24*time.Hour)

	require.NotEmpty(t, chunks)
	for index := 1; index < len(chunks); index++ {
		assert.Equal(t, chunks[index-1].EndTime.Add(time.Minute), chunks[index].StartTime,
			"第 %d 段要正好接在前一段後面", index)
	}

	whole := ingestionDomain.HistoryWindow("BTCUSDT", market.MarketCrypto, 5*24*time.Hour)
	assert.Equal(t, whole.StartTime, chunks[0].StartTime)
	assert.Equal(t, whole.EndTime, chunks[len(chunks)-1].EndTime)
}

func TestKCandleIngestionDomain_HistoryChunksCarryTheSymbolAndMarketEachNeeds(t *testing.T) {
	ingestionDomain := historyIngestionDomainAt(t, time.Date(2026, 9, 17, 10, 30, 30, 0, time.UTC))

	chunks := ingestionDomain.HistoryChunks("2330", market.MarketTaiwanStock, 2*24*time.Hour)

	require.NotEmpty(t, chunks)
	for _, chunk := range chunks {
		assert.Equal(t, "2330", chunk.Symbol)
		assert.Equal(t, market.MarketTaiwanStock, chunk.Market)
	}
}

func TestTradingKCandleCountBetween_CountsBothEnds(t *testing.T) {
	// The count is inclusive so comparing it with storage can skip a day that is already complete.
	testCases := []struct {
		name          string
		market        market.MarketVo
		startTime     time.Time
		endTime       time.Time
		expectedCount int
	}{
		{
			// TradingBucketCountBetween deliberately answers 1439 here; this is the separate inclusive count.
			name: "a whole day of a market that never closes", market: market.MarketCrypto,
			startTime:     time.Date(2026, 9, 14, 0, 0, 0, 0, time.UTC),
			endTime:       time.Date(2026, 9, 14, 23, 59, 0, 0, time.UTC),
			expectedCount: 1440,
		},
		{
			name: "one minute", market: market.MarketCrypto,
			startTime:     time.Date(2026, 9, 14, 0, 0, 0, 0, time.UTC),
			endTime:       time.Date(2026, 9, 14, 0, 0, 0, 0, time.UTC),
			expectedCount: 1,
		},
		{
			// 09:00 to 13:29 inclusive is four and a half hours of open times.
			name: "a whole session of a market that closes", market: market.MarketTaiwanStock,
			startTime:     time.Date(2026, 9, 14, 0, 0, 0, 0, historyTaipei),
			endTime:       time.Date(2026, 9, 14, 23, 59, 0, 0, historyTaipei),
			expectedCount: 270,
		},
		{
			name: "a day that market is shut on", market: market.MarketTaiwanStock,
			startTime:     time.Date(2026, 9, 12, 0, 0, 0, 0, historyTaipei),
			endTime:       time.Date(2026, 9, 12, 23, 59, 0, 0, historyTaipei),
			expectedCount: 0,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			marketDomain := historyMarketCatalog().MarketOf(string(testCase.market))

			assert.Equal(t, testCase.expectedCount,
				marketDomain.TradingKCandleCountBetween(testCase.startTime, testCase.endTime))
		})
	}
}

const historyLookbackCeiling = 90

func TestKCandleHistoryLookbackDomain_IsAStretchOfWholeDays(t *testing.T) {
	testCases := []struct {
		name             string
		days             int
		expectedDuration time.Duration
	}{
		{name: "a single day", days: 1, expectedDuration: 24 * time.Hour},
		{name: "the month somebody usually asks for", days: 30, expectedDuration: 30 * 24 * time.Hour},
		{name: "right on the ceiling", days: historyLookbackCeiling,
			expectedDuration: historyLookbackCeiling * 24 * time.Hour},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			lookback, err := NewKCandleHistoryLookbackDomain(
				testCase.days, historyLookbackCeiling)

			require.NoError(t, err)
			assert.Equal(t, testCase.expectedDuration, lookback.Duration())
		})
	}
}

func TestKCandleHistoryLookbackDomain_RefusesAStretchThatIsNotOne(t *testing.T) {
	// Zero or negative days describe no stretch at all.
	testCases := []struct {
		name string
		days int
	}{
		{name: "no days at all", days: 0},
		{name: "backwards", days: -1},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := NewKCandleHistoryLookbackDomain(
				testCase.days, historyLookbackCeiling)

			require.ErrorIs(t, err, ErrKCandleHistoryLookback)
		})
	}
}

func TestKCandleHistoryLookbackDomain_RefusalNamesTheCeiling(t *testing.T) {
	// The refusal must say what may be asked for instead.
	_, err := NewKCandleHistoryLookbackDomain(
		historyLookbackCeiling+1, historyLookbackCeiling)

	require.ErrorIs(t, err, ErrKCandleHistoryLookback)
	assert.Contains(t, err.Error(), "90")
}

func skippedAt(minute int) SkippedKCandleDto {
	return SkippedKCandleDto{
		OpenTime: time.Date(2026, 9, 22, 9, minute, 0, 0, time.UTC),
		Reason:   "標記價格不得留白",
	}
}

func TestKCandleSymbolIngestionReportDomain_StartsWithAListRatherThanNothing(t *testing.T) {
	// Every exit path, including shut markets and unresponsive sources, answers with a list.
	reportDomain := NewKCandleSymbolIngestionReportDomain("BTCUSDT", market.MarketCrypto)

	report := reportDomain.ToDto()

	assert.Equal(t, "BTCUSDT", report.Symbol)
	assert.Equal(t, "crypto", report.Market)
	assert.NotNil(t, report.SkippedKCandles)
	assert.Empty(t, report.SkippedKCandles)
	assert.False(t, report.WasAsked)
	assert.Zero(t, report.StoredCount)
	assert.Zero(t, report.SkippedCount)
	assert.False(t, report.SkippedKCandlesTruncated)
	assert.Empty(t, report.FetchFailureReason)
}

func TestKCandleSymbolIngestionReportDomain_CollectsWhatOneFetchDid(t *testing.T) {
	reportDomain := NewKCandleSymbolIngestionReportDomain("BTCUSDT", market.MarketCrypto)

	reportDomain.NoteAsked()
	reportDomain.NoteStored(3)
	reportDomain.NoteStored(1)
	reportDomain.NoteSkipped(skippedAt(1), skippedAt(2))

	report := reportDomain.ToDto()
	assert.True(t, report.WasAsked)
	assert.Equal(t, 4, report.StoredCount)
	assert.Equal(t, 2, report.SkippedCount)
	require.Len(t, report.SkippedKCandles, 2)
	assert.Equal(t, skippedAt(1).OpenTime, report.SkippedKCandles[0].OpenTime)
	assert.False(t, report.SkippedKCandlesTruncated)
}

func TestKCandleSymbolIngestionReportDomain_StopsNamingSkippedCandlesButKeepsCounting(t *testing.T) {
	// The count bounds how bad it is so a source returning years of rubbish can't make the report unopenable.
	reportDomain := NewKCandleSymbolIngestionReportDomain("BTCUSDT", market.MarketCrypto)

	for minute := range 250 {
		reportDomain.NoteSkipped(skippedAt(minute))
	}

	report := reportDomain.ToDto()
	assert.Equal(t, 250, report.SkippedCount)
	assert.Len(t, report.SkippedKCandles, 200)
	assert.True(t, report.SkippedKCandlesTruncated)
}

func TestKCandleSymbolIngestionReportDomain_NamesExactlyTheLimitWithoutClaimingItWasTruncated(t *testing.T) {
	reportDomain := NewKCandleSymbolIngestionReportDomain("BTCUSDT", market.MarketCrypto)

	for minute := range 200 {
		reportDomain.NoteSkipped(skippedAt(minute))
	}

	report := reportDomain.ToDto()
	assert.Equal(t, 200, report.SkippedCount)
	assert.Len(t, report.SkippedKCandles, 200)
	assert.False(t, report.SkippedKCandlesTruncated)
}

func TestKCandleSymbolIngestionReportDomain_CarriesWhatTheSourceRefusedWith(t *testing.T) {
	reportDomain := NewKCandleSymbolIngestionReportDomain("2330", market.MarketTaiwanStock)

	reportDomain.NoteFetchFailure("market source unreachable")

	report := reportDomain.ToDto()
	assert.Equal(t, "taiwanStock", report.Market)
	assert.Equal(t, "market source unreachable", report.FetchFailureReason)
	assert.False(t, report.WasAsked)
}
