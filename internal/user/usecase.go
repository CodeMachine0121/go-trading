package user

import (
	"context"
	"errors"
	"time"
)

// UserUseCase owns registration, sign-in and the sessions a sign-in opens.
type UserUseCase struct {
	userRepository     IUserRepository
	sessionRepository  ISessionRepository
	passwordProofProxy IPasswordProofProxy
	accessTokenProxy   IAccessTokenProxy
	refreshTokenProxy  IRefreshTokenProxy
	now                func() time.Time
	sessionLifetimes   SessionLifetimesVo
	activationPolicy   AccountActivationPolicyVo
	signInLockouts     signInLockouts
	userIdentityMemory *UserIdentityMemory
}

func NewUserUseCase(
	userRepository IUserRepository,
	sessionRepository ISessionRepository,
	passwordProofProxy IPasswordProofProxy,
	accessTokenProxy IAccessTokenProxy,
	refreshTokenProxy IRefreshTokenProxy,
	now func() time.Time,
	sessionLifetimes SessionLifetimesVo,
	activationPolicy AccountActivationPolicyVo,
	lockoutPolicy SignInLockoutPolicyVo,
	userIdentityMemory *UserIdentityMemory,
) *UserUseCase {
	return &UserUseCase{
		userRepository:     userRepository,
		sessionRepository:  sessionRepository,
		passwordProofProxy: passwordProofProxy,
		accessTokenProxy:   accessTokenProxy,
		refreshTokenProxy:  refreshTokenProxy,
		now:                now,
		sessionLifetimes:   sessionLifetimes,
		activationPolicy:   activationPolicy,
		signInLockouts:     signInLockouts{userRepository: userRepository, policy: lockoutPolicy, now: now},
		userIdentityMemory: userIdentityMemory,
	}
}

// Register validates before hashing or writing, and returns the user awaiting activation along with what to do about it.
func (u *UserUseCase) Register(
	executionContext context.Context, registrationDto UserRegistrationDto,
) (UserDto, error) {
	registration, validationError := NewUserRegistrationDomain(registrationDto)
	if validationError != nil {
		return UserDto{}, validationError
	}

	passwordProof, proveError := u.passwordProofProxy.Prove(registration.Password())
	if proveError != nil {
		return UserDto{}, proveError
	}

	// Uniqueness is enforced by the write, not a prior lookup, so concurrent registrations cannot both pass.
	savedUser, saveError := u.userRepository.Save(
		executionContext, registration.ToEntity(passwordProof))
	if saveError != nil {
		return UserDto{}, saveError
	}

	return NewAccountActivationDomain(savedUser, u.activationPolicy).ToUserDto(), nil
}

