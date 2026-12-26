package connectorauthorization

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/user"
)

type ConnectorAuthorizationApplication struct {
	connectorAuthorizationService *ConnectorAuthorizationService
}

func NewConnectorAuthorizationApplication(
	connectorAuthorizationService *ConnectorAuthorizationService,
) *ConnectorAuthorizationApplication {
	return &ConnectorAuthorizationApplication{
		connectorAuthorizationService: connectorAuthorizationService,
	}
}

func (connectorAuthorizationApplication *ConnectorAuthorizationApplication) DescribeAuthorizationServer() ConnectorAuthorizationServerMetadataDto {
	return connectorAuthorizationApplication.connectorAuthorizationService.DescribeAuthorizationServer()
}

func (connectorAuthorizationApplication *ConnectorAuthorizationApplication) RegisterConnectorClient(
	executionContext context.Context, registrationDto ConnectorClientRegistrationDto,
) (ConnectorClientDto, error) {
	return connectorAuthorizationApplication.connectorAuthorizationService.RegisterConnectorClient(
		executionContext, registrationDto)
}

func (connectorAuthorizationApplication *ConnectorAuthorizationApplication) StartConnectorAuthorization(
	executionContext context.Context, startDto ConnectorAuthorizationStartDto,
) (ConnectorAuthorizationRedirectDto, error) {
	return connectorAuthorizationApplication.connectorAuthorizationService.StartConnectorAuthorization(
		executionContext, startDto)
}

func (connectorAuthorizationApplication *ConnectorAuthorizationApplication) GetConnectorAuthorizationRequest(
	executionContext context.Context, requestIdentifier string,
) (ConnectorAuthorizationRequestDto, error) {
	return connectorAuthorizationApplication.connectorAuthorizationService.GetConnectorAuthorizationRequest(
		executionContext, requestIdentifier)
}

func (connectorAuthorizationApplication *ConnectorAuthorizationApplication) ApproveConnectorAuthorization(
	executionContext context.Context, requestIdentifier string, userID uint,
) (ConnectorAuthorizationRedirectDto, error) {
	return connectorAuthorizationApplication.connectorAuthorizationService.ApproveConnectorAuthorization(
		executionContext, requestIdentifier, userID)
}

func (connectorAuthorizationApplication *ConnectorAuthorizationApplication) DenyConnectorAuthorization(
	executionContext context.Context, requestIdentifier string,
) (ConnectorAuthorizationRedirectDto, error) {
	return connectorAuthorizationApplication.connectorAuthorizationService.DenyConnectorAuthorization(
		executionContext, requestIdentifier)
}

func (connectorAuthorizationApplication *ConnectorAuthorizationApplication) ExchangeAuthorizationCode(
	executionContext context.Context, exchangeDto ConnectorAuthorizationCodeExchangeDto,
) (ConnectorTokensDto, error) {
	return connectorAuthorizationApplication.connectorAuthorizationService.ExchangeAuthorizationCode(
		executionContext, exchangeDto)
}

func (connectorAuthorizationApplication *ConnectorAuthorizationApplication) RenewConnectorSession(
	executionContext context.Context, renewalDto user.SessionRenewalDto,
) (ConnectorTokensDto, error) {
	return connectorAuthorizationApplication.connectorAuthorizationService.RenewConnectorSession(
		executionContext, renewalDto)
}

func (connectorAuthorizationApplication *ConnectorAuthorizationApplication) IntrospectAccessToken(
	executionContext context.Context, accessToken string,
) (AccessTokenIntrospectionDto, error) {
	return connectorAuthorizationApplication.connectorAuthorizationService.IntrospectAccessToken(
		executionContext, accessToken)
}
