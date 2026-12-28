package security

import (
	"crypto/sha256"
	"sync"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/user"
)

type cachedAccessTokenEntry struct {
	claims      user.AccessTokenClaimsVo
	cachedUntil time.Time
}

// accessTokenClaimsMemory remembers the verified claims of a bounded number of tokens for a short while. It knows a
// token only by its digest.
type accessTokenClaimsMemory struct {
	ttl        time.Duration
	maxEntries int

	mutex   sync.RWMutex
	entries map[[sha256.Size]byte]cachedAccessTokenEntry
}

// recall scopes the read lock solely to the map lookup so hashing and inner JWT verification run without holding the
// lock.
func (a *accessTokenClaimsMemory) recall(
	tokenDigest [sha256.Size]byte, now time.Time,
) (user.AccessTokenClaimsVo, bool) {
	a.mutex.RLock()
	defer a.mutex.RUnlock()

	entry, found := a.entries[tokenDigest]
	if !found {
		return user.AccessTokenClaimsVo{}, false
	}
	if !now.Before(entry.cachedUntil) || !now.Before(entry.claims.ExpiresAt) {
		return user.AccessTokenClaimsVo{}, false
	}

	return entry.claims, true
}

// remember scopes the write lock solely to the bounded cache update and releases it via defer on every path.
func (a *accessTokenClaimsMemory) remember(
	tokenDigest [sha256.Size]byte, claims user.AccessTokenClaimsVo, now time.Time,
) {
	if !now.Before(claims.ExpiresAt) {
		return
	}

	cachedUntil := now.Add(a.ttl)
	if claims.ExpiresAt.Before(cachedUntil) {
		cachedUntil = claims.ExpiresAt
	}

	a.mutex.Lock()
	defer a.mutex.Unlock()

	if _, exists := a.entries[tokenDigest]; !exists && len(a.entries) >= a.maxEntries {
		for key, entry := range a.entries {
			if !now.Before(entry.cachedUntil) || !now.Before(entry.claims.ExpiresAt) {
				delete(a.entries, key)
			}
		}
		for key := range a.entries {
			if len(a.entries) < a.maxEntries {
				break
			}
			delete(a.entries, key)
		}
	}

	a.entries[tokenDigest] = cachedAccessTokenEntry{
		claims:      claims,
		cachedUntil: cachedUntil,
	}
}
