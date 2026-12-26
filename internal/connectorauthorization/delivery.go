package connectorauthorization

import (
	"errors"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/user"
)

// The underlying failure is logged, never answered, so storage and driver details stay on the server.
const connectorAuthorizationServerFailureDescription = "伺服器發生錯誤，請稍後再試"

// ConnectorAuthorizationHandler speaks OAuth (snake_case, {"error","error_description"}) to connectors, and the project's usual JSON to the web front end.
type ConnectorAuthorizationHandler struct {
	connectorAuthorizationApplication *ConnectorAuthorizationApplication
}

func NewConnectorAuthorizationHandler(
	connectorAuthorizationApplication *ConnectorAuthorizationApplication,
) *ConnectorAuthorizationHandler {
	return &ConnectorAuthorizationHandler{
		connectorAuthorizationApplication: connectorAuthorizationApplication,
	}
}

func (connectorAuthorizationHandler *ConnectorAuthorizationHandler) DescribeAuthorizationServer(
	ginContext *gin.Context,
) {
	ginContext.JSON(http.StatusOK,
		connectorAuthorizationHandler.connectorAuthorizationApplication.DescribeAuthorizationServer())
}

func (connectorAuthorizationHandler *ConnectorAuthorizationHandler) RegisterConnectorClient(
	ginContext *gin.Context,
) {
	var registrationRequest ConnectorClientRegistrationRequest

	if bindError := ginContext.ShouldBindJSON(&registrationRequest); bindError != nil {
		connectorAuthorizationHandler.respondWithProtocolError(
			ginContext, ErrConnectorClientMetadataInvalid)
		return
	}

	connectorClientDto, err := connectorAuthorizationHandler.connectorAuthorizationApplication.
		RegisterConnectorClient(ginContext.Request.Context(), registrationRequest.ToRegistrationDto())
	if err != nil {
		// Hosted connectors only show an opaque reference on refusal, so the submitted metadata is the one clue.
		log.Printf("connector registration refused: %v (client_name=%q redirect_uris=%q token_endpoint_auth_method=%q grant_types=%q response_types=%q)",
			err, registrationRequest.ClientName, registrationRequest.RedirectUris,
			registrationRequest.TokenEndpointAuthMethod, registrationRequest.GrantTypes, registrationRequest.ResponseTypes)
		connectorAuthorizationHandler.respondWithProtocolError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusCreated, connectorClientDto)
}

func (connectorAuthorizationHandler *ConnectorAuthorizationHandler) StartConnectorAuthorization(
	ginContext *gin.Context,
) {
	redirectDto, err := connectorAuthorizationHandler.connectorAuthorizationApplication.
		StartConnectorAuthorization(ginContext.Request.Context(), ConnectorAuthorizationStartDto{
			ResponseType:        ginContext.Query("response_type"),
			ClientIdentifier:    ginContext.Query("client_id"),
			RedirectUri:         ginContext.Query("redirect_uri"),
			CodeChallenge:       ginContext.Query("code_challenge"),
			CodeChallengeMethod: ginContext.Query("code_challenge_method"),
			State:               ginContext.Query("state"),
			Resource:            ginContext.Query("resource"),
		})
	if err != nil {
		connectorAuthorizationHandler.respondWithProtocolError(ginContext, err)
		return
	}

	ginContext.Redirect(http.StatusFound, redirectDto.RedirectTo)
}

func (connectorAuthorizationHandler *ConnectorAuthorizationHandler) GetConnectorAuthorizationRequest(
	ginContext *gin.Context,
) {
	authorizationRequestDto, err := connectorAuthorizationHandler.connectorAuthorizationApplication.
		GetConnectorAuthorizationRequest(ginContext.Request.Context(), ginContext.Param("requestId"))
	if err != nil {
		connectorAuthorizationHandler.respondWithDecisionError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, authorizationRequestDto)
}

func (connectorAuthorizationHandler *ConnectorAuthorizationHandler) ApproveConnectorAuthorization(
	ginContext *gin.Context,
) {
	redirectDto, err := connectorAuthorizationHandler.connectorAuthorizationApplication.
		ApproveConnectorAuthorization(ginContext.Request.Context(), ginContext.Param("requestId"),
			user.CurrentUserID(ginContext))
	if err != nil {
		connectorAuthorizationHandler.respondWithDecisionError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, redirectDto)
}

