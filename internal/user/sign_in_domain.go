package user

import (
	"errors"
	"fmt"
	"time"
	"unicode/utf8"
)

// ErrSignInLocked is deliberately distinct from ErrCredentialsRejected so a user with the right password is not told to retype it during the lock.
var ErrSignInLocked = errors.New("這個帳號因為連續登入失敗已被鎖住")

// ErrSignInLockoutStateStale signals that a concurrent attempt changed the streak between read and write; without this guard parallel guesses would all count as one.
var ErrSignInLockoutStateStale = errors.New("這次登入的計數已被另一次登入改寫")

// SignInLockedError carries the lock's end so callers don't re-derive the lock duration from settings.
type SignInLockedError struct {
	LockedUntil time.Time
}

func (s SignInLockedError) Error() string {
	// UTC so the message doesn't depend on the process timezone; callers convert to the viewer's.
	return fmt.Sprintf("%s，%s 之後才能再試",
		ErrSignInLocked.Error(),
		s.LockedUntil.UTC().Format(time.RFC3339))
}

// Is lets errors.Is match ErrSignInLocked while errors.As still reaches the lock end.
func (s SignInLockedError) Is(target error) bool {
	return target == ErrSignInLocked
}

// SignInDomain normalises the address like registration but refuses every problem with one identical error, so the refusal cannot be used to discover which addresses have accounts.
// Password length rules are deliberately not applied, since they govern what a password may be set to, not whether it matches.
type SignInDomain struct {
	email    string
	password string
}

// NewSignInDomain refuses blank or malformed input before storage is queried, so the store is never asked a question that reveals who is registered.
func NewSignInDomain(signInDto SignInDto) (SignInDomain, error) {
	email, emailError := NewEmailDomain(signInDto.Email)
	if emailError != nil {
		return SignInDomain{}, ErrCredentialsRejected
	}

	if signInDto.Password == "" {
		return SignInDomain{}, ErrCredentialsRejected
	}

	return SignInDomain{email: email.Value(), password: signInDto.Password}, nil
}

// Email is trimmed and lowercased, exactly as stored.
func (s SignInDomain) Email() string {
	return s.email
}

// Password is as typed, only for checking against the stored proof.
func (s SignInDomain) Password() string {
	return s.password
}

// SignInLockoutDomain owns every lockout rule: whether an attempt is refused before the password is checked, and the account's state after a failure or success.
type SignInLockoutDomain struct {
	user   User
	policy SignInLockoutPolicyVo
	now    time.Time
}

// NewSignInLockoutDomain takes now explicitly so both lock edges are testable.
func NewSignInLockoutDomain(
	user User, policy SignInLockoutPolicyVo, now time.Time,
) SignInLockoutDomain {
	return SignInLockoutDomain{user: user, policy: policy, now: now}
}

// Refusal returns nil or the lock error in one call, so callers cannot check "locked" without also getting the message.
func (s SignInLockoutDomain) Refusal() error {
	if !s.isLocked() {
		return nil
	}

	return SignInLockedError{LockedUntil: *s.user.LockedUntil}
}

// AfterFailure counts from zero again after an expired lock, so someone who sat out a lock gets the full threshold back rather than one attempt.
func (s SignInLockoutDomain) AfterFailure() SignInLockoutStateVo {
	failedSignInCount := s.user.FailedSignInCount + 1
	// A served lock is more than "not locked": a never-locked account's streak must keep climbing.
	if s.user.LockedUntil != nil && !s.isLocked() {
		failedSignInCount = 1
	}

	if failedSignInCount < s.policy.FailureThreshold {
		return SignInLockoutStateVo{FailedSignInCount: failedSignInCount}
	}

	lockedUntil := s.now.Add(s.policy.LockoutDuration).UTC()

	return SignInLockoutStateVo{
		FailedSignInCount: failedSignInCount,
		LockedUntil:       &lockedUntil,
	}
}

// AfterSuccess ends any streak regardless of length.
func (s SignInLockoutDomain) AfterSuccess() SignInLockoutStateVo {
	return SignInLockoutStateVo{FailedSignInCount: 0, LockedUntil: nil}
}

// isLocked treats the lock's end instant itself as already open.
func (s SignInLockoutDomain) isLocked() bool {
	if s.user.LockedUntil == nil {
		return false
	}

	return s.now.Before(*s.user.LockedUntil)
}

// passwordMinimumLength counts characters, not bytes.
const passwordMinimumLength = 8

// passwordMaximumByteLength is the hashing scheme's 72-byte limit, enforced here so users are told rather than silently truncated.
const passwordMaximumByteLength = 72

// PasswordDomain never trims or lowercases, because blanks and capitals are part of a password.
type PasswordDomain struct {
	value string
}

// NewPasswordDomain refuses an over-long password rather than trimming it, so nobody believes a longer password guards their account than actually does.
func NewPasswordDomain(password string) (PasswordDomain, error) {
	if password == "" {
		return PasswordDomain{}, fmt.Errorf("%w: 必須給一組密碼", ErrUserValidation)
	}

	if utf8.RuneCountInString(password) < passwordMinimumLength {
		return PasswordDomain{}, fmt.Errorf(
			"%w: 密碼至少要 %d 個字元", ErrUserValidation, passwordMinimumLength)
	}

	if len(password) > passwordMaximumByteLength {
		return PasswordDomain{}, fmt.Errorf(
			"%w: 密碼長度上限為 %d 個位元組（中文字一個算三個）",
			ErrUserValidation, passwordMaximumByteLength)
	}

	return PasswordDomain{value: password}, nil
}

// Value is exactly as typed and is not stored after being hashed.
func (p PasswordDomain) Value() string {
	return p.value
}

// PasswordChangeDomain reuses PasswordDomain's rules and adds only that the new password must differ from the current one.
type PasswordChangeDomain struct {
	currentPassword string
	newPassword     PasswordDomain
}

// NewPasswordChangeDomain judges the new password before the pair so the refusal is the one that must be fixed regardless; the current password is not judged, since it may predate current rules.
func NewPasswordChangeDomain(passwordChangeDto PasswordChangeDto) (PasswordChangeDomain, error) {
	newPassword, passwordError := NewPasswordDomain(passwordChangeDto.NewPassword)
	if passwordError != nil {
		return PasswordChangeDomain{}, passwordError
	}

	// Compared exactly as typed, since blanks and capitals are part of a password.
	if passwordChangeDto.CurrentPassword == passwordChangeDto.NewPassword {
		return PasswordChangeDomain{}, fmt.Errorf(
			"%w: 新密碼不得與目前的密碼相同", ErrUserValidation)
	}

	return PasswordChangeDomain{
		currentPassword: passwordChangeDto.CurrentPassword,
		newPassword:     newPassword,
	}, nil
}

// CurrentPassword is to be checked against the stored proof and kept nowhere.
func (p PasswordChangeDomain) CurrentPassword() string {
	return p.currentPassword
}

// NewPassword is to be hashed into the replacement proof and kept nowhere.
func (p PasswordChangeDomain) NewPassword() string {
	return p.newPassword.Value()
}
