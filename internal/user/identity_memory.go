package user

import (
	"context"
	"time"
)

const (
	defaultUserIdentityCacheCapacity = 10000
	userLookupTimeout                = 5 * time.Second
)

// UserIdentityMemory keeps recently verified, activated users' non-sensitive identity fields in this process for a short TTL and coalesces concurrent misses per user ID.
// Pending accounts (IsEnabled == false), missing accounts, and errors are never remembered so operator activation takes effect immediately.
type UserIdentityMemory struct {
	now        func() time.Time
	ttl        time.Duration
	identities *userIdentities
}

// NewUserIdentityMemory constructs a bounded identity cache; ttl <= 0 disables caching and maxEntries <= 0 defaults to 10000.
func NewUserIdentityMemory(
	now func() time.Time, ttl time.Duration, maxEntries int,
) *UserIdentityMemory {
	if maxEntries <= 0 {
		maxEntries = defaultUserIdentityCacheCapacity
	}

	return &UserIdentityMemory{
		now: now,
		ttl: ttl,
		identities: &userIdentities{
			now:        now,
			ttl:        ttl,
			maxEntries: maxEntries,
			entries:    make(map[uint]rememberedUserIdentity),
			flights:    make(map[uint]*userLookupFlight),
		},
	}
}

// RecallOrFetch returns a remembered activated identity when fresh, or coalesces concurrent misses onto a single detached lookup bounded by userLookupTimeout while still honoring each caller's own context cancellation.
func (memory *UserIdentityMemory) RecallOrFetch(
	executionContext context.Context,
	userID uint,
	fetch func(context.Context) (User, error),
) (User, error) {
	if memory == nil || memory.ttl <= 0 {
		return fetch(executionContext)
	}
	if contextError := executionContext.Err(); contextError != nil {
		return User{}, contextError
	}

	rememberedUser, flight, isLeader := memory.identities.recallOrJoin(userID, memory.now())
	if flight == nil {
		return rememberedUser, nil
	}

	if isLeader {
		fetchContext, releaseFetch := context.WithTimeout(
			context.WithoutCancel(executionContext), userLookupTimeout)
		go func() {
			defer releaseFetch()
			flight.lookUp(fetchContext, fetch)
			memory.identities.land(flight)
		}()
	}

	select {
	case <-flight.done:
		if flight.panicMessage != "" {
			panic(flight.panicMessage)
		}

		return flight.user, flight.err
	case <-executionContext.Done():
		return User{}, executionContext.Err()
	}
}

// Forget removes any cached identity for userID and marks an in-flight lookup stale so pre-invalidation data is not written back.
func (memory *UserIdentityMemory) Forget(userID uint) {
	if memory == nil {
		return
	}

	memory.identities.forget(userID)
}
