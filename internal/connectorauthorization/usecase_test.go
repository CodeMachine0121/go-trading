package connectorauthorization

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/user"
)

var connectorMoment = time.Date(2026, 9, 27, 8, 0, 0, 0, time.UTC)

const (
	connectorCodeVerifier  = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	connectorCodeChallenge = "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
	connectorResource      = "https://mcp.example.com/mcp"
)

var connectorAuthorizationPolicy = ConnectorAuthorizationPolicyVo{
	PublicBaseUrl:       "https://trading-api.example.com",
	FrontendBaseUrl:     "https://web.example.com",
	RequestLifetime:     10 * time.Minute,
	CodeLifetime:        5 * time.Minute,
	TrustedRedirectUris: []string{"https://claude.ai/api/mcp/auth_callback"},
}

var connectorSessionLifetimes = user.SessionLifetimesVo{
	AccessToken:  15 * time.Minute,
	RefreshToken: 30 * 24 * time.Hour,
}

var connectorActivationPolicy = user.AccountActivationPolicyVo{
	RequestMailbox: "gatekeeper@example.com",
	SubjectPrefix:  "console access request",
}

var connectorLockoutPolicy = user.SignInLockoutPolicyVo{
	FailureThreshold: 3,
	LockoutDuration:  7 * 24 * time.Hour,
}

// The digest deliberately differs from the value, since the tests check which of the two travels where.
func aMintedConnectorRefreshToken() user.RefreshTokenVo {
	return user.RefreshTokenVo{Value: "a-refresh-token", Digest: "a-refresh-token-digest"}
}

func aConnectorUser(id uint, email string) user.User {
	return user.User{
		ID:            id,
		Email:         email,
		PasswordProof: "a-password-proof",
		CreatedAt:     connectorMoment,
		UpdatedAt:     connectorMoment,
	}
}

type connectorAuthorizationUseCaseUnderTest struct {
	connectorAuthorizationUseCase           *ConnectorAuthorizationUseCase
	userUseCase                             *user.UserUseCase
	connectorClientRepository               *MockConnectorClientRepository
	connectorAuthorizationRequestRepository *MockConnectorAuthorizationRequestRepository
	connectorAuthorizationCodeRepository    *MockConnectorAuthorizationCodeRepository
	sessionRepository                       *user.MockSessionRepository
	userRepository                          *user.MockUserRepository
	accessTokenProxy                        *user.MockAccessTokenProxy
	refreshTokenProxy                       *user.MockRefreshTokenProxy
	opaqueIdentifierProxy                   *MockOpaqueIdentifierProxy
}

// newConnectorAuthorizationUseCaseUnderTest uses the real domain services, mocking only stores, token proxies and the clock.
func newConnectorAuthorizationUseCaseUnderTest(t *testing.T) connectorAuthorizationUseCaseUnderTest {
	connectorClientRepository := NewMockConnectorClientRepository(t)
	connectorAuthorizationRequestRepository := NewMockConnectorAuthorizationRequestRepository(t)
	connectorAuthorizationCodeRepository := NewMockConnectorAuthorizationCodeRepository(t)
	sessionRepository := user.NewMockSessionRepository(t)
	userRepository := user.NewMockUserRepository(t)
	accessTokenProxy := user.NewMockAccessTokenProxy(t)
	refreshTokenProxy := user.NewMockRefreshTokenProxy(t)
	opaqueIdentifierProxy := NewMockOpaqueIdentifierProxy(t)
	opaqueIdentifierProxy.EXPECT().DigestOf(mock.Anything).RunAndReturn(func(value string) string {
		return value + "-digest"
	}).Maybe()
	now := func() time.Time { return connectorMoment }
	refreshTokenProxy.EXPECT().DigestOf(mock.Anything).RunAndReturn(func(value string) string {
		return value + "-digest"
	}).Maybe()

	userUseCase := user.NewUserUseCase(
		userRepository, sessionRepository, user.NewMockPasswordProofProxy(t),
		accessTokenProxy, refreshTokenProxy, now, connectorSessionLifetimes, connectorActivationPolicy, connectorLockoutPolicy, nil)

	return connectorAuthorizationUseCaseUnderTest{
		connectorAuthorizationUseCase: NewConnectorAuthorizationUseCase(
			connectorClientRepository, connectorAuthorizationRequestRepository,
			connectorAuthorizationCodeRepository, sessionRepository, userRepository,
			accessTokenProxy, refreshTokenProxy, opaqueIdentifierProxy, now, connectorSessionLifetimes,
			connectorAuthorizationPolicy, user.NewUserIdentityMemory(now, 0, 0), userUseCase),
		userUseCase:                             userUseCase,
		connectorClientRepository:               connectorClientRepository,
		connectorAuthorizationRequestRepository: connectorAuthorizationRequestRepository,
		connectorAuthorizationCodeRepository:    connectorAuthorizationCodeRepository,
		sessionRepository:                       sessionRepository,
		userRepository:                          userRepository,
		accessTokenProxy:                        accessTokenProxy,
		refreshTokenProxy:                       refreshTokenProxy,
		opaqueIdentifierProxy:                   opaqueIdentifierProxy,
	}
}

func aConnectorClient(clientIdentifier string) ConnectorClient {
	return ConnectorClient{
		ID: 3, ClientIdentifier: clientIdentifier, ClientName: "Claude Code",
		RedirectUris: []string{"http://localhost:33418/callback"},
	}
}

func (fixture connectorAuthorizationUseCaseUnderTest) expectConnectorClients(clientIdentifiers ...string) {
	for _, clientIdentifier := range clientIdentifiers {
		fixture.connectorClientRepository.EXPECT().
			FindOneByClientIdentifier(mock.Anything, clientIdentifier).
			Return(aConnectorClient(clientIdentifier), nil).Maybe()
	}
	fixture.connectorClientRepository.EXPECT().
		FindOneByClientIdentifier(mock.Anything, mock.Anything).
		Return(ConnectorClient{}, ErrConnectorClientNotFound).Maybe()
}

func TestConnectorAuthorizationUseCaseDescribesItselfAtThePublicAddress(t *testing.T) {
	fixture := newConnectorAuthorizationUseCaseUnderTest(t)

	metadata := fixture.connectorAuthorizationUseCase.DescribeAuthorizationServer()

	assert.Equal(t, ConnectorAuthorizationServerMetadataDto{
		Issuer:                            "https://trading-api.example.com",
		AuthorizationEndpoint:             "https://trading-api.example.com/oauth/authorize",
		TokenEndpoint:                     "https://trading-api.example.com/oauth/token",
		RegistrationEndpoint:              "https://trading-api.example.com/oauth/register",
		IntrospectionEndpoint:             "https://trading-api.example.com/oauth/introspection",
		ResponseTypesSupported:            []string{"code"},
		GrantTypesSupported:               []string{"authorization_code", "refresh_token"},
		CodeChallengeMethodsSupported:     []string{"S256"},
		TokenEndpointAuthMethodsSupported: []string{"none"},
	}, metadata)
}

