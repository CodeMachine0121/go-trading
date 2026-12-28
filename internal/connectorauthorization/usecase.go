package connectorauthorization

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/user"
)

// ConnectorAuthorizationUseCase lets a connector act for a user without ever seeing the password; the sign-in it opens
// is an ordinary session chain.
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

func (u *ConnectorAuthorizationUseCase) DescribeAuthorizationServer() ConnectorAuthorizationServerMetadataDto {
	return u.authorizationPolicy.ToServerMetadataDto()
}

func (u *ConnectorAuthorizationUseCase) RegisterConnectorClient(
	ctx context.Context, registrationDto ConnectorClientRegistrationDto,
) (ConnectorClientDto, error) {
	registration, err := NewConnectorClientRegistrationDomain(
		registrationDto, u.authorizationPolicy.TrustedRedirectUris)
	if err != nil {
		return ConnectorClientDto{}, err
	}

	clientIdentifier, err := u.opaqueIdentifierProxy.Mint()
	if err != nil {
		return ConnectorClientDto{}, err
	}

	savedClient, err := u.connectorClientRepository.Save(
		ctx,
		registration.ToEntity(clientIdentifier.Value, u.now()))
	if err != nil {
		return ConnectorClientDto{}, err
	}

	return savedClient.ToDto(), nil
}

// Start refuses outright while the connector or its address is untrusted, and only then may send the browser back with
// an error.
func (u *ConnectorAuthorizationUseCase) Start(
	ctx context.Context, startDto ConnectorAuthorizationStartDto,
) (ConnectorAuthorizationRedirectDto, error) {
	connectorClient, err := u.connectorClientRepository.FindByClientIdentifier(
		ctx, startDto.ClientIdentifier)
	if err != nil {
		return ConnectorAuthorizationRedirectDto{}, err
	}

	redirectUri, err := NewConnectorClientDomain(
		connectorClient, u.authorizationPolicy.TrustedRedirectUris).
		RegisteredRedirectUri(startDto.RedirectUri)
	if err != nil {
		return ConnectorAuthorizationRedirectDto{}, err
	}

	start := NewConnectorAuthorizationStartDomain(startDto, redirectUri)
	if refusal, refused := start.RefusalRedirect(); refused {
		return refusal, nil
	}

	requestIdentifier, err := u.opaqueIdentifierProxy.Mint()
	if err != nil {
		return ConnectorAuthorizationRedirectDto{}, err
	}

	if _, saveError := u.connectorAuthorizationRequestRepository.Save(
		ctx,
		start.ToEntity(requestIdentifier.Value, u.now(),
			u.authorizationPolicy.RequestLifetime),
	); saveError != nil {
		return ConnectorAuthorizationRedirectDto{}, saveError
	}

	return u.authorizationPolicy.ConsentRedirect(requestIdentifier.Value), nil
}

func (u *ConnectorAuthorizationUseCase) GetRequest(
	ctx context.Context, requestIdentifier string,
) (ConnectorAuthorizationRequestDto, error) {
	authorizationRequest, err := u.openAuthorizationRequest(
		ctx, requestIdentifier)
	if err != nil {
		return ConnectorAuthorizationRequestDto{}, err
	}

	connectorClient, err := u.connectorClientRepository.FindByClientIdentifier(
		ctx, authorizationRequest.ConnectorClientIdentifier())
	if errors.Is(err, ErrConnectorClientNotFound) {
		return ConnectorAuthorizationRequestDto{}, ErrConnectorAuthorizationRequestNotFound
	}
	if err != nil {
		return ConnectorAuthorizationRequestDto{}, err
	}

	return authorizationRequest.ToDto(connectorClient.ClientName), nil
}

// Approve issues a single-use code bound to the user; the code and the decision are written together so neither
// survives alone.
func (u *ConnectorAuthorizationUseCase) Approve(
	ctx context.Context, requestIdentifier string, userID uint,
) (ConnectorAuthorizationRedirectDto, error) {
	authorizationRequest, err := u.openAuthorizationRequest(
		ctx, requestIdentifier)
	if err != nil {
		return ConnectorAuthorizationRedirectDto{}, err
	}

	authorizationCode, err := u.opaqueIdentifierProxy.Mint()
	if err != nil {
		return ConnectorAuthorizationRedirectDto{}, err
	}

	approvalRedirect, err := authorizationRequest.ApprovalRedirect(authorizationCode.Value)
	if err != nil {
		return ConnectorAuthorizationRedirectDto{}, err
	}

	now := u.now()
	if approveError := u.connectorAuthorizationRequestRepository.Approve(
		ctx,
		authorizationRequest.ID(),
		now,
		authorizationRequest.ToAuthorizationCode(userID, authorizationCode.Digest, now,
			u.authorizationPolicy.CodeLifetime),
	); approveError != nil {
		return ConnectorAuthorizationRedirectDto{}, approveError
	}

	return approvalRedirect, nil
}

func (u *ConnectorAuthorizationUseCase) Deny(
	ctx context.Context, requestIdentifier string,
) (ConnectorAuthorizationRedirectDto, error) {
	authorizationRequest, err := u.openAuthorizationRequest(
		ctx, requestIdentifier)
	if err != nil {
		return ConnectorAuthorizationRedirectDto{}, err
	}

	denialRedirect, err := authorizationRequest.DenialRedirect()
	if err != nil {
		return ConnectorAuthorizationRedirectDto{}, err
	}

	if denyError := u.connectorAuthorizationRequestRepository.Deny(
		ctx, authorizationRequest.ID(), u.now(),
	); denyError != nil {
		return ConnectorAuthorizationRedirectDto{}, denyError
	}

	return denialRedirect, nil
}

