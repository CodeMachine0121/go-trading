package user

import (
	"context"
	"errors"
	"time"
)

// UserUseCase owns registration, sign-in and identification.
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

// RegisterUser validates before hashing or writing, and returns the user awaiting activation along with what to do about it.
func (userUseCase *UserUseCase) RegisterUser(
	executionContext context.Context, registrationDto UserRegistrationDto,
) (UserDto, error) {
	registration, validationError := NewUserRegistrationDomain(registrationDto)
	if validationError != nil {
		return UserDto{}, validationError
	}

	passwordProof, proveError := userUseCase.passwordProofProxy.Prove(registration.Password())
	if proveError != nil {
		return UserDto{}, proveError
	}

	// Uniqueness is enforced by the write, not a prior lookup, so concurrent registrations cannot both pass.
	savedUser, saveError := userUseCase.userRepository.Save(
		executionContext, registration.ToEntity(passwordProof))
	if saveError != nil {
		return UserDto{}, saveError
	}

	return NewAccountActivationDomain(savedUser, userUseCase.activationPolicy).ToUserDto(), nil
}

// SignIn verifies credentials and stores a new session, returning its access and renewal tokens.
func (userUseCase *UserUseCase) SignIn(
	executionContext context.Context, signInDto SignInDto,
) (SessionTokensDto, error) {
	signIn, credentialsError := NewSignInDomain(signInDto)
	if credentialsError != nil {
		return SessionTokensDto{}, credentialsError
	}

	// A missing account is not returned early so the password check still runs (no timing leak on unregistered addresses), whereas a storage error is surfaced.
	user, findError := userUseCase.userRepository.FindOneByEmail(executionContext, signIn.Email())
	if findError != nil && !errors.Is(findError, ErrUserNotFound) {
		return SessionTokensDto{}, findError
	}

	now := userUseCase.now()

	// Checked before the bcrypt comparison so a locked account costs nothing and retries cannot extend the lock.
	if refusal := userUseCase.signInLockouts.refusalAt(user, now); refusal != nil {
		return SessionTokensDto{}, refusal
	}

	if !userUseCase.passwordProofProxy.Matches(signIn.Password(), user.PasswordProof) {
		if recordError := userUseCase.signInLockouts.recordFailure(executionContext, user); recordError != nil {
			return SessionTokensDto{}, recordError
		}

		return SessionTokensDto{}, ErrCredentialsRejected
	}

	// A failure to record the outcome fails the sign-in; swallowing it would silently disable the lockout.
	if recordError := userUseCase.signInLockouts.recordSuccess(executionContext, user, now); recordError != nil {
		return SessionTokensDto{}, recordError
	}

	refreshToken, accessToken, materialError := userUseCase.newSessionMaterial(AccessTokenClaimsVo{
		UserID:    user.ID,
		ExpiresAt: now.Add(userUseCase.sessionLifetimes.AccessToken),
	})
	if materialError != nil {
		return SessionTokensDto{}, materialError
	}

	// A new chain is identified by the renewal-token digest, which is already unique and random.
	savedSession, saveError := userUseCase.sessionRepository.Save(executionContext, Session{
		UserID:             user.ID,
		ChainID:            refreshToken.Digest,
		RefreshTokenDigest: refreshToken.Digest,
		ExpiresAt:          now.Add(userUseCase.sessionLifetimes.RefreshToken).UTC(),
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
func (userUseCase *UserUseCase) RenewSession(
	executionContext context.Context, renewalDto SessionRenewalDto,
) (SessionTokensDto, error) {
	sessionTokens, _, renewError := userUseCase.RotateSession(executionContext, SessionRenewalDto{
		RefreshToken: renewalDto.RefreshToken,
	})
	if renewError != nil {
		return SessionTokensDto{}, renewError
	}

	return sessionTokens.ToDto(), nil
}

// RotateSession renews a session only through the channel that opened it, and also returns the moment it did, so a caller counts the new lifetime from the same reading of the clock.
func (userUseCase *UserUseCase) RotateSession(
	executionContext context.Context, renewalDto SessionRenewalDto,
) (SessionTokensVo, time.Time, error) {
	storedSession, sessionExists, findError := userUseCase.sessionHolding(
		executionContext, renewalDto.RefreshToken)
	if findError != nil {
		return SessionTokensVo{}, time.Time{}, findError
	}
	if !sessionExists {
		return SessionTokensVo{}, time.Time{}, ErrAuthenticationRequired
	}

	session := storedSession.ToDomain()
	now := userUseCase.now()

	if session.Revoked() {
		return SessionTokensVo{}, time.Time{}, userUseCase.tornDownChain(executionContext, session.ChainID())
	}

	if renewalError := session.CheckRenewalBy(renewalDto.ConnectorClientIdentifier, now); renewalError != nil {
		return SessionTokensVo{}, time.Time{}, renewalError
	}

	if _, userError := userUseCase.userRepository.FindOne(
		executionContext, session.UserID()); userError != nil {
		if errors.Is(userError, ErrUserNotFound) {
			return SessionTokensVo{}, time.Time{}, ErrAuthenticationRequired
		}

		return SessionTokensVo{}, time.Time{}, userError
	}

	refreshToken, accessToken, materialError := userUseCase.newSessionMaterial(
		session.ToAccessTokenClaims(now.Add(userUseCase.sessionLifetimes.AccessToken)))
	if materialError != nil {
		return SessionTokensVo{}, time.Time{}, materialError
	}

	rotatedSession, rotateError := userUseCase.sessionRepository.Rotate(
		executionContext,
		session.ID(),
		session.Renewed(refreshToken.Digest, now, userUseCase.sessionLifetimes.RefreshToken),
	)
	// A rotation refused by the store means a concurrent renewal or sign-out used this token, so treat it as reuse and revoke the chain.
	if errors.Is(rotateError, ErrSessionAlreadyRotated) {
		return SessionTokensVo{}, time.Time{}, userUseCase.tornDownChain(executionContext, session.ChainID())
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
func (userUseCase *UserUseCase) RevokeSession(
	executionContext context.Context, renewalDto SessionRenewalDto,
) error {
	storedSession, sessionExists, findError := userUseCase.sessionHolding(
		executionContext, renewalDto.RefreshToken)
	if findError != nil {
		return findError
	}
	if !sessionExists {
		return nil
	}

	// Revoke the whole chain, i.e. the device's sign-in, not just this session.
	return userUseCase.sessionRepository.RevokeChain(executionContext, storedSession.ChainID)
}

// tornDownChain revokes a chain after detected token reuse; failing to revoke fails the request.
func (userUseCase *UserUseCase) tornDownChain(
	executionContext context.Context, chainID string,
) error {
	if revokeError := userUseCase.sessionRepository.RevokeChain(
		executionContext, chainID); revokeError != nil {
		return revokeError
	}

	return ErrAuthenticationRequired
}

// sessionHolding looks up the session for a renewal token, reporting "not found" separately because callers react to it differently; an empty token skips storage.
func (userUseCase *UserUseCase) sessionHolding(
	executionContext context.Context, refreshToken string,
) (Session, bool, error) {
	if refreshToken == "" {
		return Session{}, false, nil
	}

	storedSession, findError := userUseCase.sessionRepository.FindOneByDigest(
		executionContext, userUseCase.refreshTokenProxy.DigestOf(refreshToken))
	if errors.Is(findError, ErrSessionNotFound) {
		return Session{}, false, nil
	}
	if findError != nil {
		return Session{}, false, findError
	}

	return storedSession, true, nil
}

// newSessionMaterial mints and signs tokens before any write, so a failure leaves no session behind and does not end the caller's existing one.
func (userUseCase *UserUseCase) newSessionMaterial(
	accessTokenClaims AccessTokenClaimsVo,
) (RefreshTokenVo, AccessTokenVo, error) {
	refreshToken, mintError := userUseCase.refreshTokenProxy.Mint()
	if mintError != nil {
		return RefreshTokenVo{}, AccessTokenVo{}, mintError
	}

	accessToken, issueError := userUseCase.accessTokenProxy.Issue(accessTokenClaims)
	if issueError != nil {
		return RefreshTokenVo{}, AccessTokenVo{}, issueError
	}

	return refreshToken, accessToken, nil
}

// IdentifyUser resolves a token's user even if not yet activated, so a waiting user can check their status.
func (userUseCase *UserUseCase) IdentifyUser(
	executionContext context.Context, accessToken string,
) (UserDto, error) {
	if accessToken == "" {
		return UserDto{}, ErrAuthenticationRequired
	}

	userID, identifyError := userUseCase.accessTokenProxy.UserIdentifiedBy(accessToken)
	if identifyError != nil {
		return UserDto{}, identifyError
	}

	user, findError := userUseCase.identifiedUserByID(executionContext, userID)
	if findError != nil {
		return UserDto{}, findError
	}

	return NewAccountActivationDomain(user, userUseCase.activationPolicy).ToUserDto(), nil
}

// IdentifyActivatedUser is the single activation check every endpoint uses; identification happens first so a broken token is not reported as "not activated".
func (userUseCase *UserUseCase) IdentifyActivatedUser(
	executionContext context.Context, accessToken string,
) (UserDto, error) {
	return userUseCase.activatedUser(executionContext, accessToken)
}

// IdentifyActivatedWebUser refuses connector tokens, so a connector cannot act where only the user in the browser may.
func (userUseCase *UserUseCase) IdentifyActivatedWebUser(
	executionContext context.Context, accessToken string,
) (UserDto, error) {
	if accessToken == "" {
		return UserDto{}, ErrAuthenticationRequired
	}

	claims, claimsError := userUseCase.accessTokenProxy.ClaimsOf(accessToken)
	if claimsError != nil {
		return UserDto{}, claimsError
	}
	if claims.BelongsToConnector() {
		return UserDto{}, ErrAuthenticationRequired
	}

	return userUseCase.activatedUserByID(executionContext, claims.UserID)
}

// IdentifyActivatedAdministrator checks activation first, so a pending administrator gets the activation instruction rather than a refusal.
func (userUseCase *UserUseCase) IdentifyActivatedAdministrator(
	executionContext context.Context, accessToken string,
) (UserDto, error) {
	userDto, identifyError := userUseCase.activatedUser(executionContext, accessToken)
	if identifyError != nil {
		return UserDto{}, identifyError
	}
	if !userDto.IsAdmin {
		return UserDto{}, ErrAdministratorRequired
	}

	return userDto, nil
}

func (userUseCase *UserUseCase) activatedUser(
	executionContext context.Context, accessToken string,
) (UserDto, error) {
	if accessToken == "" {
		return UserDto{}, ErrAuthenticationRequired
	}

	userID, identifyError := userUseCase.accessTokenProxy.UserIdentifiedBy(accessToken)
	if identifyError != nil {
		return UserDto{}, identifyError
	}

	return userUseCase.activatedUserByID(executionContext, userID)
}

func (userUseCase *UserUseCase) activatedUserByID(
	executionContext context.Context, userID uint,
) (UserDto, error) {
	user, identifyError := userUseCase.identifiedUserByID(executionContext, userID)
	if identifyError != nil {
		return UserDto{}, identifyError
	}

	activation := NewAccountActivationDomain(user, userUseCase.activationPolicy)
	if activation.Pending() {
		return UserDto{}, activation.NotActivatedError()
	}

	return activation.ToUserDto(), nil
}

// identifiedUserByID reads the user through userIdentityMemory when enabled so activated lookups avoid repeating DB reads while pending and missing accounts are never cached.
func (userUseCase *UserUseCase) identifiedUserByID(
	executionContext context.Context, userID uint,
) (User, error) {
	user, findError := userUseCase.userIdentityMemory.RecallOrFetch(
		executionContext,
		userID,
		func(fetchContext context.Context) (User, error) {
			return userUseCase.userRepository.FindOne(fetchContext, userID)
		},
	)
	if errors.Is(findError, ErrUserNotFound) {
		return User{}, ErrAuthenticationRequired
	}
	if findError != nil {
		return User{}, findError
	}

	return user, nil
}

// ChangePassword runs cheap validation before the slow bcrypt check and revokes every open session; the user ID comes from the token, never the request.
func (userUseCase *UserUseCase) ChangePassword(
	executionContext context.Context, userID uint, passwordChangeDto PasswordChangeDto,
) error {
	passwordChange, validationError := NewPasswordChangeDomain(passwordChangeDto)
	if validationError != nil {
		return validationError
	}

	user, findError := userUseCase.userRepository.FindOne(executionContext, userID)
	if errors.Is(findError, ErrUserNotFound) {
		return ErrAuthenticationRequired
	}
	if findError != nil {
		return findError
	}

	// No timing decoy needed here: the user is already identified, so there is nothing to enumerate.
	if !userUseCase.passwordProofProxy.Matches(
		passwordChange.CurrentPassword(), user.PasswordProof) {
		return ErrCurrentPasswordRejected
	}

	newPasswordProof, proveError := userUseCase.passwordProofProxy.Prove(
		passwordChange.NewPassword())
	if proveError != nil {
		return proveError
	}

	if changeError := userUseCase.userRepository.ChangePasswordProof(
		executionContext, userID, newPasswordProof); changeError != nil {
		return changeError
	}
	userUseCase.userIdentityMemory.Forget(userID)

	return nil
}
