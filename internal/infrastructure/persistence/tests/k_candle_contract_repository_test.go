package persistence_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/persistence"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

func contractCandleAt(symbol string, openTime time.Time, closePrice string) contractkcandle.KCandleContract {
	return contractkcandle.KCandleContract{
		Symbol:              symbol,
		OpenTime:            openTime,
		Open:                decimal.RequireFromString("100"),
		High:                decimal.RequireFromString("120"),
		Low:                 decimal.RequireFromString("90"),
		Close:               decimal.RequireFromString(closePrice),
		Volume:              decimal.RequireFromString("11"),
		QuoteVolume:         decimal.RequireFromString("1200"),
		TakerBuyBaseVolume:  decimal.RequireFromString("5"),
		TakerBuyQuoteVolume: decimal.RequireFromString("600"),
		TradeCount:          42,
		MarkOpen:            decimal.RequireFromString("101"),
		MarkHigh:            decimal.RequireFromString("121"),
		MarkLow:             decimal.RequireFromString("91"),
		MarkClose:           decimal.RequireFromString("111"),
		IndexOpen:           aStoredFigure("102"),
		IndexHigh:           aStoredFigure("122"),
		IndexLow:            aStoredFigure("92"),
		IndexClose:          aStoredFigure("112"),
		PremiumIndexOpen:    aStoredFigure("-0.0001"),
		PremiumIndexHigh:    aStoredFigure("0.0002"),
		PremiumIndexLow:     aStoredFigure("-0.0003"),
		PremiumIndexClose:   aStoredFigure("0.0001"),
	}
}

func aStoredFigure(value string) decimal.NullDecimal {
	return decimal.NewNullDecimal(decimal.RequireFromString(value))
}

// candleStoredBeforeTheLaterLines is a contract K candle stored before index price and premium index existed.
func candleStoredBeforeTheLaterLines(symbol string, openTime time.Time, closePrice string) contractkcandle.KCandleContract {
	return withoutPremiumIndex(withoutIndexPrice(contractCandleAt(symbol, openTime, closePrice)))
}

func TestKCandleContractRepositoryKeepsContractAndSpotCandlesApart(t *testing.T) {
	database := newTestDatabase(t)
	spotRepository := persistence.NewKCandleRepository(database)
	contractRepository := persistence.NewKCandleContractRepository(database)
	_, spotError := spotRepository.Save(t.Context(), kCandleAt("BTCUSDT", at(9, 0), "100"))
	require.NoError(t, spotError)

	_, contractError := contractRepository.Save(
		t.Context(), contractCandleAt("BTCUSDT", at(9, 0), "101"))

	require.NoError(t, contractError)
	storedSpot, readSpotError := spotRepository.FindOne(t.Context(), "BTCUSDT", at(9, 0))
	require.NoError(t, readSpotError)
	assert.True(t, decimal.RequireFromString("100").Equal(storedSpot.Close))
	storedContract, readContractError := contractRepository.FindOne(t.Context(), "BTCUSDT", at(9, 0))
	require.NoError(t, readContractError)
	assert.True(t, decimal.RequireFromString("101").Equal(storedContract.Close))
	assert.True(t, decimal.RequireFromString("111").Equal(storedContract.MarkClose))
	assert.Equal(t, int64(42), storedContract.TradeCount)
}

func TestKCandleContractRepositoryReadsARangeOfContractCandlesOnly(t *testing.T) {
	database := newTestDatabase(t)
	spotRepository := persistence.NewKCandleRepository(database)
	contractRepository := persistence.NewKCandleContractRepository(database)
	for _, openTime := range []time.Time{at(9, 0), at(9, 1)} {
		_, spotError := spotRepository.Save(t.Context(), kCandleAt("BTCUSDT", openTime, "100"))
		require.NoError(t, spotError)
	}
	_, contractError := contractRepository.Save(
		t.Context(), contractCandleAt("BTCUSDT", at(9, 0), "101"))
	require.NoError(t, contractError)
	query, queryError := kcandle.NewKCandleQueryDomain(kcandle.KCandleQueryDto{
		Symbol: "BTCUSDT", StartTime: at(9, 0), EndTime: at(9, 1)})
	require.NoError(t, queryError)

	storedCandles, readError := contractRepository.FindInRange(t.Context(), query, 1000)

	require.NoError(t, readError)
	require.Len(t, storedCandles, 1)
	assert.True(t, decimal.RequireFromString("101").Equal(storedCandles[0].Close))
}

