package service_test

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// relayTestBed is a Taiwan roster whose source and snapshot store are both in the test's hands.
type relayTestBed struct {
	service        *service.KCandleFollowService
	sourceFeed     chan vo.LiveKCandleVo
	sourceAsked    chan string
	sourceEnded    chan string
	savedSnapshots chan entities.LiveKCandleSnapshot
	trimmedBefore  chan time.Time
	mutex          sync.Mutex
	snapshots      []entities.LiveKCandleSnapshot
}

func newRelayTestBed(t *testing.T) *relayTestBed {
	t.Helper()

	return newRelayTestBedGoingQuietAfter(t, time.Hour)
}

// newRelayTestBedGoingQuietAfter treats a line silent for quietTimeout as stalled.
func newRelayTestBedGoingQuietAfter(t *testing.T, quietTimeout time.Duration) *relayTestBed {
	t.Helper()

	return newRelayTestBedWith(t, quietTimeout, nil, "2330")
}

// newRelayTestBedWithSnapshotGate holds every snapshot write, after reporting it, until the gate opens; the gate opens before the service stops.
func newRelayTestBedWithSnapshotGate(t *testing.T, symbols ...string) (*relayTestBed, func()) {
	t.Helper()

	gate := make(chan struct{})
	var openOnce sync.Once
	openGate := func() { openOnce.Do(func() { close(gate) }) }
	if len(symbols) == 0 {
		symbols = []string{"2330"}
	}
	testBed := newRelayTestBedWith(t, time.Hour, gate, symbols...)
	// Registered after the bed, so it runs before the bed's Stop.
	t.Cleanup(openGate)

	return testBed, openGate
}

// newRelayTestBedWith watches the given Taiwan symbols, earliest registered first, and holds snapshot writes on snapshotGate when it is set.
func newRelayTestBedWith(
	t *testing.T, quietTimeout time.Duration, snapshotGate chan struct{}, symbols ...string,
) *relayTestBed {
	t.Helper()

	mockController := gomock.NewController(t)
	testBed := &relayTestBed{
		sourceFeed:     make(chan vo.LiveKCandleVo, 8),
		sourceAsked:    make(chan string, 16),
		sourceEnded:    make(chan string, 16),
		savedSnapshots: make(chan entities.LiveKCandleSnapshot, 16),
		trimmedBefore:  make(chan time.Time, 16),
	}
	liveMarketDataProxy := mocks.NewMockILiveMarketDataProxy(mockController)
	liveMarketDataProxy.EXPECT().FollowKCandles(gomock.Any(), gomock.Any()).DoAndReturn(
		func(executionContext context.Context, channel tradingsymbol.LiveFollowChannelVo) (<-chan vo.LiveKCandleVo, error) {
			testBed.sourceAsked <- channel.Key
			go func() {
				<-executionContext.Done()
				testBed.sourceEnded <- channel.Key
			}()

			return testBed.sourceFeed, nil
		}).AnyTimes()
	snapshotRepository := mocks.NewMockILiveKCandleSnapshotRepository(mockController)
	snapshotRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, snapshot entities.LiveKCandleSnapshot) error {
			testBed.savedSnapshots <- snapshot
			if snapshotGate != nil {
				<-snapshotGate
			}

			return nil
		}).AnyTimes()
	// Answers as the table would: only sightings after since, oldest minute first.
	snapshotRepository.EXPECT().FindObservedAfter(gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, _ []string, since time.Time) ([]entities.LiveKCandleSnapshot, error) {
			testBed.mutex.Lock()
			defer testBed.mutex.Unlock()

			found := []entities.LiveKCandleSnapshot{}
			for _, snapshot := range testBed.snapshots {
				if snapshot.ObservedAt.After(since) {
					found = append(found, snapshot)
				}
			}
			slices.SortStableFunc(found, func(first, second entities.LiveKCandleSnapshot) int {
				return first.OpenTime.Compare(second.OpenTime)
			})

			return found, nil
		}).AnyTimes()
	snapshotRepository.EXPECT().DeleteObservedBefore(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, cutoff time.Time) error {
			testBed.trimmedBefore <- cutoff

			return nil
		}).AnyTimes()
	kCandleRepository := kcandle.NewMockKCandleRepository(mockController)
	kCandleRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Return(kcandle.KCandle{}, nil).AnyTimes()
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(mockController)
	watched := make([]tradingsymbol.TradingSymbol, 0, len(symbols))
	for _, symbol := range symbols {
		watched = append(watched, tradingsymbol.TradingSymbol{Symbol: symbol, Market: string(market.MarketTaiwanStock), IsWatched: true})
	}
	tradingSymbolRepository.EXPECT().FindWatched(gomock.Any()).Return(watched, nil).AnyTimes()
	for _, watchedSymbol := range watched {
		tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), watchedSymbol.Symbol).
			Return(watchedSymbol, true, nil).AnyTimes()
	}
	// Moves a millisecond each read, so the viewer throttle sees time pass between updates.
	clockMutex := sync.Mutex{}
	clockReading := taipeiFollowAt(t, "2026-09-08T10:00:00+08:00")
	clockProxy := mocks.NewMockIClockProxy(mockController)
	clockProxy.EXPECT().Now().DoAndReturn(func() time.Time {
		clockMutex.Lock()
		defer clockMutex.Unlock()
		clockReading = clockReading.Add(time.Millisecond)

		return clockReading
	}).AnyTimes()

	testBed.service = service.NewKCandleFollowService(
		liveMarketDataProxy, kCandleRepository, tradingSymbolRepository, clockProxy.Now,
		followMarketCatalog(), time.Nanosecond, quietTimeout, time.Hour, snapshotRepository, 5*time.Millisecond)
	t.Cleanup(testBed.service.Stop)

	return testBed
}

