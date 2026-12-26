package user

import (
	"context"
	"errors"
	"log"
	"time"
)

// UserService owns registration, sign-in and identification.
type UserService struct {
	userRepository     IUserRepository
	sessionRepository  ISessionRepository
	passwordProofProxy IPasswordProofProxy
	accessTokenProxy   IAccessTokenProxy
	refreshTokenProxy  IRefreshTokenProxy
	now                func() time.Time
	sessionLifetimes   SessionLifetimesVo
	activationPolicy   AccountActivationPolicyVo
	lockoutPolicy      SignInLockoutPolicyVo
	userIdentityMemory *UserIdentityMemory
}

func NewUserService(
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
) *UserService {
	return &UserService{
		userRepository:     userRepository,
		sessionRepository:  sessionRepository,
		passwordProofProxy: passwordProofProxy,
		accessTokenProxy:   accessTokenProxy,
		refreshTokenProxy:  refreshTokenProxy,
		now:                now,
		sessionLifetimes:   sessionLifetimes,
		activationPolicy:   activationPolicy,
		lockoutPolicy:      lockoutPolicy,
		userIdentityMemory: userIdentityMemory,
	}
}

// RegisterUser validates before hashing or writing, and returns the user awaiting activation along with what to do about it.
func (userService *UserService) RegisterUser(
	executionContext context.Context, registrationDto UserRegistrationDto,
) (UserDto, error) {
	registration, validationError := NewUserRegistrationDomain(registrationDto)
	if validationError != nil {
		return UserDto{}, validationError
	}

	passwordProof, proveError := userService.passwordProofProxy.Prove(registration.Password())
	if proveError != nil {
		return UserDto{}, proveError
	}

	// Uniqueness is enforced by the write, not a prior lookup, so concurrent registrations cannot both pass.
	savedUser, saveError := userService.userRepository.Save(
		executionContext, registration.ToEntity(passwordProof))
	if saveError != nil {
		return UserDto{}, saveError
	}

	return NewAccountActivationDomain(savedUser, userService.activationPolicy).ToUserDto(), nil
}

// signInFailureCountingAttempts bounds optimistic-concurrency retries when counting a failed sign-in; it matches the lockout threshold so the retries cannot all be lost.
const signInFailureCountingAttempts = 3

