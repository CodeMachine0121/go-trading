package persistence_test

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/CodeMachine0121/go-trading/internal/assistant"
	"github.com/CodeMachine0121/go-trading/internal/connectorauthorization"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/persistence"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/livefollow"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/symbolscreening"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
	"github.com/CodeMachine0121/go-trading/internal/user"
)

// testDatabaseNameSuffix is required on the test database name because these tests wipe tables.
const testDatabaseNameSuffix = "_test"

// testDataSourceName reads TEST_POSTGRES_DSN, skipping when it is unset and refusing any database not named as a test one.
func testDataSourceName(t testing.TB) string {
	dataSourceName := os.Getenv("TEST_POSTGRES_DSN")
	if dataSourceName == "" {
		t.Skip("TEST_POSTGRES_DSN is not set; skipping storage tests")
	}

	require.True(t, strings.HasSuffix(databaseNameIn(dataSourceName), testDatabaseNameSuffix),
		"TEST_POSTGRES_DSN 指向的資料庫必須以 %s 結尾——這些測試每次都會清空 KCandles，"+
			"指到應用程式在用的那一個會毀掉真實資料", testDatabaseNameSuffix)

	return dataSourceName
}

// newTestDatabase connects via TEST_POSTGRES_DSN and empties the tables, skipping when the variable is unset.
func newTestDatabase(t testing.TB) *gorm.DB {
	dataSourceName := testDataSourceName(t)

	database, err := persistence.NewDatabase(dataSourceName)
	require.NoError(t, err)
	// The service's slow-query warnings are noise here: seeding thousands of rows under
	// the race detector is slow on purpose, and every failure is asserted anyway.
	database.Logger = logger.Discard

	// Close each pool to avoid exhausting server connections; closing an already-closed pool is harmless.
	t.Cleanup(func() {
		connection, connectionError := database.DB()
		if connectionError != nil {
			return
		}

		_ = connection.Close()
	})
	// Migrating costs most of a second; doing it for each of several hundred tests was
	// most of the storage suite's run time. So it only runs when the schema is not the
	// one the last migration left behind — which also covers every test that reshapes
	// the schema on purpose (drops a column, renames a table, recreates an index) and
	// relies on the next test getting a migrated database back.
	if schemaFingerprintOf(t, database) != migratedSchemaFingerprint {
		_, err = persistence.NewSchemaMigrator(database).Migrate()
		require.NoError(t, err)
		migratedSchemaFingerprint = schemaFingerprintOf(t, database)
	}
	clearedDatabase := database.Session(&gorm.Session{AllowGlobalUpdate: true})
	require.NoError(t, clearedDatabase.WithContext(t.Context()).Delete(&kcandle.KCandle{}).Error)
	require.NoError(t, clearedDatabase.WithContext(t.Context()).Delete(&tradingsymbol.TradingSymbol{}).Error)
	require.NoError(t, clearedDatabase.WithContext(t.Context()).Delete(&strategyscript.StrategyScript{}).Error)
	// Deleting conversations cascades to their turns and lookups.
	require.NoError(t, clearedDatabase.WithContext(t.Context()).Delete(&assistant.Conversation{}).Error)
	// 刪掉使用者會連帶刪除其登入階段。
	require.NoError(t, clearedDatabase.WithContext(t.Context()).Delete(&user.User{}).Error)
	// Deleting connectors cascades to their authorization requests and codes.
	require.NoError(t, clearedDatabase.WithContext(t.Context()).Delete(&connectorauthorization.ConnectorClient{}).Error)
	require.NoError(t, clearedDatabase.WithContext(t.Context()).
		Delete(&kcandle.KCandleHistorySyncRun{}).Error)
	require.NoError(t, clearedDatabase.WithContext(t.Context()).
		Delete(&contractkcandle.KCandleContract{}).Error)
	require.NoError(t, clearedDatabase.WithContext(t.Context()).Delete(&symbolscreening.SymbolScreeningKCandle{}).Error)
	require.NoError(t, clearedDatabase.WithContext(t.Context()).
		Delete(&symbolscreening.SymbolScreeningFundingRateSettlement{}).Error)
	require.NoError(t, clearedDatabase.WithContext(t.Context()).
		Delete(&tradingsymbol.ContractTradingSymbol{}).Error)
	require.NoError(t, clearedDatabase.WithContext(t.Context()).
		Delete(&contractkcandle.KCandleContractHistorySyncRun{}).Error)
	require.NoError(t, clearedDatabase.WithContext(t.Context()).
		Delete(&contractmarketdata.ContractFundingRateSettlement{}).Error)
	require.NoError(t, clearedDatabase.WithContext(t.Context()).
		Delete(&contractmarketdata.ContractPositionStatistic{}).Error)
	require.NoError(t, clearedDatabase.WithContext(t.Context()).
		Delete(&contractmarketdata.ContractMaintenanceMarginTier{}).Error)
	require.NoError(t, clearedDatabase.WithContext(t.Context()).
		Delete(&entities.JobLeadershipLease{}).Error)
	require.NoError(t, clearedDatabase.WithContext(t.Context()).
		Delete(&pendingmessage.PendingMessage{}).Error)
	require.NoError(t, clearedDatabase.WithContext(t.Context()).
		Delete(&entities.ReplicaHeartbeat{}).Error)
	require.NoError(t, clearedDatabase.WithContext(t.Context()).
		Delete(&livefollow.LiveKCandleSnapshot{}).Error)
	for _, summaryTable := range []any{
		&kcandle.KCandleSummaryDay{}, &kcandle.KCandleSummary{},
		&contractkcandle.KCandleContractSummaryDay{}, &contractkcandle.KCandleContractSummary{},
	} {
		require.NoError(t, clearedDatabase.WithContext(t.Context()).Delete(summaryTable).Error)
	}

	return database
}

