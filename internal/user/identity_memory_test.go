package user

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestUserIdentityMemoryCachesActivatedUsersAndNeverCachesPendingOrMissing(t *testing.T) {
	baseTime := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

	t.Run("activated user hits cache until TTL expires", func(t *testing.T) {
		currentTime := baseTime
		now := func() time.Time { return currentTime }

		memory := NewUserIdentityMemory(now, 30*time.Second, 100)
		fetchCount := 0
		fetch := func(context.Context) (User, error) {
			fetchCount++
			return User{
				ID:            7,
				Email:         "alice@example.com",
				PasswordProof: "must-not-be-retained",
				IsEnabled:     true,
				IsAdmin:       true,
			}, nil
		}

		firstUser, firstError := memory.RecallOrFetch(t.Context(), 7, fetch)
		require.NoError(t, firstError)
		assert.Equal(t, uint(7), firstUser.ID)
		assert.Equal(t, "alice@example.com", firstUser.Email)
		assert.True(t, firstUser.IsEnabled)
		assert.True(t, firstUser.IsAdmin)
		assert.Empty(t, firstUser.PasswordProof)

		currentTime = baseTime.Add(29 * time.Second)
		secondUser, secondError := memory.RecallOrFetch(t.Context(), 7, fetch)
		require.NoError(t, secondError)
		assert.Equal(t, firstUser, secondUser)
		assert.Equal(t, 1, fetchCount)

		// At TTL boundary, cache expires and fetches fresh from storage.
		currentTime = baseTime.Add(30 * time.Second)
		_, thirdError := memory.RecallOrFetch(t.Context(), 7, fetch)
		require.NoError(t, thirdError)
		assert.Equal(t, 2, fetchCount)
	})

	t.Run("pending user IsEnabled=false is never cached so activation takes effect immediately", func(t *testing.T) {
		now := func() time.Time { return baseTime }

		memory := NewUserIdentityMemory(now, 30*time.Second, 100)
		activated := false
		fetchCount := 0
		fetch := func(context.Context) (User, error) {
			fetchCount++
			return User{ID: 7, Email: "pending@example.com", IsEnabled: activated}, nil
		}

		pendingUser, pendingError := memory.RecallOrFetch(t.Context(), 7, fetch)
		require.NoError(t, pendingError)
		assert.False(t, pendingUser.IsEnabled)

		activated = true
		activeUser, activeError := memory.RecallOrFetch(t.Context(), 7, fetch)
		require.NoError(t, activeError)
		assert.True(t, activeUser.IsEnabled)
		assert.Equal(t, 2, fetchCount)
	})

	t.Run("ErrUserNotFound is never cached", func(t *testing.T) {
		now := func() time.Time { return baseTime }

		memory := NewUserIdentityMemory(now, 30*time.Second, 100)
		fetchCount := 0
		fetch := func(context.Context) (User, error) {
			fetchCount++
			return User{}, ErrUserNotFound
		}

		_, firstError := memory.RecallOrFetch(t.Context(), 99, fetch)
		require.ErrorIs(t, firstError, ErrUserNotFound)
		_, secondError := memory.RecallOrFetch(t.Context(), 99, fetch)
		require.ErrorIs(t, secondError, ErrUserNotFound)
		assert.Equal(t, 2, fetchCount)
	})

	t.Run("zero TTL disables caching", func(t *testing.T) {
		memory := NewUserIdentityMemory(nil, 0, 100)
		fetchCount := 0
		fetch := func(context.Context) (User, error) {
			fetchCount++
			return User{ID: 7, Email: "alice@example.com", IsEnabled: true}, nil
		}

		_, firstError := memory.RecallOrFetch(t.Context(), 7, fetch)
		require.NoError(t, firstError)
		_, secondError := memory.RecallOrFetch(t.Context(), 7, fetch)
		require.NoError(t, secondError)
		assert.Equal(t, 2, fetchCount)
	})
}

