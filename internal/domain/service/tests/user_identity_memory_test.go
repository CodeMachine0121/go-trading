package service_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
)

func TestUserIdentityMemoryCachesActivatedUsersAndNeverCachesPendingOrMissing(t *testing.T) {
	baseTime := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

	t.Run("activated user hits cache until TTL expires", func(t *testing.T) {
		mockController := gomock.NewController(t)
		clockProxy := mocks.NewMockIClockProxy(mockController)
		currentTime := baseTime
		clockProxy.EXPECT().Now().DoAndReturn(func() time.Time { return currentTime }).AnyTimes()

		memory := service.NewUserIdentityMemory(clockProxy, 30*time.Second, 100)
		fetchCount := 0
		fetch := func(context.Context) (entities.User, error) {
			fetchCount++
			return entities.User{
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
		mockController := gomock.NewController(t)
		clockProxy := mocks.NewMockIClockProxy(mockController)
		clockProxy.EXPECT().Now().Return(baseTime).AnyTimes()

		memory := service.NewUserIdentityMemory(clockProxy, 30*time.Second, 100)
		activated := false
		fetchCount := 0
		fetch := func(context.Context) (entities.User, error) {
			fetchCount++
			return entities.User{ID: 7, Email: "pending@example.com", IsEnabled: activated}, nil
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
		mockController := gomock.NewController(t)
		clockProxy := mocks.NewMockIClockProxy(mockController)
		clockProxy.EXPECT().Now().Return(baseTime).AnyTimes()

		memory := service.NewUserIdentityMemory(clockProxy, 30*time.Second, 100)
		fetchCount := 0
		fetch := func(context.Context) (entities.User, error) {
			fetchCount++
			return entities.User{}, domains.ErrUserNotFound
		}

		_, firstError := memory.RecallOrFetch(t.Context(), 99, fetch)
		require.ErrorIs(t, firstError, domains.ErrUserNotFound)
		_, secondError := memory.RecallOrFetch(t.Context(), 99, fetch)
		require.ErrorIs(t, secondError, domains.ErrUserNotFound)
		assert.Equal(t, 2, fetchCount)
	})

	t.Run("zero TTL disables caching", func(t *testing.T) {
		mockController := gomock.NewController(t)
		clockProxy := mocks.NewMockIClockProxy(mockController)

		memory := service.NewUserIdentityMemory(clockProxy, 0, 100)
		fetchCount := 0
		fetch := func(context.Context) (entities.User, error) {
			fetchCount++
			return entities.User{ID: 7, Email: "alice@example.com", IsEnabled: true}, nil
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
		mockController := gomock.NewController(t)
		clockProxy := mocks.NewMockIClockProxy(mockController)
		clockProxy.EXPECT().Now().Return(baseTime).AnyTimes()

		memory := service.NewUserIdentityMemory(clockProxy, 30*time.Second, 100)
		started := make(chan struct{})
		release := make(chan struct{})
		var fetchCount atomic.Int32

		fetch := func(context.Context) (entities.User, error) {
			if fetchCount.Add(1) == 1 {
				close(started)
			}
			<-release
			return entities.User{ID: 7, Email: "alice@example.com", IsEnabled: true}, nil
		}

		const callerCount = 12
		var waitGroup sync.WaitGroup
		results := make([]entities.User, callerCount)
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
		mockController := gomock.NewController(t)
		clockProxy := mocks.NewMockIClockProxy(mockController)
		clockProxy.EXPECT().Now().Return(baseTime).AnyTimes()

		memory := service.NewUserIdentityMemory(clockProxy, 30*time.Second, 100)
		leaderStarted := make(chan struct{})
		releaseFetch := make(chan struct{})
		var fetchCount atomic.Int32

		fetch := func(fetchContext context.Context) (entities.User, error) {
			fetchCount.Add(1)
			close(leaderStarted)
			select {
			case <-releaseFetch:
				return entities.User{ID: 7, Email: "alice@example.com", IsEnabled: true}, nil
			case <-fetchContext.Done():
				return entities.User{}, fetchContext.Err()
			}
		}

		leaderContext, cancelLeader := context.WithCancel(t.Context())
		leaderDone := make(chan error, 1)
		go func() {
			_, err := memory.RecallOrFetch(leaderContext, 7, fetch)
			leaderDone <- err
		}()
		<-leaderStarted

		waiterResult := make(chan entities.User, 1)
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
	mockController := gomock.NewController(t)
	clockProxy := mocks.NewMockIClockProxy(mockController)
	clockProxy.EXPECT().Now().Return(time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)).AnyTimes()
	memory := service.NewUserIdentityMemory(clockProxy, 30*time.Second, 100)
	fetchCount := 0
	fetch := func(context.Context) (entities.User, error) {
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

func TestUserServiceAndConnectorAuthorizationServiceCacheInvariants(t *testing.T) {
	baseTime := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	sessionLifetimes := vo.SessionLifetimesVo{
		AccessToken:  15 * time.Minute,
		RefreshToken: 30 * 24 * time.Hour,
	}
	activationPolicy := vo.AccountActivationPolicyVo{
		RequestMailbox: "ops@example.com",
		SubjectPrefix:  "activation",
	}
	lockoutPolicy := vo.SignInLockoutPolicyVo{
		FailureThreshold: 3,
		LockoutDuration:  7 * 24 * time.Hour,
	}

	t.Run("IdentifyActivatedWebUser calls ClaimsOf once and never calls UserIdentifiedBy", func(t *testing.T) {
		mockController := gomock.NewController(t)
		userRepository := mocks.NewMockIUserRepository(mockController)
		accessTokenProxy := mocks.NewMockIAccessTokenProxy(mockController)
		clockProxy := mocks.NewMockIClockProxy(mockController)
		clockProxy.EXPECT().Now().Return(baseTime).AnyTimes()

		memory := service.NewUserIdentityMemory(clockProxy, 30*time.Second, 100)
		userService := service.NewUserService(
			userRepository,
			mocks.NewMockISessionRepository(mockController),
			mocks.NewMockIPasswordProofProxy(mockController),
			accessTokenProxy,
			mocks.NewMockIRefreshTokenProxy(mockController),
			clockProxy,
			sessionLifetimes,
			activationPolicy,
			lockoutPolicy,
			memory,
		)

		accessTokenProxy.EXPECT().ClaimsOf("web-jwt").Return(vo.AccessTokenClaimsVo{
			UserID:    7,
			ExpiresAt: baseTime.Add(15 * time.Minute),
		}, nil).Times(1)
		// UserIdentifiedBy is deliberately NOT expected; calling it would fail the mock.
		userRepository.EXPECT().FindOne(gomock.Any(), uint(7)).
			Return(entities.User{ID: 7, Email: "alice@example.com", IsEnabled: true}, nil).Times(1)

		userDto, identifyError := userService.IdentifyActivatedWebUser(t.Context(), "web-jwt")
		require.NoError(t, identifyError)
		assert.Equal(t, uint(7), userDto.ID)
	})

	t.Run("ChangePassword bypasses cache and invalidates remembered identity", func(t *testing.T) {
		mockController := gomock.NewController(t)
		userRepository := mocks.NewMockIUserRepository(mockController)
		passwordProofProxy := mocks.NewMockIPasswordProofProxy(mockController)
		accessTokenProxy := mocks.NewMockIAccessTokenProxy(mockController)
		clockProxy := mocks.NewMockIClockProxy(mockController)
		clockProxy.EXPECT().Now().Return(baseTime).AnyTimes()

		memory := service.NewUserIdentityMemory(clockProxy, 30*time.Second, 100)
		userService := service.NewUserService(
			userRepository,
			mocks.NewMockISessionRepository(mockController),
			passwordProofProxy,
			accessTokenProxy,
			mocks.NewMockIRefreshTokenProxy(mockController),
			clockProxy,
			sessionLifetimes,
			activationPolicy,
			lockoutPolicy,
			memory,
		)

		storedUser := entities.User{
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

		_, err := userService.IdentifyActivatedUser(t.Context(), "web-jwt")
		require.NoError(t, err)

		err = userService.ChangePassword(t.Context(), 7, dto.PasswordChangeDto{
			CurrentPassword: "CurrentPass123!",
			NewPassword:     "NewStrongPass123!",
		})
		require.NoError(t, err)

		_, err = userService.IdentifyActivatedUser(t.Context(), "web-jwt")
		require.NoError(t, err)
	})

	t.Run("failed SignIn lockout retry bypasses cache", func(t *testing.T) {
		mockController := gomock.NewController(t)
		userRepository := mocks.NewMockIUserRepository(mockController)
		passwordProofProxy := mocks.NewMockIPasswordProofProxy(mockController)
		accessTokenProxy := mocks.NewMockIAccessTokenProxy(mockController)
		clockProxy := mocks.NewMockIClockProxy(mockController)
		clockProxy.EXPECT().Now().Return(baseTime).AnyTimes()

		memory := service.NewUserIdentityMemory(clockProxy, 30*time.Second, 100)
		userService := service.NewUserService(
			userRepository,
			mocks.NewMockISessionRepository(mockController),
			passwordProofProxy,
			accessTokenProxy,
			mocks.NewMockIRefreshTokenProxy(mockController),
			clockProxy,
			sessionLifetimes,
			activationPolicy,
			lockoutPolicy,
			memory,
		)

		storedUser := entities.User{
			ID:                7,
			Email:             "alice@example.com",
			PasswordProof:     "stored-proof",
			IsEnabled:         true,
			FailedSignInCount: 0,
		}
		reloadedUser := entities.User{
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
				Return(domains.ErrSignInLockoutStateStale).Times(1),
			// countFailedSignIn MUST reload fresh lockout count directly from userRepository (not cached zero).
			userRepository.EXPECT().FindOne(gomock.Any(), uint(7)).Return(reloadedUser, nil).Times(1),
			userRepository.EXPECT().SaveSignInLockoutState(gomock.Any(), uint(7), 1, gomock.Any()).
				Return(nil).Times(1),
		)

		_, err := userService.IdentifyActivatedUser(t.Context(), "web-jwt")
		require.NoError(t, err)

		_, signInError := userService.SignIn(t.Context(), dto.SignInDto{
			Email:    "alice@example.com",
			Password: "wrong-password",
		})
		require.ErrorIs(t, signInError, domains.ErrCredentialsRejected)
	})

	t.Run("shared UserIdentityMemory eliminates double DB lookup between introspection and API auth", func(t *testing.T) {
		mockController := gomock.NewController(t)
		userRepository := mocks.NewMockIUserRepository(mockController)
		accessTokenProxy := mocks.NewMockIAccessTokenProxy(mockController)
		clockProxy := mocks.NewMockIClockProxy(mockController)
		clockProxy.EXPECT().Now().Return(baseTime).AnyTimes()

		sharedMemory := service.NewUserIdentityMemory(clockProxy, 30*time.Second, 100)
		userService := service.NewUserService(
			userRepository,
			mocks.NewMockISessionRepository(mockController),
			mocks.NewMockIPasswordProofProxy(mockController),
			accessTokenProxy,
			mocks.NewMockIRefreshTokenProxy(mockController),
			clockProxy,
			sessionLifetimes,
			activationPolicy,
			lockoutPolicy,
			sharedMemory,
		)
		connectorService := service.NewConnectorAuthorizationService(
			mocks.NewMockIConnectorClientRepository(mockController),
			mocks.NewMockIConnectorAuthorizationRequestRepository(mockController),
			mocks.NewMockIConnectorAuthorizationCodeRepository(mockController),
			mocks.NewMockISessionRepository(mockController),
			userRepository,
			accessTokenProxy,
			mocks.NewMockIRefreshTokenProxy(mockController),
			mocks.NewMockIOpaqueIdentifierProxy(mockController),
			clockProxy,
			sessionLifetimes,
			vo.ConnectorAuthorizationPolicyVo{
				PublicBaseUrl:   "https://api.example.com",
				FrontendBaseUrl: "https://web.example.com",
				RequestLifetime: 10 * time.Minute,
				CodeLifetime:    5 * time.Minute,
			},
			sharedMemory,
			userService,
		)

		accessTokenProxy.EXPECT().ClaimsOf("connector-jwt").Return(vo.AccessTokenClaimsVo{
			UserID:                    7,
			Audience:                  "https://mcp.example.com",
			ConnectorClientIdentifier: "client-A",
			ExpiresAt:                 baseTime.Add(15 * time.Minute),
		}, nil).Times(1)
		accessTokenProxy.EXPECT().UserIdentifiedBy("connector-jwt").Return(uint(7), nil).Times(1)
		// Only ONE database lookup across introspection + immediate authenticated API call!
		userRepository.EXPECT().FindOne(gomock.Any(), uint(7)).
			Return(entities.User{ID: 7, Email: "alice@example.com", IsEnabled: true}, nil).Times(1)

		introspectionDto, introspectError := connectorService.IntrospectAccessToken(t.Context(), "connector-jwt")
		require.NoError(t, introspectError)
		assert.True(t, introspectionDto.Active)

		userDto, identifyError := userService.IdentifyActivatedUser(t.Context(), "connector-jwt")
		require.NoError(t, identifyError)
		assert.Equal(t, uint(7), userDto.ID)
	})
}