func (testBed *relayTestBed) theReplicaOnDutySaw(closePrice string, observedAt time.Time) {
	testBed.theReplicaOnDutySawMinute(time.Date(2026, 9, 8, 1, 59, 0, 0, time.UTC), closePrice, false, observedAt)
}

// theReplicaOnDutySawMinute stores what the replica on duty saw of one minute, replacing that minute's earlier sighting as the table does.
func (testBed *relayTestBed) theReplicaOnDutySawMinute(
	openTime time.Time, closePrice string, closed bool, observedAt time.Time,
) {
	testBed.mutex.Lock()
	defer testBed.mutex.Unlock()

	testBed.snapshots = slices.DeleteFunc(testBed.snapshots, func(snapshot entities.LiveKCandleSnapshot) bool {
		return snapshot.OpenTime.Equal(openTime)
	})
	testBed.snapshots = append(testBed.snapshots, entities.LiveKCandleSnapshot{
		Symbol: "2330", OpenTime: openTime,
		Open: decimal.RequireFromString("1000"), High: decimal.RequireFromString("1010"),
		Low: decimal.RequireFromString("990"), Close: decimal.RequireFromString(closePrice),
		Volume: decimal.RequireFromString("12"), Closed: closed, ObservedAt: observedAt,
	})
}

func taiwanLiveKCandle(closePrice string) vo.LiveKCandleVo {
	return vo.LiveKCandleVo{
		Symbol: "2330", OpenTime: time.Date(2026, 9, 8, 1, 59, 0, 0, time.UTC),
		Open: decimal.RequireFromString("1000"), High: decimal.RequireFromString("1010"),
		Low: decimal.RequireFromString("990"), Close: decimal.RequireFromString(closePrice),
		Volume: decimal.RequireFromString("12"),
	}
}

func nextOf[Value any](t *testing.T, values chan Value) Value {
	t.Helper()

	select {
	case value := <-values:
		return value
	case <-time.After(2 * time.Second):
		t.Fatal("nothing arrived in time")

		var nothing Value

		return nothing
	}
}

func TestTheReplicaOnDutyPassesEveryRosteredCandleOnToTheOthers(t *testing.T) {
	testBed := newRelayTestBed(t)
	require.NoError(t, testBed.service.RefreshFixedFollows(t.Context()))
	nextOf(t, testBed.sourceAsked)

	testBed.sourceFeed <- taiwanLiveKCandle("1005")

	saved := nextOf(t, testBed.savedSnapshots)
	assert.Equal(t, "2330", saved.Symbol)
	assert.Equal(t, "1005", saved.Close.String())
	assert.False(t, saved.Closed)
}