func TestConnectorAuthorizationUseCaseRegisterConnectorClient(t *testing.T) {
	t.Run("a loopback connector gets a fresh identifier and the fixed capabilities", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		fixture.opaqueIdentifierProxy.EXPECT().Mint().Return(user.OpaqueIdentifierVo{Value: "client-A", Digest: "unused"}, nil).Once()
		fixture.connectorClientRepository.EXPECT().Save(mock.Anything, mock.Anything).
			RunAndReturn(func(_ context.Context, connectorClient ConnectorClient) (ConnectorClient, error) {
				connectorClient.ID = 3
				return connectorClient, nil
			}).Once()

		connectorClientDto, err := fixture.connectorAuthorizationUseCase.RegisterConnectorClient(
			t.Context(), ConnectorClientRegistrationDto{
				RedirectUris: []string{"http://localhost:33418/callback"}, ClientName: "Claude Code",
			})

		require.NoError(t, err)
		assert.Equal(t, ConnectorClientDto{
			ClientIdentifier:         "client-A",
			ClientName:               "Claude Code",
			RedirectUris:             []string{"http://localhost:33418/callback"},
			GrantTypes:               []string{"authorization_code", "refresh_token"},
			ResponseTypes:            []string{"code"},
			TokenEndpointAuthMethod:  "none",
			ClientIdentifierIssuedAt: connectorMoment.Unix(),
		}, connectorClientDto)
	})

	t.Run("a hosted connector may register a trusted https callback", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		fixture.opaqueIdentifierProxy.EXPECT().Mint().Return(user.OpaqueIdentifierVo{Value: "client-B"}, nil).Once()
		fixture.connectorClientRepository.EXPECT().Save(mock.Anything, mock.Anything).
			RunAndReturn(func(_ context.Context, connectorClient ConnectorClient) (ConnectorClient, error) {
				return connectorClient, nil
			}).Once()

		connectorClientDto, err := fixture.connectorAuthorizationUseCase.RegisterConnectorClient(
			t.Context(), ConnectorClientRegistrationDto{
				RedirectUris: []string{"https://claude.ai/api/mcp/auth_callback"}, ClientName: "Claude",
			})

		require.NoError(t, err)
		assert.Equal(t, []string{"https://claude.ai/api/mcp/auth_callback"}, connectorClientDto.RedirectUris)
	})

	t.Run("an address elsewhere is refused before anything is minted or stored", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)

		_, err := fixture.connectorAuthorizationUseCase.RegisterConnectorClient(
			t.Context(), ConnectorClientRegistrationDto{RedirectUris: []string{"https://evil.example.com/cb"}})

		require.ErrorIs(t, err, ErrConnectorRedirectUriInvalid)
	})

	t.Run("a request without a resource or with a malformed one goes back to the connector and records nothing", func(t *testing.T) {
		for _, testCase := range []struct {
			resource            string
			expectedError       string
			expectedDescription string
		}{
			{resource: "", expectedError: "invalid_request", expectedDescription: "缺少對象服務（resource）"},
			{resource: "trading-mcp", expectedError: "invalid_target", expectedDescription: ErrConnectorResourceInvalid.Error()},
			{resource: "http://trading-mcp.example.com/mcp", expectedError: "invalid_target", expectedDescription: ErrConnectorResourceInvalid.Error()},
			{resource: "https://trading-mcp.example.com/mcp#part", expectedError: "invalid_target", expectedDescription: ErrConnectorResourceInvalid.Error()},
		} {
			t.Run(testCase.resource, func(t *testing.T) {
				fixture := newConnectorAuthorizationUseCaseUnderTest(t)
				fixture.expectConnectorClients("client-A")
				startDto := aStartDto()
				startDto.Resource = testCase.resource

				redirect, err := fixture.connectorAuthorizationUseCase.StartConnectorAuthorization(t.Context(), startDto)

				require.NoError(t, err)
				sentBack, parseError := url.Parse(redirect.RedirectTo)
				require.NoError(t, parseError)
				assert.Equal(t, "localhost:51000", sentBack.Host)
				assert.Equal(t, "/callback", sentBack.Path)
				assert.Equal(t, testCase.expectedError, sentBack.Query().Get("error"))
				assert.Equal(t, testCase.expectedDescription, sentBack.Query().Get("error_description"))
				assert.Equal(t, "abc", sentBack.Query().Get("state"))
			})
		}
	})

	t.Run("a loopback resource over plain http is recorded", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		fixture.expectConnectorClients("client-A")
		fixture.opaqueIdentifierProxy.EXPECT().Mint().Return(user.OpaqueIdentifierVo{Value: "request-1"}, nil).Once()
		fixture.connectorAuthorizationRequestRepository.EXPECT().Save(mock.Anything, mock.Anything).
			RunAndReturn(func(_ context.Context, authorizationRequest ConnectorAuthorizationRequest) (ConnectorAuthorizationRequest, error) {
				assert.Equal(t, "http://localhost:8787/mcp", authorizationRequest.Resource)
				return authorizationRequest, nil
			}).Once()
		startDto := aStartDto()
		startDto.Resource = "http://localhost:8787/mcp"

		redirect, err := fixture.connectorAuthorizationUseCase.StartConnectorAuthorization(t.Context(), startDto)

		require.NoError(t, err)
		assert.Equal(t, "https://web.example.com/connector-authorization?request=request-1", redirect.RedirectTo)
	})

	t.Run("an unknown connector without a resource is refused without any redirect", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		fixture.expectConnectorClients("client-A")
		startDto := aStartDto()
		startDto.ClientIdentifier = "nobody"
		startDto.Resource = ""

		redirect, err := fixture.connectorAuthorizationUseCase.StartConnectorAuthorization(t.Context(), startDto)

		require.ErrorIs(t, err, ErrConnectorClientNotFound)
		assert.Empty(t, redirect.RedirectTo)
	})

	t.Run("failures to mint or store are passed on", func(t *testing.T) {
		mintFailure := errors.New("no randomness")
		storageFailure := errors.New("connection closed")
		for _, testCase := range []struct {
			name          string
			arrange       func(fixture connectorAuthorizationUseCaseUnderTest)
			expectedError error
		}{
			{name: "mint", expectedError: mintFailure, arrange: func(fixture connectorAuthorizationUseCaseUnderTest) {
				fixture.opaqueIdentifierProxy.EXPECT().Mint().Return(user.OpaqueIdentifierVo{}, mintFailure).Once()
			}},
			{name: "store", expectedError: storageFailure, arrange: func(fixture connectorAuthorizationUseCaseUnderTest) {
				fixture.opaqueIdentifierProxy.EXPECT().Mint().Return(user.OpaqueIdentifierVo{Value: "client-A"}, nil).Once()
				fixture.connectorClientRepository.EXPECT().Save(mock.Anything, mock.Anything).
					Return(ConnectorClient{}, storageFailure).Once()
			}},
		} {
			t.Run(testCase.name, func(t *testing.T) {
				fixture := newConnectorAuthorizationUseCaseUnderTest(t)
				testCase.arrange(fixture)

				_, err := fixture.connectorAuthorizationUseCase.RegisterConnectorClient(
					t.Context(), ConnectorClientRegistrationDto{RedirectUris: []string{"http://localhost/cb"}})

				require.ErrorIs(t, err, testCase.expectedError)
			})
		}
	})
}