// migratedSchemaFingerprint is the schema the last migration in this test process left
// behind; empty until the first one. The storage tests never run in parallel, so a
// plain variable is enough.
var migratedSchemaFingerprint string

// schemaFingerprintStatement hashes every column (type, nullability, identity, generation,
// collation, default), index (definition and validity) and constraint in the schema.
// It is hand-written because GORM has no API that describes a whole schema at once; it
// only reads the catalog, and it is what lets a test skip a migration safely.
const schemaFingerprintStatement = `SELECT md5(
	coalesce((SELECT string_agg(
		class.relname || '.' || attribute.attname || ':' ||
		format_type(attribute.atttypid, attribute.atttypmod) || ':' || attribute.attnotnull || ':' ||
		attribute.attidentity::text || ':' || attribute.attgenerated::text || ':' || attribute.attcollation::text || ':' ||
		coalesce(pg_get_expr(columnDefault.adbin, columnDefault.adrelid), ''),
		',' ORDER BY class.relname, attribute.attname)
	FROM pg_attribute attribute
	JOIN pg_class class ON class.oid = attribute.attrelid
	JOIN pg_namespace namespace ON namespace.oid = class.relnamespace
	LEFT JOIN pg_attrdef columnDefault
		ON columnDefault.adrelid = attribute.attrelid AND columnDefault.adnum = attribute.attnum
	WHERE namespace.nspname = current_schema() AND class.relkind = 'r'
		AND attribute.attnum > 0 AND NOT attribute.attisdropped), '') ||
	coalesce((SELECT string_agg(pg_get_indexdef(index.indexrelid) || ':' || index.indisvalid,
		',' ORDER BY pg_get_indexdef(index.indexrelid))
	FROM pg_index index
	JOIN pg_class class ON class.oid = index.indrelid
	JOIN pg_namespace namespace ON namespace.oid = class.relnamespace
	WHERE namespace.nspname = current_schema()), '') ||
	coalesce((SELECT string_agg(
		conrelid::regclass::text || '.' || conname || ':' || pg_get_constraintdef(oid),
		',' ORDER BY conrelid::regclass::text, conname)
	FROM pg_constraint WHERE connamespace = current_schema()::regnamespace), ''))`