func TestAReplicaOffDutyShowsItsViewersWhatTheReplicaOnDutySaw(t *testing.T) {
	testBed := newRelayTestBed(t)
	testBed.theReplicaOnDutySaw("1007", time.Date(2026, 9, 8, 2, 0, 0, 0, time.UTC))
	require.NoError(t, testBed.service.RefreshRelayedFollows(t.Context()))

	updates, watchError := testBed.service.WatchKCandles(t.Context(), "2330")
	require.NoError(t, watchError)

	update := firstCandleUpdateFrom(t, updates)
	assert.Equal(t, "1007", update.KCandle.Close.String())
	assert.Empty(t, testBed.sourceAsked, "off duty, the source is never asked: its places belong to the replica on duty")
}

func TestARelayPassesOnlyWhatTheReplicaOnDutyHeardAgain(t *testing.T) {
	testBed := newRelayTestBed(t)
	firstSeenAt := time.Date(2026, 9, 8, 2, 0, 0, 0, time.UTC)
	testBed.theReplicaOnDutySaw("1007", firstSeenAt)
	require.NoError(t, testBed.service.RefreshRelayedFollows(t.Context()))
	updates, watchError := testBed.service.WatchKCandles(t.Context(), "2330")
	require.NoError(t, watchError)
	firstCandleUpdateFrom(t, updates)

	testBed.theReplicaOnDutySaw("1009", firstSeenAt.Add(5*time.Second))

	assert.Equal(t, "1009", firstCandleUpdateFrom(t, updates).KCandle.Close.String())
}

func TestTakingDutySwapsARelayedRosterForTheSource(t *testing.T) {
	testBed := newRelayTestBed(t)
	require.NoError(t, testBed.service.RefreshRelayedFollows(t.Context()))
	assert.Empty(t, testBed.sourceAsked)

	require.NoError(t, testBed.service.RefreshFixedFollows(t.Context()))

	assert.Equal(t, tradingsymbol.NewLiveFollowChannelVo(market.MarketTaiwanStock, []string{"2330"}).Key, nextOf(t, testBed.sourceAsked))
	assert.Equal(t, 1, testBed.service.FollowedSymbolCount())
}

func TestLeavingDutyLetsGoOfTheSourceAtOnce(t *testing.T) {
	testBed := newRelayTestBed(t)
	require.NoError(t, testBed.service.RefreshFixedFollows(t.Context()))
	channelKey := nextOf(t, testBed.sourceAsked)

	require.NoError(t, testBed.service.RefreshRelayedFollows(t.Context()))

	assert.Equal(t, channelKey, nextOf(t, testBed.sourceEnded), "the place goes back before the next replica can take it")
	assert.Equal(t, 1, testBed.service.FollowedSymbolCount())
}

// firstCandleUpdateFrom skips status updates until a candle arrives.
func firstCandleUpdateFrom(t *testing.T, updates <-chan dto.KCandleFollowUpdateDto) dto.KCandleFollowUpdateDto {
	t.Helper()

	for {
		update := firstUpdateFrom(t, updates)
		if update.Status == dto.KCandleFollowStatusForming || update.Status == dto.KCandleFollowStatusClosed {
			return update
		}
	}
}

func TestARelayedViewerIsToldWhenTheReplicaOnDutyGoesSilent(t *testing.T) {
	testBed := newRelayTestBedGoingQuietAfter(t, 50*time.Millisecond)
	testBed.theReplicaOnDutySaw("1007", time.Date(2026, 9, 8, 2, 0, 0, 0, time.UTC))
	require.NoError(t, testBed.service.RefreshRelayedFollows(t.Context()))
	updates, watchError := testBed.service.WatchKCandles(t.Context(), "2330")
	require.NoError(t, watchError)
	firstCandleUpdateFrom(t, updates)

	// The snapshot is never refreshed again, as when the replica on duty dies.
	deadline := time.After(2 * time.Second)
	for {
		select {
		case update := <-updates:
			if update.Status == dto.KCandleFollowStatusStalled {
				return
			}
		case <-deadline:
			t.Fatal("a relay that kept repeating an old candle hid that the replica on duty went silent")
		}
	}
}