func aStartDto() ConnectorAuthorizationStartDto {
	return ConnectorAuthorizationStartDto{
		ResponseType: "code", ClientIdentifier: "client-A", RedirectUri: "http://localhost:51000/callback",
		CodeChallenge: connectorCodeChallenge, CodeChallengeMethod: "S256", State: "abc", Resource: connectorResource,
	}
}

func TestConnectorAuthorizationUseCaseStartConnectorAuthorization(t *testing.T) {
	t.Run("a complete request is recorded as sent and the browser goes to the web page", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		fixture.expectConnectorClients("client-A")
		fixture.opaqueIdentifierProxy.EXPECT().Mint().Return(user.OpaqueIdentifierVo{Value: "request-1"}, nil).Once()
		fixture.connectorAuthorizationRequestRepository.EXPECT().
			Save(mock.Anything, ConnectorAuthorizationRequest{
				RequestIdentifier:         "request-1",
				ConnectorClientIdentifier: "client-A",
				RedirectUri:               "http://localhost:51000/callback",
				CodeChallenge:             connectorCodeChallenge,
				State:                     "abc",
				Resource:                  connectorResource,
				ExpiresAt:                 connectorMoment.Add(10 * time.Minute),
				CreatedAt:                 connectorMoment,
			}).
			RunAndReturn(func(_ context.Context, authorizationRequest ConnectorAuthorizationRequest) (ConnectorAuthorizationRequest, error) {
				return authorizationRequest, nil
			}).Once()

		redirect, err := fixture.connectorAuthorizationUseCase.StartConnectorAuthorization(t.Context(), aStartDto())

		require.NoError(t, err)
		assert.Equal(t, "https://web.example.com/connector-authorization?request=request-1", redirect.RedirectTo)
	})

	t.Run("an untrusted connector or address is refused without any redirect", func(t *testing.T) {
		for _, testCase := range []struct {
			name          string
			change        func(startDto *ConnectorAuthorizationStartDto)
			expectedError error
		}{
			{name: "unknown connector", change: func(startDto *ConnectorAuthorizationStartDto) { startDto.ClientIdentifier = "nobody" }, expectedError: ErrConnectorClientNotFound},
			{name: "another path", change: func(startDto *ConnectorAuthorizationStartDto) {
				startDto.RedirectUri = "http://localhost:33418/other"
			}, expectedError: ErrConnectorRedirectUriNotRegistered},
			{name: "no address", change: func(startDto *ConnectorAuthorizationStartDto) { startDto.RedirectUri = "" }, expectedError: ErrConnectorRedirectUriNotRegistered},
		} {
			t.Run(testCase.name, func(t *testing.T) {
				fixture := newConnectorAuthorizationUseCaseUnderTest(t)
				fixture.expectConnectorClients("client-A")
				startDto := aStartDto()
				testCase.change(&startDto)

				redirect, err := fixture.connectorAuthorizationUseCase.StartConnectorAuthorization(t.Context(), startDto)

				require.ErrorIs(t, err, testCase.expectedError)
				assert.Empty(t, redirect.RedirectTo)
			})
		}
	})

	t.Run("an incomplete request goes back to the connector and records nothing", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		fixture.expectConnectorClients("client-A")
		startDto := aStartDto()
		startDto.CodeChallenge = ""

		redirect, err := fixture.connectorAuthorizationUseCase.StartConnectorAuthorization(t.Context(), startDto)

		require.NoError(t, err)
		sentBack, parseError := url.Parse(redirect.RedirectTo)
		require.NoError(t, parseError)
		assert.Equal(t, "localhost:51000", sentBack.Host)
		assert.Equal(t, "/callback", sentBack.Path)
		assert.Equal(t, "invalid_request", sentBack.Query().Get("error"))
		assert.Equal(t, "abc", sentBack.Query().Get("state"))
	})

	t.Run("failures to mint or store are passed on", func(t *testing.T) {
		mintFailure := errors.New("no randomness")
		storageFailure := errors.New("connection closed")
		for _, testCase := range []struct {
			name          string
			arrange       func(fixture connectorAuthorizationUseCaseUnderTest)
			expectedError error
		}{
			{name: "mint", expectedError: mintFailure, arrange: func(fixture connectorAuthorizationUseCaseUnderTest) {
				fixture.opaqueIdentifierProxy.EXPECT().Mint().Return(user.OpaqueIdentifierVo{}, mintFailure).Once()
			}},
			{name: "store", expectedError: storageFailure, arrange: func(fixture connectorAuthorizationUseCaseUnderTest) {
				fixture.opaqueIdentifierProxy.EXPECT().Mint().Return(user.OpaqueIdentifierVo{Value: "request-1"}, nil).Once()
				fixture.connectorAuthorizationRequestRepository.EXPECT().Save(mock.Anything, mock.Anything).
					Return(ConnectorAuthorizationRequest{}, storageFailure).Once()
			}},
		} {
			t.Run(testCase.name, func(t *testing.T) {
				fixture := newConnectorAuthorizationUseCaseUnderTest(t)
				fixture.expectConnectorClients("client-A")
				testCase.arrange(fixture)

				_, err := fixture.connectorAuthorizationUseCase.StartConnectorAuthorization(t.Context(), aStartDto())

				require.ErrorIs(t, err, testCase.expectedError)
			})
		}
	})
}

func aPendingAuthorizationRequest(createdAt time.Time, decidedAt *time.Time) ConnectorAuthorizationRequest {
	return ConnectorAuthorizationRequest{
		ID: 21, RequestIdentifier: "request-1", ConnectorClientIdentifier: "client-A",
		RedirectUri: "http://localhost:51000/callback", CodeChallenge: connectorCodeChallenge,
		State: "abc", Resource: connectorResource,
		ExpiresAt: createdAt.Add(10 * time.Minute), DecidedAt: decidedAt, CreatedAt: createdAt,
	}
}

func (fixture connectorAuthorizationUseCaseUnderTest) expectAuthorizationRequest(
	authorizationRequest ConnectorAuthorizationRequest,
) {
	fixture.connectorAuthorizationRequestRepository.EXPECT().
		FindOneByRequestIdentifier(mock.Anything, "request-1").Return(authorizationRequest, nil).Once()
}

