package user

import (
	"context"
	"errors"
	"log"
	"time"
)

// signInFailureCountingAttempts bounds optimistic-concurrency retries when counting a failed sign-in; it matches the lockout threshold so the retries cannot all be lost.
const signInFailureCountingAttempts = 3

// signInLockouts keeps every account's standing in the store: how many wrong passwords in a row, and until when it is shut.
type signInLockouts struct {
	userRepository IUserRepository
	policy         SignInLockoutPolicyVo
	now            func() time.Time
}

// refusalAt is nil unless the account is shut at that moment.
func (lockouts signInLockouts) refusalAt(user User, moment time.Time) error {
	return NewSignInLockoutDomain(user, lockouts.policy, moment).Refusal()
}

// recordSuccess ends the streak the user was read with.
func (lockouts signInLockouts) recordSuccess(executionContext context.Context, user User, moment time.Time) error {
	return lockouts.record(executionContext, user, NewSignInLockoutDomain(user, lockouts.policy, moment).AfterSuccess())
}

// recordFailure retries on write conflicts so parallel guesses cannot collapse into one increment; running out of retries is an error, not forgiven.
func (lockouts signInLockouts) recordFailure(executionContext context.Context, user User) error {
	for range signInFailureCountingAttempts {
		lockout := NewSignInLockoutDomain(user, lockouts.policy, lockouts.now())

		// Already locked by a concurrent attempt; counting again would push the lock end further out.
		if lockout.Refusal() != nil {
			return nil
		}

		nextStanding := lockout.AfterFailure()

		recordError := lockouts.record(executionContext, user, nextStanding)
		if !errors.Is(recordError, ErrSignInLockoutStateStale) {
			if recordError == nil && nextStanding.LockedUntil != nil {
				// Log only when the account locks, not every failure.
				log.Printf("sign in lockout: account %d shut until %s after %d consecutive failures",
					user.ID, nextStanding.LockedUntil.Format(time.RFC3339),
					nextStanding.FailedSignInCount)
			}

			return recordError
		}

		freshUser, findError := lockouts.userRepository.FindByID(executionContext, user.ID)
		if findError != nil {
			return findError
		}
		user = freshUser
	}

	// Retries exhausted: if the reloaded row is now locked, this attempt is accounted for.
	if lockouts.refusalAt(user, lockouts.now()) != nil {
		return nil
	}

	return ErrSignInLockoutStateStale
}

// record is a no-op for an unregistered address (user ID zero), so it leaves no trace and reads like any other wrong pair.
func (lockouts signInLockouts) record(
	executionContext context.Context, user User, state SignInLockoutStateVo,
) error {
	if user.ID == 0 {
		return nil
	}

	return lockouts.userRepository.SaveSignInLockoutState(
		executionContext, user.ID, user.FailedSignInCount, state)
}
