package main

import (
	"fmt"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/config"
	"github.com/CodeMachine0121/go-trading/internal/controller/middlewares"
	domaininterface "github.com/CodeMachine0121/go-trading/internal/domain/interface"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
)

const connectorIntrospectionRoutePath = "/oauth/introspection"

// requestAdmissionDeps is what the request admission feature needs of the rest of the program.
type requestAdmissionDeps struct {
	settings     config.RequestLimitConfig
	clock        domaininterface.IClockProxy
	accessTokens domaininterface.IAccessTokenReader
}

// requestGuards are the per-route limits; register has already installed the global ones.
type requestGuards struct {
	credentialRequest     gin.HandlerFunc
	connectorTokenRequest gin.HandlerFunc
	introspectionRequest  gin.HandlerFunc
	liveStream            gin.HandlerFunc
}

// register must run before any route is registered, because gin copies global middleware into each route
// at registration time. It refuses a range of trusted proxies it cannot read.
func (deps requestAdmissionDeps) register(engine *gin.Engine) (requestGuards, error) {
	requestLimit := deps.settings

	// Always set, because gin otherwise believes forwarding headers from anyone.
	if trustError := engine.SetTrustedProxies(requestLimit.TrustedProxyCidrs); trustError != nil {
		return requestGuards{}, fmt.Errorf("invalid TRUSTED_PROXY_CIDRS: %w", trustError)
	}
	engine.RemoteIPHeaders = requestLimit.ClientIpHeaders

	requestAdmissionApplication := application.NewRequestAdmissionApplication(
		service.NewRequestAdmissionService(
			deps.accessTokens,
			deps.clock.Now,
			vo.RequestBudgetVo{
				RequestsPerMinute: requestLimit.RequestsPerMinute,
				Burst:             requestLimit.RequestBurst,
			},
			vo.RequestBudgetVo{
				RequestsPerMinute: requestLimit.CredentialRequestsPerMinute,
				Burst:             requestLimit.CredentialRequestBurst,
			},
			vo.RequestBudgetVo{
				RequestsPerMinute: requestLimit.OAuthTokenRequestsPerMinute,
				Burst:             requestLimit.OAuthTokenRequestBurst,
			},
			vo.RequestBudgetVo{
				RequestsPerMinute: requestLimit.IntrospectionRequestsPerMinute,
				Burst:             requestLimit.IntrospectionRequestBurst,
			},
			vo.LiveStreamCapacityVo{
				PerRequester: requestLimit.LiveStreamsPerClient,
				Total:        requestLimit.LiveStreamsTotal,
			},
		),
	)

	requestRateLimitMiddleware := middlewares.NewRequestRateLimitMiddleware(
		requestAdmissionApplication, connectorIntrospectionRoutePath)
	engine.Use(
		middlewares.NewRequestBodyLimitMiddleware(requestLimit.BodyLimitBytes).Handle,
		requestRateLimitMiddleware.Handle,
	)

	return requestGuards{
		credentialRequest:     requestRateLimitMiddleware.HandleCredentialRequest,
		connectorTokenRequest: requestRateLimitMiddleware.HandleConnectorTokenRequest,
		introspectionRequest:  requestRateLimitMiddleware.HandleIntrospectionRequest,
		liveStream:            middlewares.NewLiveStreamLimitMiddleware(requestAdmissionApplication).Handle,
	}, nil
}