// schemaFingerprintOf changes whenever any column, index or constraint does.
func schemaFingerprintOf(t testing.TB, database *gorm.DB) string {
	fingerprint := ""
	require.NoError(t, database.WithContext(t.Context()).Raw(schemaFingerprintStatement).Scan(&fingerprint).Error)

	return fingerprint
}

// databaseNameIn returns an empty name when the DSN has no dbname, which fails the guard.
func databaseNameIn(dataSourceName string) string {
	for _, setting := range strings.Fields(dataSourceName) {
		name, found := strings.CutPrefix(setting, "dbname=")
		if found {
			return name
		}
	}

	return ""
}

// closedDatabase returns an already-closed connection to force storage failures.
func closedDatabase(t *testing.T) *gorm.DB {
	database := newTestDatabase(t)
	connection, connectionError := database.DB()
	require.NoError(t, connectionError)
	require.NoError(t, connection.Close())

	return database
}

func at(hour int, minute int) time.Time {
	return time.Date(2026, 8, 29, hour, minute, 0, 0, time.UTC)
}

func kCandleAt(symbol string, openTime time.Time, closePrice string) kcandle.KCandle {
	return kcandle.KCandle{
		Symbol:              symbol,
		OpenTime:            openTime,
		Open:                decimal.RequireFromString("100"),
		High:                decimal.RequireFromString("120"),
		Low:                 decimal.RequireFromString("90"),
		Close:               decimal.RequireFromString(closePrice),
		Volume:              decimal.RequireFromString("11"),
		QuoteVolume:         decimal.NewNullDecimal(decimal.RequireFromString("1200")),
		TakerBuyBaseVolume:  decimal.NewNullDecimal(decimal.RequireFromString("5")),
		TakerBuyQuoteVolume: decimal.NewNullDecimal(decimal.RequireFromString("600")),
	}
}

func queryFor(t *testing.T, symbol string, startTime time.Time, endTime time.Time) kcandle.KCandleQueryDomain {
	query, err := kcandle.NewKCandleQueryDomain(kcandle.KCandleQueryDto{
		Symbol: symbol, StartTime: startTime, EndTime: endTime,
	})
	require.NoError(t, err)
	return query
}

func TestSaveOverwritesTheCandleAlreadyHeldForTheSameSymbolAndOpenTime(t *testing.T) {
	kCandleRepository := persistence.NewKCandleRepository(newTestDatabase(t))
	_, err := kCandleRepository.Save(t.Context(), kCandleAt("BTCUSDT", at(9, 0), "100"))
	require.NoError(t, err)

	_, err = kCandleRepository.Save(t.Context(), kCandleAt("BTCUSDT", at(9, 0), "120"))
	require.NoError(t, err)

	storedKCandles, err := kCandleRepository.FindInRange(t.Context(), queryFor(t, "BTCUSDT", at(9, 0), at(9, 0)), 10)
	assert.NoError(t, err)
	assert.Len(t, storedKCandles, 1)
	assert.True(t, decimal.RequireFromString("120").Equal(storedKCandles[0].Close))
}

func TestSaveKeepsCandlesOfDifferentSymbolsApart(t *testing.T) {
	kCandleRepository := persistence.NewKCandleRepository(newTestDatabase(t))
	_, err := kCandleRepository.Save(t.Context(), kCandleAt("BTCUSDT", at(9, 0), "100"))
	require.NoError(t, err)
	_, err = kCandleRepository.Save(t.Context(), kCandleAt("ETHUSDT", at(9, 0), "200"))
	require.NoError(t, err)

	storedKCandles, err := kCandleRepository.FindInRange(t.Context(), queryFor(t, "ETHUSDT", at(9, 0), at(9, 0)), 10)
	assert.NoError(t, err)
	assert.Len(t, storedKCandles, 1)
	assert.True(t, decimal.RequireFromString("200").Equal(storedKCandles[0].Close))
}

