package security

import (
	"crypto/sha256"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/user"
)

const defaultAccessTokenCacheCapacity = 10000

// CachingAccessTokenProxy decorates an IAccessTokenProxy with a short-lived, bounded, SHA-256-keyed cache of verified claims so middleware and services do not re-parse the same JWT multiple times per request.
type CachingAccessTokenProxy struct {
	inner  user.IAccessTokenProxy
	now    func() time.Time
	memory *accessTokenClaimsMemory
}

// NewCachingAccessTokenProxy wraps inner with a claims cache; ttl <= 0 disables caching and maxEntries <= 0 defaults to 10000.
func NewCachingAccessTokenProxy(
	inner user.IAccessTokenProxy,
	now func() time.Time,
	ttl time.Duration,
	maxEntries int,
) *CachingAccessTokenProxy {
	if maxEntries <= 0 {
		maxEntries = defaultAccessTokenCacheCapacity
	}

	return &CachingAccessTokenProxy{
		inner: inner,
		now:   now,
		memory: &accessTokenClaimsMemory{
			ttl:        ttl,
			maxEntries: maxEntries,
			entries:    make(map[[sha256.Size]byte]cachedAccessTokenEntry),
		},
	}
}

func (p *CachingAccessTokenProxy) Issue(claims user.AccessTokenClaimsVo) (user.AccessTokenVo, error) {
	return p.inner.Issue(claims)
}

// ClaimsOf checks the bounded claims cache before falling back to inner verification; invalid or expired tokens are never cached.
func (p *CachingAccessTokenProxy) ClaimsOf(accessToken string) (user.AccessTokenClaimsVo, error) {
	if accessToken == "" || p.memory.ttl <= 0 {
		return p.inner.ClaimsOf(accessToken)
	}

	tokenDigest := sha256.Sum256([]byte(accessToken))
	now := p.now()
	if claims, found := p.memory.recall(tokenDigest, now); found {
		return claims, nil
	}

	claims, claimsError := p.inner.ClaimsOf(accessToken)
	if claimsError != nil {
		return user.AccessTokenClaimsVo{}, claimsError
	}

	p.memory.remember(tokenDigest, claims, p.now())

	return claims, nil
}

// UserIdentifiedBy delegates to ClaimsOf so verification in rate-limit middleware warms the cache for downstream authentication and introspection.
func (p *CachingAccessTokenProxy) UserIdentifiedBy(accessToken string) (uint, error) {
	claims, claimsError := p.ClaimsOf(accessToken)
	if claimsError != nil {
		return 0, claimsError
	}

	return claims.UserID, nil
}
