package user

import "time"

// SignInLockoutPolicyVo is how many consecutive wrong passwords lock an account and for how long; it is configurable so
// tests need not wait out a real lock.
type SignInLockoutPolicyVo struct {
	// FailureThreshold is inclusive: the attempt that reaches it is itself refused.
	FailureThreshold int
	// LockoutDuration counts from the locking attempt and is never extended by later ones.
	LockoutDuration time.Duration
}

// SignInLockoutStateVo is an account's consecutive failure count and lock expiry after an attempt.
type SignInLockoutStateVo struct {
	FailedSignInCount int
	// LockedUntil is nil when never locked, distinct from a lock that has already passed.
	LockedUntil *time.Time
}