// DenyConnectorAuthorization needs no sign-in, since denying grants nothing.
func (connectorAuthorizationHandler *ConnectorAuthorizationHandler) DenyConnectorAuthorization(
	ginContext *gin.Context,
) {
	redirectDto, err := connectorAuthorizationHandler.connectorAuthorizationApplication.
		DenyConnectorAuthorization(ginContext.Request.Context(), ginContext.Param("requestId"))
	if err != nil {
		connectorAuthorizationHandler.respondWithDecisionError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, redirectDto)
}

// IssueConnectorTokens lets no answer be cached, successful or not.
func (connectorAuthorizationHandler *ConnectorAuthorizationHandler) IssueConnectorTokens(
	ginContext *gin.Context,
) {
	ginContext.Header("Cache-Control", "no-store")

	var tokenRequest ConnectorTokenRequest

	if bindError := ginContext.ShouldBind(&tokenRequest); bindError != nil || tokenRequest.GrantType == "" {
		connectorAuthorizationHandler.respondWithProtocolError(ginContext, ErrConnectorTokenRequestInvalid)
		return
	}

	executionContext := ginContext.Request.Context()
	switch tokenRequest.GrantType {
	case "authorization_code":
		tokensDto, err := connectorAuthorizationHandler.connectorAuthorizationApplication.
			ExchangeAuthorizationCode(executionContext, tokenRequest.ToCodeExchangeDto())
		if err != nil {
			connectorAuthorizationHandler.respondWithProtocolError(ginContext, err)
			return
		}
		ginContext.JSON(http.StatusOK, tokensDto)
	case "refresh_token":
		tokensDto, err := connectorAuthorizationHandler.connectorAuthorizationApplication.
			RenewConnectorSession(executionContext, tokenRequest.ToRenewalDto())
		if err != nil {
			connectorAuthorizationHandler.respondWithProtocolError(ginContext, err)
			return
		}
		ginContext.JSON(http.StatusOK, tokensDto)
	default:
		ginContext.JSON(http.StatusBadRequest, gin.H{
			"error":             "unsupported_grant_type",
			"error_description": "只支援 authorization_code 與 refresh_token",
		})
	}
}

func (connectorAuthorizationHandler *ConnectorAuthorizationHandler) IntrospectAccessToken(
	ginContext *gin.Context,
) {
	var introspectionRequest AccessTokenIntrospectionRequest

	if bindError := ginContext.ShouldBind(&introspectionRequest); bindError != nil {
		connectorAuthorizationHandler.respondWithProtocolError(ginContext, ErrConnectorTokenRequestInvalid)
		return
	}

	introspectionDto, err := connectorAuthorizationHandler.connectorAuthorizationApplication.
		IntrospectAccessToken(ginContext.Request.Context(), introspectionRequest.Token)
	if err != nil {
		connectorAuthorizationHandler.respondWithProtocolError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, introspectionDto)
}

func (connectorAuthorizationHandler *ConnectorAuthorizationHandler) respondWithProtocolError(
	ginContext *gin.Context, err error,
) {
	status, code := http.StatusBadRequest, ""
	switch {
	case errors.Is(err, ErrConnectorRedirectUriInvalid):
		code = "invalid_redirect_uri"
	case errors.Is(err, ErrConnectorClientMetadataInvalid):
		code = "invalid_client_metadata"
	case errors.Is(err, ErrConnectorClientNotFound):
		code = "invalid_client"
	case errors.Is(err, ErrConnectorRedirectUriNotRegistered),
		errors.Is(err, ErrConnectorTokenRequestInvalid):
		code = "invalid_request"
	case errors.Is(err, ErrConnectorGrantInvalid),
		errors.Is(err, user.ErrAuthenticationRequired):
		code = "invalid_grant"
	case errors.Is(err, user.ErrAccessTokenUnavailable):
		status, code = http.StatusServiceUnavailable, "temporarily_unavailable"
	default:
		log.Printf("connector authorization: %s %s failed: %v",
			ginContext.Request.Method, ginContext.FullPath(), err)
		ginContext.JSON(http.StatusInternalServerError, gin.H{
			"error": "server_error", "error_description": connectorAuthorizationServerFailureDescription,
		})
		return
	}

	ginContext.JSON(status, gin.H{"error": code, "error_description": err.Error()})
}

func (connectorAuthorizationHandler *ConnectorAuthorizationHandler) respondWithDecisionError(
	ginContext *gin.Context, err error,
) {
	if errors.Is(err, ErrConnectorAuthorizationRequestNotFound) {
		ginContext.JSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}

	log.Printf("connector authorization: %s %s failed: %v",
		ginContext.Request.Method, ginContext.FullPath(), err)
	ginContext.JSON(http.StatusInternalServerError, gin.H{"message": connectorAuthorizationServerFailureDescription})
}