func TestConnectorAuthorizationUseCaseGetConnectorAuthorizationRequest(t *testing.T) {
	decidedAt := connectorMoment.Add(-time.Minute)

	t.Run("a nine-minute-old request shows its connector and expiry", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		fixture.expectConnectorClients("client-A")
		fixture.expectAuthorizationRequest(aPendingAuthorizationRequest(connectorMoment.Add(-9*time.Minute), nil))

		authorizationRequestDto, err := fixture.connectorAuthorizationUseCase.GetConnectorAuthorizationRequest(
			t.Context(), "request-1")

		require.NoError(t, err)
		assert.Equal(t, ConnectorAuthorizationRequestDto{
			ClientName: "Claude Code", ExpiresAt: connectorMoment.Add(time.Minute),
		}, authorizationRequestDto)
	})

	for _, testCase := range []struct {
		name                 string
		authorizationRequest ConnectorAuthorizationRequest
	}{
		{name: "exactly ten minutes old", authorizationRequest: aPendingAuthorizationRequest(connectorMoment.Add(-10*time.Minute), nil)},
		{name: "already decided", authorizationRequest: aPendingAuthorizationRequest(connectorMoment.Add(-time.Minute), &decidedAt)},
	} {
		t.Run(testCase.name+" is not found", func(t *testing.T) {
			fixture := newConnectorAuthorizationUseCaseUnderTest(t)
			fixture.expectAuthorizationRequest(testCase.authorizationRequest)

			_, err := fixture.connectorAuthorizationUseCase.GetConnectorAuthorizationRequest(t.Context(), "request-1")

			require.ErrorIs(t, err, ErrConnectorAuthorizationRequestNotFound)
		})
	}

	t.Run("an unknown request is not found", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		fixture.connectorAuthorizationRequestRepository.EXPECT().
			FindOneByRequestIdentifier(mock.Anything, "request-1").
			Return(ConnectorAuthorizationRequest{}, ErrConnectorAuthorizationRequestNotFound).Once()

		_, err := fixture.connectorAuthorizationUseCase.GetConnectorAuthorizationRequest(t.Context(), "request-1")

		require.ErrorIs(t, err, ErrConnectorAuthorizationRequestNotFound)
	})

	t.Run("a request whose connector is gone is not found", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		fixture.expectConnectorClients()
		fixture.expectAuthorizationRequest(aPendingAuthorizationRequest(connectorMoment, nil))

		_, err := fixture.connectorAuthorizationUseCase.GetConnectorAuthorizationRequest(t.Context(), "request-1")

		require.ErrorIs(t, err, ErrConnectorAuthorizationRequestNotFound)
	})

	t.Run("a storage failure looking up the connector is passed on", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		storageFailure := errors.New("connection closed")
		fixture.expectAuthorizationRequest(aPendingAuthorizationRequest(connectorMoment, nil))
		fixture.connectorClientRepository.EXPECT().FindOneByClientIdentifier(mock.Anything, "client-A").
			Return(ConnectorClient{}, storageFailure).Once()

		_, err := fixture.connectorAuthorizationUseCase.GetConnectorAuthorizationRequest(t.Context(), "request-1")

		require.ErrorIs(t, err, storageFailure)
	})
}

func TestConnectorAuthorizationUseCaseApproveConnectorAuthorization(t *testing.T) {
	t.Run("approval issues a code bound to the user and sends it back with the state", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		fixture.expectAuthorizationRequest(aPendingAuthorizationRequest(connectorMoment.Add(-time.Minute), nil))
		fixture.opaqueIdentifierProxy.EXPECT().Mint().Return(user.OpaqueIdentifierVo{Value: "the-code", Digest: "the-code-digest"}, nil).Once()
		fixture.connectorAuthorizationRequestRepository.EXPECT().
			Approve(mock.Anything, uint(21), connectorMoment, ConnectorAuthorizationCode{
				CodeDigest:                "the-code-digest",
				UserID:                    7,
				ConnectorClientIdentifier: "client-A",
				RedirectUri:               "http://localhost:51000/callback",
				CodeChallenge:             connectorCodeChallenge,
				Resource:                  connectorResource,
				ExpiresAt:                 connectorMoment.Add(5 * time.Minute),
				CreatedAt:                 connectorMoment,
			}).Return(nil).Once()

		redirect, err := fixture.connectorAuthorizationUseCase.ApproveConnectorAuthorization(t.Context(), "request-1", 7)

		require.NoError(t, err)
		assert.Equal(t, "http://localhost:51000/callback?code=the-code&state=abc", redirect.RedirectTo)
	})

	t.Run("losing a concurrent decision is not found", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		fixture.expectAuthorizationRequest(aPendingAuthorizationRequest(connectorMoment, nil))
		fixture.opaqueIdentifierProxy.EXPECT().Mint().Return(user.OpaqueIdentifierVo{Value: "the-code"}, nil).Once()
		fixture.connectorAuthorizationRequestRepository.EXPECT().Approve(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(ErrConnectorAuthorizationRequestNotFound).Once()

		_, err := fixture.connectorAuthorizationUseCase.ApproveConnectorAuthorization(t.Context(), "request-1", 7)

		require.ErrorIs(t, err, ErrConnectorAuthorizationRequestNotFound)
	})

	t.Run("an expired request cannot be approved", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		fixture.expectAuthorizationRequest(aPendingAuthorizationRequest(connectorMoment.Add(-10*time.Minute), nil))

		_, err := fixture.connectorAuthorizationUseCase.ApproveConnectorAuthorization(t.Context(), "request-1", 7)

		require.ErrorIs(t, err, ErrConnectorAuthorizationRequestNotFound)
	})

	t.Run("a request recorded without a resource cannot be approved and mints no code", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		requestWithoutResource := aPendingAuthorizationRequest(connectorMoment.Add(-time.Minute), nil)
		requestWithoutResource.Resource = ""
		fixture.expectAuthorizationRequest(requestWithoutResource)

		_, err := fixture.connectorAuthorizationUseCase.ApproveConnectorAuthorization(t.Context(), "request-1", 7)

		require.ErrorIs(t, err, ErrConnectorAuthorizationRequestNotFound)
	})

	t.Run("a mint failure stores nothing", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		mintFailure := errors.New("no randomness")
		fixture.expectAuthorizationRequest(aPendingAuthorizationRequest(connectorMoment, nil))
		fixture.opaqueIdentifierProxy.EXPECT().Mint().Return(user.OpaqueIdentifierVo{}, mintFailure).Once()

		_, err := fixture.connectorAuthorizationUseCase.ApproveConnectorAuthorization(t.Context(), "request-1", 7)

		require.ErrorIs(t, err, mintFailure)
	})

	t.Run("a stored address that is no longer trusted is never redirected to", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		authorizationRequest := aPendingAuthorizationRequest(connectorMoment, nil)
		authorizationRequest.RedirectUri = "https://evil.example.com/cb"
		fixture.expectAuthorizationRequest(authorizationRequest)
		fixture.opaqueIdentifierProxy.EXPECT().Mint().Return(user.OpaqueIdentifierVo{Value: "the-code"}, nil).Once()

		_, err := fixture.connectorAuthorizationUseCase.ApproveConnectorAuthorization(t.Context(), "request-1", 7)

		require.ErrorIs(t, err, ErrConnectorRedirectUriInvalid)
	})
}

