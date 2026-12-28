package connectorauthorization

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/user"
)

// ConnectorAuthorizationUseCase lets a connector act for a user without ever seeing the password; the sign-in it opens is an ordinary session chain.
type ConnectorAuthorizationUseCase struct {
	connectorClientRepository               IConnectorClientRepository
	connectorAuthorizationRequestRepository IConnectorAuthorizationRequestRepository
	singleUseCodes                          singleUseCodes
	userReader                              IUserReader
	accessTokenProxy                        IAccessTokenProxy
	refreshTokenProxy                       IRefreshTokenProxy
	opaqueIdentifierProxy                   IOpaqueIdentifierProxy
	now                                     func() time.Time
	sessionLifetimes                        user.SessionLifetimesVo
	authorizationPolicy                     ConnectorAuthorizationPolicyVo
	userIdentityRecaller                    IUserIdentityRecaller
	sessionRotator                          ISessionRotator
}

func NewConnectorAuthorizationUseCase(
	connectorClientRepository IConnectorClientRepository,
	connectorAuthorizationRequestRepository IConnectorAuthorizationRequestRepository,
	connectorAuthorizationCodeRepository IConnectorAuthorizationCodeRepository,
	sessionChainRevoker ISessionChainRevoker,
	userReader IUserReader,
	accessTokenProxy IAccessTokenProxy,
	refreshTokenProxy IRefreshTokenProxy,
	opaqueIdentifierProxy IOpaqueIdentifierProxy,
	now func() time.Time,
	sessionLifetimes user.SessionLifetimesVo,
	authorizationPolicy ConnectorAuthorizationPolicyVo,
	userIdentityRecaller IUserIdentityRecaller,
	sessionRotator ISessionRotator,
) *ConnectorAuthorizationUseCase {
	return &ConnectorAuthorizationUseCase{
		connectorClientRepository:               connectorClientRepository,
		connectorAuthorizationRequestRepository: connectorAuthorizationRequestRepository,
		singleUseCodes: singleUseCodes{
			connectorAuthorizationCodeRepository: connectorAuthorizationCodeRepository,
			sessionChainRevoker:                  sessionChainRevoker,
		},
		userReader:            userReader,
		accessTokenProxy:      accessTokenProxy,
		refreshTokenProxy:     refreshTokenProxy,
		opaqueIdentifierProxy: opaqueIdentifierProxy,
		now:                   now,
		sessionLifetimes:      sessionLifetimes,
		authorizationPolicy:   authorizationPolicy,
		userIdentityRecaller:  userIdentityRecaller,
		sessionRotator:        sessionRotator,
	}
}

func (connectorAuthorizationUseCase *ConnectorAuthorizationUseCase) DescribeAuthorizationServer() ConnectorAuthorizationServerMetadataDto {
	return connectorAuthorizationUseCase.authorizationPolicy.ToServerMetadataDto()
}

func (connectorAuthorizationUseCase *ConnectorAuthorizationUseCase) RegisterConnectorClient(
	executionContext context.Context, registrationDto ConnectorClientRegistrationDto,
) (ConnectorClientDto, error) {
	registration, validationError := NewConnectorClientRegistrationDomain(
		registrationDto, connectorAuthorizationUseCase.authorizationPolicy.TrustedRedirectUris)
	if validationError != nil {
		return ConnectorClientDto{}, validationError
	}

	clientIdentifier, mintError := connectorAuthorizationUseCase.opaqueIdentifierProxy.Mint()
	if mintError != nil {
		return ConnectorClientDto{}, mintError
	}

	savedClient, saveError := connectorAuthorizationUseCase.connectorClientRepository.Save(
		executionContext,
		registration.ToEntity(clientIdentifier.Value, connectorAuthorizationUseCase.now()))
	if saveError != nil {
		return ConnectorClientDto{}, saveError
	}

	return savedClient.ToDto(), nil
}

// StartConnectorAuthorization refuses outright while the connector or its address is untrusted, and only then may send the browser back with an error.
func (connectorAuthorizationUseCase *ConnectorAuthorizationUseCase) StartConnectorAuthorization(
	executionContext context.Context, startDto ConnectorAuthorizationStartDto,
) (ConnectorAuthorizationRedirectDto, error) {
	connectorClient, findError := connectorAuthorizationUseCase.connectorClientRepository.FindByClientIdentifier(
		executionContext, startDto.ClientIdentifier)
	if findError != nil {
		return ConnectorAuthorizationRedirectDto{}, findError
	}

	redirectUri, redirectUriError := NewConnectorClientDomain(
		connectorClient, connectorAuthorizationUseCase.authorizationPolicy.TrustedRedirectUris).
		RegisteredRedirectUri(startDto.RedirectUri)
	if redirectUriError != nil {
		return ConnectorAuthorizationRedirectDto{}, redirectUriError
	}

	start := NewConnectorAuthorizationStartDomain(startDto, redirectUri)
	if refusal, refused := start.RefusalRedirect(); refused {
		return refusal, nil
	}

	requestIdentifier, mintError := connectorAuthorizationUseCase.opaqueIdentifierProxy.Mint()
	if mintError != nil {
		return ConnectorAuthorizationRedirectDto{}, mintError
	}

	if _, saveError := connectorAuthorizationUseCase.connectorAuthorizationRequestRepository.Save(
		executionContext,
		start.ToEntity(requestIdentifier.Value, connectorAuthorizationUseCase.now(),
			connectorAuthorizationUseCase.authorizationPolicy.RequestLifetime),
	); saveError != nil {
		return ConnectorAuthorizationRedirectDto{}, saveError
	}

	return connectorAuthorizationUseCase.authorizationPolicy.ConsentRedirect(requestIdentifier.Value), nil
}

