package persistence_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/persistence"
)

// startedRun is a sync recorded before any candle is fetched.
func startedRun(symbol string, totalChunks int) entities.KCandleHistorySyncRun {
	return entities.KCandleHistorySyncRun{
		Symbol:       symbol,
		LookbackDays: 30,
		Status:       string(vo.KCandleHistorySyncRunning),
		TotalChunks:  totalChunks,
		StartedAt:    time.Date(2026, 9, 7, 1, 0, 0, 0, time.UTC),
	}
}

func TestSavingAHistorySyncGivesItSomewhereToBeLookedUp(t *testing.T) {
	repository := persistence.NewKCandleHistorySyncRunRepository(newTestDatabase(t))

	saved, saveError := repository.Save(t.Context(), startedRun("BTCUSDT", 30))

	require.NoError(t, saveError)
	require.NotZero(t, saved.ID)

	found, exists, findError := repository.FindOne(t.Context(), saved.ID)

	require.NoError(t, findError)
	require.True(t, exists)
	assert.Equal(t, "BTCUSDT", found.Symbol)
	assert.Equal(t, 30, found.TotalChunks)
	assert.Equal(t, string(vo.KCandleHistorySyncRunning), found.Status)
	assert.Nil(t, found.FinishedAt)
}

func TestSavingAHistorySyncAgainMovesItAlongInsteadOfMakingASecondOne(t *testing.T) {
	// Progress updates must rewrite the same row, not add rows.
	repository := persistence.NewKCandleHistorySyncRunRepository(newTestDatabase(t))
	saved, saveError := repository.Save(t.Context(), startedRun("BTCUSDT", 30))
	require.NoError(t, saveError)

	saved.CompletedChunks = 11
	saved.StoredCount = 15840
	saved.PresumedClosedDayCount = 3
	_, progressError := repository.Save(t.Context(), saved)
	require.NoError(t, progressError)

	found, _, findError := repository.FindOne(t.Context(), saved.ID)

	require.NoError(t, findError)
	assert.Equal(t, 11, found.CompletedChunks)
	assert.Equal(t, 15840, found.StoredCount)
	assert.Equal(t, 3, found.PresumedClosedDayCount)
}

func TestAHistorySyncGoingBackToNothingStoredIsWrittenDownAsSuch(t *testing.T) {
	// Zero counts must overwrite previous values rather than be skipped as empty.
	repository := persistence.NewKCandleHistorySyncRunRepository(newTestDatabase(t))
	saved, saveError := repository.Save(t.Context(), startedRun("BTCUSDT", 30))
	require.NoError(t, saveError)

	saved.StoredCount = 42
	_, firstError := repository.Save(t.Context(), saved)
	require.NoError(t, firstError)

	saved.StoredCount = 0
	_, secondError := repository.Save(t.Context(), saved)
	require.NoError(t, secondError)

	found, _, findError := repository.FindOne(t.Context(), saved.ID)

	require.NoError(t, findError)
	assert.Equal(t, 0, found.StoredCount)
}

func TestOneSymbolCannotBeFetchedByTwoHistorySyncsAtOnce(t *testing.T) {
	// A duplicate running sync per symbol wastes hours of quota, and the database index rather than a read must prevent it.
	repository := persistence.NewKCandleHistorySyncRunRepository(newTestDatabase(t))
	_, firstError := repository.Save(t.Context(), startedRun("BTCUSDT", 30))
	require.NoError(t, firstError)

	_, secondError := repository.Save(t.Context(), startedRun("BTCUSDT", 30))

	require.ErrorIs(t, secondError, domains.ErrKCandleHistorySyncInProgress)
	assert.Contains(t, secondError.Error(), "BTCUSDT")
}

func TestAnotherSymbolMayBeFetchedWhileOneIsRunning(t *testing.T) {
	repository := persistence.NewKCandleHistorySyncRunRepository(newTestDatabase(t))
	_, firstError := repository.Save(t.Context(), startedRun("BTCUSDT", 30))
	require.NoError(t, firstError)

	_, secondError := repository.Save(t.Context(), startedRun("ETHUSDT", 30))

	require.NoError(t, secondError)
}

func TestASymbolMayBeFetchedAgainOnceTheRunBeforeItEnded(t *testing.T) {
	// Only a running sync blocks the symbol; finished ones do not.
	repository := persistence.NewKCandleHistorySyncRunRepository(newTestDatabase(t))
	first, firstError := repository.Save(t.Context(), startedRun("BTCUSDT", 30))
	require.NoError(t, firstError)

	finishedAt := time.Date(2026, 9, 7, 2, 0, 0, 0, time.UTC)
	first.Status = string(vo.KCandleHistorySyncSucceeded)
	first.FinishedAt = &finishedAt
	_, endError := repository.Save(t.Context(), first)
	require.NoError(t, endError)

	_, secondError := repository.Save(t.Context(), startedRun("BTCUSDT", 30))

	require.NoError(t, secondError)
}

func TestLookingUpAHistorySyncNobodyStartedIsNotAnError(t *testing.T) {
	repository := persistence.NewKCandleHistorySyncRunRepository(newTestDatabase(t))

	_, exists, findError := repository.FindOne(t.Context(), 4242)

	require.NoError(t, findError)
	assert.False(t, exists)
}