// SignIn verifies credentials and stores a new session, returning its access and renewal tokens.
func (userService *UserService) SignIn(
	executionContext context.Context, signInDto SignInDto,
) (SessionTokensDto, error) {
	signIn, credentialsError := NewSignInDomain(signInDto)
	if credentialsError != nil {
		return SessionTokensDto{}, credentialsError
	}

	// A missing account is not returned early so the password check still runs (no timing leak on unregistered addresses), whereas a storage error is surfaced.
	user, findError := userService.userRepository.FindOneByEmail(executionContext, signIn.Email())
	if findError != nil && !errors.Is(findError, ErrUserNotFound) {
		return SessionTokensDto{}, findError
	}

	now := userService.now()
	lockout := NewSignInLockoutDomain(user, userService.lockoutPolicy, now)

	// Checked before the bcrypt comparison so a locked account costs nothing and retries cannot extend the lock.
	if refusal := lockout.Refusal(); refusal != nil {
		return SessionTokensDto{}, refusal
	}

	if !userService.passwordProofProxy.Matches(signIn.Password(), user.PasswordProof) {
		if recordError := userService.countFailedSignIn(executionContext, user); recordError != nil {
			return SessionTokensDto{}, recordError
		}

		return SessionTokensDto{}, ErrCredentialsRejected
	}

	// A failure to record the outcome fails the sign-in; swallowing it would silently disable the lockout.
	if recordError := userService.recordSignInOutcome(
		executionContext, user.ID, user.FailedSignInCount,
		lockout.AfterSuccess()); recordError != nil {
		return SessionTokensDto{}, recordError
	}

	refreshToken, accessToken, materialError := userService.newSessionMaterial(AccessTokenClaimsVo{
		UserID:    user.ID,
		ExpiresAt: now.Add(userService.sessionLifetimes.AccessToken),
	})
	if materialError != nil {
		return SessionTokensDto{}, materialError
	}

	// A new chain is identified by the renewal-token digest, which is already unique and random.
	savedSession, saveError := userService.sessionRepository.Save(executionContext, Session{
		UserID:             user.ID,
		ChainID:            refreshToken.Digest,
		RefreshTokenDigest: refreshToken.Digest,
		ExpiresAt:          now.Add(userService.sessionLifetimes.RefreshToken).UTC(),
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

// recordSignInOutcome is a no-op for an unregistered address (user ID zero), so it leaves no trace and reads like any other wrong pair.
func (userService *UserService) recordSignInOutcome(
	executionContext context.Context,
	userID uint,
	observedFailedSignInCount int,
	state SignInLockoutStateVo,
) error {
	if userID == 0 {
		return nil
	}

	return userService.userRepository.SaveSignInLockoutState(
		executionContext, userID, observedFailedSignInCount, state)
}

// countFailedSignIn retries on write conflicts so parallel guesses cannot collapse into one increment; running out of retries is an error, not forgiven.
func (userService *UserService) countFailedSignIn(
	executionContext context.Context, user User,
) error {
	for range signInFailureCountingAttempts {
		lockout := NewSignInLockoutDomain(user, userService.lockoutPolicy,
			userService.now())

		// Already locked by a concurrent attempt; counting again would push the lock end further out.
		if lockout.Refusal() != nil {
			return nil
		}

		nextStanding := lockout.AfterFailure()

		recordError := userService.recordSignInOutcome(
			executionContext, user.ID, user.FailedSignInCount, nextStanding)
		if !errors.Is(recordError, ErrSignInLockoutStateStale) {
			if recordError == nil && nextStanding.LockedUntil != nil {
				// Log only when the account locks, not every failure.
				log.Printf("sign in lockout: account %d shut until %s after %d consecutive failures",
					user.ID, nextStanding.LockedUntil.Format(time.RFC3339),
					nextStanding.FailedSignInCount)
			}

			return recordError
		}

		freshUser, findError := userService.userRepository.FindOne(executionContext, user.ID)
		if findError != nil {
			return findError
		}
		user = freshUser
	}

	// Retries exhausted: if the reloaded row is now locked, this attempt is accounted for.
	if NewSignInLockoutDomain(
		user, userService.lockoutPolicy, userService.now()).Refusal() != nil {
		return nil
	}

	return ErrSignInLockoutStateStale
}

// RenewSession rotates a web renewal token; reuse of an already-rotated token signals theft, so the whole chain is revoked.
func (userService *UserService) RenewSession(
	executionContext context.Context, renewalDto SessionRenewalDto,
) (SessionTokensDto, error) {
	sessionTokens, _, renewError := userService.RotateSession(executionContext, SessionRenewalDto{
		RefreshToken: renewalDto.RefreshToken,
	})
	if renewError != nil {
		return SessionTokensDto{}, renewError
	}

	return sessionTokens.ToDto(), nil
}

// RotateSession renews a session only through the channel that opened it, and also returns the moment it did, so a caller counts the new lifetime from the same reading of the clock.
func (userService *UserService) RotateSession(
	executionContext context.Context, renewalDto SessionRenewalDto,
) (SessionTokensVo, time.Time, error) {
	storedSession, sessionExists, findError := userService.sessionHolding(
		executionContext, renewalDto.RefreshToken)
	if findError != nil {
		return SessionTokensVo{}, time.Time{}, findError
	}
	if !sessionExists {
		return SessionTokensVo{}, time.Time{}, ErrAuthenticationRequired
	}

	session := NewSessionDomain(storedSession)
	now := userService.now()

	if session.Revoked() {
		return SessionTokensVo{}, time.Time{}, userService.tornDownChain(executionContext, session.ChainID())
	}

	// A token presented through the other channel is refused without teardown: it is misuse, not proof of theft.
	if !session.HeldBy(renewalDto.ConnectorClientIdentifier) {
		return SessionTokensVo{}, time.Time{}, ErrAuthenticationRequired
	}

	// Not theft either, so the chain is left to expire; the connector has to reconnect.
	if session.ConnectorWithoutAudience() {
		return SessionTokensVo{}, time.Time{}, ErrAuthenticationRequired
	}

	if session.Expired(now) {
		// Expiry is not theft, so the chain is left intact.
		return SessionTokensVo{}, time.Time{}, ErrAuthenticationRequired
	}

	if _, userError := userService.userRepository.FindOne(
		executionContext, session.UserID()); userError != nil {
		if errors.Is(userError, ErrUserNotFound) {
			return SessionTokensVo{}, time.Time{}, ErrAuthenticationRequired
		}

		return SessionTokensVo{}, time.Time{}, userError
	}

	refreshToken, accessToken, materialError := userService.newSessionMaterial(
		session.ToAccessTokenClaims(now.Add(userService.sessionLifetimes.AccessToken)))
	if materialError != nil {
		return SessionTokensVo{}, time.Time{}, materialError
	}

	rotatedSession, rotateError := userService.sessionRepository.Rotate(
		executionContext,
		session.ID(),
		session.Renewed(refreshToken.Digest, now, userService.sessionLifetimes.RefreshToken),
	)
	// A rotation refused by the store means a concurrent renewal or sign-out used this token, so treat it as reuse and revoke the chain.
	if errors.Is(rotateError, ErrSessionAlreadyRotated) {
		return SessionTokensVo{}, time.Time{}, userService.tornDownChain(executionContext, session.ChainID())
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
func (userService *UserService) RevokeSession(
	executionContext context.Context, renewalDto SessionRenewalDto,
) error {
	storedSession, sessionExists, findError := userService.sessionHolding(
		executionContext, renewalDto.RefreshToken)
	if findError != nil {
		return findError
	}
	if !sessionExists {
		return nil
	}

	// Revoke the whole chain, i.e. the device's sign-in, not just this session.
	return userService.sessionRepository.RevokeChain(executionContext, storedSession.ChainID)
}

// tornDownChain revokes a chain after detected token reuse; failing to revoke fails the request.
func (userService *UserService) tornDownChain(
	executionContext context.Context, chainID string,
) error {
	if revokeError := userService.sessionRepository.RevokeChain(
		executionContext, chainID); revokeError != nil {
		return revokeError
	}

	return ErrAuthenticationRequired
}

// sessionHolding looks up the session for a renewal token, reporting "not found" separately because callers react to it differently; an empty token skips storage.
func (userService *UserService) sessionHolding(
	executionContext context.Context, refreshToken string,
) (Session, bool, error) {
	if refreshToken == "" {
		return Session{}, false, nil
	}

	storedSession, findError := userService.sessionRepository.FindOneByDigest(
		executionContext, userService.refreshTokenProxy.DigestOf(refreshToken))
	if errors.Is(findError, ErrSessionNotFound) {
		return Session{}, false, nil
	}
	if findError != nil {
		return Session{}, false, findError
	}

	return storedSession, true, nil
}

// newSessionMaterial mints and signs tokens before any write, so a failure leaves no session behind and does not end the caller's existing one.
func (userService *UserService) newSessionMaterial(
	accessTokenClaims AccessTokenClaimsVo,
) (RefreshTokenVo, AccessTokenVo, error) {
	refreshToken, mintError := userService.refreshTokenProxy.Mint()
	if mintError != nil {
		return RefreshTokenVo{}, AccessTokenVo{}, mintError
	}

	accessToken, issueError := userService.accessTokenProxy.Issue(accessTokenClaims)
	if issueError != nil {
		return RefreshTokenVo{}, AccessTokenVo{}, issueError
	}

	return refreshToken, accessToken, nil
}

// IdentifyUser resolves a token's user even if not yet activated, so a waiting user can check their status.
func (userService *UserService) IdentifyUser(
	executionContext context.Context, accessToken string,
) (UserDto, error) {
	if accessToken == "" {
		return UserDto{}, ErrAuthenticationRequired
	}

	userID, identifyError := userService.accessTokenProxy.UserIdentifiedBy(accessToken)
	if identifyError != nil {
		return UserDto{}, identifyError
	}

	user, findError := userService.identifiedUserByID(executionContext, userID)
	if findError != nil {
		return UserDto{}, findError
	}

	return NewAccountActivationDomain(user, userService.activationPolicy).ToUserDto(), nil
}

// IdentifyActivatedUser is the single activation check every endpoint uses; identification happens first so a broken token is not reported as "not activated".
func (userService *UserService) IdentifyActivatedUser(
	executionContext context.Context, accessToken string,
) (UserDto, error) {
	return userService.activatedUser(executionContext, accessToken)
}

// IdentifyActivatedWebUser refuses connector tokens, so a connector cannot act where only the user in the browser may; either mark is enough.
func (userService *UserService) IdentifyActivatedWebUser(
	executionContext context.Context, accessToken string,
) (UserDto, error) {
	if accessToken == "" {
		return UserDto{}, ErrAuthenticationRequired
	}

	claims, claimsError := userService.accessTokenProxy.ClaimsOf(accessToken)
	if claimsError != nil {
		return UserDto{}, claimsError
	}
	if claims.Audience != "" || claims.ConnectorClientIdentifier != "" {
		return UserDto{}, ErrAuthenticationRequired
	}

	return userService.activatedUserByID(executionContext, claims.UserID)
}

// IdentifyActivatedAdministrator checks activation first, so a pending administrator gets the activation instruction rather than a refusal.
func (userService *UserService) IdentifyActivatedAdministrator(
	executionContext context.Context, accessToken string,
) (UserDto, error) {
	userDto, identifyError := userService.activatedUser(executionContext, accessToken)
	if identifyError != nil {
		return UserDto{}, identifyError
	}
	if !userDto.IsAdmin {
		return UserDto{}, ErrAdministratorRequired
	}

	return userDto, nil
}

func (userService *UserService) activatedUser(
	executionContext context.Context, accessToken string,
) (UserDto, error) {
	if accessToken == "" {
		return UserDto{}, ErrAuthenticationRequired
	}

	userID, identifyError := userService.accessTokenProxy.UserIdentifiedBy(accessToken)
	if identifyError != nil {
		return UserDto{}, identifyError
	}

	return userService.activatedUserByID(executionContext, userID)
}

func (userService *UserService) activatedUserByID(
	executionContext context.Context, userID uint,
) (UserDto, error) {
	user, identifyError := userService.identifiedUserByID(executionContext, userID)
	if identifyError != nil {
		return UserDto{}, identifyError
	}

	activation := NewAccountActivationDomain(user, userService.activationPolicy)
	if activation.Pending() {
		return UserDto{}, activation.NotActivatedError()
	}

	return activation.ToUserDto(), nil
}

// identifiedUserByID reads the user through userIdentityMemory when enabled so activated lookups avoid repeating DB reads while pending and missing accounts are never cached.
func (userService *UserService) identifiedUserByID(
	executionContext context.Context, userID uint,
) (User, error) {
	user, findError := userService.userIdentityMemory.RecallOrFetch(
		executionContext,
		userID,
		func(fetchContext context.Context) (User, error) {
			return userService.userRepository.FindOne(fetchContext, userID)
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
func (userService *UserService) ChangePassword(
	executionContext context.Context, userID uint, passwordChangeDto PasswordChangeDto,
) error {
	passwordChange, validationError := NewPasswordChangeDomain(passwordChangeDto)
	if validationError != nil {
		return validationError
	}

	user, findError := userService.userRepository.FindOne(executionContext, userID)
	if errors.Is(findError, ErrUserNotFound) {
		return ErrAuthenticationRequired
	}
	if findError != nil {
		return findError
	}

	// No timing decoy needed here: the user is already identified, so there is nothing to enumerate.
	if !userService.passwordProofProxy.Matches(
		passwordChange.CurrentPassword(), user.PasswordProof) {
		return ErrCurrentPasswordRejected
	}

	newPasswordProof, proveError := userService.passwordProofProxy.Prove(
		passwordChange.NewPassword())
	if proveError != nil {
		return proveError
	}

	if changeError := userService.userRepository.ChangePasswordProof(
		executionContext, userID, newPasswordProof); changeError != nil {
		return changeError
	}
	userService.userIdentityMemory.Forget(userID)

	return nil
}

type UserApplication struct {
	userService *UserService
}

func NewUserApplication(userService *UserService) *UserApplication {
	return &UserApplication{userService: userService}
}

func (userApplication *UserApplication) RegisterUser(
	executionContext context.Context, registrationDto UserRegistrationDto,
) (UserDto, error) {
	return userApplication.userService.RegisterUser(executionContext, registrationDto)
}

func (userApplication *UserApplication) SignIn(
	executionContext context.Context, signInDto SignInDto,
) (SessionTokensDto, error) {
	return userApplication.userService.SignIn(executionContext, signInDto)
}

func (userApplication *UserApplication) RenewSession(
	executionContext context.Context, renewalDto SessionRenewalDto,
) (SessionTokensDto, error) {
	return userApplication.userService.RenewSession(executionContext, renewalDto)
}

func (userApplication *UserApplication) RevokeSession(
	executionContext context.Context, renewalDto SessionRenewalDto,
) error {
	return userApplication.userService.RevokeSession(executionContext, renewalDto)
}

func (userApplication *UserApplication) IdentifyUser(
	executionContext context.Context, accessToken string,
) (UserDto, error) {
	return userApplication.userService.IdentifyUser(executionContext, accessToken)
}

// IdentifyActivatedUser also requires activation; IdentifyUser stays separate because a pending
// user must still be able to view themselves.
func (userApplication *UserApplication) IdentifyActivatedUser(
	executionContext context.Context, accessToken string,
) (UserDto, error) {
	return userApplication.userService.IdentifyActivatedUser(executionContext, accessToken)
}

func (userApplication *UserApplication) IdentifyActivatedAdministrator(
	executionContext context.Context, accessToken string,
) (UserDto, error) {
	return userApplication.userService.IdentifyActivatedAdministrator(executionContext, accessToken)
}

func (userApplication *UserApplication) IdentifyActivatedWebUser(
	executionContext context.Context, accessToken string,
) (UserDto, error) {
	return userApplication.userService.IdentifyActivatedWebUser(executionContext, accessToken)
}

func (userApplication *UserApplication) ChangePassword(
	executionContext context.Context, userID uint, passwordChangeDto PasswordChangeDto,
) error {
	return userApplication.userService.ChangePassword(
		executionContext, userID, passwordChangeDto)
}