func TestARelayedViewerSeesAMinuteCloseEvenWhenTheNextOneFollowsAtOnce(t *testing.T) {
	testBed := newRelayTestBed(t)
	seenAt := time.Date(2026, 9, 8, 2, 0, 0, 0, time.UTC)
	require.NoError(t, testBed.service.RefreshRelayedFollows(t.Context()))
	updates, watchError := testBed.service.WatchKCandles(t.Context(), "2330")
	require.NoError(t, watchError)

	// The source reports the closed minute and the next one in the same breath.
	testBed.theReplicaOnDutySawMinute(time.Date(2026, 9, 8, 1, 59, 0, 0, time.UTC), "1007", true, seenAt)
	testBed.theReplicaOnDutySawMinute(time.Date(2026, 9, 8, 2, 0, 0, 0, time.UTC), "1008", false,
		seenAt.Add(time.Millisecond))

	closing := firstCandleUpdateFrom(t, updates)
	assert.Equal(t, dto.KCandleFollowStatusClosed, closing.Status)
	assert.Equal(t, "1007", closing.KCandle.Close.String())
}

func TestARelayNeverPassesOnACandleFromBeforeAnOutageAsLive(t *testing.T) {
	testBed := newRelayTestBedGoingQuietAfter(t, 50*time.Millisecond)
	// Seen an hour ago, as when the replica on duty died before this replica came up.
	testBed.theReplicaOnDutySaw("1007", time.Date(2026, 9, 8, 1, 0, 0, 0, time.UTC))
	require.NoError(t, testBed.service.RefreshRelayedFollows(t.Context()))
	updates, watchError := testBed.service.WatchKCandles(t.Context(), "2330")
	require.NoError(t, watchError)

	deadline := time.After(500 * time.Millisecond)
	for {
		select {
		case update := <-updates:
			assert.NotEqual(t, dto.KCandleFollowStatusForming, update.Status, "an old candle was passed on as live")
		case <-deadline:
			return
		}
	}
}

func TestARelayPassesEachSightingOnOnlyOnce(t *testing.T) {
	testBed := newRelayTestBed(t)
	testBed.theReplicaOnDutySaw("1007", time.Date(2026, 9, 8, 2, 0, 0, 0, time.UTC))
	require.NoError(t, testBed.service.RefreshRelayedFollows(t.Context()))
	updates, watchError := testBed.service.WatchKCandles(t.Context(), "2330")
	require.NoError(t, watchError)
	firstCandleUpdateFrom(t, updates)

	deadline := time.After(200 * time.Millisecond)
	for {
		select {
		case update := <-updates:
			assert.NotEqual(t, dto.KCandleFollowStatusForming, update.Status, "the same sighting was passed on again")
		case <-deadline:
			return
		}
	}
}

func TestTheReplicaOnDutyDropsOldSnapshotsAsEachMinuteCloses(t *testing.T) {
	testBed := newRelayTestBed(t)
	require.NoError(t, testBed.service.RefreshFixedFollows(t.Context()))
	nextOf(t, testBed.sourceAsked)

	closing := taiwanLiveKCandle("1007")
	closing.Closed = true
	testBed.sourceFeed <- closing

	nextOf(t, testBed.savedSnapshots)
	cutoff := nextOf(t, testBed.trimmedBefore)
	assert.True(t, cutoff.Before(taipeiFollowAt(t, "2026-09-08T09:51:00+08:00")),
		"only snapshots older than ten minutes are dropped")
	assert.True(t, cutoff.After(taipeiFollowAt(t, "2026-09-08T09:49:00+08:00")))
}

func taiwanLiveKCandleOf(openTime time.Time, closePrice string, closed bool) vo.LiveKCandleVo {
	liveKCandle := taiwanLiveKCandle(closePrice)
	liveKCandle.OpenTime = openTime
	liveKCandle.Closed = closed

	return liveKCandle
}

