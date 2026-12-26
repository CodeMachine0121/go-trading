package livefollow

import (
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
