package connectorauthorization

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/user"
)

//go:generate go tool mockgen -source=i_connector_authorization_code_repository.go -destination=i_connector_authorization_code_repository_mock.go -package=connectorauthorization -self_package=github.com/CodeMachine0121/go-trading/internal/connectorauthorization -mock_names=IConnectorAuthorizationCodeRepository=MockConnectorAuthorizationCodeRepository

type IConnectorAuthorizationCodeRepository interface {
	// FindOneByDigest returns redeemed codes too, because presenting one is the signal of a leaked code; ErrConnectorAuthorizationCodeNotFound when absent.
	FindOneByDigest(executionContext context.Context, codeDigest string) (ConnectorAuthorizationCode, error)
	// Redeem records the new session's chain on the code and stores the session in one transaction, only if not yet redeemed; otherwise ErrConnectorAuthorizationCodeAlreadyRedeemed.
	Redeem(
		executionContext context.Context, codeID uint, session user.Session,
	) (user.Session, error)
}