func TestUserIdentityMemoryCoalescesConcurrentMissesAndIsolatesCancellation(t *testing.T) {
	baseTime := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

	t.Run("N concurrent misses trigger exactly one DB fetch", func(t *testing.T) {
		now := func() time.Time { return baseTime }

		memory := NewUserIdentityMemory(now, 30*time.Second, 100)
		started := make(chan struct{})
		release := make(chan struct{})
		var fetchCount atomic.Int32

		fetch := func(context.Context) (User, error) {
			if fetchCount.Add(1) == 1 {
				close(started)
			}
			<-release
			return User{ID: 7, Email: "alice@example.com", IsEnabled: true}, nil
		}

		const callerCount = 12
		var waitGroup sync.WaitGroup
		results := make([]User, callerCount)
		errorsObserved := make([]error, callerCount)

		for index := range callerCount {
			waitGroup.Add(1)
			go func(slot int) {
				defer waitGroup.Done()
				results[slot], errorsObserved[slot] = memory.RecallOrFetch(t.Context(), 7, fetch)
			}(index)
		}

		<-started
		time.Sleep(20 * time.Millisecond)
		close(release)
		waitGroup.Wait()

		assert.Equal(t, int32(1), fetchCount.Load())
		for index := range callerCount {
			require.NoError(t, errorsObserved[index])
			assert.Equal(t, uint(7), results[index].ID)
		}
	})

	t.Run("canceling the leader caller does not fail sibling waiters", func(t *testing.T) {
		now := func() time.Time { return baseTime }

		memory := NewUserIdentityMemory(now, 30*time.Second, 100)
		leaderStarted := make(chan struct{})
		releaseFetch := make(chan struct{})
		var fetchCount atomic.Int32

		fetch := func(fetchContext context.Context) (User, error) {
			fetchCount.Add(1)
			close(leaderStarted)
			select {
			case <-releaseFetch:
				return User{ID: 7, Email: "alice@example.com", IsEnabled: true}, nil
			case <-fetchContext.Done():
				return User{}, fetchContext.Err()
			}
		}

		leaderContext, cancelLeader := context.WithCancel(t.Context())
		leaderDone := make(chan error, 1)
		go func() {
			_, err := memory.RecallOrFetch(leaderContext, 7, fetch)
			leaderDone <- err
		}()
		<-leaderStarted

		waiterResult := make(chan User, 1)
		waiterError := make(chan error, 1)
		go func() {
			user, err := memory.RecallOrFetch(t.Context(), 7, fetch)
			waiterResult <- user
			waiterError <- err
		}()
		time.Sleep(20 * time.Millisecond)

		// Cancel the leader while the detached DB fetch is still running.
		cancelLeader()
		require.ErrorIs(t, <-leaderDone, context.Canceled)

		close(releaseFetch)
		require.NoError(t, <-waiterError)
		assert.Equal(t, uint(7), (<-waiterResult).ID)
		assert.Equal(t, int32(1), fetchCount.Load())
	})
}

func TestUserIdentityMemoryRePanicsInTheCallerWhenTheLookupPanics(t *testing.T) {
	now := func() time.Time { return time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC) }
	memory := NewUserIdentityMemory(now, 30*time.Second, 100)
	fetchCount := 0
	fetch := func(context.Context) (User, error) {
		fetchCount++
		panic("storage is gone")
	}

	assert.PanicsWithValue(t, "storage is gone", func() {
		_, _ = memory.RecallOrFetch(t.Context(), 7, fetch)
	})
	// A panicked lookup is never remembered, so the next caller asks storage again.
	assert.Panics(t, func() {
		_, _ = memory.RecallOrFetch(t.Context(), 7, fetch)
	})
	assert.Equal(t, 2, fetchCount)
}

func TestUserIdentityMemoryStaysWithinItsCapacity(t *testing.T) {
	baseTime := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	currentTime := baseTime
	memory := NewUserIdentityMemory(func() time.Time { return currentTime }, 30*time.Second, 2)
	fetchCount := map[uint]int{}
	recall := func(userID uint) {
		_, recallError := memory.RecallOrFetch(t.Context(), userID, func(context.Context) (User, error) {
			fetchCount[userID]++

			return User{ID: userID, IsEnabled: true}, nil
		})
		require.NoError(t, recallError)
	}

	recall(1)
	currentTime = baseTime.Add(20 * time.Second)
	recall(2)

	// User 1 has expired by now, so remembering user 3 costs user 2 nothing.
	currentTime = baseTime.Add(31 * time.Second)
	recall(3)
	recall(2)
	recall(3)
	assert.Equal(t, map[uint]int{1: 1, 2: 1, 3: 1}, fetchCount)

	// Nobody has expired, so remembering user 4 makes one of the other two forgotten.
	recall(4)
	recall(4)
	assert.Equal(t, 1, fetchCount[4])
	recall(2)
	recall(3)
	assert.Greater(t, fetchCount[2]+fetchCount[3], 2)
}