// SignIn verifies credentials and stores a new session, returning its access and renewal tokens.
func (u *UserUseCase) SignIn(
	executionContext context.Context, signInDto SignInDto,
) (SessionTokensDto, error) {
	signIn, credentialsError := NewSignInDomain(signInDto)
	if credentialsError != nil {
		return SessionTokensDto{}, credentialsError
	}

	// A missing account is not returned early so the password check still runs (no timing leak on unregistered addresses), whereas a storage error is surfaced.
	user, findError := u.userRepository.FindByEmail(executionContext, signIn.Email())
	if findError != nil && !errors.Is(findError, ErrUserNotFound) {
		return SessionTokensDto{}, findError
	}

	now := u.now()

	// Checked before the bcrypt comparison so a locked account costs nothing and retries cannot extend the lock.
	if refusal := u.signInLockouts.refusalAt(user, now); refusal != nil {
		return SessionTokensDto{}, refusal
	}

	if !u.passwordProofProxy.Matches(signIn.Password(), user.PasswordProof) {
		if recordError := u.signInLockouts.recordFailure(executionContext, user); recordError != nil {
			return SessionTokensDto{}, recordError
		}

		return SessionTokensDto{}, ErrCredentialsRejected
	}

	// A failure to record the outcome fails the sign-in; swallowing it would silently disable the lockout.
	if recordError := u.signInLockouts.recordSuccess(executionContext, user, now); recordError != nil {
		return SessionTokensDto{}, recordError
	}

	refreshToken, accessToken, materialError := u.newSessionMaterial(AccessTokenClaimsVo{
		UserID:    user.ID,
		ExpiresAt: now.Add(u.sessionLifetimes.AccessToken),
	})
	if materialError != nil {
		return SessionTokensDto{}, materialError
	}

	// A new chain is identified by the renewal-token digest, which is already unique and random.
	savedSession, saveError := u.sessionRepository.Save(executionContext, Session{
		UserID:             user.ID,
		ChainID:            refreshToken.Digest,
		RefreshTokenDigest: refreshToken.Digest,
		ExpiresAt:          now.Add(u.sessionLifetimes.RefreshToken).UTC(),
	})
	if saveError != nil {
		return SessionTokensDto{}, saveError
	}

	return SessionTokensVo{
		AccessToken:           accessToken,
		RefreshToken:          refreshToken,
		RefreshTokenExpiresAt: savedSession.ExpiresAt,
	}.ToDto(), nil
}

// RenewSession rotates a web renewal token; reuse of an already-rotated token signals theft, so the whole chain is revoked.
func (u *UserUseCase) RenewSession(
	executionContext context.Context, renewalDto SessionRenewalDto,
) (SessionTokensDto, error) {
	sessionTokens, _, renewError := u.RotateSession(executionContext, SessionRenewalDto{
		RefreshToken: renewalDto.RefreshToken,
	})
	if renewError != nil {
		return SessionTokensDto{}, renewError
	}

	return sessionTokens.ToDto(), nil
}

// RotateSession renews a session only through the channel that opened it, and also returns the moment it did, so a caller counts the new lifetime from the same reading of the clock.
func (u *UserUseCase) RotateSession(
	executionContext context.Context, renewalDto SessionRenewalDto,
) (SessionTokensVo, time.Time, error) {
	storedSession, sessionExists, findError := u.sessionHolding(
		executionContext, renewalDto.RefreshToken)
	if findError != nil {
		return SessionTokensVo{}, time.Time{}, findError
	}
	if !sessionExists {
		return SessionTokensVo{}, time.Time{}, ErrAuthenticationRequired
	}

	session := storedSession.ToDomain()
	now := u.now()

	if session.IsRevoked() {
		return SessionTokensVo{}, time.Time{}, u.tornDownChain(executionContext, session.ChainID())
	}

	if renewalError := session.CheckRenewalBy(renewalDto.ConnectorClientIdentifier, now); renewalError != nil {
		return SessionTokensVo{}, time.Time{}, renewalError
	}

	if _, userError := u.userRepository.FindByID(
		executionContext, session.UserID()); userError != nil {
		if errors.Is(userError, ErrUserNotFound) {
			return SessionTokensVo{}, time.Time{}, ErrAuthenticationRequired
		}

		return SessionTokensVo{}, time.Time{}, userError
	}

	refreshToken, accessToken, materialError := u.newSessionMaterial(
		session.ToAccessTokenClaims(now.Add(u.sessionLifetimes.AccessToken)))
	if materialError != nil {
		return SessionTokensVo{}, time.Time{}, materialError
	}

	rotatedSession, rotateError := u.sessionRepository.Rotate(
		executionContext,
		session.ID(),
		session.Renewed(refreshToken.Digest, now, u.sessionLifetimes.RefreshToken),
	)
	// A rotation refused by the store means a concurrent renewal or sign-out used this token, so treat it as reuse and revoke the chain.
	if errors.Is(rotateError, ErrSessionAlreadyRotated) {
		return SessionTokensVo{}, time.Time{}, u.tornDownChain(executionContext, session.ChainID())
	}
	if rotateError != nil {
		return SessionTokensVo{}, time.Time{}, rotateError
	}

	return SessionTokensVo{
		AccessToken:           accessToken,
		RefreshToken:          refreshToken,
		RefreshTokenExpiresAt: rotatedSession.ExpiresAt,
	}, now, nil
}

