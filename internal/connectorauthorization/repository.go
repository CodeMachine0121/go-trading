package connectorauthorization

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/user"
)

//go:generate go tool mockgen -source=repository.go -destination=repository_mock.go -package=connectorauthorization -self_package=github.com/CodeMachine0121/go-trading/internal/connectorauthorization -mock_names=IConnectorClientRepository=MockConnectorClientRepository,IConnectorAuthorizationRequestRepository=MockConnectorAuthorizationRequestRepository,IConnectorAuthorizationCodeRepository=MockConnectorAuthorizationCodeRepository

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
