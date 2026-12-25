package main

import (
	"fmt"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/config"
	domaininterface "github.com/CodeMachine0121/go-trading/internal/domain/interface"
	"github.com/CodeMachine0121/go-trading/internal/requestadmission"
)

const connectorIntrospectionRoutePath = "/oauth/introspection"

// requestAdmissionDeps is what the request admission feature needs of the rest of the program.
type requestAdmissionDeps struct {
	settings     config.RequestLimitConfig
	clock        domaininterface.IClockProxy
	accessTokens requestadmission.IAccessTokenReader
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

	requestAdmissionApplication := requestadmission.NewRequestAdmissionApplication(
		requestadmission.NewRequestAdmissionService(
			deps.accessTokens,
			deps.clock.Now,
			requestadmission.RequestBudgetVo{
				RequestsPerMinute: requestLimit.RequestsPerMinute,
				Burst:             requestLimit.RequestBurst,
			},
			requestadmission.RequestBudgetVo{
				RequestsPerMinute: requestLimit.CredentialRequestsPerMinute,
				Burst:             requestLimit.CredentialRequestBurst,
			},
			requestadmission.RequestBudgetVo{
				RequestsPerMinute: requestLimit.OAuthTokenRequestsPerMinute,
				Burst:             requestLimit.OAuthTokenRequestBurst,
			},
			requestadmission.RequestBudgetVo{
				RequestsPerMinute: requestLimit.IntrospectionRequestsPerMinute,
				Burst:             requestLimit.IntrospectionRequestBurst,
			},
			requestadmission.LiveStreamCapacityVo{
				PerRequester: requestLimit.LiveStreamsPerClient,
				Total:        requestLimit.LiveStreamsTotal,
			},
		),
	)

	requestRateLimitMiddleware := requestadmission.NewRequestRateLimitMiddleware(
		requestAdmissionApplication, connectorIntrospectionRoutePath)
	engine.Use(
		requestadmission.NewRequestBodyLimitMiddleware(requestLimit.BodyLimitBytes).Handle,
		requestRateLimitMiddleware.Handle,
	)

	return requestGuards{
		credentialRequest:     requestRateLimitMiddleware.HandleCredentialRequest,
		connectorTokenRequest: requestRateLimitMiddleware.HandleConnectorTokenRequest,
		introspectionRequest:  requestRateLimitMiddleware.HandleIntrospectionRequest,
		liveStream:            requestadmission.NewLiveStreamLimitMiddleware(requestAdmissionApplication).Handle,
	}, nil
}