func TestKCandleContractRepositoryDeleteLeavesTheSpotCandleAlone(t *testing.T) {
	database := newTestDatabase(t)
	spotRepository := persistence.NewKCandleRepository(database)
	contractRepository := persistence.NewKCandleContractRepository(database)
	_, spotError := spotRepository.Save(t.Context(), kCandleAt("BTCUSDT", at(9, 0), "100"))
	require.NoError(t, spotError)
	_, contractError := contractRepository.Save(
		t.Context(), contractCandleAt("BTCUSDT", at(9, 0), "101"))
	require.NoError(t, contractError)

	deleteError := contractRepository.Delete(t.Context(), "BTCUSDT", at(9, 0))

	require.NoError(t, deleteError)
	_, readContractError := contractRepository.FindOne(t.Context(), "BTCUSDT", at(9, 0))
	assert.ErrorIs(t, readContractError, contractkcandle.ErrKCandleContractNotFound)
	storedSpot, readSpotError := spotRepository.FindOne(t.Context(), "BTCUSDT", at(9, 0))
	require.NoError(t, readSpotError)
	assert.True(t, decimal.RequireFromString("100").Equal(storedSpot.Close))
}

func TestKCandleContractRepositoryOverwritesTheSameSymbolAndOpenTime(t *testing.T) {
	database := newTestDatabase(t)
	contractRepository := persistence.NewKCandleContractRepository(database)
	_, firstError := contractRepository.Save(
		t.Context(), contractCandleAt("BTCUSDT", at(9, 0), "100"))
	require.NoError(t, firstError)

	_, secondError := contractRepository.Save(
		t.Context(), contractCandleAt("BTCUSDT", at(9, 0), "120"))

	require.NoError(t, secondError)
	heldCount, countError := contractRepository.CountInRange(
		t.Context(), "BTCUSDT", at(9, 0), at(9, 0))
	require.NoError(t, countError)
	assert.Equal(t, 1, heldCount)
	stored, readError := contractRepository.FindOne(t.Context(), "BTCUSDT", at(9, 0))
	require.NoError(t, readError)
	assert.True(t, decimal.RequireFromString("120").Equal(stored.Close))
}

func TestKCandleContractRepositoryTreatsLookAlikeSymbolsAsUnrelated(t *testing.T) {
	database := newTestDatabase(t)
	contractRepository := persistence.NewKCandleContractRepository(database)
	_, shortNameError := contractRepository.Save(
		t.Context(), contractCandleAt("SHIBUSDT", at(9, 0), "0.00001"))
	require.NoError(t, shortNameError)
	_, longNameError := contractRepository.Save(
		t.Context(), contractCandleAt("1000SHIBUSDT", at(9, 0), "0.01"))
	require.NoError(t, longNameError)

	storedSymbols, readError := contractRepository.FindDistinctSymbols(t.Context())

	require.NoError(t, readError)
	assert.Equal(t, []string{"1000SHIBUSDT", "SHIBUSDT"}, storedSymbols)
	shortNameCandle, shortReadError := contractRepository.FindOne(t.Context(), "SHIBUSDT", at(9, 0))
	require.NoError(t, shortReadError)
	assert.True(t, decimal.RequireFromString("0.00001").Equal(shortNameCandle.Close))
}

