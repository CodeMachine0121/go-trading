package connectorauthorization

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/user"
)

// IConnectorClientRepository keeps the connectors that registered themselves.
type IConnectorClientRepository interface {
	Save(ctx context.Context, connectorClient ConnectorClient) (ConnectorClient, error)
	// FindByClientIdentifier returns ErrConnectorClientNotFound when absent.
	FindByClientIdentifier(ctx context.Context, clientIdentifier string) (ConnectorClient, error)
}

// IConnectorAuthorizationRequestRepository decides a request at write time, so two concurrent decisions cannot both
// succeed.
type IConnectorAuthorizationRequestRepository interface {
	Save(
		ctx context.Context, authorizationRequest ConnectorAuthorizationRequest,
	) (ConnectorAuthorizationRequest, error)
	// FindByRequestIdentifier returns decided and expired requests too; ErrConnectorAuthorizationRequestNotFound when
	// absent.
	FindByRequestIdentifier(
		ctx context.Context, requestIdentifier string,
	) (ConnectorAuthorizationRequest, error)
	// Approve marks the request decided at decidedAt and stores the code in one transaction, only if still undecided;
	// otherwise ErrConnectorAuthorizationRequestNotFound.
	Approve(
		ctx context.Context, requestID uint, decidedAt time.Time,
		authorizationCode ConnectorAuthorizationCode,
	) error
	// Deny marks the request decided at decidedAt only if still undecided; otherwise
	// ErrConnectorAuthorizationRequestNotFound.
	Deny(ctx context.Context, requestID uint, decidedAt time.Time) error
}

// IConnectorAuthorizationCodeRepository keeps codes by their digest only, so a stored code cannot be used.
type IConnectorAuthorizationCodeRepository interface {
	// FindByDigest returns redeemed codes too, because presenting one is the signal of a leaked code;
	// ErrConnectorAuthorizationCodeNotFound when absent.
	FindByDigest(ctx context.Context, codeDigest string) (ConnectorAuthorizationCode, error)
	// Redeem records the new session's chain on the code and stores the session in one transaction, only if not yet
	// redeemed; otherwise ErrConnectorAuthorizationCodeAlreadyRedeemed.
	Redeem(
		ctx context.Context, codeID uint, session user.Session,
	) (user.Session, error)
}

// IUserReader looks up the user a code or a token names.
type IUserReader interface {
	// FindByID returns user.ErrUserNotFound when absent.
	FindByID(ctx context.Context, id uint) (user.User, error)
}

// IUserIdentityRecaller shares what the sign-in guard remembers about a user, so an introspection and the request after
// it read the user once.
type IUserIdentityRecaller interface {
	RecallOrFetch(
		executionContext context.Context, userID uint, fetch func(context.Context) (user.User, error),
	) (user.User, error)
}

// ISessionRotator renews a session under the rules every sign-in follows.
type ISessionRotator interface {
	// RotateSession also returns the moment the new tokens were issued at.
	RotateSession(
		ctx context.Context, renewalDto user.SessionRenewalDto,
	) (user.SessionTokensVo, time.Time, error)
}

// ISessionChainRevoker ends the sign-in a leaked code was exchanged for.
type ISessionChainRevoker interface {
	// RevokeChain ends every session of one sign-in; an ended or unknown chain is a no-op.
	RevokeChain(ctx context.Context, chainID string) error
}

// IAccessTokenProxy signs access tokens and reads them back.
type IAccessTokenProxy interface {
	// Issue returns user.ErrAccessTokenUnavailable rather than an unsigned token when no signing key is set.
	Issue(claims user.AccessTokenClaimsVo) (user.AccessTokenVo, error)
	// ClaimsOf returns what a valid token asserts; any invalid token yields user.ErrAuthenticationRequired.
	ClaimsOf(accessToken string) (user.AccessTokenClaimsVo, error)
}

// IRefreshTokenProxy makes refresh tokens, of which only the digest is stored.
type IRefreshTokenProxy interface {
	// Mint returns the value to hand out together with the digest to store, since the value exists only now.
	Mint() (user.RefreshTokenVo, error)
}

// IOpaqueIdentifierProxy mints unguessable client ids, request ids and authorization codes.
type IOpaqueIdentifierProxy interface {
	Mint() (user.OpaqueIdentifierVo, error)
	// DigestOf is deterministic so a code stored as a digest can be looked up.
	DigestOf(identifier string) string
}
