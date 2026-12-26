package connectorauthorization

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/user"
)

// ConnectorAuthorizationService lets a connector act for a user without ever seeing the password; the sign-in it opens is an ordinary session chain.
type ConnectorAuthorizationService struct {
	connectorClientRepository               IConnectorClientRepository
	connectorAuthorizationRequestRepository IConnectorAuthorizationRequestRepository
	connectorAuthorizationCodeRepository    IConnectorAuthorizationCodeRepository
	sessionRepository                       user.ISessionRepository
	userRepository                          user.IUserRepository
	accessTokenProxy                        user.IAccessTokenProxy
	refreshTokenProxy                       user.IRefreshTokenProxy
	opaqueIdentifierProxy                   user.IOpaqueIdentifierProxy
	now                                     func() time.Time
	sessionLifetimes                        user.SessionLifetimesVo
	authorizationPolicy                     ConnectorAuthorizationPolicyVo
	userIdentityMemory                      *user.UserIdentityMemory
	userService                             *user.UserService
}

func NewConnectorAuthorizationService(
	connectorClientRepository IConnectorClientRepository,
	connectorAuthorizationRequestRepository IConnectorAuthorizationRequestRepository,
	connectorAuthorizationCodeRepository IConnectorAuthorizationCodeRepository,
	sessionRepository user.ISessionRepository,
	userRepository user.IUserRepository,
	accessTokenProxy user.IAccessTokenProxy,
	refreshTokenProxy user.IRefreshTokenProxy,
	opaqueIdentifierProxy user.IOpaqueIdentifierProxy,
	now func() time.Time,
	sessionLifetimes user.SessionLifetimesVo,
	authorizationPolicy ConnectorAuthorizationPolicyVo,
	userIdentityMemory *user.UserIdentityMemory,
	userService *user.UserService,
) *ConnectorAuthorizationService {
	return &ConnectorAuthorizationService{
		connectorClientRepository:               connectorClientRepository,
		connectorAuthorizationRequestRepository: connectorAuthorizationRequestRepository,
		connectorAuthorizationCodeRepository:    connectorAuthorizationCodeRepository,
		sessionRepository:                       sessionRepository,
		userRepository:                          userRepository,
		accessTokenProxy:                        accessTokenProxy,
		refreshTokenProxy:                       refreshTokenProxy,
		opaqueIdentifierProxy:                   opaqueIdentifierProxy,
		now:                                     now,
		sessionLifetimes:                        sessionLifetimes,
		authorizationPolicy:                     authorizationPolicy,
		userIdentityMemory:                      userIdentityMemory,
		userService:                             userService,
	}
}

func (connectorAuthorizationService *ConnectorAuthorizationService) DescribeAuthorizationServer() ConnectorAuthorizationServerMetadataDto {
	return connectorAuthorizationService.authorizationPolicy.ToServerMetadataDto()
}

func (connectorAuthorizationService *ConnectorAuthorizationService) RegisterConnectorClient(
	executionContext context.Context, registrationDto ConnectorClientRegistrationDto,
) (ConnectorClientDto, error) {
	registration, validationError := NewConnectorClientRegistrationDomain(
		registrationDto, connectorAuthorizationService.authorizationPolicy.TrustedRedirectUris)
	if validationError != nil {
		return ConnectorClientDto{}, validationError
	}

	clientIdentifier, mintError := connectorAuthorizationService.opaqueIdentifierProxy.Mint()
	if mintError != nil {
		return ConnectorClientDto{}, mintError
	}

	savedClient, saveError := connectorAuthorizationService.connectorClientRepository.Save(
		executionContext,
		registration.ToEntity(clientIdentifier.Value, connectorAuthorizationService.now()))
	if saveError != nil {
		return ConnectorClientDto{}, saveError
	}

	return savedClient.ToDto(), nil
}