func TestConnectorAuthorizationUseCaseDenyConnectorAuthorization(t *testing.T) {
	t.Run("denial sends the browser back with access_denied and the state", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		fixture.expectAuthorizationRequest(aPendingAuthorizationRequest(connectorMoment, nil))
		fixture.connectorAuthorizationRequestRepository.EXPECT().Deny(mock.Anything, uint(21), connectorMoment).Return(nil).Once()

		redirect, err := fixture.connectorAuthorizationUseCase.DenyConnectorAuthorization(t.Context(), "request-1")

		require.NoError(t, err)
		assert.Equal(t, "http://localhost:51000/callback?error=access_denied&state=abc", redirect.RedirectTo)
	})

	t.Run("a decided request cannot be denied", func(t *testing.T) {
		decidedAt := connectorMoment.Add(-time.Minute)
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		fixture.expectAuthorizationRequest(aPendingAuthorizationRequest(connectorMoment, &decidedAt))

		_, err := fixture.connectorAuthorizationUseCase.DenyConnectorAuthorization(t.Context(), "request-1")

		require.ErrorIs(t, err, ErrConnectorAuthorizationRequestNotFound)
	})

	t.Run("losing a concurrent decision is not found", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		fixture.expectAuthorizationRequest(aPendingAuthorizationRequest(connectorMoment, nil))
		fixture.connectorAuthorizationRequestRepository.EXPECT().Deny(mock.Anything, uint(21), connectorMoment).
			Return(ErrConnectorAuthorizationRequestNotFound).Once()

		_, err := fixture.connectorAuthorizationUseCase.DenyConnectorAuthorization(t.Context(), "request-1")

		require.ErrorIs(t, err, ErrConnectorAuthorizationRequestNotFound)
	})

	t.Run("an untrusted stored address is never redirected to", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		authorizationRequest := aPendingAuthorizationRequest(connectorMoment, nil)
		authorizationRequest.RedirectUri = "https://evil.example.com/cb"
		fixture.expectAuthorizationRequest(authorizationRequest)

		_, err := fixture.connectorAuthorizationUseCase.DenyConnectorAuthorization(t.Context(), "request-1")

		require.ErrorIs(t, err, ErrConnectorRedirectUriInvalid)
	})
}

func anAuthorizationCode(issuedAt time.Time) ConnectorAuthorizationCode {
	return ConnectorAuthorizationCode{
		ID: 31, CodeDigest: "the-code-digest", UserID: 7, ConnectorClientIdentifier: "client-A",
		RedirectUri: "http://localhost:51000/callback", CodeChallenge: connectorCodeChallenge,
		Resource: connectorResource, ExpiresAt: issuedAt.Add(5 * time.Minute), CreatedAt: issuedAt,
	}
}

func anAuthorizationCodeWithoutResource() ConnectorAuthorizationCode {
	authorizationCode := anAuthorizationCode(connectorMoment)
	authorizationCode.Resource = ""

	return authorizationCode
}

func anExchangeDto() ConnectorAuthorizationCodeExchangeDto {
	return ConnectorAuthorizationCodeExchangeDto{
		Code: "the-code", RedirectUri: "http://localhost:51000/callback",
		ClientIdentifier: "client-A", CodeVerifier: connectorCodeVerifier,
	}
}

func (fixture connectorAuthorizationUseCaseUnderTest) expectAuthorizationCode(
	authorizationCode ConnectorAuthorizationCode,
) {
	fixture.connectorAuthorizationCodeRepository.EXPECT().
		FindOneByDigest(mock.Anything, "the-code-digest").Return(authorizationCode, nil).Once()
}