func TestFindInRange(t *testing.T) {
	kCandleRepository := persistence.NewKCandleRepository(newTestDatabase(t))
	for _, openTime := range []time.Time{at(9, 10), at(9, 0), at(9, 5)} {
		_, err := kCandleRepository.Save(t.Context(), kCandleAt("BTCUSDT", openTime, "100"))
		require.NoError(t, err)
	}

	testCases := []struct {
		name              string
		startTime         time.Time
		endTime           time.Time
		limit             int
		expectedOpenTimes []time.Time
	}{
		{
			name:              "returns every candle in the range, earliest first",
			startTime:         at(9, 0),
			endTime:           at(9, 10),
			limit:             10,
			expectedOpenTimes: []time.Time{at(9, 0), at(9, 5), at(9, 10)},
		},
		{
			name:              "includes both ends of the range",
			startTime:         at(9, 5),
			endTime:           at(9, 5),
			limit:             10,
			expectedOpenTimes: []time.Time{at(9, 5)},
		},
		{
			name:              "accepts a range whose ends are off the five minute mark",
			startTime:         at(9, 1),
			endTime:           at(9, 9),
			limit:             10,
			expectedOpenTimes: []time.Time{at(9, 5)},
		},
		{
			name:              "returns nothing when the range holds no candle",
			startTime:         at(11, 0),
			endTime:           at(12, 0),
			limit:             10,
			expectedOpenTimes: []time.Time{},
		},
		{
			name:              "returns no more than the limit",
			startTime:         at(9, 0),
			endTime:           at(9, 10),
			limit:             2,
			expectedOpenTimes: []time.Time{at(9, 0), at(9, 5)},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			storedKCandles, err := kCandleRepository.FindInRange(t.Context(),
				queryFor(t, "BTCUSDT", testCase.startTime, testCase.endTime), testCase.limit)

			assert.NoError(t, err)
			assert.Len(t, storedKCandles, len(testCase.expectedOpenTimes))
			for index, expectedOpenTime := range testCase.expectedOpenTimes {
				assert.Equal(t, expectedOpenTime, storedKCandles[index].OpenTime.UTC())
			}
		})
	}
}

func TestFindOne(t *testing.T) {
	kCandleRepository := persistence.NewKCandleRepository(newTestDatabase(t))
	_, err := kCandleRepository.Save(t.Context(), kCandleAt("BTCUSDT", at(9, 0), "110"))
	require.NoError(t, err)

	t.Run("returns the named candle", func(t *testing.T) {
		storedKCandle, err := kCandleRepository.FindOne(t.Context(), "BTCUSDT", at(9, 0))

		assert.NoError(t, err)
		assert.True(t, decimal.RequireFromString("110").Equal(storedKCandle.Close))
	})

	t.Run("reports not found when no candle carries that symbol and open time", func(t *testing.T) {
		_, err := kCandleRepository.FindOne(t.Context(), "BTCUSDT", at(9, 5))

		assert.ErrorIs(t, err, kcandle.ErrKCandleNotFound)
	})
}

func TestUpdate(t *testing.T) {
	kCandleRepository := persistence.NewKCandleRepository(newTestDatabase(t))
	_, err := kCandleRepository.Save(t.Context(), kCandleAt("BTCUSDT", at(9, 0), "100"))
	require.NoError(t, err)

	t.Run("replaces the figures of an existing candle", func(t *testing.T) {
		_, err := kCandleRepository.Update(t.Context(), kCandleAt("BTCUSDT", at(9, 0), "120"))
		assert.NoError(t, err)

		storedKCandle, err := kCandleRepository.FindOne(t.Context(), "BTCUSDT", at(9, 0))
		assert.NoError(t, err)
		assert.True(t, decimal.RequireFromString("120").Equal(storedKCandle.Close))
	})

	t.Run("stores a figure of zero rather than skipping it", func(t *testing.T) {
		zeroVolumeKCandle := kCandleAt("BTCUSDT", at(9, 0), "120")
		zeroVolumeKCandle.Volume = decimal.Zero

		_, err := kCandleRepository.Update(t.Context(), zeroVolumeKCandle)
		assert.NoError(t, err)

		storedKCandle, err := kCandleRepository.FindOne(t.Context(), "BTCUSDT", at(9, 0))
		assert.NoError(t, err)
		assert.True(t, storedKCandle.Volume.IsZero())
	})

	t.Run("reports not found when no candle carries that symbol and open time", func(t *testing.T) {
		_, err := kCandleRepository.Update(t.Context(), kCandleAt("BTCUSDT", at(9, 5), "120"))

		assert.ErrorIs(t, err, kcandle.ErrKCandleNotFound)
	})
}

