package replica

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const leadershipReplicaName = "go-trading-7d9f-abcde"

var (
	renewedAt        = time.Date(2026, 10, 2, 8, 0, 0, 0, time.UTC)
	renewedAtPlus24s = time.Date(2026, 10, 2, 8, 0, 24, 0, time.UTC)
	renewedAtPlus25s = time.Date(2026, 10, 2, 8, 0, 25, 0, time.UTC)
	renewedAtPlus26s = time.Date(2026, 10, 2, 8, 0, 26, 0, time.UTC)
	leaseStoredUntil = time.Date(2026, 10, 2, 8, 0, 30, 0, time.UTC)
	errLeaseStorage  = errors.New("storage unavailable")
)

type jobLeadershipUseCaseUnderTest struct {
	jobLeadershipUseCase         *JobLeadershipUseCase
	jobLeadershipLeaseRepository *MockJobLeadershipLeaseRepository
	clock                        *movableClock
}

// movableClock lets a test ask "is it still on duty" at a later moment without sleeping.
type movableClock struct {
	now time.Time
}

func newJobLeadershipUseCaseUnderTest(t *testing.T) jobLeadershipUseCaseUnderTest {
	jobLeadershipLeaseRepository := NewMockJobLeadershipLeaseRepository(t)
	clock := &movableClock{now: renewedAt}

	return jobLeadershipUseCaseUnderTest{
		jobLeadershipUseCase: NewJobLeadershipUseCase(
			jobLeadershipLeaseRepository, func() time.Time { return clock.now },
			NewJobLeadershipTermDomain(30*time.Second, 5*time.Second), leadershipReplicaName),
		jobLeadershipLeaseRepository: jobLeadershipLeaseRepository,
		clock:                        clock,
	}
}

func TestJobLeadershipUseCaseTrustsTheDutyUntilJustBeforeTheLeaseEnds(t *testing.T) {
	testCases := []struct {
		name          string
		askedAt       time.Time
		expectedReply bool
	}{
		{name: "twenty-four seconds after renewing it is still on duty", askedAt: renewedAtPlus24s, expectedReply: true},
		{name: "at exactly twenty-five seconds it has already let go", askedAt: renewedAtPlus25s, expectedReply: false},
		{name: "twenty-six seconds after renewing it is no longer on duty", askedAt: renewedAtPlus26s, expectedReply: false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newJobLeadershipUseCaseUnderTest(t)
			underTest.jobLeadershipLeaseRepository.EXPECT().
				Acquire(mock.Anything, mock.Anything, leadershipReplicaName, renewedAt, leaseStoredUntil).
				Return(true, nil).Once()

			_, renewError := underTest.jobLeadershipUseCase.RenewLeadership(t.Context())
			require.NoError(t, renewError)
			underTest.clock.now = testCase.askedAt

			assert.Equal(t, testCase.expectedReply, underTest.jobLeadershipUseCase.IsLeader())
		})
	}
}