// RevokeSession ends the sign-in a renewal token belongs to; an unknown token is success, and the stateless access token stays valid until it expires.
func (u *UserUseCase) RevokeSession(
	executionContext context.Context, renewalDto SessionRenewalDto,
) error {
	storedSession, sessionExists, findError := u.sessionHolding(
		executionContext, renewalDto.RefreshToken)
	if findError != nil {
		return findError
	}
	if !sessionExists {
		return nil
	}

	// Revoke the whole chain, i.e. the device's sign-in, not just this session.
	return u.sessionRepository.RevokeChain(executionContext, storedSession.ChainID)
}

// tornDownChain revokes a chain after detected token reuse; failing to revoke fails the request.
func (u *UserUseCase) tornDownChain(
	executionContext context.Context, chainID string,
) error {
	if revokeError := u.sessionRepository.RevokeChain(
		executionContext, chainID); revokeError != nil {
		return revokeError
	}

	return ErrAuthenticationRequired
}

// sessionHolding looks up the session for a renewal token, reporting "not found" separately because callers react to it differently; an empty token skips storage.
func (u *UserUseCase) sessionHolding(
	executionContext context.Context, refreshToken string,
) (Session, bool, error) {
	if refreshToken == "" {
		return Session{}, false, nil
	}

	storedSession, findError := u.sessionRepository.FindByDigest(
		executionContext, u.refreshTokenProxy.DigestOf(refreshToken))
	if errors.Is(findError, ErrSessionNotFound) {
		return Session{}, false, nil
	}
	if findError != nil {
		return Session{}, false, findError
	}

	return storedSession, true, nil
}

// newSessionMaterial mints and signs tokens before any write, so a failure leaves no session behind and does not end the caller's existing one.
func (u *UserUseCase) newSessionMaterial(
	accessTokenClaims AccessTokenClaimsVo,
) (RefreshTokenVo, AccessTokenVo, error) {
	refreshToken, mintError := u.refreshTokenProxy.Mint()
	if mintError != nil {
		return RefreshTokenVo{}, AccessTokenVo{}, mintError
	}

	accessToken, issueError := u.accessTokenProxy.Issue(accessTokenClaims)
	if issueError != nil {
		return RefreshTokenVo{}, AccessTokenVo{}, issueError
	}

	return refreshToken, accessToken, nil
}

// ChangePassword runs cheap validation before the slow bcrypt check and revokes every open session; the user ID comes from the token, never the request.
func (u *UserUseCase) ChangePassword(
	executionContext context.Context, userID uint, passwordChangeDto PasswordChangeDto,
) error {
	passwordChange, validationError := NewPasswordChangeDomain(passwordChangeDto)
	if validationError != nil {
		return validationError
	}

	user, findError := u.userRepository.FindByID(executionContext, userID)
	if errors.Is(findError, ErrUserNotFound) {
		return ErrAuthenticationRequired
	}
	if findError != nil {
		return findError
	}

	// No timing decoy needed here: the user is already identified, so there is nothing to enumerate.
	if !u.passwordProofProxy.Matches(
		passwordChange.CurrentPassword(), user.PasswordProof) {
		return ErrCurrentPasswordRejected
	}

	newPasswordProof, proveError := u.passwordProofProxy.Prove(
		passwordChange.NewPassword())
	if proveError != nil {
		return proveError
	}

	if changeError := u.userRepository.ChangePasswordProof(
		executionContext, userID, newPasswordProof); changeError != nil {
		return changeError
	}
	u.userIdentityMemory.Forget(userID)

	return nil
}
