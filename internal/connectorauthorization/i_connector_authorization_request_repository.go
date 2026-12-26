package connectorauthorization

import (
	"context"
	"time"
)

//go:generate go tool mockgen -source=i_connector_authorization_request_repository.go -destination=i_connector_authorization_request_repository_mock.go -package=connectorauthorization -self_package=github.com/CodeMachine0121/go-trading/internal/connectorauthorization -mock_names=IConnectorAuthorizationRequestRepository=MockConnectorAuthorizationRequestRepository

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