func TestFailingTheRunningHistorySyncsLeavesTheFinishedOnesAlone(t *testing.T) {
	// A restart marks still-fetching runs interrupted and leaves finished ones untouched.
	repository := persistence.NewKCandleHistorySyncRunRepository(newTestDatabase(t))
	interrupted, firstError := repository.Save(t.Context(), startedRun("BTCUSDT", 30))
	require.NoError(t, firstError)

	finishedAt := time.Date(2026, 9, 7, 2, 0, 0, 0, time.UTC)
	succeeded := startedRun("ETHUSDT", 30)
	succeeded.Status = string(vo.KCandleHistorySyncSucceeded)
	succeeded.FinishedAt = &finishedAt
	succeeded, secondError := repository.Save(t.Context(), succeeded)
	require.NoError(t, secondError)

	sweptAt := time.Date(2026, 9, 7, 3, 0, 0, 0, time.UTC)
	// No replica is alive, so every running run is swept.
	sweptCount, sweepError := repository.FailRunningOutside(
		t.Context(), nil, "interrupted by restart", sweptAt)

	require.NoError(t, sweepError)
	assert.Equal(t, 1, sweptCount)

	foundInterrupted, _, _ := repository.FindOne(t.Context(), interrupted.ID)
	assert.Equal(t, string(vo.KCandleHistorySyncFailed), foundInterrupted.Status)
	assert.Equal(t, "interrupted by restart", foundInterrupted.FailureReason)
	// A swept run must get a finish time, or it reads as still in flight.
	require.NotNil(t, foundInterrupted.FinishedAt)
	assert.Equal(t, sweptAt, foundInterrupted.FinishedAt.UTC())

	foundSucceeded, _, _ := repository.FindOne(t.Context(), succeeded.ID)
	assert.Equal(t, string(vo.KCandleHistorySyncSucceeded), foundSucceeded.Status)
}

func TestAHistorySyncRepositorySaysSoWhenStorageIsGone(t *testing.T) {
	repository := persistence.NewKCandleHistorySyncRunRepository(closedDatabase(t))

	_, saveError := repository.Save(t.Context(), startedRun("BTCUSDT", 30))
	require.Error(t, saveError)

	_, _, findError := repository.FindOne(t.Context(), 1)
	require.Error(t, findError)

	_, sweepError := repository.FailRunningOutside(
		t.Context(), nil, "interrupted by restart", time.Date(2026, 9, 7, 3, 0, 0, 0, time.UTC))
	require.Error(t, sweepError)

	_, countError := repository.CountRunning(t.Context())
	require.Error(t, countError)
}

func TestCountingRunningHistorySyncsLeavesTheEndedOnesOut(t *testing.T) {
	database := newTestDatabase(t)
	repository := persistence.NewKCandleHistorySyncRunRepository(database)
	nothingCount, nothingError := repository.CountRunning(t.Context())
	require.NoError(t, nothingError)
	assert.Zero(t, nothingCount)

	_, firstError := repository.Save(t.Context(), startedRun("BTCUSDT", 30))
	require.NoError(t, firstError)
	_, secondError := repository.Save(t.Context(), startedRun("ETHUSDT", 30))
	require.NoError(t, secondError)
	finishedAt := time.Date(2026, 9, 7, 2, 0, 0, 0, time.UTC)
	for _, endedStatus := range []vo.KCandleHistorySyncRunStatusVo{
		vo.KCandleHistorySyncSucceeded, vo.KCandleHistorySyncFailed,
	} {
		endedRun := startedRun("SOLUSDT", 30)
		endedRun.Status = string(endedStatus)
		endedRun.FinishedAt = &finishedAt
		_, endedError := repository.Save(t.Context(), endedRun)
		require.NoError(t, endedError)
	}

	// A contract run draws on another venue's allowance, so it must not take a spot place.
	_, contractError := persistence.NewKCandleContractHistorySyncRunRepository(database).Save(
		t.Context(), entities.KCandleContractHistorySyncRun{
			Symbol:       "XRPUSDT",
			LookbackDays: 30,
			Status:       string(vo.KCandleHistorySyncRunning),
			StartedAt:    time.Date(2026, 9, 7, 1, 0, 0, 0, time.UTC),
		})
	require.NoError(t, contractError)

	runningCount, countError := repository.CountRunning(t.Context())

	require.NoError(t, countError)
	assert.Equal(t, 2, runningCount)
}

func TestSweepingHistorySyncsSparesRunsOfReplicasStillAlive(t *testing.T) {
	repository := persistence.NewKCandleHistorySyncRunRepository(newTestDatabase(t))
	vanished := startedRun("BTCUSDT", 30)
	vanished.ReplicaName = "replica-gone"
	vanished, vanishedError := repository.Save(t.Context(), vanished)
	require.NoError(t, vanishedError)
	alive := startedRun("ETHUSDT", 30)
	alive.ReplicaName = "replica-alive"
	alive, aliveError := repository.Save(t.Context(), alive)
	require.NoError(t, aliveError)

	sweptCount, sweepError := repository.FailRunningOutside(
		t.Context(), []string{"replica-alive"}, "interrupted by restart", time.Date(2026, 9, 7, 3, 0, 0, 0, time.UTC))

	require.NoError(t, sweepError)
	assert.Equal(t, 1, sweptCount)
	foundVanished, _, _ := repository.FindOne(t.Context(), vanished.ID)
	assert.Equal(t, string(vo.KCandleHistorySyncFailed), foundVanished.Status)
	foundAlive, _, _ := repository.FindOne(t.Context(), alive.ID)
	assert.Equal(t, string(vo.KCandleHistorySyncRunning), foundAlive.Status)
}