func (connectorAuthorizationUseCase *ConnectorAuthorizationUseCase) GetConnectorAuthorizationRequest(
	executionContext context.Context, requestIdentifier string,
) (ConnectorAuthorizationRequestDto, error) {
	authorizationRequest, openError := connectorAuthorizationUseCase.openAuthorizationRequest(
		executionContext, requestIdentifier)
	if openError != nil {
		return ConnectorAuthorizationRequestDto{}, openError
	}

	connectorClient, findError := connectorAuthorizationUseCase.connectorClientRepository.FindByClientIdentifier(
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
func (connectorAuthorizationUseCase *ConnectorAuthorizationUseCase) ApproveConnectorAuthorization(
	executionContext context.Context, requestIdentifier string, userID uint,
) (ConnectorAuthorizationRedirectDto, error) {
	authorizationRequest, openError := connectorAuthorizationUseCase.openAuthorizationRequest(
		executionContext, requestIdentifier)
	if openError != nil {
		return ConnectorAuthorizationRedirectDto{}, openError
	}

	authorizationCode, mintError := connectorAuthorizationUseCase.opaqueIdentifierProxy.Mint()
	if mintError != nil {
		return ConnectorAuthorizationRedirectDto{}, mintError
	}

	approvalRedirect, redirectError := authorizationRequest.ApprovalRedirect(authorizationCode.Value)
	if redirectError != nil {
		return ConnectorAuthorizationRedirectDto{}, redirectError
	}

	now := connectorAuthorizationUseCase.now()
	if approveError := connectorAuthorizationUseCase.connectorAuthorizationRequestRepository.Approve(
		executionContext,
		authorizationRequest.ID(),
		now,
		authorizationRequest.ToAuthorizationCode(userID, authorizationCode.Digest, now,
			connectorAuthorizationUseCase.authorizationPolicy.CodeLifetime),
	); approveError != nil {
		return ConnectorAuthorizationRedirectDto{}, approveError
	}

	return approvalRedirect, nil
}

func (connectorAuthorizationUseCase *ConnectorAuthorizationUseCase) DenyConnectorAuthorization(
	executionContext context.Context, requestIdentifier string,
) (ConnectorAuthorizationRedirectDto, error) {
	authorizationRequest, openError := connectorAuthorizationUseCase.openAuthorizationRequest(
		executionContext, requestIdentifier)
	if openError != nil {
		return ConnectorAuthorizationRedirectDto{}, openError
	}

	denialRedirect, redirectError := authorizationRequest.DenialRedirect()
	if redirectError != nil {
		return ConnectorAuthorizationRedirectDto{}, redirectError
	}

	if denyError := connectorAuthorizationUseCase.connectorAuthorizationRequestRepository.Deny(
		executionContext, authorizationRequest.ID(), connectorAuthorizationUseCase.now(),
	); denyError != nil {
		return ConnectorAuthorizationRedirectDto{}, denyError
	}

	return denialRedirect, nil
}

// openAuthorizationRequest answers unknown, expired and decided with the same error so nothing can be probed.
func (connectorAuthorizationUseCase *ConnectorAuthorizationUseCase) openAuthorizationRequest(
	executionContext context.Context, requestIdentifier string,
) (ConnectorAuthorizationRequestDomain, error) {
	storedRequest, findError := connectorAuthorizationUseCase.connectorAuthorizationRequestRepository.
		FindByRequestIdentifier(executionContext, requestIdentifier)
	if findError != nil {
		return ConnectorAuthorizationRequestDomain{}, findError
	}

	authorizationRequest := NewConnectorAuthorizationRequestDomain(
		storedRequest, connectorAuthorizationUseCase.authorizationPolicy.TrustedRedirectUris)
	if !authorizationRequest.IsOpen(connectorAuthorizationUseCase.now()) {
		return ConnectorAuthorizationRequestDomain{}, ErrConnectorAuthorizationRequestNotFound
	}

	return authorizationRequest, nil
}

// IssueConnectorTokens is the one door to a connector's tokens, whichever grant it offers.
func (connectorAuthorizationUseCase *ConnectorAuthorizationUseCase) IssueConnectorTokens(
	executionContext context.Context, grantDto ConnectorTokenGrantDto,
) (ConnectorTokensDto, error) {
	switch grantDto.GrantType {
	case "":
		return ConnectorTokensDto{}, ErrConnectorTokenRequestInvalid
	case connectorAuthorizationCodeGrant:
		return connectorAuthorizationUseCase.ExchangeAuthorizationCode(executionContext, grantDto.ToCodeExchangeDto())
	case connectorRefreshTokenGrant:
		return connectorAuthorizationUseCase.RenewConnectorSession(executionContext, grantDto.ToRenewalDto())
	default:
		return ConnectorTokensDto{}, ErrConnectorGrantTypeUnsupported
	}
}

// ExchangeAuthorizationCode opens a new session chain for the code's user; a replayed code means it leaked, so the chain it produced is torn down.
func (connectorAuthorizationUseCase *ConnectorAuthorizationUseCase) ExchangeAuthorizationCode(
	executionContext context.Context, exchangeDto ConnectorAuthorizationCodeExchangeDto,
) (ConnectorTokensDto, error) {
	exchange, validationError := NewConnectorAuthorizationCodeExchangeDomain(exchangeDto)
	if validationError != nil {
		return ConnectorTokensDto{}, validationError
	}

	if _, clientError := connectorAuthorizationUseCase.connectorClientRepository.FindByClientIdentifier(
		executionContext, exchange.ClientIdentifier()); clientError != nil {
		return ConnectorTokensDto{}, clientError
	}

	codeDigest := connectorAuthorizationUseCase.opaqueIdentifierProxy.DigestOf(exchange.Code())
	authorizationCode, findError := connectorAuthorizationUseCase.singleUseCodes.unredeemed(executionContext, codeDigest)
	if findError != nil {
		return ConnectorTokensDto{}, findError
	}

	now := connectorAuthorizationUseCase.now()
	if authorizationCode.IsExpired(now) || !authorizationCode.CanBeExchangedBy(exchange) {
		return ConnectorTokensDto{}, ErrConnectorGrantInvalid
	}

	if _, userError := connectorAuthorizationUseCase.userReader.FindByID(
		executionContext, authorizationCode.UserID()); userError != nil {
		if errors.Is(userError, user.ErrUserNotFound) {
			return ConnectorTokensDto{}, ErrConnectorGrantInvalid
		}

		return ConnectorTokensDto{}, userError
	}

	refreshToken, mintError := connectorAuthorizationUseCase.refreshTokenProxy.Mint()
	if mintError != nil {
		return ConnectorTokensDto{}, mintError
	}

	accessToken, issueError := connectorAuthorizationUseCase.accessTokenProxy.Issue(
		authorizationCode.ToAccessTokenClaims(now.Add(connectorAuthorizationUseCase.sessionLifetimes.AccessToken)))
	if issueError != nil {
		return ConnectorTokensDto{}, issueError
	}

	savedSession, redeemError := connectorAuthorizationUseCase.singleUseCodes.redeem(
		executionContext, codeDigest, authorizationCode.ID(),
		authorizationCode.ToSession(refreshToken.Digest, now,
			connectorAuthorizationUseCase.sessionLifetimes.RefreshToken),
	)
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
func (connectorAuthorizationUseCase *ConnectorAuthorizationUseCase) RenewConnectorSession(
	executionContext context.Context, renewalDto user.SessionRenewalDto,
) (ConnectorTokensDto, error) {
	if renewalDto.RefreshToken == "" || renewalDto.ConnectorClientIdentifier == "" {
		return ConnectorTokensDto{}, ErrConnectorTokenRequestInvalid
	}

	sessionTokens, now, renewError := connectorAuthorizationUseCase.sessionRotator.RotateSession(executionContext, renewalDto)
	if renewError != nil {
		return ConnectorTokensDto{}, renewError
	}

	return NewConnectorTokensDomain(sessionTokens, now).ToDto(), nil
}

// IntrospectAccessToken says nothing about why a token is inactive.
func (connectorAuthorizationUseCase *ConnectorAuthorizationUseCase) IntrospectAccessToken(
	executionContext context.Context, accessToken string,
) (AccessTokenIntrospectionDto, error) {
	if accessToken == "" {
		return AccessTokenIntrospectionDto{Active: false}, nil
	}

	claims, claimsError := connectorAuthorizationUseCase.accessTokenProxy.ClaimsOf(accessToken)
	if claimsError != nil {
		return AccessTokenIntrospectionDto{Active: false}, nil
	}

	_, findError := connectorAuthorizationUseCase.userIdentityRecaller.RecallOrFetch(
		executionContext,
		claims.UserID,
		func(fetchContext context.Context) (user.User, error) {
			return connectorAuthorizationUseCase.userReader.FindByID(fetchContext, claims.UserID)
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