func TestConnectorAuthorizationUseCaseExchangeAuthorizationCode(t *testing.T) {
	t.Run("a valid code opens a new chain for the connector with the audience on the token", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		fixture.expectConnectorClients("client-A")
		fixture.expectAuthorizationCode(anAuthorizationCode(connectorMoment.Add(-4 * time.Minute)))
		fixture.userRepository.EXPECT().FindOne(mock.Anything, uint(7)).Return(aConnectorUser(7, "james@example.com"), nil).Once()
		fixture.refreshTokenProxy.EXPECT().Mint().Return(aMintedConnectorRefreshToken(), nil).Once()
		fixture.accessTokenProxy.EXPECT().
			Issue(user.AccessTokenClaimsVo{
				UserID: 7, Audience: connectorResource, ConnectorClientIdentifier: "client-A",
				ExpiresAt: accessTokenExpiryAfterConnectorMoment(),
			}).
			Return(user.AccessTokenVo{AccessToken: "a-signed-token", ExpiresAt: accessTokenExpiryAfterConnectorMoment()}, nil).Once()
		fixture.connectorAuthorizationCodeRepository.EXPECT().
			Redeem(mock.Anything, uint(31), user.Session{
				UserID:                    7,
				ChainID:                   "a-refresh-token-digest",
				RefreshTokenDigest:        "a-refresh-token-digest",
				ExpiresAt:                 connectorMoment.Add(30 * 24 * time.Hour),
				ConnectorClientIdentifier: "client-A",
				Audience:                  connectorResource,
			}).
			RunAndReturn(func(_ context.Context, _ uint, session user.Session) (user.Session, error) {
				return session, nil
			}).Once()

		tokens, err := fixture.connectorAuthorizationUseCase.ExchangeAuthorizationCode(t.Context(), anExchangeDto())

		require.NoError(t, err)
		assert.Equal(t, ConnectorTokensDto{
			AccessToken: "a-signed-token", TokenType: "Bearer", ExpiresInSeconds: 900, RefreshToken: "a-refresh-token",
		}, tokens)
	})

	for _, testCase := range []struct {
		name   string
		code   ConnectorAuthorizationCode
		change func(exchangeDto *ConnectorAuthorizationCodeExchangeDto)
	}{
		{name: "a code exactly five minutes old", code: anAuthorizationCode(connectorMoment.Add(-5 * time.Minute)), change: func(*ConnectorAuthorizationCodeExchangeDto) {}},
		{name: "a wrong verifier", code: anAuthorizationCode(connectorMoment), change: func(exchangeDto *ConnectorAuthorizationCodeExchangeDto) {
			exchangeDto.CodeVerifier = strings.Repeat("w", 43)
		}},
		{name: "a different port", code: anAuthorizationCode(connectorMoment), change: func(exchangeDto *ConnectorAuthorizationCodeExchangeDto) {
			exchangeDto.RedirectUri = "http://localhost:33418/callback"
		}},
		{name: "another connector", code: anAuthorizationCode(connectorMoment), change: func(exchangeDto *ConnectorAuthorizationCodeExchangeDto) {
			exchangeDto.ClientIdentifier = "client-B"
		}},
		{name: "a code bound to no resource", code: anAuthorizationCodeWithoutResource(), change: func(*ConnectorAuthorizationCodeExchangeDto) {}},
	} {
		t.Run(testCase.name+" is an invalid grant and opens nothing", func(t *testing.T) {
			fixture := newConnectorAuthorizationUseCaseUnderTest(t)
			fixture.expectConnectorClients("client-A", "client-B")
			fixture.expectAuthorizationCode(testCase.code)
			exchangeDto := anExchangeDto()
			testCase.change(&exchangeDto)

			_, err := fixture.connectorAuthorizationUseCase.ExchangeAuthorizationCode(t.Context(), exchangeDto)

			require.ErrorIs(t, err, ErrConnectorGrantInvalid)
		})
	}

	t.Run("a replayed code tears down the chain it produced", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		fixture.expectConnectorClients("client-A")
		redeemedCode := anAuthorizationCode(connectorMoment.Add(-2 * time.Minute))
		redeemedCode.SessionChainID = "chain-1"
		fixture.expectAuthorizationCode(redeemedCode)
		fixture.sessionRepository.EXPECT().RevokeChain(mock.Anything, "chain-1").Return(nil).Once()

		_, err := fixture.connectorAuthorizationUseCase.ExchangeAuthorizationCode(t.Context(), anExchangeDto())

		require.ErrorIs(t, err, ErrConnectorGrantInvalid)
	})

	t.Run("failing to tear down a replayed code's chain fails the request", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		fixture.expectConnectorClients("client-A")
		storageFailure := errors.New("connection closed")
		redeemedCode := anAuthorizationCode(connectorMoment)
		redeemedCode.SessionChainID = "chain-1"
		fixture.expectAuthorizationCode(redeemedCode)
		fixture.sessionRepository.EXPECT().RevokeChain(mock.Anything, "chain-1").Return(storageFailure).Once()

		_, err := fixture.connectorAuthorizationUseCase.ExchangeAuthorizationCode(t.Context(), anExchangeDto())

		require.ErrorIs(t, err, storageFailure)
	})

	t.Run("losing a concurrent exchange tears down the winner's chain", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		fixture.expectConnectorClients("client-A")
		fixture.expectAuthorizationCode(anAuthorizationCode(connectorMoment))
		fixture.userRepository.EXPECT().FindOne(mock.Anything, uint(7)).Return(aConnectorUser(7, "james@example.com"), nil).Once()
		fixture.refreshTokenProxy.EXPECT().Mint().Return(aMintedConnectorRefreshToken(), nil).Once()
		fixture.accessTokenProxy.EXPECT().Issue(mock.Anything).Return(user.AccessTokenVo{AccessToken: "a-signed-token"}, nil).Once()
		fixture.connectorAuthorizationCodeRepository.EXPECT().Redeem(mock.Anything, mock.Anything, mock.Anything).
			Return(user.Session{}, ErrConnectorAuthorizationCodeAlreadyRedeemed).Once()
		wonCode := anAuthorizationCode(connectorMoment)
		wonCode.SessionChainID = "winner-chain"
		fixture.expectAuthorizationCode(wonCode)
		fixture.sessionRepository.EXPECT().RevokeChain(mock.Anything, "winner-chain").Return(nil).Once()

		_, err := fixture.connectorAuthorizationUseCase.ExchangeAuthorizationCode(t.Context(), anExchangeDto())

		require.ErrorIs(t, err, ErrConnectorGrantInvalid)
	})

	t.Run("an unknown code is an invalid grant", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		fixture.expectConnectorClients("client-A")
		fixture.connectorAuthorizationCodeRepository.EXPECT().FindOneByDigest(mock.Anything, "the-code-digest").
			Return(ConnectorAuthorizationCode{}, ErrConnectorAuthorizationCodeNotFound).Once()

		_, err := fixture.connectorAuthorizationUseCase.ExchangeAuthorizationCode(t.Context(), anExchangeDto())

		require.ErrorIs(t, err, ErrConnectorGrantInvalid)
	})

	t.Run("a code whose user is gone is an invalid grant", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		fixture.expectConnectorClients("client-A")
		fixture.expectAuthorizationCode(anAuthorizationCode(connectorMoment))
		fixture.userRepository.EXPECT().FindOne(mock.Anything, uint(7)).Return(user.User{}, user.ErrUserNotFound).Once()

		_, err := fixture.connectorAuthorizationUseCase.ExchangeAuthorizationCode(t.Context(), anExchangeDto())

		require.ErrorIs(t, err, ErrConnectorGrantInvalid)
	})

	t.Run("an unknown connector is an invalid client", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		fixture.expectConnectorClients()

		_, err := fixture.connectorAuthorizationUseCase.ExchangeAuthorizationCode(t.Context(), anExchangeDto())

		require.ErrorIs(t, err, ErrConnectorClientNotFound)
	})

	t.Run("a request missing a field is invalid", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		exchangeDto := anExchangeDto()
		exchangeDto.CodeVerifier = ""

		_, err := fixture.connectorAuthorizationUseCase.ExchangeAuthorizationCode(t.Context(), exchangeDto)

		require.ErrorIs(t, err, ErrConnectorTokenRequestInvalid)
	})

	storageFailure := errors.New("connection closed")
	for _, testCase := range []struct {
		name    string
		arrange func(fixture connectorAuthorizationUseCaseUnderTest)
	}{
		{name: "reading the code", arrange: func(fixture connectorAuthorizationUseCaseUnderTest) {
			fixture.connectorAuthorizationCodeRepository.EXPECT().FindOneByDigest(mock.Anything, mock.Anything).
				Return(ConnectorAuthorizationCode{}, storageFailure).Once()
		}},
		{name: "reading the user", arrange: func(fixture connectorAuthorizationUseCaseUnderTest) {
			fixture.expectAuthorizationCode(anAuthorizationCode(connectorMoment))
			fixture.userRepository.EXPECT().FindOne(mock.Anything, uint(7)).Return(user.User{}, storageFailure).Once()
		}},
		{name: "minting", arrange: func(fixture connectorAuthorizationUseCaseUnderTest) {
			fixture.expectAuthorizationCode(anAuthorizationCode(connectorMoment))
			fixture.userRepository.EXPECT().FindOne(mock.Anything, uint(7)).Return(aConnectorUser(7, "james@example.com"), nil).Once()
			fixture.refreshTokenProxy.EXPECT().Mint().Return(user.RefreshTokenVo{}, storageFailure).Once()
		}},
		{name: "signing", arrange: func(fixture connectorAuthorizationUseCaseUnderTest) {
			fixture.expectAuthorizationCode(anAuthorizationCode(connectorMoment))
			fixture.userRepository.EXPECT().FindOne(mock.Anything, uint(7)).Return(aConnectorUser(7, "james@example.com"), nil).Once()
			fixture.refreshTokenProxy.EXPECT().Mint().Return(aMintedConnectorRefreshToken(), nil).Once()
			fixture.accessTokenProxy.EXPECT().Issue(mock.Anything).Return(user.AccessTokenVo{}, storageFailure).Once()
		}},
		{name: "redeeming", arrange: func(fixture connectorAuthorizationUseCaseUnderTest) {
			fixture.expectAuthorizationCode(anAuthorizationCode(connectorMoment))
			fixture.userRepository.EXPECT().FindOne(mock.Anything, uint(7)).Return(aConnectorUser(7, "james@example.com"), nil).Once()
			fixture.refreshTokenProxy.EXPECT().Mint().Return(aMintedConnectorRefreshToken(), nil).Once()
			fixture.accessTokenProxy.EXPECT().Issue(mock.Anything).Return(user.AccessTokenVo{}, nil).Once()
			fixture.connectorAuthorizationCodeRepository.EXPECT().Redeem(mock.Anything, mock.Anything, mock.Anything).
				Return(user.Session{}, storageFailure).Once()
		}},
		{name: "rereading a code lost in a race", arrange: func(fixture connectorAuthorizationUseCaseUnderTest) {
			fixture.expectAuthorizationCode(anAuthorizationCode(connectorMoment))
			fixture.userRepository.EXPECT().FindOne(mock.Anything, uint(7)).Return(aConnectorUser(7, "james@example.com"), nil).Once()
			fixture.refreshTokenProxy.EXPECT().Mint().Return(aMintedConnectorRefreshToken(), nil).Once()
			fixture.accessTokenProxy.EXPECT().Issue(mock.Anything).Return(user.AccessTokenVo{}, nil).Once()
			fixture.connectorAuthorizationCodeRepository.EXPECT().Redeem(mock.Anything, mock.Anything, mock.Anything).
				Return(user.Session{}, ErrConnectorAuthorizationCodeAlreadyRedeemed).Once()
			fixture.connectorAuthorizationCodeRepository.EXPECT().FindOneByDigest(mock.Anything, mock.Anything).
				Return(ConnectorAuthorizationCode{}, storageFailure).Once()
		}},
	} {
		t.Run("a failure "+testCase.name+" is passed on", func(t *testing.T) {
			fixture := newConnectorAuthorizationUseCaseUnderTest(t)
			fixture.expectConnectorClients("client-A")
			testCase.arrange(fixture)

			_, err := fixture.connectorAuthorizationUseCase.ExchangeAuthorizationCode(t.Context(), anExchangeDto())

			require.ErrorIs(t, err, storageFailure)
		})
	}
}

