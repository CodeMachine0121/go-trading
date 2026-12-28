package kcandle

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// newSpotHistorySyncUnderTest knows BTCUSDT and runs no other sync.
func newSpotHistorySyncUnderTest(t *testing.T) ingestionUnderTest {
	t.Helper()

	underTest := newIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").
		Return(tradingsymbol.TradingSymbol{Symbol: "BTCUSDT", Market: string(market.MarketCrypto)}, true, nil).Once()
	underTest.historySyncRunRepository.EXPECT().CountRunning(mock.Anything).Return(0, nil).Once()

	return underTest
}

func startSpotHistorySync(t *testing.T, underTest ingestionUnderTest) error {
	t.Helper()
	_, err := underTest.useCase.StartSymbolHistorySync(t.Context(), historySyncOf("BTCUSDT", 2), historyCeilingDays)

	return err
}

// writtenDuring is every version of the run a sync writes until it is closed, after the first one that starts it.
func writtenDuring(t *testing.T, underTest ingestionUnderTest, start func() error) []KCandleHistorySyncRun {
	t.Helper()

	written := make([]KCandleHistorySyncRun, 0)
	closed := make(chan struct{})
	underTest.historySyncRunRepository.EXPECT().Save(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, syncRun KCandleHistorySyncRun) (KCandleHistorySyncRun, error) {
			if syncRun.ID == 0 {
				syncRun.ID = 41

				return syncRun, nil
			}
			written = append(written, syncRun)
			if syncRun.FinishedAt != nil {
				close(closed)
			}

			return syncRun, nil
		}).Maybe()

	require.NoError(t, start())
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("the history sync was never closed")
	}

	return written
}

func TestKCandleIngestionUseCase_SpotHistorySyncWritesEveryStepOfARefusedWalk(t *testing.T) {
	underTest := newSpotHistorySyncUnderTest(t)
	underTest.kCandleRepository.EXPECT().CountInRange(mock.Anything, "BTCUSDT", mock.Anything, mock.Anything).
		Return(0, nil).Times(2)
	stillRunning := ingestionAt(9, 7, 0)
	mock.InOrder(
		underTest.marketDataProxy.EXPECT().FetchKCandles(mock.Anything, mock.Anything).
			Return([]MarketKCandleVo{validReportedKCandle(ingestionAt(0, 1, 0).AddDate(0, 0, -2)), validReportedKCandle(stillRunning)}, nil).Once(),
		underTest.kCandleRepository.EXPECT().SaveAllIfAbsent(mock.Anything, mock.MatchedBy(func(kCandles []KCandle) bool {
			return len(kCandles) == 1
		})).Return(1, nil).Once(),
		underTest.marketDataProxy.EXPECT().FetchKCandles(mock.Anything, mock.Anything).Return(nil, errSourceUnreachable).Once(),
	)

	written := writtenDuring(t, underTest, func() error { return startSpotHistorySync(t, underTest) })

	finishedAt := ingestionAt(9, 7, 30)
	stepOf := func(completedChunks int, storedCount int, fetchFailureReason string) KCandleHistorySyncRun {
		return KCandleHistorySyncRun{ID: 41, Symbol: "BTCUSDT", LookbackDays: 2, Status: "running",
			ReplicaName: "replica-under-test", TotalChunks: 3, CompletedChunks: completedChunks, StoredCount: storedCount,
			FetchFailureReason: fetchFailureReason, StartedAt: finishedAt}
	}
	closed := stepOf(1, 1, "market source unreachable")
	closed.Status = "succeeded"
	closed.FinishedAt = &finishedAt
	assert.Equal(t, []KCandleHistorySyncRun{
		stepOf(0, 0, ""), stepOf(1, 1, ""), stepOf(1, 1, ""), closed,
	}, written)
}

func TestKCandleIngestionUseCase_SpotHistorySyncThatPanicsIsLoggedAndClosedAsFailed(t *testing.T) {
	logged := captureLog(t)
	underTest := newSpotHistorySyncUnderTest(t)
	underTest.kCandleRepository.EXPECT().CountInRange(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(context.Context, string, time.Time, time.Time) (int, error) {
			panic("storage went away mid-walk")
		}).Once()

	written := writtenDuring(t, underTest, func() error { return startSpotHistorySync(t, underTest) })

	closed := written[len(written)-1]
	assert.Equal(t, "failed", closed.Status)
	assert.Equal(t, "k candle history sync broke down", closed.FailureReason)
	assert.Contains(t, logged.String(), " k candle history sync 41 panicked: storage went away mid-walk\ngoroutine ")
}

func TestKCandleIngestionUseCase_SpotHistorySyncWritesProgressOnceAndTheEndingUpToThreeTimes(t *testing.T) {
	logged := captureLog(t)
	underTest := newSpotHistorySyncUnderTest(t)
	underTest.kCandleRepository.EXPECT().CountInRange(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(0, errSourceUnreachable).Once()
	closingAttempts, closed := 0, make(chan struct{})
	underTest.historySyncRunRepository.EXPECT().Save(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, syncRun KCandleHistorySyncRun) (KCandleHistorySyncRun, error) {
			switch {
			case syncRun.ID == 0:
				syncRun.ID = 41

				return syncRun, nil
			case syncRun.FinishedAt == nil:
				return KCandleHistorySyncRun{}, errors.New("progress not written")
			}
			closingAttempts++
			if closingAttempts == 3 {
				close(closed)

				return syncRun, nil
			}

			return KCandleHistorySyncRun{}, errors.New("ending not written")
		}).Maybe()

	require.NoError(t, startSpotHistorySync(t, underTest))
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("the history sync was never closed")
	}

	assert.Equal(t, []time.Duration{2 * time.Second, 2 * time.Second}, *underTest.waits)
	line := " k candle history sync 41 could not be brought up to date: "
	assert.Equal(t, 2, strings.Count(logged.String(), line+"progress not written\n"))
	assert.Equal(t, 2, strings.Count(logged.String(), line+"ending not written\n"))
}

// captureLog collects what is logged until the test ends.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()

	logged, previousOutput := &bytes.Buffer{}, log.Writer()
	log.SetOutput(logged)
	t.Cleanup(func() { log.SetOutput(previousOutput) })

	return logged
}

func TestKCandleIngestionUseCase_SpotHistorySyncReportsASymbolItCannotLookUp(t *testing.T) {
	underTest := newIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").
		Return(tradingsymbol.TradingSymbol{}, false, errSourceUnreachable).Once()

	assert.ErrorIs(t, startSpotHistorySync(t, underTest), errSourceUnreachable)
}
