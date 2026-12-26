package user

import "context"

//go:generate go tool mockgen -source=repository.go -destination=repository_mock.go -package=user -self_package=github.com/CodeMachine0121/go-trading/internal/user -mock_names=IUserRepository=MockUserRepository,ISessionRepository=MockSessionRepository,IPasswordProofProxy=MockPasswordProofProxy,IAccessTokenProxy=MockAccessTokenProxy,IRefreshTokenProxy=MockRefreshTokenProxy,IOpaqueIdentifierProxy=MockOpaqueIdentifierProxy

// IUserRepository enforces email uniqueness at write time so concurrent registrations cannot create duplicates.
type IUserRepository interface {
	// Save returns ErrEmailAlreadyRegistered when the address is taken.
	Save(executionContext context.Context, user User) (User, error)
	// FindOneByEmail expects an already-normalised address and returns ErrUserNotFound when absent.
	FindOneByEmail(executionContext context.Context, email string) (User, error)
	// FindOne returns ErrUserNotFound when absent.
	FindOne(executionContext context.Context, id uint) (User, error)
	// ChangePasswordProof replaces the proof, ends all open sessions and clears any sign-in lock in one transaction, so old sessions never outlive a password change; ErrUserNotFound when absent.
	ChangePasswordProof(executionContext context.Context, userID uint, newPasswordProof string) error
	// SaveSignInLockoutState writes the whole lockout standing only while the row's streak still equals observedFailedSignInCount, else ErrSignInLockoutStateStale, so parallel guesses cannot share one count.
	// ErrUserNotFound when the user does not exist.
	SaveSignInLockoutState(
		executionContext context.Context,
		userID uint,
		observedFailedSignInCount int,
		state SignInLockoutStateVo,
	) error
}

// ISessionRepository exposes each business action as one method so operations that must happen together cannot be mis-sequenced.
type ISessionRepository interface {
	Save(executionContext context.Context, session Session) (Session, error)
	// FindOneByDigest returns ErrSessionNotFound when no session matches the refresh token digest.
	FindOneByDigest(executionContext context.Context, refreshTokenDigest string) (Session, error)
	// Rotate atomically ends a session and opens its successor, only if it had not already ended; otherwise ErrSessionAlreadyRotated, which is what makes a refresh token single-use under races.
	Rotate(
		executionContext context.Context, previousSessionID uint, next Session,
	) (Session, error)
	// RevokeChain ends every session of one sign-in; revoking an ended or unknown chain is a no-op.
	RevokeChain(executionContext context.Context, chainID string) error
}

// IPasswordProofProxy derives storable password proofs and checks passwords against them; length rules live in the domain.
type IPasswordProofProxy interface {
	// Prove is salted, so the same password yields different proofs.
	Prove(password string) (string, error)
	// Matches treats an unreadable proof as a non-match, and an empty proof costs as much as a real check so response timing never reveals whether an account exists.
	Matches(password string, passwordProof string) bool
}

// IAccessTokenProxy issues access tokens and reads them back.
type IAccessTokenProxy interface {
	// Issue signs the claims; the expiry is supplied because session length is a business rule, and the audience is written only when present.
	// With no signing key it returns ErrAccessTokenUnavailable rather than an unsigned token.
	Issue(claims AccessTokenClaimsVo) (AccessTokenVo, error)
	// ClaimsOf returns what a valid token asserts, audience included; any invalid token yields ErrAuthenticationRequired.
	ClaimsOf(accessToken string) (AccessTokenClaimsVo, error)
	// UserIdentifiedBy returns the token's user; missing, tampered, expired or foreign-key tokens all yield ErrAuthenticationRequired.
	UserIdentifiedBy(accessToken string) (uint, error)
}

// IRefreshTokenProxy is separate from IPasswordProofProxy because refresh tokens are random (no need for slow hashing) and must be findable by an unsalted, deterministic digest.
type IRefreshTokenProxy interface {
	// Mint returns the value to hand out together with the digest to store, since the value exists only now.
	Mint() (RefreshTokenVo, error)
	// DigestOf is deterministic so the session holding a token can be looked up.
	DigestOf(refreshToken string) string
}

// IOpaqueIdentifierProxy mints unguessable identifiers such as client ids, request ids and authorization codes; refresh tokens stay with IRefreshTokenProxy.
type IOpaqueIdentifierProxy interface {
	// Mint returns the identifier together with a digest, for identifiers that must be stored only as a digest.
	Mint() (OpaqueIdentifierVo, error)
	// DigestOf is deterministic so an identifier stored as a digest can be looked up.
	DigestOf(identifier string) string
}
