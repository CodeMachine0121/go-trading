package requestadmission

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

// RequestRateLimitMiddleware refuses a requester who has spent their allowance with 429 and Retry-After.
type RequestRateLimitMiddleware struct {
	requestAdmissionApplication *RequestAdmissionApplication
	introspectionPath           string
}

func NewRequestRateLimitMiddleware(
	requestAdmissionApplication *RequestAdmissionApplication,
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
	var rateExceeded RequestRateExceededError
	if errors.As(admissionError, &rateExceeded) {
		ginContext.Header("Retry-After", strconv.Itoa(rateExceeded.RetryAfterSeconds()))
		ginContext.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"message": rateExceeded.Error()})
		return
	}

	ginContext.Next()
}

// requesterOf reads the address through the engine's trusted-proxy settings, never the raw forwarding headers.
func requesterOf(ginContext *gin.Context) RequesterDto {
	return RequesterDto{
		AccessToken:   NewRequesterAuthorizationDomain(ginContext.GetHeader("Authorization")).AccessToken(),
		ClientAddress: ginContext.ClientIP(),
	}
}

// RequestBodyLimitMiddleware refuses a declared oversize body outright and cuts an undeclared one off at the limit.
type RequestBodyLimitMiddleware struct {
	maximumBytes int64
}

func NewRequestBodyLimitMiddleware(maximumBytes int64) *RequestBodyLimitMiddleware {
	return &RequestBodyLimitMiddleware{maximumBytes: maximumBytes}
}

func (requestBodyLimitMiddleware *RequestBodyLimitMiddleware) Handle(ginContext *gin.Context) {
	if ginContext.Request.ContentLength > requestBodyLimitMiddleware.maximumBytes {
		ginContext.AbortWithStatusJSON(http.StatusRequestEntityTooLarge, gin.H{
			"message": fmt.Sprintf("送入的內容太大，上限為 %d KB", requestBodyLimitMiddleware.maximumBytes>>10),
		})
		return
	}

	ginContext.Request.Body = http.MaxBytesReader(
		ginContext.Writer, ginContext.Request.Body, requestBodyLimitMiddleware.maximumBytes)
	ginContext.Next()
}