func TestKCandleContractRepositorySaveAllIfAbsentLeavesHeldCandlesUntouched(t *testing.T) {
	database := newTestDatabase(t)
	contractRepository := persistence.NewKCandleContractRepository(database)
	_, heldError := contractRepository.Save(
		t.Context(), contractCandleAt("BTCUSDT", at(9, 0), "100"))
	require.NoError(t, heldError)

	storedCount, saveError := contractRepository.SaveAllIfAbsent(t.Context(), []contractkcandle.KCandleContract{
		contractCandleAt("BTCUSDT", at(9, 0), "999"),
		contractCandleAt("BTCUSDT", at(9, 1), "101"),
	})

	require.NoError(t, saveError)
	assert.Equal(t, 1, storedCount)
	held, readError := contractRepository.FindOne(t.Context(), "BTCUSDT", at(9, 0))
	require.NoError(t, readError)
	assert.True(t, decimal.RequireFromString("100").Equal(held.Close))
}

func TestKCandleContractRepositorySaveAllIfAbsentAcceptsAnEmptyBatch(t *testing.T) {
	database := newTestDatabase(t)
	contractRepository := persistence.NewKCandleContractRepository(database)

	storedCount, saveError := contractRepository.SaveAllIfAbsent(
		t.Context(), []contractkcandle.KCandleContract{})

	require.NoError(t, saveError)
	assert.Equal(t, 0, storedCount)
}

func TestKCandleContractRepositoryReadsARangeEarliestFirst(t *testing.T) {
	database := newTestDatabase(t)
	contractRepository := persistence.NewKCandleContractRepository(database)
	_, saveError := contractRepository.SaveAllIfAbsent(t.Context(), []contractkcandle.KCandleContract{
		contractCandleAt("BTCUSDT", at(9, 2), "102"),
		contractCandleAt("BTCUSDT", at(9, 0), "100"),
		contractCandleAt("BTCUSDT", at(9, 1), "101"),
	})
	require.NoError(t, saveError)
	query, queryError := kcandle.NewKCandleQueryDomain(kcandle.KCandleQueryDto{
		Symbol: "BTCUSDT", StartTime: at(9, 0), EndTime: at(9, 2)})
	require.NoError(t, queryError)

	storedCandles, readError := contractRepository.FindInRange(t.Context(), query, 1000)

	require.NoError(t, readError)
	require.Len(t, storedCandles, 3)
	assert.Equal(t, at(9, 0), storedCandles[0].OpenTime.UTC())
	assert.Equal(t, at(9, 2), storedCandles[2].OpenTime.UTC())
}

func TestKCandleContractRepositoryReadsTheLatestCandlesNewestFirst(t *testing.T) {
	database := newTestDatabase(t)
	contractRepository := persistence.NewKCandleContractRepository(database)
	_, saveError := contractRepository.SaveAllIfAbsent(t.Context(), []contractkcandle.KCandleContract{
		contractCandleAt("BTCUSDT", at(9, 0), "100"),
		contractCandleAt("BTCUSDT", at(9, 1), "101"),
	})
	require.NoError(t, saveError)

	latestCandles, readError := contractRepository.FindLatest(t.Context(), "BTCUSDT", 1)

	require.NoError(t, readError)
	require.Len(t, latestCandles, 1)
	assert.Equal(t, at(9, 1), latestCandles[0].OpenTime.UTC())
}

func TestKCandleContractRepositoryUpdatesTheFiguresOfAHeldCandle(t *testing.T) {
	database := newTestDatabase(t)
	contractRepository := persistence.NewKCandleContractRepository(database)
	_, saveError := contractRepository.Save(t.Context(), contractCandleAt("BTCUSDT", at(9, 0), "100"))
	require.NoError(t, saveError)
	amendedCandle := contractCandleAt("BTCUSDT", at(9, 0), "120")
	amendedCandle.MarkClose = decimal.RequireFromString("121")
	amendedCandle.TradeCount = 7

	_, updateError := contractRepository.Update(t.Context(), amendedCandle)

	require.NoError(t, updateError)
	stored, readError := contractRepository.FindOne(t.Context(), "BTCUSDT", at(9, 0))
	require.NoError(t, readError)
	assert.True(t, decimal.RequireFromString("120").Equal(stored.Close))
	assert.True(t, decimal.RequireFromString("121").Equal(stored.MarkClose))
	assert.Equal(t, int64(7), stored.TradeCount)
}

