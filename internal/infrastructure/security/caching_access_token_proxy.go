package security

import (
	"crypto/sha256"
	"sync"
	"time"

	domaininterface "github.com/CodeMachine0121/go-trading/internal/domain/interface"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
)

const defaultAccessTokenCacheCapacity = 10000

type cachedAccessTokenEntry struct {
	claims      vo.AccessTokenClaimsVo
	cachedUntil time.Time
}

// CachingAccessTokenProxy decorates an IAccessTokenProxy with a short-lived, bounded, SHA-256-keyed cache of verified claims so middleware and services do not re-parse the same JWT multiple times per request.
type CachingAccessTokenProxy struct {
	inner      domaininterface.IAccessTokenProxy
	clockProxy domaininterface.IClockProxy
	ttl        time.Duration
	maxEntries int
	mutex      sync.RWMutex
	entries    map[[sha256.Size]byte]cachedAccessTokenEntry
}

// NewCachingAccessTokenProxy wraps inner with a claims cache; ttl <= 0 disables caching and maxEntries <= 0 defaults to 10000.
func NewCachingAccessTokenProxy(
	inner domaininterface.IAccessTokenProxy,
	clockProxy domaininterface.IClockProxy,
	ttl time.Duration,
	maxEntries int,
) *CachingAccessTokenProxy {
	if maxEntries <= 0 {
		maxEntries = defaultAccessTokenCacheCapacity
	}

	return &CachingAccessTokenProxy{
		inner:      inner,
		clockProxy: clockProxy,
		ttl:        ttl,
		maxEntries: maxEntries,
		entries:    make(map[[sha256.Size]byte]cachedAccessTokenEntry),
	}
}

func (proxy *CachingAccessTokenProxy) Issue(claims vo.AccessTokenClaimsVo) (vo.AccessTokenVo, error) {
	return proxy.inner.Issue(claims)
}

// ClaimsOf checks the bounded claims cache before falling back to inner verification; invalid or expired tokens are never cached.
func (proxy *CachingAccessTokenProxy) ClaimsOf(accessToken string) (vo.AccessTokenClaimsVo, error) {
	if accessToken == "" || proxy.ttl <= 0 {
		return proxy.inner.ClaimsOf(accessToken)
	}

	tokenDigest := sha256.Sum256([]byte(accessToken))
	now := proxy.clockProxy.Now()
	if claims, found := proxy.recall(tokenDigest, now); found {
		return claims, nil
	}

	claims, claimsError := proxy.inner.ClaimsOf(accessToken)
	if claimsError != nil {
		return vo.AccessTokenClaimsVo{}, claimsError
	}

	proxy.remember(tokenDigest, claims, proxy.clockProxy.Now())

	return claims, nil
}

// UserIdentifiedBy delegates to ClaimsOf so verification in rate-limit middleware warms the cache for downstream authentication and introspection.
func (proxy *CachingAccessTokenProxy) UserIdentifiedBy(accessToken string) (uint, error) {
	claims, claimsError := proxy.ClaimsOf(accessToken)
	if claimsError != nil {
		return 0, claimsError
	}

	return claims.UserID, nil
}

// recall scopes the read lock solely to the map lookup so hashing and inner JWT verification run without holding the lock.
func (proxy *CachingAccessTokenProxy) recall(
	tokenDigest [sha256.Size]byte, now time.Time,
) (vo.AccessTokenClaimsVo, bool) {
	proxy.mutex.RLock()
	defer proxy.mutex.RUnlock()

	entry, found := proxy.entries[tokenDigest]
	if !found {
		return vo.AccessTokenClaimsVo{}, false
	}
	if !now.Before(entry.cachedUntil) || !now.Before(entry.claims.ExpiresAt) {
		return vo.AccessTokenClaimsVo{}, false
	}

	return entry.claims, true
}

// remember scopes the write lock solely to the bounded cache update and releases it via defer on every path.
func (proxy *CachingAccessTokenProxy) remember(
	tokenDigest [sha256.Size]byte, claims vo.AccessTokenClaimsVo, now time.Time,
) {
	if !now.Before(claims.ExpiresAt) {
		return
	}

	cachedUntil := now.Add(proxy.ttl)
	if claims.ExpiresAt.Before(cachedUntil) {
		cachedUntil = claims.ExpiresAt
	}

	proxy.mutex.Lock()
	defer proxy.mutex.Unlock()

	if _, exists := proxy.entries[tokenDigest]; !exists && len(proxy.entries) >= proxy.maxEntries {
		for key, entry := range proxy.entries {
			if !now.Before(entry.cachedUntil) || !now.Before(entry.claims.ExpiresAt) {
				delete(proxy.entries, key)
			}
		}
		for key := range proxy.entries {
			if len(proxy.entries) < proxy.maxEntries {
				break
			}
			delete(proxy.entries, key)
		}
	}

	proxy.entries[tokenDigest] = cachedAccessTokenEntry{
		claims:      claims,
		cachedUntil: cachedUntil,
	}
}
