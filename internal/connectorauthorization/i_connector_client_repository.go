package connectorauthorization

import (
	"context"
)

//go:generate go tool mockgen -source=i_connector_client_repository.go -destination=i_connector_client_repository_mock.go -package=connectorauthorization -self_package=github.com/CodeMachine0121/go-trading/internal/connectorauthorization -mock_names=IConnectorClientRepository=MockConnectorClientRepository

type IConnectorClientRepository interface {
	Save(executionContext context.Context, connectorClient ConnectorClient) (ConnectorClient, error)
	// FindOneByClientIdentifier returns ErrConnectorClientNotFound when absent.
	FindOneByClientIdentifier(executionContext context.Context, clientIdentifier string) (ConnectorClient, error)
}