// StartConnectorAuthorization refuses outright while the connector or its address is untrusted, and only then may send the browser back with an error.
func (connectorAuthorizationService *ConnectorAuthorizationService) StartConnectorAuthorization(
	executionContext context.Context, startDto ConnectorAuthorizationStartDto,
) (ConnectorAuthorizationRedirectDto, error) {
	connectorClient, findError := connectorAuthorizationService.connectorClientRepository.FindOneByClientIdentifier(
		executionContext, startDto.ClientIdentifier)
	if findError != nil {
		return ConnectorAuthorizationRedirectDto{}, findError
	}

	redirectUri, redirectUriError := NewConnectorClientDomain(
		connectorClient, connectorAuthorizationService.authorizationPolicy.TrustedRedirectUris).
		RegisteredRedirectUri(startDto.RedirectUri)
	if redirectUriError != nil {
		return ConnectorAuthorizationRedirectDto{}, redirectUriError
	}

	start := NewConnectorAuthorizationStartDomain(startDto, redirectUri)
	if refusal, refused := start.RefusalRedirect(); refused {
		return refusal, nil
	}

	requestIdentifier, mintError := connectorAuthorizationService.opaqueIdentifierProxy.Mint()
	if mintError != nil {
		return ConnectorAuthorizationRedirectDto{}, mintError
	}

	if _, saveError := connectorAuthorizationService.connectorAuthorizationRequestRepository.Save(
		executionContext,
		start.ToEntity(requestIdentifier.Value, connectorAuthorizationService.now(),
			connectorAuthorizationService.authorizationPolicy.RequestLifetime),
	); saveError != nil {
		return ConnectorAuthorizationRedirectDto{}, saveError
	}

	return ConnectorAuthorizationRedirectDto{
		RedirectTo: connectorAuthorizationService.authorizationPolicy.FrontendBaseUrl +
			"/connector-authorization?" + url.Values{"request": {requestIdentifier.Value}}.Encode(),
	}, nil
}

func (connectorAuthorizationService *ConnectorAuthorizationService) GetConnectorAuthorizationRequest(
	executionContext context.Context, requestIdentifier string,
) (ConnectorAuthorizationRequestDto, error) {
	authorizationRequest, openError := connectorAuthorizationService.openAuthorizationRequest(
		executionContext, requestIdentifier)
	if openError != nil {
		return ConnectorAuthorizationRequestDto{}, openError
	}

	connectorClient, findError := connectorAuthorizationService.connectorClientRepository.FindOneByClientIdentifier(
		executionContext, authorizationRequest.ConnectorClientIdentifier())
	if errors.Is(findError, ErrConnectorClientNotFound) {
		return ConnectorAuthorizationRequestDto{}, ErrConnectorAuthorizationRequestNotFound
	}
	if findError != nil {
		return ConnectorAuthorizationRequestDto{}, findError
	}

	return authorizationRequest.ToDto(connectorClient.ClientName), nil
}

// ApproveConnectorAuthorization issues a single-use code bound to the user; the code and the decision are written together so neither survives alone.
func (connectorAuthorizationService *ConnectorAuthorizationService) ApproveConnectorAuthorization(
	executionContext context.Context, requestIdentifier string, userID uint,
) (ConnectorAuthorizationRedirectDto, error) {
	authorizationRequest, openError := connectorAuthorizationService.openAuthorizationRequest(
		executionContext, requestIdentifier)
	if openError != nil {
		return ConnectorAuthorizationRedirectDto{}, openError
	}

	authorizationCode, mintError := connectorAuthorizationService.opaqueIdentifierProxy.Mint()
	if mintError != nil {
		return ConnectorAuthorizationRedirectDto{}, mintError
	}

	approvalRedirect, redirectError := authorizationRequest.ApprovalRedirect(authorizationCode.Value)
	if redirectError != nil {
		return ConnectorAuthorizationRedirectDto{}, redirectError
	}

	now := connectorAuthorizationService.now()
	if approveError := connectorAuthorizationService.connectorAuthorizationRequestRepository.Approve(
		executionContext,
		authorizationRequest.ID(),
		now,
		authorizationRequest.ToAuthorizationCode(userID, authorizationCode.Digest, now,
			connectorAuthorizationService.authorizationPolicy.CodeLifetime),
	); approveError != nil {
		return ConnectorAuthorizationRedirectDto{}, approveError
	}

	return approvalRedirect, nil
}

