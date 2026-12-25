package security_test

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/security"
)

func TestCachingAccessTokenProxyReusesVerifiedClaimsAndWarmsFromUserIdentifiedBy(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	expectedClaims := vo.AccessTokenClaimsVo{
		UserID:                    42,
		Audience:                  "https://mcp.example.com",
		ConnectorClientIdentifier: "client-A",
		ExpiresAt:                 now.Add(15 * time.Minute),
	}

	t.Run("cache hit avoids inner ClaimsOf re-parse", func(t *testing.T) {
		mockController := gomock.NewController(t)
		inner := mocks.NewMockIAccessTokenProxy(mockController)
		clockProxy := mocks.NewMockIClockProxy(mockController)
		clockProxy.EXPECT().Now().Return(now).AnyTimes()
		inner.EXPECT().ClaimsOf("valid-token").Return(expectedClaims, nil).Times(1)

		proxy := security.NewCachingAccessTokenProxy(inner, clockProxy, 30*time.Second, 100)

		firstClaims, firstError := proxy.ClaimsOf("valid-token")
		require.NoError(t, firstError)
		secondClaims, secondError := proxy.ClaimsOf("valid-token")
		require.NoError(t, secondError)

		assert.Equal(t, expectedClaims, firstClaims)
		assert.Equal(t, expectedClaims, secondClaims)
	})

	t.Run("UserIdentifiedBy warms cache for subsequent ClaimsOf", func(t *testing.T) {
		mockController := gomock.NewController(t)
		inner := mocks.NewMockIAccessTokenProxy(mockController)
		clockProxy := mocks.NewMockIClockProxy(mockController)
		clockProxy.EXPECT().Now().Return(now).AnyTimes()
		inner.EXPECT().ClaimsOf("valid-token").Return(expectedClaims, nil).Times(1)

		proxy := security.NewCachingAccessTokenProxy(inner, clockProxy, 30*time.Second, 100)

		userID, identifyError := proxy.UserIdentifiedBy("valid-token")
		require.NoError(t, identifyError)
		assert.Equal(t, uint(42), userID)

		claims, claimsError := proxy.ClaimsOf("valid-token")
		require.NoError(t, claimsError)
		assert.Equal(t, expectedClaims, claims)
	})

	t.Run("Issue passes directly through to inner proxy", func(t *testing.T) {
		mockController := gomock.NewController(t)
		inner := mocks.NewMockIAccessTokenProxy(mockController)
		clockProxy := mocks.NewMockIClockProxy(mockController)
		issued := vo.AccessTokenVo{AccessToken: "issued-jwt", ExpiresAt: expectedClaims.ExpiresAt}
		inner.EXPECT().Issue(expectedClaims).Return(issued, nil).Times(1)

		proxy := security.NewCachingAccessTokenProxy(inner, clockProxy, 30*time.Second, 100)

		got, issueError := proxy.Issue(expectedClaims)
		require.NoError(t, issueError)
		assert.Equal(t, issued, got)
	})
}

func TestCachingAccessTokenProxyEnforcesTtlAndTokenExpiryStrictly(t *testing.T) {
	baseTime := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

	t.Run("entry expires at cachedUntil TTL boundary", func(t *testing.T) {
		mockController := gomock.NewController(t)
		inner := mocks.NewMockIAccessTokenProxy(mockController)
		clockProxy := mocks.NewMockIClockProxy(mockController)
		currentTime := baseTime
		clockProxy.EXPECT().Now().DoAndReturn(func() time.Time { return currentTime }).AnyTimes()

		claims := vo.AccessTokenClaimsVo{UserID: 7, ExpiresAt: baseTime.Add(15 * time.Minute)}
		inner.EXPECT().ClaimsOf("ttl-token").Return(claims, nil).Times(2)

		proxy := security.NewCachingAccessTokenProxy(inner, clockProxy, 30*time.Second, 100)

		_, err := proxy.ClaimsOf("ttl-token")
		require.NoError(t, err)

		currentTime = baseTime.Add(29 * time.Second)
		_, err = proxy.ClaimsOf("ttl-token")
		require.NoError(t, err)

		// At exactly cachedUntil, the cache must miss and re-verify.
		currentTime = baseTime.Add(30 * time.Second)
		_, err = proxy.ClaimsOf("ttl-token")
		require.NoError(t, err)
	})

	t.Run("entry is never served once now reaches token ExpiresAt even if TTL is longer", func(t *testing.T) {
		mockController := gomock.NewController(t)
		inner := mocks.NewMockIAccessTokenProxy(mockController)
		clockProxy := mocks.NewMockIClockProxy(mockController)
		currentTime := baseTime
		clockProxy.EXPECT().Now().DoAndReturn(func() time.Time { return currentTime }).AnyTimes()

		claims := vo.AccessTokenClaimsVo{UserID: 7, ExpiresAt: baseTime.Add(10 * time.Second)}
		gomock.InOrder(
			inner.EXPECT().ClaimsOf("short-lived").Return(claims, nil).Times(1),
			inner.EXPECT().ClaimsOf("short-lived").Return(vo.AccessTokenClaimsVo{}, domains.ErrAuthenticationRequired).Times(1),
		)

		proxy := security.NewCachingAccessTokenProxy(inner, clockProxy, 60*time.Second, 100)

		got, err := proxy.ClaimsOf("short-lived")
		require.NoError(t, err)
		assert.Equal(t, uint(7), got.UserID)

		// At now == ExpiresAt, cache must reject and ask inner.
		currentTime = baseTime.Add(10 * time.Second)
		_, err = proxy.ClaimsOf("short-lived")
		require.ErrorIs(t, err, domains.ErrAuthenticationRequired)
	})
}