func TestDelete(t *testing.T) {
	kCandleRepository := persistence.NewKCandleRepository(newTestDatabase(t))
	_, err := kCandleRepository.Save(t.Context(), kCandleAt("BTCUSDT", at(9, 0), "100"))
	require.NoError(t, err)

	t.Run("removes the named candle", func(t *testing.T) {
		err := kCandleRepository.Delete(t.Context(), "BTCUSDT", at(9, 0))
		assert.NoError(t, err)

		_, err = kCandleRepository.FindOne(t.Context(), "BTCUSDT", at(9, 0))
		assert.ErrorIs(t, err, kcandle.ErrKCandleNotFound)
	})

	t.Run("reports not found when no candle carries that symbol and open time", func(t *testing.T) {
		err := kCandleRepository.Delete(t.Context(), "BTCUSDT", at(9, 5))

		assert.ErrorIs(t, err, kcandle.ErrKCandleNotFound)
	})
}

func TestEveryOperationReportsAnUnusableStore(t *testing.T) {
	database := newTestDatabase(t)
	kCandleRepository := persistence.NewKCandleRepository(database)

	sqlDatabase, err := database.DB()
	require.NoError(t, err)
	require.NoError(t, sqlDatabase.Close())

	t.Run("save", func(t *testing.T) {
		_, err := kCandleRepository.Save(t.Context(), kCandleAt("BTCUSDT", at(9, 0), "100"))
		assert.Error(t, err)
		assert.NotErrorIs(t, err, kcandle.ErrKCandleNotFound)
	})

	t.Run("update", func(t *testing.T) {
		_, err := kCandleRepository.Update(t.Context(), kCandleAt("BTCUSDT", at(9, 0), "100"))
		assert.Error(t, err)
		assert.NotErrorIs(t, err, kcandle.ErrKCandleNotFound)
	})

	t.Run("read one", func(t *testing.T) {
		_, err := kCandleRepository.FindOne(t.Context(), "BTCUSDT", at(9, 0))
		assert.Error(t, err)
		assert.NotErrorIs(t, err, kcandle.ErrKCandleNotFound)
	})

	t.Run("read a range", func(t *testing.T) {
		storedKCandles, err := kCandleRepository.FindInRange(t.Context(), queryFor(t, "BTCUSDT", at(9, 0), at(9, 10)), 10)
		assert.Error(t, err)
		assert.Nil(t, storedKCandles)
	})

	t.Run("read the latest", func(t *testing.T) {
		storedKCandles, err := kCandleRepository.FindLatest(t.Context(), "BTCUSDT", 5)
		assert.Error(t, err)
		assert.Nil(t, storedKCandles)
	})

	t.Run("delete", func(t *testing.T) {
		err := kCandleRepository.Delete(t.Context(), "BTCUSDT", at(9, 0))
		assert.Error(t, err)
		assert.NotErrorIs(t, err, kcandle.ErrKCandleNotFound)
	})
}