func (connectorAuthorizationService *ConnectorAuthorizationService) DenyConnectorAuthorization(
	executionContext context.Context, requestIdentifier string,
) (ConnectorAuthorizationRedirectDto, error) {
	authorizationRequest, openError := connectorAuthorizationService.openAuthorizationRequest(
		executionContext, requestIdentifier)
	if openError != nil {
		return ConnectorAuthorizationRedirectDto{}, openError
	}

	denialRedirect, redirectError := authorizationRequest.DenialRedirect()
	if redirectError != nil {
		return ConnectorAuthorizationRedirectDto{}, redirectError
	}

	if denyError := connectorAuthorizationService.connectorAuthorizationRequestRepository.Deny(
		executionContext, authorizationRequest.ID(), connectorAuthorizationService.now(),
	); denyError != nil {
		return ConnectorAuthorizationRedirectDto{}, denyError
	}

	return denialRedirect, nil
}

// openAuthorizationRequest answers unknown, expired and decided with the same error so nothing can be probed.
func (connectorAuthorizationService *ConnectorAuthorizationService) openAuthorizationRequest(
	executionContext context.Context, requestIdentifier string,
) (ConnectorAuthorizationRequestDomain, error) {
	storedRequest, findError := connectorAuthorizationService.connectorAuthorizationRequestRepository.
		FindOneByRequestIdentifier(executionContext, requestIdentifier)
	if findError != nil {
		return ConnectorAuthorizationRequestDomain{}, findError
	}

	authorizationRequest := NewConnectorAuthorizationRequestDomain(
		storedRequest, connectorAuthorizationService.authorizationPolicy.TrustedRedirectUris)
	if !authorizationRequest.Open(connectorAuthorizationService.now()) {
		return ConnectorAuthorizationRequestDomain{}, ErrConnectorAuthorizationRequestNotFound
	}

	return authorizationRequest, nil
}

// ExchangeAuthorizationCode opens a new session chain for the code's user; a replayed code means it leaked, so the chain it produced is torn down.
func (connectorAuthorizationService *ConnectorAuthorizationService) ExchangeAuthorizationCode(
	executionContext context.Context, exchangeDto ConnectorAuthorizationCodeExchangeDto,
) (ConnectorTokensDto, error) {
	exchange, validationError := NewConnectorAuthorizationCodeExchangeDomain(exchangeDto)
	if validationError != nil {
		return ConnectorTokensDto{}, validationError
	}

	if _, clientError := connectorAuthorizationService.connectorClientRepository.FindOneByClientIdentifier(
		executionContext, exchange.ClientIdentifier()); clientError != nil {
		return ConnectorTokensDto{}, clientError
	}

	codeDigest := connectorAuthorizationService.opaqueIdentifierProxy.DigestOf(exchange.Code())
	storedCode, findError := connectorAuthorizationService.connectorAuthorizationCodeRepository.FindOneByDigest(
		executionContext, codeDigest)
	if errors.Is(findError, ErrConnectorAuthorizationCodeNotFound) {
		return ConnectorTokensDto{}, ErrConnectorGrantInvalid
	}
	if findError != nil {
		return ConnectorTokensDto{}, findError
	}

	authorizationCode := NewConnectorAuthorizationCodeDomain(storedCode)
	if authorizationCode.Redeemed() {
		return ConnectorTokensDto{}, connectorAuthorizationService.revokedReplay(
			executionContext, authorizationCode.SessionChainID())
	}

	now := connectorAuthorizationService.now()
	if authorizationCode.Expired(now) || !authorizationCode.Accepts(exchange) {
		return ConnectorTokensDto{}, ErrConnectorGrantInvalid
	}

	if _, userError := connectorAuthorizationService.userRepository.FindOne(
		executionContext, authorizationCode.UserID()); userError != nil {
		if errors.Is(userError, user.ErrUserNotFound) {
			return ConnectorTokensDto{}, ErrConnectorGrantInvalid
		}

		return ConnectorTokensDto{}, userError
	}

	refreshToken, mintError := connectorAuthorizationService.refreshTokenProxy.Mint()
	if mintError != nil {
		return ConnectorTokensDto{}, mintError
	}

	accessToken, issueError := connectorAuthorizationService.accessTokenProxy.Issue(
		authorizationCode.ToAccessTokenClaims(now.Add(connectorAuthorizationService.sessionLifetimes.AccessToken)))
	if issueError != nil {
		return ConnectorTokensDto{}, issueError
	}

	savedSession, redeemError := connectorAuthorizationService.connectorAuthorizationCodeRepository.Redeem(
		executionContext,
		authorizationCode.ID(),
		authorizationCode.ToSession(refreshToken.Digest, now,
			connectorAuthorizationService.sessionLifetimes.RefreshToken),
	)
	if errors.Is(redeemError, ErrConnectorAuthorizationCodeAlreadyRedeemed) {
		// Lost a race with a concurrent exchange; the winner's chain is only known after it committed.
		redeemedCode, rereadError := connectorAuthorizationService.connectorAuthorizationCodeRepository.
			FindOneByDigest(executionContext, codeDigest)
		if rereadError != nil {
			return ConnectorTokensDto{}, rereadError
		}

		return ConnectorTokensDto{}, connectorAuthorizationService.revokedReplay(
			executionContext, NewConnectorAuthorizationCodeDomain(redeemedCode).SessionChainID())
	}
	if redeemError != nil {
		return ConnectorTokensDto{}, redeemError
	}

	return NewConnectorTokensDomain(user.SessionTokensVo{
		AccessToken:           accessToken,
		RefreshToken:          refreshToken,
		RefreshTokenExpiresAt: savedSession.ExpiresAt,
	}, now).ToDto(), nil
}