// A relay must still see a minute close, even if a forming sighting of that minute arrives while the closing one waits to be stored.
func TestAFormingMinuteNeverReplacesTheClosedMinuteBeforeIt(t *testing.T) {
	testBed, openGate := newRelayTestBedWithSnapshotGate(t)
	require.NoError(t, testBed.service.RefreshFixedFollows(t.Context()))
	nextOf(t, testBed.sourceAsked)
	updates, watchError := testBed.service.WatchKCandles(t.Context(), "2330")
	require.NoError(t, watchError)

	// The first sighting holds the store busy while the rest queue up behind it.
	testBed.sourceFeed <- taiwanLiveKCandleOf(time.Date(2026, 9, 8, 1, 58, 0, 0, time.UTC), "1003", false)
	assert.Equal(t, "1003", nextOf(t, testBed.savedSnapshots).Close.String())

	testBed.sourceFeed <- taiwanLiveKCandleOf(time.Date(2026, 9, 8, 1, 59, 0, 0, time.UTC), "1007", true)
	testBed.sourceFeed <- taiwanLiveKCandleOf(time.Date(2026, 9, 8, 1, 59, 0, 0, time.UTC), "1006", false)
	testBed.sourceFeed <- taiwanLiveKCandleOf(time.Date(2026, 9, 8, 2, 0, 0, 0, time.UTC), "1008", false)
	// The feed reports one sighting at a time, so once the last reaches the viewer the earlier ones are queued.
	for firstCandleUpdateFrom(t, updates).KCandle.Close.String() != "1008" {
	}
	openGate()

	closing := nextOf(t, testBed.savedSnapshots)
	assert.True(t, closing.OpenTime.Equal(time.Date(2026, 9, 8, 1, 59, 0, 0, time.UTC)))
	assert.True(t, closing.Closed, "the closing sighting was replaced by a forming one")
	assert.Equal(t, "1007", closing.Close.String())

	next := nextOf(t, testBed.savedSnapshots)
	assert.True(t, next.OpenTime.Equal(time.Date(2026, 9, 8, 2, 0, 0, 0, time.UTC)))
	assert.False(t, next.Closed)
}

func TestOldSnapshotsAreDroppedAtMostOncePerMinute(t *testing.T) {
	testBed := newRelayTestBed(t)
	require.NoError(t, testBed.service.RefreshFixedFollows(t.Context()))
	nextOf(t, testBed.sourceAsked)

	// The clock moves a millisecond per read, so both minutes close within the same minute of observation.
	testBed.sourceFeed <- taiwanLiveKCandleOf(time.Date(2026, 9, 8, 1, 59, 0, 0, time.UTC), "1007", true)
	testBed.sourceFeed <- taiwanLiveKCandleOf(time.Date(2026, 9, 8, 2, 0, 0, 0, time.UTC), "1008", true)
	nextOf(t, testBed.savedSnapshots)
	nextOf(t, testBed.savedSnapshots)

	nextOf(t, testBed.trimmedBefore)
	select {
	case <-testBed.trimmedBefore:
		t.Fatal("old snapshots were dropped twice within one minute")
	case <-time.After(300 * time.Millisecond):
	}
}

func TestRosteredViewersSeeCandlesWhileSnapshotsAreSlow(t *testing.T) {
	testBed, _ := newRelayTestBedWithSnapshotGate(t)
	require.NoError(t, testBed.service.RefreshFixedFollows(t.Context()))
	nextOf(t, testBed.sourceAsked)
	updates, watchError := testBed.service.WatchKCandles(t.Context(), "2330")
	require.NoError(t, watchError)

	testBed.sourceFeed <- taiwanLiveKCandle("1005")
	nextOf(t, testBed.savedSnapshots)
	testBed.sourceFeed <- taiwanLiveKCandle("1006")

	select {
	case update := <-updates:
		assert.Equal(t, "1005", update.KCandle.Close.String())
	case <-time.After(time.Second):
		t.Fatal("a slow snapshot store held up the viewer")
	}
	select {
	case update := <-updates:
		assert.Equal(t, "1006", update.KCandle.Close.String(), "the viewer saw the next sighting while the store was still busy")
	case <-time.After(time.Second):
		t.Fatal("a slow snapshot store held up the viewer")
	}
}