func TestKCandleContractRepositoryReportsNotFound(t *testing.T) {
	database := newTestDatabase(t)
	contractRepository := persistence.NewKCandleContractRepository(database)

	_, readError := contractRepository.FindOne(t.Context(), "BTCUSDT", at(9, 0))
	_, updateError := contractRepository.Update(t.Context(), contractCandleAt("BTCUSDT", at(9, 0), "100"))
	deleteError := contractRepository.Delete(t.Context(), "BTCUSDT", at(9, 0))

	assert.ErrorIs(t, readError, contractkcandle.ErrKCandleContractNotFound)
	assert.ErrorIs(t, updateError, contractkcandle.ErrKCandleContractNotFound)
	assert.ErrorIs(t, deleteError, contractkcandle.ErrKCandleContractNotFound)
}

func TestKCandleContractRepositorySaysSoWhenStorageIsUnreachable(t *testing.T) {
	database := closedDatabase(t)
	contractRepository := persistence.NewKCandleContractRepository(database)
	query, queryError := kcandle.NewKCandleQueryDomain(kcandle.KCandleQueryDto{
		Symbol: "BTCUSDT", StartTime: at(9, 0), EndTime: at(9, 2)})
	require.NoError(t, queryError)

	_, saveError := contractRepository.Save(t.Context(), contractCandleAt("BTCUSDT", at(9, 0), "100"))
	_, batchError := contractRepository.SaveAllIfAbsent(
		t.Context(), []contractkcandle.KCandleContract{contractCandleAt("BTCUSDT", at(9, 0), "100")})
	_, countError := contractRepository.CountInRange(t.Context(), "BTCUSDT", at(9, 0), at(9, 2))
	_, updateError := contractRepository.Update(t.Context(), contractCandleAt("BTCUSDT", at(9, 0), "100"))
	_, findOneError := contractRepository.FindOne(t.Context(), "BTCUSDT", at(9, 0))
	_, rangeError := contractRepository.FindInRange(t.Context(), query, 1000)
	_, symbolsError := contractRepository.FindDistinctSymbols(t.Context())
	_, latestError := contractRepository.FindLatest(t.Context(), "BTCUSDT", 1)
	deleteError := contractRepository.Delete(t.Context(), "BTCUSDT", at(9, 0))

	for _, storageError := range []error{
		saveError, batchError, countError, updateError, findOneError,
		rangeError, symbolsError, latestError, deleteError,
	} {
		assert.Error(t, storageError)
	}
}

func withoutIndexPrice(candle contractkcandle.KCandleContract) contractkcandle.KCandleContract {
	candle.IndexOpen, candle.IndexHigh = decimal.NullDecimal{}, decimal.NullDecimal{}
	candle.IndexLow, candle.IndexClose = decimal.NullDecimal{}, decimal.NullDecimal{}

	return candle
}

func withoutPremiumIndex(candle contractkcandle.KCandleContract) contractkcandle.KCandleContract {
	candle.PremiumIndexOpen, candle.PremiumIndexHigh = decimal.NullDecimal{}, decimal.NullDecimal{}
	candle.PremiumIndexLow, candle.PremiumIndexClose = decimal.NullDecimal{}, decimal.NullDecimal{}

	return candle
}

func TestKCandleContractRepositoryCountsOnlyCandlesCarryingBothLaterLines(t *testing.T) {
	database := newTestDatabase(t)
	contractRepository := persistence.NewKCandleContractRepository(database)
	for _, candle := range []contractkcandle.KCandleContract{
		contractCandleAt("BTCUSDT", at(9, 0), "100"),
		candleStoredBeforeTheLaterLines("BTCUSDT", at(9, 1), "100"),
		contractCandleAt("BTCUSDT", at(9, 2), "100"),
		withoutIndexPrice(contractCandleAt("BTCUSDT", at(9, 3), "100")),
		withoutPremiumIndex(contractCandleAt("BTCUSDT", at(9, 4), "100")),
	} {
		_, saveError := contractRepository.Save(t.Context(), candle)
		require.NoError(t, saveError)
	}

	heldCount, countError := contractRepository.CountInRange(
		t.Context(), "BTCUSDT", at(9, 0), at(9, 4))

	require.NoError(t, countError)
	assert.Equal(t, 2, heldCount)
}