// RenewConnectorSession rotates a connector's renewal token under the same rules as the web, keeping the session's audience on the new access token.
func (connectorAuthorizationService *ConnectorAuthorizationService) RenewConnectorSession(
	executionContext context.Context, renewalDto user.SessionRenewalDto,
) (ConnectorTokensDto, error) {
	if renewalDto.RefreshToken == "" || renewalDto.ConnectorClientIdentifier == "" {
		return ConnectorTokensDto{}, ErrConnectorTokenRequestInvalid
	}

	sessionTokens, now, renewError := connectorAuthorizationService.userService.RotateSession(executionContext, renewalDto)
	if renewError != nil {
		return ConnectorTokensDto{}, renewError
	}

	return NewConnectorTokensDomain(sessionTokens, now).ToDto(), nil
}

// revokedReplay tears down the chain a replayed code produced; failing to revoke fails the request.
func (connectorAuthorizationService *ConnectorAuthorizationService) revokedReplay(
	executionContext context.Context, sessionChainID string,
) error {
	if sessionChainID != "" {
		if revokeError := connectorAuthorizationService.sessionRepository.RevokeChain(
			executionContext, sessionChainID); revokeError != nil {
			return revokeError
		}
	}

	return ErrConnectorGrantInvalid
}

// IntrospectAccessToken says nothing about why a token is inactive.
func (connectorAuthorizationService *ConnectorAuthorizationService) IntrospectAccessToken(
	executionContext context.Context, accessToken string,
) (AccessTokenIntrospectionDto, error) {
	if accessToken == "" {
		return AccessTokenIntrospectionDto{Active: false}, nil
	}

	claims, claimsError := connectorAuthorizationService.accessTokenProxy.ClaimsOf(accessToken)
	if claimsError != nil {
		return AccessTokenIntrospectionDto{Active: false}, nil
	}

	_, findError := connectorAuthorizationService.userIdentityMemory.RecallOrFetch(
		executionContext,
		claims.UserID,
		func(fetchContext context.Context) (user.User, error) {
			return connectorAuthorizationService.userRepository.FindOne(fetchContext, claims.UserID)
		},
	)
	if errors.Is(findError, user.ErrUserNotFound) {
		return AccessTokenIntrospectionDto{Active: false}, nil
	}
	if findError != nil {
		return AccessTokenIntrospectionDto{}, findError
	}

	subject := strconv.FormatUint(uint64(claims.UserID), 10)
	expiresAt := claims.ExpiresAt.Unix()

	return AccessTokenIntrospectionDto{
		Active:    true,
		Subject:   &subject,
		Audience:  &claims.Audience,
		ExpiresAt: &expiresAt,
	}, nil
}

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
