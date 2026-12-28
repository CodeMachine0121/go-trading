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

// Register validates before hashing or writing, and returns the user awaiting activation along with what to do about
// it.
func (u *UserUseCase) Register(
	ctx context.Context, registrationDto UserRegistrationDto,
) (UserDto, error) {
	registration, err := NewUserRegistrationDomain(registrationDto)
	if err != nil {
		return UserDto{}, err
	}

	passwordProof, err := u.passwordProofProxy.Prove(registration.Password())
	if err != nil {
		return UserDto{}, err
	}

	// Uniqueness is enforced by the write, not a prior lookup, so concurrent registrations cannot both pass.
	savedUser, err := u.userRepository.Save(
		ctx, registration.ToEntity(passwordProof))
	if err != nil {
		return UserDto{}, err
	}

	return NewAccountActivationDomain(savedUser, u.activationPolicy).ToUserDto(), nil
}

// SignIn verifies credentials and stores a new session, returning its access and renewal tokens.
func (u *UserUseCase) SignIn(
	ctx context.Context, signInDto SignInDto,
) (SessionTokensDto, error) {
	signIn, err := NewSignInDomain(signInDto)
	if err != nil {
		return SessionTokensDto{}, err
	}

	// A missing account is not returned early so the password check still runs (no timing leak on unregistered
	// addresses), whereas a storage error is surfaced.
	user, err := u.userRepository.FindByEmail(ctx, signIn.Email())
	if err != nil && !errors.Is(err, ErrUserNotFound) {
		return SessionTokensDto{}, err
	}

	now := u.now()

	// Checked before the bcrypt comparison so a locked account costs nothing and retries cannot extend the lock.
	if refusal := u.signInLockouts.refusalAt(user, now); refusal != nil {
		return SessionTokensDto{}, refusal
	}

	if !u.passwordProofProxy.Matches(signIn.Password(), user.PasswordProof) {
		if recordError := u.signInLockouts.recordFailure(ctx, user); recordError != nil {
			return SessionTokensDto{}, recordError
		}

		return SessionTokensDto{}, ErrCredentialsRejected
	}

	// A failure to record the outcome fails the sign-in; swallowing it would silently disable the lockout.
	if recordError := u.signInLockouts.recordSuccess(ctx, user, now); recordError != nil {
		return SessionTokensDto{}, recordError
	}

	refreshToken, accessToken, err := u.newSessionMaterial(AccessTokenClaimsVo{
		UserID:    user.ID,
		ExpiresAt: now.Add(u.sessionLifetimes.AccessToken),
	})
	if err != nil {
		return SessionTokensDto{}, err
	}

	// A new chain is identified by the renewal-token digest, which is already unique and random.
	savedSession, err := u.sessionRepository.Save(ctx, Session{
		UserID:             user.ID,
		ChainID:            refreshToken.Digest,
		RefreshTokenDigest: refreshToken.Digest,
		ExpiresAt:          now.Add(u.sessionLifetimes.RefreshToken).UTC(),
	})
	if err != nil {
		return SessionTokensDto{}, err
	}

	return SessionTokensVo{
		AccessToken:           accessToken,
		RefreshToken:          refreshToken,
		RefreshTokenExpiresAt: savedSession.ExpiresAt,
	}.ToDto(), nil
}

// RenewSession rotates a web renewal token; reuse of an already-rotated token signals theft, so the whole chain is
// revoked.
func (u *UserUseCase) RenewSession(
	ctx context.Context, renewalDto SessionRenewalDto,
) (SessionTokensDto, error) {
	sessionTokens, _, err := u.RotateSession(ctx, SessionRenewalDto{
		RefreshToken: renewalDto.RefreshToken,
	})
	if err != nil {
		return SessionTokensDto{}, err
	}

	return sessionTokens.ToDto(), nil
}

