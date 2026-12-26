package persistence_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/persistence"
	"github.com/CodeMachine0121/go-trading/internal/symbolscreening"
)

// storedSampleText reads a sample recorded beside the DTOs, so both suites hold the same bytes.
func storedSampleText(t *testing.T, fileName string) string {
	t.Helper()
	sample, readError := os.ReadFile(
		filepath.Join("..", "..", "..", "domain", "models", "dto", "tests", "testdata", "stored", fileName))
	require.NoError(t, readError)

	return string(sample)
}

// The row is put in place as text and read through the repository, then saved through it and read back as text: the
// column and the serializer are what is proved here, not only the DTO.
func TestAStoredBacktestRequestGoesThroughTheRepositoryUnchanged(t *testing.T) {
	database := newBacktestRunTestDatabase(t)
	repository := persistence.NewBacktestRunRepository(database)

	for _, fileName := range []string{
		"request_spot_script.json", "request_spot_portfolio.json", "request_contract_script.json",
		"request_spot_trading_strategy.json", "request_contract_trading_strategy.json",
		"request_contract_trading_strategy_legacy.json",
	} {
		t.Run(fileName, func(t *testing.T) {
			sample := storedSampleText(t, fileName)
			expected := backtest.BacktestRunRequestDto{}
			require.NoError(t, json.Unmarshal([]byte(sample), &expected))
			storedRun, saveError := repository.Save(t.Context(), aQueuedBacktestRun(backtestRunOwnerID, 0))
			require.NoError(t, saveError)
			require.NoError(t, database.Exec(
				`UPDATE "BacktestRuns" SET request = ?::jsonb WHERE id = ?`, sample, storedRun.ID).Error)

			found, isFound, findError := repository.FindOneOwned(t.Context(), backtestRunOwnerID, storedRun.ID)
			require.NoError(t, findError)
			require.True(t, isFound)
			assert.Equal(t, expected, found.Request)

			newRun := aQueuedBacktestRun(backtestRunOwnerID, 1)
			newRun.Request = found.Request
			savedRun, saveAgainError := repository.Save(t.Context(), newRun)
			require.NoError(t, saveAgainError)
			written := ""
			require.NoError(t, database.Raw(
				`SELECT request::text FROM "BacktestRuns" WHERE id = ?`, savedRun.ID).Scan(&written).Error)
			assert.JSONEq(t, sample, written)
		})
	}
}

func TestAStoredScreeningSnapshotGoesThroughTheRepositoryUnchanged(t *testing.T) {
	database := newScreeningTestDatabase(t)
	repository := persistence.NewSymbolScreeningRunRepository(database)
	sample := storedSampleText(t, "screening_snapshot.json")
	expected := symbolscreening.SymbolScreeningSnapshotDto{}
	require.NoError(t, json.Unmarshal([]byte(sample), &expected))
	storedRun, saveError := repository.Save(t.Context(), aQueuedScreeningRun(screeningAdministratorID, nil))
	require.NoError(t, saveError)
	require.NoError(t, database.Exec(
		`UPDATE "SymbolScreeningRuns" SET snapshot = ?::jsonb WHERE id = ?`, sample, storedRun.ID).Error)

	found, isFound, findError := repository.FindOneOwned(t.Context(), screeningAdministratorID, storedRun.ID)
	require.NoError(t, findError)
	require.True(t, isFound)
	assert.Equal(t, expected, found.Snapshot)

	newRun := aQueuedScreeningRun(otherScreeningAdministratorID, nil)
	newRun.Snapshot = found.Snapshot
	savedRun, saveAgainError := repository.Save(t.Context(), newRun)
	require.NoError(t, saveAgainError)
	written := ""
	require.NoError(t, database.Raw(
		`SELECT snapshot::text FROM "SymbolScreeningRuns" WHERE id = ?`, savedRun.ID).Scan(&written).Error)
	assert.JSONEq(t, sample, written)
}
