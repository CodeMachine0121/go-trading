package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/config"
	"github.com/CodeMachine0121/go-trading/internal/connectorauthorization"
	domaininterface "github.com/CodeMachine0121/go-trading/internal/domain/interface"
	"github.com/CodeMachine0121/go-trading/internal/requestadmission"
)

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

// register must run before any route is registered, as requestadmission.Register says.
func (deps requestAdmissionDeps) register(engine *gin.Engine) (requestGuards, error) {
	requestLimit := deps.settings

	requestRateLimitMiddleware, liveStreamLimitMiddleware, refusal := requestadmission.Register(engine, requestadmission.Deps{
		AccessTokens:         deps.accessTokens,
		Now:                  deps.clock.Now,
		TrustedProxyRanges:   requestLimit.TrustedProxyCidrs,
		ClientAddressHeaders: requestLimit.ClientIpHeaders,
		IntrospectionPath:    connectorauthorization.IntrospectionPath,
		BodyLimitBytes:       requestLimit.BodyLimitBytes,
		RequestBudget: requestadmission.RequestBudgetVo{
			RequestsPerMinute: requestLimit.RequestsPerMinute,
			Burst:             requestLimit.RequestBurst,
		},
		CredentialRequestBudget: requestadmission.RequestBudgetVo{
			RequestsPerMinute: requestLimit.CredentialRequestsPerMinute,
			Burst:             requestLimit.CredentialRequestBurst,
		},
		ConnectorTokenRequestBudget: requestadmission.RequestBudgetVo{
			RequestsPerMinute: requestLimit.OAuthTokenRequestsPerMinute,
			Burst:             requestLimit.OAuthTokenRequestBurst,
		},
		IntrospectionRequestBudget: requestadmission.RequestBudgetVo{
			RequestsPerMinute: requestLimit.IntrospectionRequestsPerMinute,
			Burst:             requestLimit.IntrospectionRequestBurst,
		},
		LiveStreamCapacity: requestadmission.LiveStreamCapacityVo{
			PerRequester: requestLimit.LiveStreamsPerClient,
			Total:        requestLimit.LiveStreamsTotal,
		},
	})
	if refusal != nil {
		return requestGuards{}, refusal
	}

	return requestGuards{
		credentialRequest:     requestRateLimitMiddleware.HandleCredentialRequest,
		connectorTokenRequest: requestRateLimitMiddleware.HandleConnectorTokenRequest,
		introspectionRequest:  requestRateLimitMiddleware.HandleIntrospectionRequest,
		liveStream:            liveStreamLimitMiddleware.Handle,
	}, nil
}
