package connectorauthorization

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/user"
)

//go:generate go tool mockgen -source=repository.go -destination=repository_mock.go -package=connectorauthorization -self_package=github.com/CodeMachine0121/go-trading/internal/connectorauthorization -mock_names=IConnectorClientRepository=MockConnectorClientRepository,IConnectorAuthorizationRequestRepository=MockConnectorAuthorizationRequestRepository,IConnectorAuthorizationCodeRepository=MockConnectorAuthorizationCodeRepository,IUserReader=MockUserReader,IUserIdentityRecaller=MockUserIdentityRecaller,ISessionRotator=MockSessionRotator,ISessionChainRevoker=MockSessionChainRevoker,IAccessTokenProxy=MockAccessTokenProxy,IRefreshTokenProxy=MockRefreshTokenProxy,IOpaqueIdentifierProxy=MockOpaqueIdentifierProxy

type IConnectorClientRepository interface {
	Save(executionContext context.Context, connectorClient ConnectorClient) (ConnectorClient, error)
	// FindOneByClientIdentifier returns ErrConnectorClientNotFound when absent.
	FindOneByClientIdentifier(executionContext context.Context, clientIdentifier string) (ConnectorClient, error)
}

// IConnectorAuthorizationRequestRepository decides a request at write time, so two concurrent decisions cannot both succeed.
type IConnectorAuthorizationRequestRepository interface {
	Save(
		executionContext context.Context, authorizationRequest ConnectorAuthorizationRequest,
	) (ConnectorAuthorizationRequest, error)
	// FindOneByRequestIdentifier returns decided and expired requests too; ErrConnectorAuthorizationRequestNotFound when absent.
	FindOneByRequestIdentifier(
		executionContext context.Context, requestIdentifier string,
	) (ConnectorAuthorizationRequest, error)
	// Approve marks the request decided at decidedAt and stores the code in one transaction, only if still undecided; otherwise ErrConnectorAuthorizationRequestNotFound.
	Approve(
		executionContext context.Context, requestID uint, decidedAt time.Time,
		authorizationCode ConnectorAuthorizationCode,
	) error
	// Deny marks the request decided at decidedAt only if still undecided; otherwise ErrConnectorAuthorizationRequestNotFound.
	Deny(executionContext context.Context, requestID uint, decidedAt time.Time) error
}

type IConnectorAuthorizationCodeRepository interface {
	// FindOneByDigest returns redeemed codes too, because presenting one is the signal of a leaked code; ErrConnectorAuthorizationCodeNotFound when absent.
	FindOneByDigest(executionContext context.Context, codeDigest string) (ConnectorAuthorizationCode, error)
	// Redeem records the new session's chain on the code and stores the session in one transaction, only if not yet redeemed; otherwise ErrConnectorAuthorizationCodeAlreadyRedeemed.
	Redeem(
		executionContext context.Context, codeID uint, session user.Session,
	) (user.Session, error)
}

// IUserReader looks up the user a code or a token names.
type IUserReader interface {
	// FindOne returns user.ErrUserNotFound when absent.
	FindOne(executionContext context.Context, id uint) (user.User, error)
}

// IUserIdentityRecaller shares what the sign-in guard remembers about a user, so an introspection and the request after it read the user once.
type IUserIdentityRecaller interface {
	RecallOrFetch(
		executionContext context.Context, userID uint, fetch func(context.Context) (user.User, error),
	) (user.User, error)
}

// ISessionRotator renews a session under the rules every sign-in follows.
type ISessionRotator interface {
	// RotateSession also returns the moment the new tokens were issued at.
	RotateSession(
		executionContext context.Context, renewalDto user.SessionRenewalDto,
	) (user.SessionTokensVo, time.Time, error)
}

type ISessionChainRevoker interface {
	// RevokeChain ends every session of one sign-in; an ended or unknown chain is a no-op.
	RevokeChain(executionContext context.Context, chainID string) error
}

type IAccessTokenProxy interface {
	// Issue returns user.ErrAccessTokenUnavailable rather than an unsigned token when no signing key is set.
	Issue(claims user.AccessTokenClaimsVo) (user.AccessTokenVo, error)
	// ClaimsOf returns what a valid token asserts; any invalid token yields user.ErrAuthenticationRequired.
	ClaimsOf(accessToken string) (user.AccessTokenClaimsVo, error)
}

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
