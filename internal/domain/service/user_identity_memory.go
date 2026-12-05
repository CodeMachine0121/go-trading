package service

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	domaininterface "github.com/CodeMachine0121/go-trading/internal/domain/interface"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
)

const (
	defaultUserIdentityCacheCapacity = 10000
	userLookupTimeout                = 5 * time.Second
)

// rememberedUserIdentity holds only non-sensitive account identity fields; password proofs and sign-in lockout counters are never kept in memory.
type rememberedUserIdentity struct {
	id          uint
	email       string
	isEnabled   bool
	isAdmin     bool
	cachedUntil time.Time
}

// userLookupFlight coalesces concurrent cache misses for one user ID without untyped polymorphism.
type userLookupFlight struct {
	done  chan struct{}
	user  entities.User
	err   error
	stale bool
	// panicMessage is non-empty when the lookup panicked; every waiter re-panics so the caller's own recovery handles it exactly as a direct lookup would.
	panicMessage string
}

var errUserLookupPanicked = errors.New("user lookup panicked")

// UserIdentityMemory keeps recently verified, activated users' non-sensitive identity fields in this process for a short TTL and coalesces concurrent misses per user ID.
// Pending accounts (IsEnabled == false), missing accounts, and errors are never remembered so operator activation takes effect immediately.
type UserIdentityMemory struct {
	clockProxy domaininterface.IClockProxy
	ttl        time.Duration
	maxEntries int
	mutex      sync.Mutex
	entries    map[uint]rememberedUserIdentity
	flights    map[uint]*userLookupFlight
}

// NewUserIdentityMemory constructs a bounded identity cache; ttl <= 0 disables caching and maxEntries <= 0 defaults to 10000.
func NewUserIdentityMemory(
	clockProxy domaininterface.IClockProxy, ttl time.Duration, maxEntries int,
) *UserIdentityMemory {
	if maxEntries <= 0 {
		maxEntries = defaultUserIdentityCacheCapacity
	}

	return &UserIdentityMemory{
		clockProxy: clockProxy,
		ttl:        ttl,
		maxEntries: maxEntries,
		entries:    make(map[uint]rememberedUserIdentity),
		flights:    make(map[uint]*userLookupFlight),
	}
}

// RecallOrFetch returns a remembered activated identity when fresh, or coalesces concurrent misses onto a single detached lookup bounded by userLookupTimeout while still honoring each caller's own context cancellation.
func (memory *UserIdentityMemory) RecallOrFetch(
	executionContext context.Context,
	userID uint,
	fetch func(context.Context) (entities.User, error),
) (entities.User, error) {
	if memory == nil || memory.ttl <= 0 {
		return fetch(executionContext)
	}
	if contextError := executionContext.Err(); contextError != nil {
		return entities.User{}, contextError
	}

	cachedUser, found, flight, isLeader := memory.recallOrStartFlight(userID, memory.clockProxy.Now())
	if found {
		return cachedUser, nil
	}

	if isLeader {
		fetchContext, releaseFetch := context.WithTimeout(
			context.WithoutCancel(executionContext), userLookupTimeout)
		go func() {
			defer releaseFetch()
			fetchedUser := entities.User{}
			fetchError := error(nil)
			panicMessage := ""
			func() {
				defer func() {
					if recovered := recover(); recovered != nil {
						panicMessage = fmt.Sprint(recovered)
						fetchError = errUserLookupPanicked
					}
				}()
				fetchedUser, fetchError = fetch(fetchContext)
			}()
			memory.finishFlight(userID, flight, fetchedUser, fetchError, panicMessage)
		}()
	}

	select {
	case <-flight.done:
		if flight.panicMessage != "" {
			panic(flight.panicMessage)
		}

		return flight.user, flight.err
	case <-executionContext.Done():
		return entities.User{}, executionContext.Err()
	}
}

// Forget removes any cached identity for userID and marks an in-flight lookup stale so pre-invalidation data is not written back.
func (memory *UserIdentityMemory) Forget(userID uint) {
	if memory == nil {
		return
	}

	memory.mutex.Lock()
	defer memory.mutex.Unlock()

	delete(memory.entries, userID)
	if flight, exists := memory.flights[userID]; exists {
		flight.stale = true
	}
}

// recallOrStartFlight scopes the mutex to checking the cache and joining or creating the single in-flight lookup so database I/O runs unlocked.
func (memory *UserIdentityMemory) recallOrStartFlight(
	userID uint, now time.Time,
) (entities.User, bool, *userLookupFlight, bool) {
	memory.mutex.Lock()
	defer memory.mutex.Unlock()

	if entry, found := memory.entries[userID]; found {
		if now.Before(entry.cachedUntil) {
			return entities.User{
				ID:        entry.id,
				Email:     entry.email,
				IsEnabled: entry.isEnabled,
				IsAdmin:   entry.isAdmin,
			}, true, nil, false
		}
		delete(memory.entries, userID)
	}

	if flight, inFlight := memory.flights[userID]; inFlight {
		return entities.User{}, false, flight, false
	}

	flight := &userLookupFlight{done: make(chan struct{})}
	memory.flights[userID] = flight

	return entities.User{}, false, flight, true
}

// finishFlight scopes the mutex to recording an activated identity, removing the completed flight, and waking waiters via defer-released locking.
func (memory *UserIdentityMemory) finishFlight(
	userID uint, flight *userLookupFlight, fetchedUser entities.User, fetchError error, panicMessage string,
) {
	identity := entities.User{}
	if fetchError == nil {
		identity = entities.User{
			ID:        fetchedUser.ID,
			Email:     fetchedUser.Email,
			IsEnabled: fetchedUser.IsEnabled,
			IsAdmin:   fetchedUser.IsAdmin,
		}
	}

	memory.mutex.Lock()
	defer memory.mutex.Unlock()

	if fetchError == nil && identity.IsEnabled && !flight.stale {
		now := memory.clockProxy.Now()
		if _, exists := memory.entries[userID]; !exists && len(memory.entries) >= memory.maxEntries {
			for key, entry := range memory.entries {
				if !now.Before(entry.cachedUntil) {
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

		memory.entries[userID] = rememberedUserIdentity{
			id:          identity.ID,
			email:       identity.Email,
			isEnabled:   identity.IsEnabled,
			isAdmin:     identity.IsAdmin,
			cachedUntil: now.Add(memory.ttl),
		}
	}

	flight.user = identity
	flight.err = fetchError
	flight.panicMessage = panicMessage
	delete(memory.flights, userID)
	close(flight.done)
}