func TestFindDistinctSymbols(t *testing.T) {
	t.Run("returns every symbol that has a stored candle, each once, by name", func(t *testing.T) {
		repository := persistence.NewKCandleRepository(newTestDatabase(t))
		_, saveError := repository.Save(t.Context(), kCandleAt("SOLUSDT", at(9, 0), "100"))
		require.NoError(t, saveError)
		_, saveError = repository.Save(t.Context(), kCandleAt("BTCUSDT", at(9, 0), "100"))
		require.NoError(t, saveError)
		_, saveError = repository.Save(t.Context(), kCandleAt("BTCUSDT", at(9, 5), "101"))
		require.NoError(t, saveError)
		_, saveError = repository.Save(t.Context(), kCandleAt("ETHUSDT", at(9, 0), "100"))
		require.NoError(t, saveError)

		symbols, findError := repository.FindDistinctSymbols(t.Context())

		assert.NoError(t, findError)
		assert.Equal(t, []string{"BTCUSDT", "ETHUSDT", "SOLUSDT"}, symbols)
	})

	t.Run("returns an empty list when nothing is stored", func(t *testing.T) {
		repository := persistence.NewKCandleRepository(newTestDatabase(t))

		symbols, findError := repository.FindDistinctSymbols(t.Context())

		assert.NoError(t, findError)
		assert.Empty(t, symbols)
	})

	t.Run("stops naming a symbol once its candles are gone", func(t *testing.T) {
		repository := persistence.NewKCandleRepository(newTestDatabase(t))
		_, saveError := repository.Save(t.Context(), kCandleAt("BTCUSDT", at(9, 0), "100"))
		require.NoError(t, saveError)
		_, saveError = repository.Save(t.Context(), kCandleAt("ETHUSDT", at(9, 0), "100"))
		require.NoError(t, saveError)
		require.NoError(t, repository.Delete(t.Context(), "ETHUSDT", at(9, 0)))

		symbols, findError := repository.FindDistinctSymbols(t.Context())

		assert.NoError(t, findError)
		assert.Equal(t, []string{"BTCUSDT"}, symbols)
	})
}

func TestFindLatest(t *testing.T) {
	kCandleRepository := persistence.NewKCandleRepository(newTestDatabase(t))
	for _, openTime := range []time.Time{at(9, 5), at(9, 15), at(9, 0), at(9, 10)} {
		_, err := kCandleRepository.Save(t.Context(), kCandleAt("BTCUSDT", openTime, "100"))
		require.NoError(t, err)
	}
	_, err := kCandleRepository.Save(t.Context(), kCandleAt("ETHUSDT", at(9, 20), "200"))
	require.NoError(t, err)

	testCases := []struct {
		name              string
		symbol            string
		limit             int
		expectedOpenTimes []time.Time
	}{
		{
			name:              "returns the latest candles newest first",
			symbol:            "BTCUSDT",
			limit:             2,
			expectedOpenTimes: []time.Time{at(9, 15), at(9, 10)},
		},
		{
			name:              "returns every candle when the limit exceeds what is stored",
			symbol:            "BTCUSDT",
			limit:             10,
			expectedOpenTimes: []time.Time{at(9, 15), at(9, 10), at(9, 5), at(9, 0)},
		},
		{
			name:              "keeps trading symbols apart",
			symbol:            "ETHUSDT",
			limit:             10,
			expectedOpenTimes: []time.Time{at(9, 20)},
		},
		{
			name:              "returns nothing for a symbol with no candles",
			symbol:            "SOLUSDT",
			limit:             10,
			expectedOpenTimes: []time.Time{},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			storedKCandles, err := kCandleRepository.FindLatest(t.Context(), testCase.symbol, testCase.limit)

			assert.NoError(t, err)
			assert.Len(t, storedKCandles, len(testCase.expectedOpenTimes))
			for index, expectedOpenTime := range testCase.expectedOpenTimes {
				assert.Equal(t, expectedOpenTime, storedKCandles[index].OpenTime.UTC())
			}
		})
	}
}

func TestSavingABatchOverwritesWhatIsHeldAndAddsWhatIsNotWithoutDuplicating(t *testing.T) {
	database := newTestDatabase(t)
	kCandleRepository := persistence.NewKCandleRepository(database)
	for _, openTime := range []time.Time{at(8, 50), at(8, 55), at(9, 0)} {
		_, saveError := kCandleRepository.Save(t.Context(), kCandleAt("BTCUSDT", openTime, "100"))
		require.NoError(t, saveError)
	}

	batch := []time.Time{at(8, 50), at(8, 55), at(9, 0), at(9, 5), at(9, 10)}
	for _, openTime := range batch {
		_, saveError := kCandleRepository.Save(t.Context(), kCandleAt("BTCUSDT", openTime, "120"))
		require.NoError(t, saveError)
	}

	stored, findError := kCandleRepository.FindInRange(t.Context(), queryFor(t, "BTCUSDT", at(8, 50), at(9, 10)), 100)
	require.NoError(t, findError)
	storedOpenTimes := make([]time.Time, 0, len(stored))
	for _, kCandle := range stored {
		storedOpenTimes = append(storedOpenTimes, kCandle.OpenTime.UTC())
		assert.Equal(t, "120", kCandle.Close.String())
	}
	assert.Equal(t, batch, storedOpenTimes)
}