// theReplicaOnDutyCommitted adds one written snapshot to the table, replacing that symbol's earlier sighting of the same minute.
func (testBed *relayTestBed) theReplicaOnDutyCommitted(committed entities.LiveKCandleSnapshot) {
	testBed.mutex.Lock()
	defer testBed.mutex.Unlock()

	testBed.snapshots = slices.DeleteFunc(testBed.snapshots, func(snapshot entities.LiveKCandleSnapshot) bool {
		return snapshot.Symbol == committed.Symbol && snapshot.OpenTime.Equal(committed.OpenTime)
	})
	testBed.snapshots = append(testBed.snapshots, committed)
}

// A relay reads past the newest sighting it passed on, so the replica on duty must write sightings in the order it saw them,
// or a minute that closed while another symbol's minute was re-sighted is skipped for good.
func TestSnapshotsAreWrittenInTheOrderTheyWereSeenSoARelayMissesNoClose(t *testing.T) {
	onDuty, openGate := newRelayTestBedWithSnapshotGate(t, "2330", "2317")
	require.NoError(t, onDuty.service.RefreshFixedFollows(t.Context()))
	nextOf(t, onDuty.sourceAsked)
	onDutyUpdates, watchError := onDuty.service.WatchKCandles(t.Context(), "2330")
	require.NoError(t, watchError)

	minuteOf := func(symbol string, minute int, closePrice string, closed bool) vo.LiveKCandleVo {
		liveKCandle := taiwanLiveKCandleOf(time.Date(2026, 9, 8, 1, minute, 0, 0, time.UTC), closePrice, closed)
		liveKCandle.Symbol = symbol

		return liveKCandle
	}

	// The first sighting holds the store busy while the rest queue up behind it.
	onDuty.sourceFeed <- minuteOf("2330", 58, "1003", false)
	written := []entities.LiveKCandleSnapshot{nextOf(t, onDuty.savedSnapshots)}

	onDuty.sourceFeed <- minuteOf("2330", 59, "1005", false)
	onDuty.sourceFeed <- minuteOf("2317", 58, "1004", true)
	onDuty.sourceFeed <- minuteOf("2330", 59, "1009", false)
	// The feed reports one sighting at a time, so once the last reaches the viewer the earlier ones are queued.
	for firstCandleUpdateFrom(t, onDutyUpdates).KCandle.Close.String() != "1009" {
	}
	openGate()
	written = append(written, nextOf(t, onDuty.savedSnapshots), nextOf(t, onDuty.savedSnapshots))

	for index := 1; index < len(written); index++ {
		assert.False(t, written[index].ObservedAt.Before(written[index-1].ObservedAt),
			"%s %s was written after a later sighting", written[index].Symbol, written[index].OpenTime)
	}

	// A replica off duty reads the table between every write, as a relay poll may.
	offDuty := newRelayTestBedWith(t, time.Hour, nil, "2330", "2317")
	require.NoError(t, offDuty.service.RefreshRelayedFollows(t.Context()))
	offDutyUpdates := map[string]<-chan dto.KCandleFollowUpdateDto{}
	for _, symbol := range []string{"2330", "2317"} {
		updates, offDutyWatchError := offDuty.service.WatchKCandles(t.Context(), symbol)
		require.NoError(t, offDutyWatchError)
		offDutyUpdates[symbol] = updates
	}
	for _, snapshot := range written {
		offDuty.theReplicaOnDutyCommitted(snapshot)

		select {
		case update := <-offDutyUpdates[snapshot.Symbol]:
			assert.Equal(t, snapshot.Close.String(), update.KCandle.Close.String())
			assert.Equal(t, snapshot.Closed, update.Status == dto.KCandleFollowStatusClosed)
		case <-time.After(time.Second):
			t.Fatalf("the replica off duty never passed on %s %s (closed: %v)",
				snapshot.Symbol, snapshot.OpenTime, snapshot.Closed)
		}
	}
}