func TestKCandleContractRepositorySaveAllIfAbsentFillsInOnlyTheLinesAnOldCandleLacks(t *testing.T) {
	testCases := []struct {
		name       string
		heldCandle contractkcandle.KCandleContract
	}{
		{name: "兩組都缺", heldCandle: candleStoredBeforeTheLaterLines("BTCUSDT", at(9, 0), "100")},
		{name: "只缺指數價格", heldCandle: withoutIndexPrice(contractCandleAt("BTCUSDT", at(9, 0), "100"))},
		{name: "只缺溢價指數", heldCandle: withoutPremiumIndex(contractCandleAt("BTCUSDT", at(9, 0), "100"))},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			database := newTestDatabase(t)
			contractRepository := persistence.NewKCandleContractRepository(database)
			_, heldError := contractRepository.Save(t.Context(), testCase.heldCandle)
			require.NoError(t, heldError)
			refetched := contractCandleAt("BTCUSDT", at(9, 0), "999")
			refetched.MarkClose = decimal.RequireFromString("888")
			refetched.TradeCount = 1

			storedCount, saveError := contractRepository.SaveAllIfAbsent(
				t.Context(), []contractkcandle.KCandleContract{refetched})

			require.NoError(t, saveError)
			assert.Equal(t, 1, storedCount)
			held, readError := contractRepository.FindOne(t.Context(), "BTCUSDT", at(9, 0))
			require.NoError(t, readError)
			assert.True(t, decimal.RequireFromString("100").Equal(held.Close))
			assert.True(t, decimal.RequireFromString("111").Equal(held.MarkClose))
			assert.Equal(t, int64(42), held.TradeCount)
			require.True(t, held.IndexClose.Valid)
			assert.True(t, decimal.RequireFromString("102").Equal(held.IndexOpen.Decimal))
			assert.True(t, decimal.RequireFromString("122").Equal(held.IndexHigh.Decimal))
			assert.True(t, decimal.RequireFromString("92").Equal(held.IndexLow.Decimal))
			assert.True(t, decimal.RequireFromString("112").Equal(held.IndexClose.Decimal))
			require.True(t, held.PremiumIndexClose.Valid)
			assert.True(t, decimal.RequireFromString("-0.0001").Equal(held.PremiumIndexOpen.Decimal))
			assert.True(t, decimal.RequireFromString("0.0002").Equal(held.PremiumIndexHigh.Decimal))
			assert.True(t, decimal.RequireFromString("-0.0003").Equal(held.PremiumIndexLow.Decimal))
			assert.True(t, decimal.RequireFromString("0.0001").Equal(held.PremiumIndexClose.Decimal))
		})
	}
}

func TestKCandleContractRepositorySaveAllIfAbsentLeavesACompleteCandleExactlyAsItWas(t *testing.T) {
	database := newTestDatabase(t)
	contractRepository := persistence.NewKCandleContractRepository(database)
	_, heldError := contractRepository.Save(t.Context(), contractCandleAt("BTCUSDT", at(9, 0), "100"))
	require.NoError(t, heldError)
	refetched := contractCandleAt("BTCUSDT", at(9, 0), "999")
	refetched.IndexClose = aStoredFigure("5")
	refetched.PremiumIndexClose = aStoredFigure("0.5")

	storedCount, saveError := contractRepository.SaveAllIfAbsent(
		t.Context(), []contractkcandle.KCandleContract{refetched})

	require.NoError(t, saveError)
	assert.Equal(t, 0, storedCount)
	held, readError := contractRepository.FindOne(t.Context(), "BTCUSDT", at(9, 0))
	require.NoError(t, readError)
	assert.True(t, decimal.RequireFromString("100").Equal(held.Close))
	assert.True(t, decimal.RequireFromString("112").Equal(held.IndexClose.Decimal))
	assert.True(t, decimal.RequireFromString("0.0001").Equal(held.PremiumIndexClose.Decimal))
}

