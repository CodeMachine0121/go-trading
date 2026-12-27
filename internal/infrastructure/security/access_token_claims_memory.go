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

// accessTokenClaimsMemory remembers the verified claims of a bounded number of tokens for a short while. It knows a token only by its digest.
type accessTokenClaimsMemory struct {
	ttl        time.Duration
	maxEntries int

	mutex   sync.RWMutex
	entries map[[sha256.Size]byte]cachedAccessTokenEntry
}

// recall scopes the read lock solely to the map lookup so hashing and inner JWT verification run without holding the lock.
func (memory *accessTokenClaimsMemory) recall(
	tokenDigest [sha256.Size]byte, now time.Time,
) (user.AccessTokenClaimsVo, bool) {
	memory.mutex.RLock()
	defer memory.mutex.RUnlock()

	entry, found := memory.entries[tokenDigest]
	if !found {
		return user.AccessTokenClaimsVo{}, false
	}
	if !now.Before(entry.cachedUntil) || !now.Before(entry.claims.ExpiresAt) {
		return user.AccessTokenClaimsVo{}, false
	}

	return entry.claims, true
}

// remember scopes the write lock solely to the bounded cache update and releases it via defer on every path.
func (memory *accessTokenClaimsMemory) remember(
	tokenDigest [sha256.Size]byte, claims user.AccessTokenClaimsVo, now time.Time,
) {
	if !now.Before(claims.ExpiresAt) {
		return
	}

	cachedUntil := now.Add(memory.ttl)
	if claims.ExpiresAt.Before(cachedUntil) {
		cachedUntil = claims.ExpiresAt
	}

	memory.mutex.Lock()
	defer memory.mutex.Unlock()

	if _, exists := memory.entries[tokenDigest]; !exists && len(memory.entries) >= memory.maxEntries {
		for key, entry := range memory.entries {
			if !now.Before(entry.cachedUntil) || !now.Before(entry.claims.ExpiresAt) {
				delete(memory.entries, key)
			}
		}
		for key := range memory.entries {
			if len(memory.entries) < memory.maxEntries {
				break
			}
			delete(memory.entries, key)
		}
	}

	memory.entries[tokenDigest] = cachedAccessTokenEntry{
		claims:      claims,
		cachedUntil: cachedUntil,
	}
}