func accessTokenExpiryAfterConnectorMoment() time.Time {
	return time.Date(2026, 9, 27, 8, 15, 0, 0, time.UTC)
}

func aConnectorSession(clientIdentifier string, revokedAt *time.Time) user.Session {
	return user.Session{
		ID: 41, UserID: 7, ChainID: "chain-1", RefreshTokenDigest: "a-connector-refresh-token-digest",
		ExpiresAt: connectorMoment.Add(time.Hour), RevokedAt: revokedAt,
		ConnectorClientIdentifier: clientIdentifier, Audience: connectorResource,
	}
}

func TestConnectorAuthorizationUseCaseRenewConnectorSession(t *testing.T) {
	t.Run("renewal keeps the connector and audience", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		fixture.sessionRepository.EXPECT().FindOneByDigest(mock.Anything, "a-connector-refresh-token-digest").
			Return(aConnectorSession("client-A", nil), nil).Once()
		fixture.userRepository.EXPECT().FindOne(mock.Anything, uint(7)).Return(aConnectorUser(7, "james@example.com"), nil).Once()
		fixture.refreshTokenProxy.EXPECT().Mint().Return(aMintedConnectorRefreshToken(), nil).Once()
		fixture.accessTokenProxy.EXPECT().
			Issue(user.AccessTokenClaimsVo{
				UserID: 7, Audience: connectorResource, ConnectorClientIdentifier: "client-A",
				ExpiresAt: accessTokenExpiryAfterConnectorMoment(),
			}).
			Return(user.AccessTokenVo{AccessToken: "a-signed-token", ExpiresAt: accessTokenExpiryAfterConnectorMoment()}, nil).Once()
		fixture.sessionRepository.EXPECT().
			Rotate(mock.Anything, uint(41), user.Session{
				UserID: 7, ChainID: "chain-1", RefreshTokenDigest: "a-refresh-token-digest",
				ExpiresAt:                 connectorMoment.Add(30 * 24 * time.Hour),
				ConnectorClientIdentifier: "client-A", Audience: connectorResource,
			}).
			RunAndReturn(func(_ context.Context, _ uint, session user.Session) (user.Session, error) {
				return session, nil
			}).Once()

		tokens, err := fixture.connectorAuthorizationUseCase.RenewConnectorSession(t.Context(), user.SessionRenewalDto{
			RefreshToken: "a-connector-refresh-token", ConnectorClientIdentifier: "client-A",
		})

		require.NoError(t, err)
		assert.Equal(t, ConnectorTokensDto{
			AccessToken: "a-signed-token", TokenType: "Bearer", ExpiresInSeconds: 900, RefreshToken: "a-refresh-token",
		}, tokens)
	})

	t.Run("a reused renewal token tears down the chain", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		revokedAt := connectorMoment.Add(-time.Minute)
		fixture.sessionRepository.EXPECT().FindOneByDigest(mock.Anything, mock.Anything).
			Return(aConnectorSession("client-A", &revokedAt), nil).Once()
		fixture.sessionRepository.EXPECT().RevokeChain(mock.Anything, "chain-1").Return(nil).Once()

		_, err := fixture.connectorAuthorizationUseCase.RenewConnectorSession(t.Context(), user.SessionRenewalDto{
			RefreshToken: "a-connector-refresh-token", ConnectorClientIdentifier: "client-A",
		})

		require.ErrorIs(t, err, user.ErrAuthenticationRequired)
	})

	t.Run("another connector cannot renew it and nothing rotates", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		fixture.sessionRepository.EXPECT().FindOneByDigest(mock.Anything, mock.Anything).
			Return(aConnectorSession("client-A", nil), nil).Once()

		_, err := fixture.connectorAuthorizationUseCase.RenewConnectorSession(t.Context(), user.SessionRenewalDto{
			RefreshToken: "a-connector-refresh-token", ConnectorClientIdentifier: "client-B",
		})

		require.ErrorIs(t, err, user.ErrAuthenticationRequired)
	})

	t.Run("a connector chain without audience is refused, left intact and nothing rotates", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		sessionWithoutAudience := aConnectorSession("client-A", nil)
		sessionWithoutAudience.Audience = ""
		fixture.sessionRepository.EXPECT().FindOneByDigest(mock.Anything, mock.Anything).
			Return(sessionWithoutAudience, nil).Once()

		_, err := fixture.connectorAuthorizationUseCase.RenewConnectorSession(t.Context(), user.SessionRenewalDto{
			RefreshToken: "a-connector-refresh-token", ConnectorClientIdentifier: "client-A",
		})

		require.ErrorIs(t, err, user.ErrAuthenticationRequired)
	})

	t.Run("the web renewal path cannot renew a connector's session", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		fixture.sessionRepository.EXPECT().FindOneByDigest(mock.Anything, mock.Anything).
			Return(aConnectorSession("client-A", nil), nil).Once()

		_, err := fixture.userUseCase.RenewSession(t.Context(), user.SessionRenewalDto{
			RefreshToken: "a-connector-refresh-token", ConnectorClientIdentifier: "client-A",
		})

		require.ErrorIs(t, err, user.ErrAuthenticationRequired)
	})

	for _, testCase := range []struct {
		name       string
		renewalDto user.SessionRenewalDto
	}{
		{name: "no renewal token", renewalDto: user.SessionRenewalDto{ConnectorClientIdentifier: "client-A"}},
		{name: "no connector", renewalDto: user.SessionRenewalDto{RefreshToken: "a-connector-refresh-token"}},
	} {
		t.Run(testCase.name+" is an invalid request", func(t *testing.T) {
			fixture := newConnectorAuthorizationUseCaseUnderTest(t)

			_, err := fixture.connectorAuthorizationUseCase.RenewConnectorSession(t.Context(), testCase.renewalDto)

			require.ErrorIs(t, err, ErrConnectorTokenRequestInvalid)
		})
	}
}