func TestKCandleContractRepositoryHandsAnOldCandleOutWithoutTheLaterLines(t *testing.T) {
	database := newTestDatabase(t)
	contractRepository := persistence.NewKCandleContractRepository(database)
	_, heldError := contractRepository.Save(
		t.Context(), candleStoredBeforeTheLaterLines("BTCUSDT", at(9, 0), "100"))
	require.NoError(t, heldError)
	query, queryError := kcandle.NewKCandleQueryDomain(kcandle.KCandleQueryDto{
		Symbol: "BTCUSDT", StartTime: at(9, 0), EndTime: at(9, 0),
	})
	require.NoError(t, queryError)

	heldCandles, readError := contractRepository.FindInRange(t.Context(), query, 10)

	require.NoError(t, readError)
	require.Len(t, heldCandles, 1)
	handedOut := heldCandles[0].ToDto()
	assert.True(t, decimal.RequireFromString("111").Equal(handedOut.MarkClose))
	assert.False(t, handedOut.IndexOpen.Valid)
	assert.False(t, handedOut.IndexClose.Valid)
	assert.False(t, handedOut.PremiumIndexOpen.Valid)
	assert.False(t, handedOut.PremiumIndexClose.Valid)
	serialized, marshalError := json.Marshal(handedOut)
	require.NoError(t, marshalError)
	assert.Contains(t, string(serialized), `"indexClose":null`)
	assert.Contains(t, string(serialized), `"premiumIndexClose":null`)
}

func TestKCandleContractRepositoryReplacesAnOldCandleInsideTheRecentMinutesWithTheCompleteOne(t *testing.T) {
	// Re-fetching recent minutes replaces an old candle with the complete one.
	database := newTestDatabase(t)
	contractRepository := persistence.NewKCandleContractRepository(database)
	_, heldError := contractRepository.Save(
		t.Context(), candleStoredBeforeTheLaterLines("BTCUSDT", at(9, 0), "100"))
	require.NoError(t, heldError)

	_, saveError := contractRepository.Save(t.Context(), contractCandleAt("BTCUSDT", at(9, 0), "105"))

	require.NoError(t, saveError)
	held, readError := contractRepository.FindOne(t.Context(), "BTCUSDT", at(9, 0))
	require.NoError(t, readError)
	assert.True(t, decimal.RequireFromString("105").Equal(held.Close))
	require.True(t, held.IndexClose.Valid)
	assert.True(t, decimal.RequireFromString("112").Equal(held.IndexClose.Decimal))
	require.True(t, held.PremiumIndexClose.Valid)
	assert.True(t, decimal.RequireFromString("0.0001").Equal(held.PremiumIndexClose.Decimal))
}

func TestKCandleContractRepositoryFindsTheLatestFewBeforeACutOff(t *testing.T) {
	database := newTestDatabase(t)
	contractRepository := persistence.NewKCandleContractRepository(database)
	for _, openTime := range []time.Time{at(9, 5), at(9, 15), at(9, 0), at(9, 10)} {
		_, saveError := contractRepository.Save(t.Context(), contractCandleAt("BTCUSDT", openTime, "100"))
		require.NoError(t, saveError)
	}
	_, saveError := contractRepository.Save(t.Context(), contractCandleAt("ETHUSDT", at(9, 5), "200"))
	require.NoError(t, saveError)

	testCases := []struct {
		name              string
		symbol            string
		cutoffTime        time.Time
		limit             int
		expectedOpenTimes []time.Time
	}{
		{name: "the newest few from before the cut-off, newest first", symbol: "BTCUSDT",
			cutoffTime: at(9, 15), limit: 2, expectedOpenTimes: []time.Time{at(9, 10), at(9, 5)}},
		{name: "a candle opening exactly at the cut-off is left out", symbol: "BTCUSDT",
			cutoffTime: at(9, 10), limit: 10, expectedOpenTimes: []time.Time{at(9, 5), at(9, 0)}},
		{name: "another symbol's candles are never read", symbol: "ETHUSDT",
			cutoffTime: at(10, 0), limit: 10, expectedOpenTimes: []time.Time{at(9, 5)}},
		{name: "nothing before the cut-off is an empty answer", symbol: "BTCUSDT",
			cutoffTime: at(9, 0), limit: 10, expectedOpenTimes: []time.Time{}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			storedCandles, findError := contractRepository.FindLatestBefore(
				t.Context(), testCase.symbol, testCase.cutoffTime, testCase.limit)

			require.NoError(t, findError)
			require.Len(t, storedCandles, len(testCase.expectedOpenTimes))
			for index, expectedOpenTime := range testCase.expectedOpenTimes {
				assert.Equal(t, expectedOpenTime.UTC(), storedCandles[index].OpenTime.UTC())
			}
		})
	}
}