// RotateSession renews a session only through the channel that opened it, and also returns the moment it did, so a
// caller counts the new lifetime from the same reading of the clock.
func (u *UserUseCase) RotateSession(
	ctx context.Context, renewalDto SessionRenewalDto,
) (SessionTokensVo, time.Time, error) {
	storedSession, sessionExists, err := u.sessionHolding(
		ctx, renewalDto.RefreshToken)
	if err != nil {
		return SessionTokensVo{}, time.Time{}, err
	}
	if !sessionExists {
		return SessionTokensVo{}, time.Time{}, ErrAuthenticationRequired
	}

	session := storedSession.ToDomain()
	now := u.now()

	if session.IsRevoked() {
		return SessionTokensVo{}, time.Time{}, u.tornDownChain(ctx, session.ChainID())
	}

	if renewalError := session.CheckRenewalBy(renewalDto.ConnectorClientIdentifier, now); renewalError != nil {
		return SessionTokensVo{}, time.Time{}, renewalError
	}

	if _, userError := u.userRepository.FindByID(
		ctx, session.UserID()); userError != nil {
		if errors.Is(userError, ErrUserNotFound) {
			return SessionTokensVo{}, time.Time{}, ErrAuthenticationRequired
		}

		return SessionTokensVo{}, time.Time{}, userError
	}

	refreshToken, accessToken, err := u.newSessionMaterial(
		session.ToAccessTokenClaims(now.Add(u.sessionLifetimes.AccessToken)))
	if err != nil {
		return SessionTokensVo{}, time.Time{}, err
	}

	rotatedSession, err := u.sessionRepository.Rotate(
		ctx,
		session.ID(),
		session.Renewed(refreshToken.Digest, now, u.sessionLifetimes.RefreshToken),
	)
	// A rotation refused by the store means a concurrent renewal or sign-out used this token, so treat it as reuse and
	// revoke the chain.
	if errors.Is(err, ErrSessionAlreadyRotated) {
		return SessionTokensVo{}, time.Time{}, u.tornDownChain(ctx, session.ChainID())
	}
	if err != nil {
		return SessionTokensVo{}, time.Time{}, err
	}

	return SessionTokensVo{
		AccessToken:           accessToken,
		RefreshToken:          refreshToken,
		RefreshTokenExpiresAt: rotatedSession.ExpiresAt,
	}, now, nil
}

// RevokeSession ends the sign-in a renewal token belongs to; an unknown token is success, and the stateless access
// token stays valid until it expires.
func (u *UserUseCase) RevokeSession(
	ctx context.Context, renewalDto SessionRenewalDto,
) error {
	storedSession, sessionExists, err := u.sessionHolding(
		ctx, renewalDto.RefreshToken)
	if err != nil {
		return err
	}
	if !sessionExists {
		return nil
	}

	// Revoke the whole chain, i.e. the device's sign-in, not just this session.
	return u.sessionRepository.RevokeChain(ctx, storedSession.ChainID)
}

// tornDownChain revokes a chain after detected token reuse; failing to revoke fails the request.
func (u *UserUseCase) tornDownChain(
	ctx context.Context, chainID string,
) error {
	if err := u.sessionRepository.RevokeChain(
		ctx, chainID); err != nil {
		return err
	}

	return ErrAuthenticationRequired
}

// sessionHolding looks up the session for a renewal token, reporting "not found" separately because callers react to it
// differently; an empty token skips storage.
func (u *UserUseCase) sessionHolding(
	ctx context.Context, refreshToken string,
) (Session, bool, error) {
	if refreshToken == "" {
		return Session{}, false, nil
	}

	storedSession, err := u.sessionRepository.FindByDigest(
		ctx, u.refreshTokenProxy.DigestOf(refreshToken))
	if errors.Is(err, ErrSessionNotFound) {
		return Session{}, false, nil
	}
	if err != nil {
		return Session{}, false, err
	}

	return storedSession, true, nil
}

// newSessionMaterial mints and signs tokens before any write, so a failure leaves no session behind and does not end
// the caller's existing one.
func (u *UserUseCase) newSessionMaterial(
	accessTokenClaims AccessTokenClaimsVo,
) (RefreshTokenVo, AccessTokenVo, error) {
	refreshToken, err := u.refreshTokenProxy.Mint()
	if err != nil {
		return RefreshTokenVo{}, AccessTokenVo{}, err
	}

	accessToken, err := u.accessTokenProxy.Issue(accessTokenClaims)
	if err != nil {
		return RefreshTokenVo{}, AccessTokenVo{}, err
	}

	return refreshToken, accessToken, nil
}

// ChangePassword runs cheap validation before the slow bcrypt check and revokes every open session; the user ID comes
// from the token, never the request.
func (u *UserUseCase) ChangePassword(
	ctx context.Context, userID uint, passwordChangeDto PasswordChangeDto,
) error {
	passwordChange, err := NewPasswordChangeDomain(passwordChangeDto)
	if err != nil {
		return err
	}

	user, err := u.userRepository.FindByID(ctx, userID)
	if errors.Is(err, ErrUserNotFound) {
		return ErrAuthenticationRequired
	}
	if err != nil {
		return err
	}

	// No timing decoy needed here: the user is already identified, so there is nothing to enumerate.
	if !u.passwordProofProxy.Matches(
		passwordChange.CurrentPassword(), user.PasswordProof) {
		return ErrCurrentPasswordRejected
	}

	newPasswordProof, err := u.passwordProofProxy.Prove(
		passwordChange.NewPassword())
	if err != nil {
		return err
	}

	if changeError := u.userRepository.ChangePasswordProof(
		ctx, userID, newPasswordProof); changeError != nil {
		return changeError
	}
	u.userIdentityMemory.Forget(userID)

	return nil
}
