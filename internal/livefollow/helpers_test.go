package livefollow

import (
	"log"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/mock"
)

// allowingSnapshots is a snapshot store that accepts every live candle passed on and has none to relay.
func allowingSnapshots(t *testing.T) *MockLiveKCandleSnapshotRepository {
	t.Helper()

	snapshotRepository := NewMockLiveKCandleSnapshotRepository(t)
	snapshotRepository.EXPECT().Save(mock.Anything, mock.Anything).Return(nil).Maybe()
	snapshotRepository.EXPECT().ListObservedAfter(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Maybe()
	snapshotRepository.EXPECT().DeleteObservedBefore(mock.Anything, mock.Anything).Return(nil).Maybe()

	return snapshotRepository
}

// logRecorder collects what is logged from any goroutine.
type logRecorder struct {
	mutex  sync.Mutex
	logged strings.Builder
}

// recordLog keeps what is logged until the test ends.
func recordLog(t *testing.T) *logRecorder {
	t.Helper()

	recorder, previousOutput := &logRecorder{}, log.Writer()
	log.SetOutput(recorder)
	t.Cleanup(func() { log.SetOutput(previousOutput) })

	return recorder
}

func (l *logRecorder) Write(line []byte) (int, error) {
	l.mutex.Lock()
	defer l.mutex.Unlock()

	return l.logged.Write(line)
}

func (l *logRecorder) text() string {
	l.mutex.Lock()
	defer l.mutex.Unlock()

	return l.logged.String()
}