func TestKCandleContractRepositoryFindLatestBeforeReportsAStorageFailure(t *testing.T) {
	contractRepository := persistence.NewKCandleContractRepository(closedDatabase(t))

	_, findError := contractRepository.FindLatestBefore(t.Context(), "BTCUSDT", at(10, 0), 10)

	assert.Error(t, findError)
}

func TestKCandleContractRepositoryFindsTheLatestCandleOfSeveralSymbolsAtOnce(t *testing.T) {
	firstOpenTime := time.Date(2026, 9, 25, 14, 0, 0, 0, time.UTC)
	testCases := []struct {
		name            string
		requested       []string
		expectedSymbols []string
		expectedCloses  []string
	}{
		{
			name:            "each symbol answers with its newest candle",
			requested:       []string{"ETHUSDT", "BTCUSDT"},
			expectedSymbols: []string{"BTCUSDT", "ETHUSDT"},
			expectedCloses:  []string{"102", "202"},
		},
		{
			name:            "a symbol without candles is absent",
			requested:       []string{"BTCUSDT", "SOLUSDT"},
			expectedSymbols: []string{"BTCUSDT"},
			expectedCloses:  []string{"102"},
		},
		{
			name:            "a symbol asked twice answers once",
			requested:       []string{"BTCUSDT", "BTCUSDT"},
			expectedSymbols: []string{"BTCUSDT"},
			expectedCloses:  []string{"102"},
		},
		{
			name:            "asking for nothing answers nothing",
			requested:       []string{},
			expectedSymbols: []string{},
			expectedCloses:  []string{},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			database := newTestDatabase(t)
			repository := persistence.NewKCandleContractRepository(database)
			for minute, closePrice := range []string{"100", "101", "102"} {
				_, saveError := repository.Save(t.Context(),
					contractCandleAt("BTCUSDT", firstOpenTime.Add(time.Duration(minute)*time.Minute), closePrice))
				require.NoError(t, saveError)
			}
			for minute, closePrice := range []string{"200", "201", "202"} {
				_, saveError := repository.Save(t.Context(),
					contractCandleAt("ETHUSDT", firstOpenTime.Add(time.Duration(minute)*time.Minute), closePrice))
				require.NoError(t, saveError)
			}

			latest, findError := repository.FindLatestBySymbols(t.Context(), testCase.requested)

			require.NoError(t, findError)
			symbols := []string{}
			closes := []string{}
			for _, candle := range latest {
				symbols = append(symbols, candle.Symbol)
				closes = append(closes, candle.Close.String())
			}
			assert.Equal(t, testCase.expectedSymbols, symbols)
			assert.Equal(t, testCase.expectedCloses, closes)
		})
	}
}

func TestKCandleContractRepositoryFindLatestBySymbolsReportsAStorageFailure(t *testing.T) {
	repository := persistence.NewKCandleContractRepository(closedDatabase(t))

	_, findError := repository.FindLatestBySymbols(t.Context(), []string{"BTCUSDT"})

	require.Error(t, findError)
}