func TestFindDistinctSymbolsStorageFailure(t *testing.T) {
	repository := persistence.NewKCandleRepository(closedDatabase(t))

	_, findError := repository.FindDistinctSymbols(t.Context())

	assert.Error(t, findError)
}

func TestFindLatestBefore(t *testing.T) {
	kCandleRepository := persistence.NewKCandleRepository(newTestDatabase(t))
	for _, openTime := range []time.Time{at(9, 5), at(9, 15), at(9, 0), at(9, 10)} {
		_, saveError := kCandleRepository.Save(t.Context(), kCandleAt("BTCUSDT", openTime, "100"))
		require.NoError(t, saveError)
	}
	_, saveError := kCandleRepository.Save(t.Context(), kCandleAt("ETHUSDT", at(9, 5), "200"))
	require.NoError(t, saveError)

	testCases := []struct {
		name              string
		symbol            string
		cutoffTime        time.Time
		limit             int
		expectedOpenTimes []time.Time
	}{
		{
			name:   "the newest few from before the cut-off",
			symbol: "BTCUSDT", cutoffTime: at(9, 15), limit: 2,
			expectedOpenTimes: []time.Time{at(9, 10), at(9, 5)},
		},
		{
			// The end time is exclusive, so the still-running bucket starting at the cut-off is excluded.
			name:   "a candle opening exactly at the cut-off is left out",
			symbol: "BTCUSDT", cutoffTime: at(9, 10), limit: 10,
			expectedOpenTimes: []time.Time{at(9, 5), at(9, 0)},
		},
		{
			name:   "everything stored when the cut-off is past all of it",
			symbol: "BTCUSDT", cutoffTime: at(10, 0), limit: 10,
			expectedOpenTimes: []time.Time{at(9, 15), at(9, 10), at(9, 5), at(9, 0)},
		},
		{
			name:   "nothing at all when the cut-off is before everything stored",
			symbol: "BTCUSDT", cutoffTime: at(9, 0), limit: 10,
			expectedOpenTimes: []time.Time{},
		},
		{
			name:   "keeps trading symbols apart",
			symbol: "ETHUSDT", cutoffTime: at(10, 0), limit: 10,
			expectedOpenTimes: []time.Time{at(9, 5)},
		},
		{
			name:   "nothing for a symbol with no candles",
			symbol: "SOLUSDT", cutoffTime: at(10, 0), limit: 10,
			expectedOpenTimes: []time.Time{},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			storedKCandles, findError := kCandleRepository.FindLatestBefore(
				t.Context(), testCase.symbol, testCase.cutoffTime, testCase.limit)

			require.NoError(t, findError)
			require.Len(t, storedKCandles, len(testCase.expectedOpenTimes))
			for index, expectedOpenTime := range testCase.expectedOpenTimes {
				assert.Equal(t, expectedOpenTime.UTC(), storedKCandles[index].OpenTime.UTC())
			}
		})
	}
}

func TestFindLatestBeforeReportsAStorageFailure(t *testing.T) {
	kCandleRepository := persistence.NewKCandleRepository(closedDatabase(t))

	_, findError := kCandleRepository.FindLatestBefore(t.Context(), "BTCUSDT", at(10, 0), 10)

	assert.Error(t, findError)
}