func TestCachingAccessTokenProxyNeverCachesInvalidTokensOrDisabledTtl(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

	t.Run("invalid tokens are never cached", func(t *testing.T) {
		mockController := gomock.NewController(t)
		inner := mocks.NewMockIAccessTokenProxy(mockController)
		clockProxy := mocks.NewMockIClockProxy(mockController)
		clockProxy.EXPECT().Now().Return(now).AnyTimes()
		inner.EXPECT().ClaimsOf("bad-token").
			Return(vo.AccessTokenClaimsVo{}, domains.ErrAuthenticationRequired).Times(2)

		proxy := security.NewCachingAccessTokenProxy(inner, clockProxy, 30*time.Second, 100)

		_, firstError := proxy.ClaimsOf("bad-token")
		require.ErrorIs(t, firstError, domains.ErrAuthenticationRequired)
		_, secondError := proxy.ClaimsOf("bad-token")
		require.ErrorIs(t, secondError, domains.ErrAuthenticationRequired)
	})

	t.Run("non-positive TTL disables caching", func(t *testing.T) {
		mockController := gomock.NewController(t)
		inner := mocks.NewMockIAccessTokenProxy(mockController)
		clockProxy := mocks.NewMockIClockProxy(mockController)
		claims := vo.AccessTokenClaimsVo{UserID: 7, ExpiresAt: now.Add(15 * time.Minute)}
		inner.EXPECT().ClaimsOf("valid-token").Return(claims, nil).Times(2)

		proxy := security.NewCachingAccessTokenProxy(inner, clockProxy, 0, 100)

		_, firstError := proxy.ClaimsOf("valid-token")
		require.NoError(t, firstError)
		_, secondError := proxy.ClaimsOf("valid-token")
		require.NoError(t, secondError)
	})
}

func TestCachingAccessTokenProxyEnforcesCapacityBoundAndConcurrencySafety(t *testing.T) {
	baseTime := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

	t.Run("capacity bound evicts entries once full", func(t *testing.T) {
		mockController := gomock.NewController(t)
		inner := mocks.NewMockIAccessTokenProxy(mockController)
		clockProxy := mocks.NewMockIClockProxy(mockController)
		clockProxy.EXPECT().Now().Return(baseTime).AnyTimes()

		innerCalls := 0
		inner.EXPECT().ClaimsOf(gomock.Any()).DoAndReturn(func(token string) (vo.AccessTokenClaimsVo, error) {
			innerCalls++
			return vo.AccessTokenClaimsVo{UserID: 1, ExpiresAt: baseTime.Add(10 * time.Minute)}, nil
		}).AnyTimes()

		proxy := security.NewCachingAccessTokenProxy(inner, clockProxy, 30*time.Second, 2)

		for index := range 3 {
			_, err := proxy.ClaimsOf(fmt.Sprintf("token-%d", index))
			require.NoError(t, err)
		}
		assert.Equal(t, 3, innerCalls)

		// At least one of the 3 distinct tokens had to be evicted because capacity is 2.
		for index := range 3 {
			_, err := proxy.ClaimsOf(fmt.Sprintf("token-%d", index))
			require.NoError(t, err)
		}
		assert.Greater(t, innerCalls, 3)
	})

	t.Run("concurrent lookups across goroutines are race-free", func(t *testing.T) {
		mockController := gomock.NewController(t)
		inner := mocks.NewMockIAccessTokenProxy(mockController)
		clockProxy := mocks.NewMockIClockProxy(mockController)
		clockProxy.EXPECT().Now().Return(baseTime).AnyTimes()

		var innerCalls atomic.Int32
		inner.EXPECT().ClaimsOf(gomock.Any()).DoAndReturn(func(token string) (vo.AccessTokenClaimsVo, error) {
			innerCalls.Add(1)
			return vo.AccessTokenClaimsVo{UserID: 9, ExpiresAt: baseTime.Add(10 * time.Minute)}, nil
		}).AnyTimes()

		proxy := security.NewCachingAccessTokenProxy(inner, clockProxy, 30*time.Second, 16)

		var waitGroup sync.WaitGroup
		for worker := range 24 {
			waitGroup.Add(1)
			go func(workerID int) {
				defer waitGroup.Done()
				for iteration := range 50 {
					token := fmt.Sprintf("token-%d", (workerID+iteration)%20)
					userID, err := proxy.UserIdentifiedBy(token)
					assert.NoError(t, err)
					assert.Equal(t, uint(9), userID)
				}
			}(worker)
		}
		waitGroup.Wait()
		assert.Greater(t, innerCalls.Load(), int32(0))
	})
}
