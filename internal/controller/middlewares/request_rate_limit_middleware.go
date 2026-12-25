package middlewares

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
)

// RequestRateLimitMiddleware refuses a requester who has spent their allowance with 429 and Retry-After.
type RequestRateLimitMiddleware struct {
	requestAdmissionApplication *application.RequestAdmissionApplication
	introspectionPath           string
}

func NewRequestRateLimitMiddleware(
	requestAdmissionApplication *application.RequestAdmissionApplication,
	introspectionPath string,
) *RequestRateLimitMiddleware {
	return &RequestRateLimitMiddleware{
		requestAdmissionApplication: requestAdmissionApplication,
		introspectionPath:           introspectionPath,
	}
}

// Handle spends the general allowance and runs for every route except the dedicated introspection route, which is metered by HandleIntrospectionRequest.
func (requestRateLimitMiddleware *RequestRateLimitMiddleware) Handle(ginContext *gin.Context) {
	if requestRateLimitMiddleware.introspectionPath != "" &&
		ginContext.Request.Method == http.MethodPost &&
		ginContext.FullPath() == requestRateLimitMiddleware.introspectionPath {
		ginContext.Next()
		return
	}

	requestRateLimitMiddleware.admitOrRefuse(ginContext,
		requestRateLimitMiddleware.requestAdmissionApplication.AdmitRequest(requesterOf(ginContext)))
}

// HandleCredentialRequest spends the stricter allowance and is mounted only on the routes that check a password or session.
func (requestRateLimitMiddleware *RequestRateLimitMiddleware) HandleCredentialRequest(ginContext *gin.Context) {
	requestRateLimitMiddleware.admitOrRefuse(ginContext,
		requestRateLimitMiddleware.requestAdmissionApplication.AdmitCredentialRequest(requesterOf(ginContext)))
}

// HandleConnectorTokenRequest spends the dedicated OAuth token allowance, isolated from password brute-force limits.
func (requestRateLimitMiddleware *RequestRateLimitMiddleware) HandleConnectorTokenRequest(ginContext *gin.Context) {
	requestRateLimitMiddleware.admitOrRefuse(ginContext,
		requestRateLimitMiddleware.requestAdmissionApplication.AdmitConnectorTokenRequest(requesterOf(ginContext)))
}

// HandleIntrospectionRequest spends the isolated introspection allowance, reading the inspected token from Authorization Bearer or a form-encoded "token" field.
func (requestRateLimitMiddleware *RequestRateLimitMiddleware) HandleIntrospectionRequest(ginContext *gin.Context) {
	requester := requesterOf(ginContext)
	if requester.AccessToken == "" && ginContext.ContentType() == "application/x-www-form-urlencoded" {
		requester.AccessToken = ginContext.PostForm("token")
	}

	requestRateLimitMiddleware.admitOrRefuse(ginContext,
		requestRateLimitMiddleware.requestAdmissionApplication.AdmitIntrospectionRequest(requester))
}

func (requestRateLimitMiddleware *RequestRateLimitMiddleware) admitOrRefuse(
	ginContext *gin.Context, admissionError error,
) {
	var rateExceeded domains.RequestRateExceededError
	if errors.As(admissionError, &rateExceeded) {
		ginContext.Header("Retry-After", strconv.Itoa(rateExceeded.RetryAfterSeconds()))
		ginContext.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"message": rateExceeded.Error()})
		return
	}

	ginContext.Next()
}

// requesterOf reads the address through the engine's trusted-proxy settings, never the raw forwarding headers.
func requesterOf(ginContext *gin.Context) dto.RequesterDto {
	return dto.RequesterDto{
		AccessToken:   domains.NewRequesterAuthorizationDomain(ginContext.GetHeader("Authorization")).AccessToken(),
		ClientAddress: ginContext.ClientIP(),
	}
}