func TestCountInRangeCountsBothEnds(t *testing.T) {
	kCandleRepository := persistence.NewKCandleRepository(newTestDatabase(t))
	for _, openTime := range []time.Time{at(9, 0), at(9, 1), at(9, 2)} {
		_, saveError := kCandleRepository.Save(t.Context(), kCandleAt("BTCUSDT", openTime, "100"))
		require.NoError(t, saveError)
	}

	testCases := []struct {
		name          string
		startTime     time.Time
		endTime       time.Time
		expectedCount int
	}{
		{name: "the whole stretch", startTime: at(9, 0), endTime: at(9, 2), expectedCount: 3},
		{name: "both ends are included", startTime: at(9, 1), endTime: at(9, 1), expectedCount: 1},
		{name: "a stretch holding none", startTime: at(10, 0), endTime: at(10, 5), expectedCount: 0},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			count, countError := kCandleRepository.CountInRange(
				t.Context(), "BTCUSDT", testCase.startTime, testCase.endTime)

			require.NoError(t, countError)
			assert.Equal(t, testCase.expectedCount, count)
		})
	}
}

func TestCountInRangeKeepsSymbolsApart(t *testing.T) {
	kCandleRepository := persistence.NewKCandleRepository(newTestDatabase(t))
	_, saveError := kCandleRepository.Save(t.Context(), kCandleAt("BTCUSDT", at(9, 0), "100"))
	require.NoError(t, saveError)

	count, countError := kCandleRepository.CountInRange(t.Context(), "ETHUSDT", at(9, 0), at(9, 5))

	require.NoError(t, countError)
	assert.Equal(t, 0, count)
}

func TestSaveAllIfAbsentWritesOnlyTheOnesNothingIsHeldFor(t *testing.T) {
	// One statement per day instead of per candle, since four years is two million candles.
	kCandleRepository := persistence.NewKCandleRepository(newTestDatabase(t))
	_, saveError := kCandleRepository.Save(t.Context(), kCandleAt("BTCUSDT", at(9, 1), "100"))
	require.NoError(t, saveError)

	storedCount, saveAllError := kCandleRepository.SaveAllIfAbsent(t.Context(), []kcandle.KCandle{
		kCandleAt("BTCUSDT", at(9, 0), "999"),
		kCandleAt("BTCUSDT", at(9, 1), "999"),
		kCandleAt("BTCUSDT", at(9, 2), "999"),
	})

	require.NoError(t, saveAllError)
	assert.Equal(t, 2, storedCount, "只有沒有的那兩根算數")

	held, findError := kCandleRepository.FindInRange(
		t.Context(), queryFor(t, "BTCUSDT", at(9, 0), at(9, 2)), 10)
	require.NoError(t, findError)
	require.Len(t, held, 3)
	assert.True(t, decimal.RequireFromString("100").Equal(held[1].Close),
		"本來就有的那一根原封不動")
}

func TestSaveAllIfAbsentWithNothingToWriteTouchesNothing(t *testing.T) {
	// A closed-market day yields an empty batch, which must be a no-op.
	kCandleRepository := persistence.NewKCandleRepository(newTestDatabase(t))

	storedCount, saveAllError := kCandleRepository.SaveAllIfAbsent(
		t.Context(), []kcandle.KCandle{})

	require.NoError(t, saveAllError)
	assert.Equal(t, 0, storedCount)
}

func TestKCandleRepositoryFindsTheLatestCandleOfSeveralSymbolsAtOnce(t *testing.T) {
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
			repository := persistence.NewKCandleRepository(database)
			for minute, closePrice := range []string{"100", "101", "102"} {
				_, saveError := repository.Save(t.Context(),
					kCandleAt("BTCUSDT", firstOpenTime.Add(time.Duration(minute)*time.Minute), closePrice))
				require.NoError(t, saveError)
			}
			for minute, closePrice := range []string{"200", "201", "202"} {
				_, saveError := repository.Save(t.Context(),
					kCandleAt("ETHUSDT", firstOpenTime.Add(time.Duration(minute)*time.Minute), closePrice))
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

func TestKCandleRepositoryFindLatestBySymbolsReportsAStorageFailure(t *testing.T) {
	repository := persistence.NewKCandleRepository(closedDatabase(t))

	_, findError := repository.FindLatestBySymbols(t.Context(), []string{"BTCUSDT"})

	require.Error(t, findError)
}
