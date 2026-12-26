package main

import (
	"time"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/controller"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
)

// connectorAuthorizationDeps is what the connector authorization feature needs of the rest of the program.
type connectorAuthorizationDeps struct {
	foundation
	signInGuards
	requestGuards
	users userFeature
}

func (deps connectorAuthorizationDeps) register(engine gin.IRouter) {
	connectorAuthorizationController := controller.NewConnectorAuthorizationController(
		application.NewConnectorAuthorizationApplication(
			service.NewConnectorAuthorizationService(
				deps.stored.connectorClient,
				deps.stored.connectorAuthorizationRequest,
				deps.stored.connectorAuthorizationCode,
				deps.stored.session,
				deps.stored.user,
				deps.outside.accessToken,
				deps.outside.refreshToken,
				deps.outside.opaqueIdentifier,
				deps.clock.Now,
				deps.users.sessionLifetimes,
				vo.ConnectorAuthorizationPolicyVo{
					PublicBaseUrl:       deps.settings.ConnectorAuthorization.PublicBaseUrl,
					FrontendBaseUrl:     deps.settings.ConnectorAuthorization.FrontendBaseUrl,
					RequestLifetime:     10 * time.Minute,
					CodeLifetime:        5 * time.Minute,
					TrustedRedirectUris: deps.settings.ConnectorAuthorization.TrustedRedirectUris,
				},
				deps.users.identityMemory,
				deps.users.service,
			),
		),
	)

	engine.GET("/.well-known/oauth-authorization-server",
		connectorAuthorizationController.DescribeAuthorizationServer)
	engine.POST("/oauth/register", deps.credentialRequest,
		connectorAuthorizationController.RegisterConnectorClient)
	// Every accepted start writes a pending request, so it spends the stricter allowance.
	engine.GET("/oauth/authorize", deps.credentialRequest,
		connectorAuthorizationController.StartConnectorAuthorization)
	engine.GET("/oauth/authorization-requests/:requestId",
		connectorAuthorizationController.GetConnectorAuthorizationRequest)
	engine.POST("/oauth/authorization-requests/:requestId/approval", deps.requiresWebSignIn,
		connectorAuthorizationController.ApproveConnectorAuthorization)
	engine.POST("/oauth/authorization-requests/:requestId/denial",
		connectorAuthorizationController.DenyConnectorAuthorization)
	engine.POST("/oauth/token", deps.connectorTokenRequest,
		connectorAuthorizationController.IssueConnectorTokens)
	// Dedicated ledger keyed by verified token subject so the connector server introspecting for many users from one IP never collides.
	engine.POST(connectorIntrospectionRoutePath, deps.introspectionRequest,
		connectorAuthorizationController.IntrospectAccessToken)
}
