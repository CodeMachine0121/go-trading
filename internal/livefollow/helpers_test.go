package livefollow

import (
	"log"
	"strings"
	"sync"
	"testing"

	"go.uber.org/mock/gomock"
)

// allowingSnapshots is a snapshot store that accepts every live candle passed on and has none to relay.
func allowingSnapshots(t *testing.T) *MockLiveKCandleSnapshotRepository {
	t.Helper()

	snapshotRepository := NewMockLiveKCandleSnapshotRepository(gomock.NewController(t))
	snapshotRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil).AnyTimes()
	snapshotRepository.EXPECT().FindObservedAfter(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	snapshotRepository.EXPECT().DeleteObservedBefore(gomock.Any(), gomock.Any()).Return(nil).AnyTimes()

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

func (recorder *logRecorder) Write(line []byte) (int, error) {
	recorder.mutex.Lock()
	defer recorder.mutex.Unlock()

	return recorder.logged.Write(line)
}

func (recorder *logRecorder) text() string {
	recorder.mutex.Lock()
	defer recorder.mutex.Unlock()

	return recorder.logged.String()
}