func TestUserIdentityMemoryLooksNothingUpForACallerWhoHasLeft(t *testing.T) {
	memory := NewUserIdentityMemory(time.Now, 30*time.Second, 100)
	executionContext, leave := context.WithCancel(t.Context())
	leave()

	_, recallError := memory.RecallOrFetch(executionContext, 7, func(context.Context) (User, error) {
		t.Error("nobody is waiting for this lookup")

		return User{}, nil
	})

	require.ErrorIs(t, recallError, context.Canceled)
}

func TestAnAbsentUserIdentityMemoryRemembersNothing(t *testing.T) {
	var memory *UserIdentityMemory
	fetchCount := 0
	for range 2 {
		_, recallError := memory.RecallOrFetch(t.Context(), 7, func(context.Context) (User, error) {
			fetchCount++

			return User{ID: 7, IsEnabled: true}, nil
		})
		require.NoError(t, recallError)
	}

	assert.NotPanics(t, func() { memory.Forget(7) })
	assert.Equal(t, 2, fetchCount)
}

func TestUserIdentityMemoryIsSharedByIdentifyingAndSigningIn(t *testing.T) {
	baseTime := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	sessionLifetimes := SessionLifetimesVo{
		AccessToken:  15 * time.Minute,
		RefreshToken: 30 * 24 * time.Hour,
	}
	activationPolicy := AccountActivationPolicyVo{
		RequestMailbox: "ops@example.com",
		SubjectPrefix:  "activation",
	}
	lockoutPolicy := SignInLockoutPolicyVo{
		FailureThreshold: 3,
		LockoutDuration:  7 * 24 * time.Hour,
	}

	t.Run("IdentifyActivatedWebUser calls ClaimsOf once and never calls UserIdentifiedBy", func(t *testing.T) {
		mockController := gomock.NewController(t)
		userRepository := NewMockUserRepository(mockController)
		accessTokenProxy := NewMockAccessTokenProxy(mockController)
		now := func() time.Time { return baseTime }

		memory := NewUserIdentityMemory(now, 30*time.Second, 100)
		authenticationUseCase := NewAuthenticationUseCase(userRepository, accessTokenProxy, activationPolicy, memory)

		accessTokenProxy.EXPECT().ClaimsOf("web-jwt").Return(AccessTokenClaimsVo{
			UserID:    7,
			ExpiresAt: baseTime.Add(15 * time.Minute),
		}, nil).Times(1)
		// UserIdentifiedBy is deliberately NOT expected; calling it would fail the mock.
		userRepository.EXPECT().FindOne(gomock.Any(), uint(7)).
			Return(User{ID: 7, Email: "alice@example.com", IsEnabled: true}, nil).Times(1)

		userDto, identifyError := authenticationUseCase.IdentifyActivatedWebUser(t.Context(), "web-jwt")
		require.NoError(t, identifyError)
		assert.Equal(t, uint(7), userDto.ID)
	})

	t.Run("ChangePassword bypasses cache and invalidates remembered identity", func(t *testing.T) {
		mockController := gomock.NewController(t)
		userRepository := NewMockUserRepository(mockController)
		passwordProofProxy := NewMockPasswordProofProxy(mockController)
		accessTokenProxy := NewMockAccessTokenProxy(mockController)
		now := func() time.Time { return baseTime }

		memory := NewUserIdentityMemory(now, 30*time.Second, 100)
		userUseCase := NewUserUseCase(
			userRepository,
			NewMockSessionRepository(mockController),
			passwordProofProxy,
			accessTokenProxy,
			NewMockRefreshTokenProxy(mockController),
			now,
			sessionLifetimes,
			activationPolicy,
			lockoutPolicy,
			memory,
		)
		authenticationUseCase := NewAuthenticationUseCase(userRepository, accessTokenProxy, activationPolicy, memory)

		storedUser := User{
			ID:            7,
			Email:         "alice@example.com",
			PasswordProof: "old-proof",
			IsEnabled:     true,
		}
		accessTokenProxy.EXPECT().UserIdentifiedBy("web-jwt").Return(uint(7), nil).Times(2)
		// 1) Initial IdentifyActivatedUser populates cache;
		// 2) ChangePassword MUST bypass cache to read fresh PasswordProof;
		// 3) IdentifyActivatedUser after ChangePassword MUST miss cache because ChangePassword called Forget.
		userRepository.EXPECT().FindOne(gomock.Any(), uint(7)).Return(storedUser, nil).Times(3)
		passwordProofProxy.EXPECT().Matches("CurrentPass123!", "old-proof").Return(true).Times(1)
		passwordProofProxy.EXPECT().Prove("NewStrongPass123!").Return("new-proof", nil).Times(1)
		userRepository.EXPECT().ChangePasswordProof(gomock.Any(), uint(7), "new-proof").Return(nil).Times(1)

		_, err := authenticationUseCase.IdentifyActivatedUser(t.Context(), "web-jwt")
		require.NoError(t, err)

		err = userUseCase.ChangePassword(t.Context(), 7, PasswordChangeDto{
			CurrentPassword: "CurrentPass123!",
			NewPassword:     "NewStrongPass123!",
		})
		require.NoError(t, err)

		_, err = authenticationUseCase.IdentifyActivatedUser(t.Context(), "web-jwt")
		require.NoError(t, err)
	})

	t.Run("failed SignIn lockout retry bypasses cache", func(t *testing.T) {
		mockController := gomock.NewController(t)
		userRepository := NewMockUserRepository(mockController)
		passwordProofProxy := NewMockPasswordProofProxy(mockController)
		accessTokenProxy := NewMockAccessTokenProxy(mockController)
		now := func() time.Time { return baseTime }

		memory := NewUserIdentityMemory(now, 30*time.Second, 100)
		userUseCase := NewUserUseCase(
			userRepository,
			NewMockSessionRepository(mockController),
			passwordProofProxy,
			accessTokenProxy,
			NewMockRefreshTokenProxy(mockController),
			now,
			sessionLifetimes,
			activationPolicy,
			lockoutPolicy,
			memory,
		)
		authenticationUseCase := NewAuthenticationUseCase(userRepository, accessTokenProxy, activationPolicy, memory)

		storedUser := User{
			ID:                7,
			Email:             "alice@example.com",
			PasswordProof:     "stored-proof",
			IsEnabled:         true,
			FailedSignInCount: 0,
		}
		reloadedUser := User{
			ID:                7,
			Email:             "alice@example.com",
			PasswordProof:     "stored-proof",
			IsEnabled:         true,
			FailedSignInCount: 1,
		}

		// Warm cache first via IdentifyActivatedUser.
		accessTokenProxy.EXPECT().UserIdentifiedBy("web-jwt").Return(uint(7), nil).Times(1)
		gomock.InOrder(
			userRepository.EXPECT().FindOne(gomock.Any(), uint(7)).Return(storedUser, nil).Times(1),
			userRepository.EXPECT().FindOneByEmail(gomock.Any(), "alice@example.com").Return(storedUser, nil).Times(1),
			passwordProofProxy.EXPECT().Matches("wrong-password", "stored-proof").Return(false).Times(1),
			userRepository.EXPECT().SaveSignInLockoutState(gomock.Any(), uint(7), 0, gomock.Any()).
				Return(ErrSignInLockoutStateStale).Times(1),
			// countFailedSignIn MUST reload fresh lockout count directly from userRepository (not cached zero).
			userRepository.EXPECT().FindOne(gomock.Any(), uint(7)).Return(reloadedUser, nil).Times(1),
			userRepository.EXPECT().SaveSignInLockoutState(gomock.Any(), uint(7), 1, gomock.Any()).
				Return(nil).Times(1),
		)

		_, err := authenticationUseCase.IdentifyActivatedUser(t.Context(), "web-jwt")
		require.NoError(t, err)

		_, signInError := userUseCase.SignIn(t.Context(), SignInDto{
			Email:    "alice@example.com",
			Password: "wrong-password",
		})
		require.ErrorIs(t, signInError, ErrCredentialsRejected)
	})
}
