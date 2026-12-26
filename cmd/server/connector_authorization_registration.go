package main

import (
	"time"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/connectorauthorization"
)

// connectorAuthorizationDeps is what the connector authorization feature needs of the rest of the program.
type connectorAuthorizationDeps struct {
	foundation
	signInGuards
	requestGuards
	users userFeature
}

func (deps connectorAuthorizationDeps) register(engine gin.IRouter) {
	connectorauthorization.Register(engine, connectorauthorization.Deps{
		Clients:               deps.stored.connectorClient,
		AuthorizationRequests: deps.stored.connectorAuthorizationRequest,
		AuthorizationCodes:    deps.stored.connectorAuthorizationCode,
		SessionChains:         deps.stored.session,
		Users:                 deps.stored.user,
		UserIdentities:        deps.users.identityMemory,
		Sessions:              deps.users.service,
		AccessTokens:          deps.outside.accessToken,
		RefreshTokens:         deps.outside.refreshToken,
		OpaqueIdentifiers:     deps.outside.opaqueIdentifier,
		Now:                   deps.clock.Now,
		SessionLifetimes:      deps.users.sessionLifetimes,
		AuthorizationPolicy: connectorauthorization.ConnectorAuthorizationPolicyVo{
			PublicBaseUrl:       deps.settings.ConnectorAuthorization.PublicBaseUrl,
			FrontendBaseUrl:     deps.settings.ConnectorAuthorization.FrontendBaseUrl,
			RequestLifetime:     10 * time.Minute,
			CodeLifetime:        5 * time.Minute,
			TrustedRedirectUris: deps.settings.ConnectorAuthorization.TrustedRedirectUris,
		},
		RequiresWebSignIn:     deps.requiresWebSignIn,
		CredentialRequest:     deps.credentialRequest,
		ConnectorTokenRequest: deps.connectorTokenRequest,
		IntrospectionRequest:  deps.introspectionRequest,
	})
}