// openAuthorizationRequest answers unknown, expired and decided with the same error so nothing can be probed.
func (u *ConnectorAuthorizationUseCase) openAuthorizationRequest(
	ctx context.Context, requestIdentifier string,
) (ConnectorAuthorizationRequestDomain, error) {
	storedRequest, err := u.connectorAuthorizationRequestRepository.
		FindByRequestIdentifier(ctx, requestIdentifier)
	if err != nil {
		return ConnectorAuthorizationRequestDomain{}, err
	}

	authorizationRequest := NewConnectorAuthorizationRequestDomain(
		storedRequest, u.authorizationPolicy.TrustedRedirectUris)
	if !authorizationRequest.IsOpen(u.now()) {
		return ConnectorAuthorizationRequestDomain{}, ErrConnectorAuthorizationRequestNotFound
	}

	return authorizationRequest, nil
}

// IssueConnectorTokens is the one door to a connector's tokens, whichever grant it offers.
func (u *ConnectorAuthorizationUseCase) IssueConnectorTokens(
	ctx context.Context, grantDto ConnectorTokenGrantDto,
) (ConnectorTokensDto, error) {
	switch grantDto.GrantType {
	case "":
		return ConnectorTokensDto{}, ErrConnectorTokenRequestInvalid
	case connectorAuthorizationCodeGrant:
		return u.ExchangeAuthorizationCode(ctx, grantDto.ToCodeExchangeDto())
	case connectorRefreshTokenGrant:
		return u.RenewConnectorSession(ctx, grantDto.ToRenewalDto())
	default:
		return ConnectorTokensDto{}, ErrConnectorGrantTypeUnsupported
	}
}

// ExchangeAuthorizationCode opens a new session chain for the code's user; a replayed code means it leaked, so the
// chain it produced is torn down.
func (u *ConnectorAuthorizationUseCase) ExchangeAuthorizationCode(
	ctx context.Context, exchangeDto ConnectorAuthorizationCodeExchangeDto,
) (ConnectorTokensDto, error) {
	exchange, err := NewConnectorAuthorizationCodeExchangeDomain(exchangeDto)
	if err != nil {
		return ConnectorTokensDto{}, err
	}

	if _, clientError := u.connectorClientRepository.FindByClientIdentifier(
		ctx, exchange.ClientIdentifier()); clientError != nil {
		return ConnectorTokensDto{}, clientError
	}

	codeDigest := u.opaqueIdentifierProxy.DigestOf(exchange.Code())
	authorizationCode, err := u.singleUseCodes.unredeemed(ctx, codeDigest)
	if err != nil {
		return ConnectorTokensDto{}, err
	}

	now := u.now()
	if authorizationCode.IsExpired(now) || !authorizationCode.CanBeExchangedBy(exchange) {
		return ConnectorTokensDto{}, ErrConnectorGrantInvalid
	}

	if _, userError := u.userReader.FindByID(
		ctx, authorizationCode.UserID()); userError != nil {
		if errors.Is(userError, user.ErrUserNotFound) {
			return ConnectorTokensDto{}, ErrConnectorGrantInvalid
		}

		return ConnectorTokensDto{}, userError
	}

	refreshToken, err := u.refreshTokenProxy.Mint()
	if err != nil {
		return ConnectorTokensDto{}, err
	}

	accessToken, err := u.accessTokenProxy.Issue(
		authorizationCode.ToAccessTokenClaims(now.Add(u.sessionLifetimes.AccessToken)))
	if err != nil {
		return ConnectorTokensDto{}, err
	}

	savedSession, err := u.singleUseCodes.redeem(
		ctx, codeDigest, authorizationCode.ID(),
		authorizationCode.ToSession(refreshToken.Digest, now,
			u.sessionLifetimes.RefreshToken),
	)
	if err != nil {
		return ConnectorTokensDto{}, err
	}

	return NewConnectorTokensDomain(user.SessionTokensVo{
		AccessToken:           accessToken,
		RefreshToken:          refreshToken,
		RefreshTokenExpiresAt: savedSession.ExpiresAt,
	}, now).ToDto(), nil
}

// RenewConnectorSession rotates a connector's renewal token under the same rules as the web, keeping the session's
// audience on the new access token.
func (u *ConnectorAuthorizationUseCase) RenewConnectorSession(
	ctx context.Context, renewalDto user.SessionRenewalDto,
) (ConnectorTokensDto, error) {
	if renewalDto.RefreshToken == "" || renewalDto.ConnectorClientIdentifier == "" {
		return ConnectorTokensDto{}, ErrConnectorTokenRequestInvalid
	}

	sessionTokens, now, err := u.sessionRotator.RotateSession(ctx, renewalDto)
	if err != nil {
		return ConnectorTokensDto{}, err
	}

	return NewConnectorTokensDomain(sessionTokens, now).ToDto(), nil
}

// IntrospectAccessToken says nothing about why a token is inactive.
func (u *ConnectorAuthorizationUseCase) IntrospectAccessToken(
	ctx context.Context, accessToken string,
) (AccessTokenIntrospectionDto, error) {
	if accessToken == "" {
		return AccessTokenIntrospectionDto{Active: false}, nil
	}

	claims, err := u.accessTokenProxy.ClaimsOf(accessToken)
	if err != nil {
		return AccessTokenIntrospectionDto{Active: false}, nil
	}

	_, err = u.userIdentityRecaller.RecallOrFetch(
		ctx,
		claims.UserID,
		func(fetchContext context.Context) (user.User, error) {
			return u.userReader.FindByID(fetchContext, claims.UserID)
		},
	)
	if errors.Is(err, user.ErrUserNotFound) {
		return AccessTokenIntrospectionDto{Active: false}, nil
	}
	if err != nil {
		return AccessTokenIntrospectionDto{}, err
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