func TestConnectorAuthorizationUseCaseIntrospectAccessToken(t *testing.T) {
	t.Run("a connector token reports its user, audience and expiry", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		fixture.accessTokenProxy.EXPECT().ClaimsOf("a-token").Return(user.AccessTokenClaimsVo{
			UserID: 7, Audience: connectorResource, ExpiresAt: accessTokenExpiryAfterConnectorMoment(),
		}, nil).Once()
		fixture.userRepository.EXPECT().FindOne(mock.Anything, uint(7)).Return(aConnectorUser(7, "james@example.com"), nil).Once()

		introspection, err := fixture.connectorAuthorizationUseCase.IntrospectAccessToken(t.Context(), "a-token")

		require.NoError(t, err)
		subject, audience, expiresAt := "7", connectorResource, accessTokenExpiryAfterConnectorMoment().Unix()
		assert.Equal(t, AccessTokenIntrospectionDto{
			Active: true, Subject: &subject, Audience: &audience, ExpiresAt: &expiresAt,
		}, introspection)
	})

	t.Run("a web token reports an empty audience", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		fixture.accessTokenProxy.EXPECT().ClaimsOf("a-token").Return(user.AccessTokenClaimsVo{
			UserID: 7, ExpiresAt: accessTokenExpiryAfterConnectorMoment(),
		}, nil).Once()
		fixture.userRepository.EXPECT().FindOne(mock.Anything, uint(7)).Return(aConnectorUser(7, "james@example.com"), nil).Once()

		introspection, err := fixture.connectorAuthorizationUseCase.IntrospectAccessToken(t.Context(), "a-token")

		require.NoError(t, err)
		require.NotNil(t, introspection.Audience)
		assert.Equal(t, "", *introspection.Audience)
	})

	for _, testCase := range []struct {
		name        string
		accessToken string
		arrange     func(fixture connectorAuthorizationUseCaseUnderTest)
	}{
		{name: "an empty token", accessToken: "", arrange: func(connectorAuthorizationUseCaseUnderTest) {}},
		{name: "a broken token", accessToken: "a-token", arrange: func(fixture connectorAuthorizationUseCaseUnderTest) {
			fixture.accessTokenProxy.EXPECT().ClaimsOf("a-token").Return(user.AccessTokenClaimsVo{}, user.ErrAuthenticationRequired).Once()
		}},
		{name: "a token whose user is gone", accessToken: "a-token", arrange: func(fixture connectorAuthorizationUseCaseUnderTest) {
			fixture.accessTokenProxy.EXPECT().ClaimsOf("a-token").Return(user.AccessTokenClaimsVo{UserID: 7}, nil).Once()
			fixture.userRepository.EXPECT().FindOne(mock.Anything, uint(7)).Return(user.User{}, user.ErrUserNotFound).Once()
		}},
	} {
		t.Run(testCase.name+" is only inactive", func(t *testing.T) {
			fixture := newConnectorAuthorizationUseCaseUnderTest(t)
			testCase.arrange(fixture)

			introspection, err := fixture.connectorAuthorizationUseCase.IntrospectAccessToken(t.Context(), testCase.accessToken)

			require.NoError(t, err)
			assert.Equal(t, AccessTokenIntrospectionDto{Active: false}, introspection)
		})
	}

	t.Run("a storage failure is not reported as inactive", func(t *testing.T) {
		fixture := newConnectorAuthorizationUseCaseUnderTest(t)
		storageFailure := errors.New("connection closed")
		fixture.accessTokenProxy.EXPECT().ClaimsOf("a-token").Return(user.AccessTokenClaimsVo{UserID: 7}, nil).Once()
		fixture.userRepository.EXPECT().FindOne(mock.Anything, uint(7)).Return(user.User{}, storageFailure).Once()

		_, err := fixture.connectorAuthorizationUseCase.IntrospectAccessToken(t.Context(), "a-token")

		require.ErrorIs(t, err, storageFailure)
	})
}

func TestConnectorAuthorizationUseCaseNeverRedirectsIntoTheFrontEndWithAnUnescapedIdentifier(t *testing.T) {
	fixture := newConnectorAuthorizationUseCaseUnderTest(t)
	fixture.expectConnectorClients("client-A")
	fixture.opaqueIdentifierProxy.EXPECT().Mint().Return(user.OpaqueIdentifierVo{Value: "a b&c"}, nil).Once()
	fixture.connectorAuthorizationRequestRepository.EXPECT().Save(mock.Anything, mock.Anything).
		Return(ConnectorAuthorizationRequest{}, nil).Once()

	redirect, err := fixture.connectorAuthorizationUseCase.StartConnectorAuthorization(t.Context(), aStartDto())

	require.NoError(t, err)
	assert.True(t, strings.HasSuffix(redirect.RedirectTo, "?request=a+b%26c"))
}

func TestIntrospectionAndTheRequestAfterItReadTheUserOnce(t *testing.T) {
	baseTime := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	sessionLifetimes := user.SessionLifetimesVo{
		AccessToken:  15 * time.Minute,
		RefreshToken: 30 * 24 * time.Hour,
	}
	activationPolicy := user.AccountActivationPolicyVo{
		RequestMailbox: "ops@example.com",
		SubjectPrefix:  "activation",
	}
	lockoutPolicy := user.SignInLockoutPolicyVo{
		FailureThreshold: 3,
		LockoutDuration:  7 * 24 * time.Hour,
	}

	userRepository := user.NewMockUserRepository(t)
	accessTokenProxy := user.NewMockAccessTokenProxy(t)
	now := func() time.Time { return baseTime }

	sharedMemory := user.NewUserIdentityMemory(now, 30*time.Second, 100)
	userUseCase := user.NewUserUseCase(
		userRepository,
		user.NewMockSessionRepository(t),
		user.NewMockPasswordProofProxy(t),
		accessTokenProxy,
		user.NewMockRefreshTokenProxy(t),
		now,
		sessionLifetimes,
		activationPolicy,
		lockoutPolicy,
		sharedMemory,
	)
	authenticationUseCase := user.NewAuthenticationUseCase(userRepository, accessTokenProxy, activationPolicy, sharedMemory)
	connectorAuthorizationUseCase := NewConnectorAuthorizationUseCase(
		NewMockConnectorClientRepository(t),
		NewMockConnectorAuthorizationRequestRepository(t),
		NewMockConnectorAuthorizationCodeRepository(t),
		user.NewMockSessionRepository(t),
		userRepository,
		accessTokenProxy,
		user.NewMockRefreshTokenProxy(t),
		NewMockOpaqueIdentifierProxy(t),
		now,
		sessionLifetimes,
		ConnectorAuthorizationPolicyVo{
			PublicBaseUrl:   "https://api.example.com",
			FrontendBaseUrl: "https://web.example.com",
			RequestLifetime: 10 * time.Minute,
			CodeLifetime:    5 * time.Minute,
		},
		sharedMemory,
		userUseCase,
	)

	accessTokenProxy.EXPECT().ClaimsOf("connector-jwt").Return(user.AccessTokenClaimsVo{
		UserID:                    7,
		Audience:                  "https://mcp.example.com",
		ConnectorClientIdentifier: "client-A",
		ExpiresAt:                 baseTime.Add(15 * time.Minute),
	}, nil).Once()
	accessTokenProxy.EXPECT().UserIdentifiedBy("connector-jwt").Return(uint(7), nil).Once()
	// Only ONE database lookup across introspection + immediate authenticated API call!
	userRepository.EXPECT().FindOne(mock.Anything, uint(7)).
		Return(user.User{ID: 7, Email: "alice@example.com", IsEnabled: true}, nil).Once()

	introspectionDto, introspectError := connectorAuthorizationUseCase.IntrospectAccessToken(t.Context(), "connector-jwt")
	require.NoError(t, introspectError)
	assert.True(t, introspectionDto.Active)

	userDto, identifyError := authenticationUseCase.IdentifyActivatedUser(t.Context(), "connector-jwt")
	require.NoError(t, identifyError)
	assert.Equal(t, uint(7), userDto.ID)
}