func TestJobLeadershipUseCaseRenewal(t *testing.T) {
	testCases := []struct {
		name           string
		previouslyHeld bool
		acquired       bool
		acquireError   error
		expectedLeader bool
		expectedChange JobLeadershipChangeDto
	}{
		{
			name: "a replica that wins becomes the leader", previouslyHeld: false, acquired: true,
			expectedLeader: true, expectedChange: JobLeadershipChangeDto{Gained: true},
		},
		{
			name: "a replica that loses to the holder is not the leader", previouslyHeld: false, acquired: false,
			expectedLeader: false, expectedChange: JobLeadershipChangeDto{},
		},
		{
			name: "a leader still holding it reports no change", previouslyHeld: true, acquired: true,
			expectedLeader: true, expectedChange: JobLeadershipChangeDto{},
		},
		{
			name: "a leader that is outbid reports the loss", previouslyHeld: true, acquired: false,
			expectedLeader: false, expectedChange: JobLeadershipChangeDto{Lost: true},
		},
		{
			name: "a leader whose renewal fails keeps the duty until its last renewal runs out", previouslyHeld: true,
			acquireError: errLeaseStorage, expectedLeader: true, expectedChange: JobLeadershipChangeDto{},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newJobLeadershipUseCaseUnderTest(t)
			if testCase.previouslyHeld {
				underTest.jobLeadershipLeaseRepository.EXPECT().
					Acquire(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
					Return(true, nil).Once()
				_, _ = underTest.jobLeadershipUseCase.RenewLeadership(t.Context())
			}
			underTest.jobLeadershipLeaseRepository.EXPECT().
				Acquire(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				Return(testCase.acquired, testCase.acquireError).Once()

			change, renewError := underTest.jobLeadershipUseCase.RenewLeadership(t.Context())

			assert.ErrorIs(t, renewError, testCase.acquireError)
			assert.Equal(t, testCase.expectedChange, change)
			assert.Equal(t, testCase.expectedLeader, underTest.jobLeadershipUseCase.IsLeader())
		})
	}
}

func TestJobLeadershipUseCaseReleaseGivesTheDutyBack(t *testing.T) {
	underTest := newJobLeadershipUseCaseUnderTest(t)
	underTest.jobLeadershipLeaseRepository.EXPECT().
		Acquire(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(true, nil).Once()
	_, _ = underTest.jobLeadershipUseCase.RenewLeadership(t.Context())
	underTest.jobLeadershipLeaseRepository.EXPECT().
		Release(mock.Anything, mock.Anything, leadershipReplicaName).Return(nil).Once()

	released, releaseError := underTest.jobLeadershipUseCase.ReleaseLeadership(t.Context())

	require.NoError(t, releaseError)
	assert.True(t, released)
	assert.False(t, underTest.jobLeadershipUseCase.IsLeader())
}

func TestJobLeadershipUseCaseReleaseDoesNothingWhenNeverOnDuty(t *testing.T) {
	underTest := newJobLeadershipUseCaseUnderTest(t)
	// No Release expectation: the mock fails the test if it is called.

	released, releaseError := underTest.jobLeadershipUseCase.ReleaseLeadership(t.Context())

	require.NoError(t, releaseError)
	assert.False(t, released)
}

func TestJobLeadershipUseCaseAFailedRenewalAfterTheCutoffReportsTheLoss(t *testing.T) {
	underTest := newJobLeadershipUseCaseUnderTest(t)
	underTest.jobLeadershipLeaseRepository.EXPECT().
		Acquire(mock.Anything, mock.Anything, mock.Anything, renewedAt, mock.Anything).Return(true, nil).Once()
	_, _ = underTest.jobLeadershipUseCase.RenewLeadership(t.Context())
	underTest.clock.now = renewedAtPlus26s
	underTest.jobLeadershipLeaseRepository.EXPECT().
		Acquire(mock.Anything, mock.Anything, mock.Anything, renewedAtPlus26s, mock.Anything).Return(false, errLeaseStorage).Once()

	change, renewError := underTest.jobLeadershipUseCase.RenewLeadership(t.Context())

	assert.ErrorIs(t, renewError, errLeaseStorage)
	assert.Equal(t, JobLeadershipChangeDto{Lost: true}, change)
	assert.False(t, underTest.jobLeadershipUseCase.IsLeader())
}

func TestJobLeadershipUseCaseAFailedRenewalNeverExtendsTheDuty(t *testing.T) {
	underTest := newJobLeadershipUseCaseUnderTest(t)
	underTest.jobLeadershipLeaseRepository.EXPECT().
		Acquire(mock.Anything, mock.Anything, mock.Anything, renewedAt, mock.Anything).Return(true, nil).Once()
	_, _ = underTest.jobLeadershipUseCase.RenewLeadership(t.Context())
	underTest.clock.now = renewedAtPlus24s
	underTest.jobLeadershipLeaseRepository.EXPECT().
		Acquire(mock.Anything, mock.Anything, mock.Anything, renewedAtPlus24s, mock.Anything).Return(false, errLeaseStorage).Once()
	_, _ = underTest.jobLeadershipUseCase.RenewLeadership(t.Context())

	underTest.clock.now = renewedAtPlus26s

	assert.False(t, underTest.jobLeadershipUseCase.IsLeader(),
		"the failed renewal at 24 seconds must not move the cutoff past 25")
}

func TestJobLeadershipUseCaseWinningTheDutyBackAfterItRanOutIsAGain(t *testing.T) {
	underTest := newJobLeadershipUseCaseUnderTest(t)
	underTest.jobLeadershipLeaseRepository.EXPECT().
		Acquire(mock.Anything, mock.Anything, mock.Anything, renewedAt, mock.Anything).Return(true, nil).Once()
	_, _ = underTest.jobLeadershipUseCase.RenewLeadership(t.Context())
	underTest.clock.now = renewedAtPlus26s
	underTest.jobLeadershipLeaseRepository.EXPECT().
		Acquire(mock.Anything, mock.Anything, mock.Anything, renewedAtPlus26s, mock.Anything).Return(false, errLeaseStorage).Once()
	_, _ = underTest.jobLeadershipUseCase.RenewLeadership(t.Context())
	wonBackAt := renewedAtPlus26s.Add(10 * time.Second)
	underTest.clock.now = wonBackAt
	underTest.jobLeadershipLeaseRepository.EXPECT().
		Acquire(mock.Anything, mock.Anything, mock.Anything, wonBackAt, mock.Anything).Return(true, nil).Once()

	change, renewError := underTest.jobLeadershipUseCase.RenewLeadership(t.Context())

	require.NoError(t, renewError)
	assert.Equal(t, JobLeadershipChangeDto{Gained: true}, change)
}
