package user

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

var errUserLookupPanicked = errors.New("user lookup panicked")

// rememberedUserIdentity holds only non-sensitive account identity fields; password proofs and sign-in lockout counters are never kept in memory.
type rememberedUserIdentity struct {
	id          uint
	email       string
	isEnabled   bool
	isAdmin     bool
	cachedUntil time.Time
}

// userLookupFlight coalesces concurrent cache misses for one user ID without untyped polymorphism.
// Everything but stale is written before done is closed and only read after it.
type userLookupFlight struct {
	userID uint
	done   chan struct{}
	user   User
	err    error
	stale  bool
	// panicMessage is non-empty when the lookup panicked; every waiter re-panics so the caller's own recovery handles it exactly as a direct lookup would.
	panicMessage string
}

// lookUp keeps what fetch answers, less everything that must not be remembered.
func (flight *userLookupFlight) lookUp(fetchContext context.Context, fetch func(context.Context) (User, error)) {
	defer func() {
		if recovered := recover(); recovered != nil {
			flight.panicMessage = fmt.Sprint(recovered)
			flight.err = errUserLookupPanicked
		}
	}()

	fetchedUser, fetchError := fetch(fetchContext)
	if fetchError != nil {
		flight.err = fetchError

		return
	}

	flight.user = User{
		ID:        fetchedUser.ID,
		Email:     fetchedUser.Email,
		IsEnabled: fetchedUser.IsEnabled,
		IsAdmin:   fetchedUser.IsAdmin,
	}
}

// userIdentities is what is remembered and what is being looked up right now, under one lock so that a miss joins or starts exactly one lookup.
type userIdentities struct {
	now        func() time.Time
	ttl        time.Duration
	maxEntries int
	mutex      sync.Mutex
	entries    map[uint]rememberedUserIdentity
	flights    map[uint]*userLookupFlight
}

// recallOrJoin returns no flight when the identity is still remembered at now; otherwise the flight to wait for, and whether the caller is the one to fly it.
func (identities *userIdentities) recallOrJoin(userID uint, now time.Time) (User, *userLookupFlight, bool) {
	identities.mutex.Lock()
	defer identities.mutex.Unlock()

	if entry, found := identities.entries[userID]; found {
		if now.Before(entry.cachedUntil) {
			return User{
				ID:        entry.id,
				Email:     entry.email,
				IsEnabled: entry.isEnabled,
				IsAdmin:   entry.isAdmin,
			}, nil, false
		}
		delete(identities.entries, userID)
	}

	if flight, inFlight := identities.flights[userID]; inFlight {
		return User{}, flight, false
	}

	flight := &userLookupFlight{userID: userID, done: make(chan struct{})}
	identities.flights[userID] = flight

	return User{}, flight, true
}

// land remembers an activated identity unless it went stale on the way, makes room for it when full, and wakes everyone waiting.
func (identities *userIdentities) land(flight *userLookupFlight) {
	identities.mutex.Lock()
	defer identities.mutex.Unlock()

	if flight.err == nil && flight.user.IsEnabled && !flight.stale {
		now := identities.now()
		if _, exists := identities.entries[flight.userID]; !exists && len(identities.entries) >= identities.maxEntries {
			for key, entry := range identities.entries {
				if !now.Before(entry.cachedUntil) {
					delete(identities.entries, key)
				}
			}
			for key := range identities.entries {
				if len(identities.entries) < identities.maxEntries {
					break
				}
				delete(identities.entries, key)
			}
		}

		identities.entries[flight.userID] = rememberedUserIdentity{
			id:          flight.user.ID,
			email:       flight.user.Email,
			isEnabled:   flight.user.IsEnabled,
			isAdmin:     flight.user.IsAdmin,
			cachedUntil: now.Add(identities.ttl),
		}
	}

	delete(identities.flights, flight.userID)
	close(flight.done)
}

// forget drops the identity and marks a lookup in flight stale, so what it read before is not written back.
func (identities *userIdentities) forget(userID uint) {
	identities.mutex.Lock()
	defer identities.mutex.Unlock()

	delete(identities.entries, userID)
	if flight, exists := identities.flights[userID]; exists {
		flight.stale = true
	}
}
