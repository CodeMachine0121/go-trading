package domains_test

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/user"
)

var connectorRuleMoment = time.Date(2026, 9, 27, 8, 0, 0, 0, time.UTC)

var trustedRedirectUris = []string{"https://claude.ai/api/mcp/auth_callback"}

const (
	rfcCodeVerifier  = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	rfcCodeChallenge = "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
)

func TestConnectorClientRegistrationAcceptsLoopbackHttpAndTrustedHttpsAddresses(t *testing.T) {
	testCases := []struct {
		name          string
		redirectUris  []string
		expectedError error
	}{
		{name: "localhost with a port and path", redirectUris: []string{"http://localhost:33418/callback"}},
		{name: "IPv4 loopback", redirectUris: []string{"http://127.0.0.1:1/x"}},
		{name: "IPv6 loopback on any port", redirectUris: []string{"http://[::1]:8765/"}},
		{name: "a trusted hosted callback", redirectUris: []string{"https://claude.ai/api/mcp/auth_callback"}},
		{name: "a trusted callback alongside loopback", redirectUris: []string{"http://localhost/cb", "https://claude.ai/api/mcp/auth_callback"}},
		{name: "a trusted callback with another path", redirectUris: []string{"https://claude.ai/api/mcp/other"}, expectedError: domains.ErrConnectorRedirectUriInvalid},
		{name: "a trusted callback with a port", redirectUris: []string{"https://claude.ai:8443/api/mcp/auth_callback"}, expectedError: domains.ErrConnectorRedirectUriInvalid},
		{name: "a trusted callback over plain http", redirectUris: []string{"http://claude.ai/api/mcp/auth_callback"}, expectedError: domains.ErrConnectorRedirectUriInvalid},
		{name: "a trusted callback with a query", redirectUris: []string{"https://claude.ai/api/mcp/auth_callback?x=1"}, expectedError: domains.ErrConnectorRedirectUriInvalid},
		{name: "a public site", redirectUris: []string{"https://evil.example.com/cb"}, expectedError: domains.ErrConnectorRedirectUriInvalid},
		{name: "loopback over https", redirectUris: []string{"https://localhost:33418/callback"}, expectedError: domains.ErrConnectorRedirectUriInvalid},
		{name: "a plain http public host", redirectUris: []string{"http://example.com/cb"}, expectedError: domains.ErrConnectorRedirectUriInvalid},
		{name: "no address at all", redirectUris: nil, expectedError: domains.ErrConnectorRedirectUriInvalid},
		{name: "a fragment", redirectUris: []string{"http://localhost:1/cb#frag"}, expectedError: domains.ErrConnectorRedirectUriInvalid},
		{name: "an empty fragment", redirectUris: []string{"http://localhost:1/cb#"}, expectedError: domains.ErrConnectorRedirectUriInvalid},
		{name: "credentials in the address", redirectUris: []string{"http://user@localhost/cb"}, expectedError: domains.ErrConnectorRedirectUriInvalid},
		{name: "an unparseable address", redirectUris: []string{"http://localhost:port/cb"}, expectedError: domains.ErrConnectorRedirectUriInvalid},
		{name: "an overlong address", redirectUris: []string{"http://localhost/" + strings.Repeat("a", 2048)}, expectedError: domains.ErrConnectorRedirectUriInvalid},
		{name: "one bad among good", redirectUris: []string{"http://localhost/cb", "https://evil.example.com"}, expectedError: domains.ErrConnectorRedirectUriInvalid},
		{
			name:          "eleven addresses",
			redirectUris:  []string{"http://localhost/1", "http://localhost/2", "http://localhost/3", "http://localhost/4", "http://localhost/5", "http://localhost/6", "http://localhost/7", "http://localhost/8", "http://localhost/9", "http://localhost/10", "http://localhost/11"},
			expectedError: domains.ErrConnectorRedirectUriInvalid,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := domains.NewConnectorClientRegistrationDomain(
				dto.ConnectorClientRegistrationDto{RedirectUris: testCase.redirectUris}, trustedRedirectUris)

			if testCase.expectedError == nil {
				assert.NoError(t, err)
				return
			}
			assert.ErrorIs(t, err, testCase.expectedError)
		})
	}
}

func TestConnectorClientRegistrationAcceptsTrustedRedirectUriPrefixes(t *testing.T) {
	trustedUris := []string{
		"https://claude.ai/api/mcp/auth_callback",
		"https://claude.ai/api/mcp/auth_callback/",
		"https://oauth-redirect.googleusercontent.com/r/*",
		"https://example.com:8443/r/*",
	}

	testCases := []struct {
		name          string
		redirectUri   string
		expectedError error
	}{
		{name: "single-segment subpath under trusted prefix", redirectUri: "https://oauth-redirect.googleusercontent.com/r/user_bound_custom-mcp-abc123"},
		{name: "multi-segment clean subpath under trusted prefix", redirectUri: "https://oauth-redirect.googleusercontent.com/r/tenant-a/mcp-1"},
		{name: "uppercase scheme and host matching prefix", redirectUri: "HTTPS://OAUTH-REDIRECT.GOOGLEUSERCONTENT.COM/r/abc"},
		{name: "explicit port matching prefix port", redirectUri: "https://example.com:8443/r/abc"},
		{name: "fixed exact address alongside prefix rules", redirectUri: "https://claude.ai/api/mcp/auth_callback"},
		{name: "bare prefix without trailing segment", redirectUri: "https://oauth-redirect.googleusercontent.com/r/", expectedError: domains.ErrConnectorRedirectUriInvalid},
		{name: "same host with no path", redirectUri: "https://oauth-redirect.googleusercontent.com", expectedError: domains.ErrConnectorRedirectUriInvalid},
		{name: "same host with different path", redirectUri: "https://oauth-redirect.googleusercontent.com/other/abc", expectedError: domains.ErrConnectorRedirectUriInvalid},
		{name: "unexpected custom port", redirectUri: "https://oauth-redirect.googleusercontent.com:8443/r/abc", expectedError: domains.ErrConnectorRedirectUriInvalid},
		{name: "missing port against explicit-port prefix", redirectUri: "https://example.com/r/abc", expectedError: domains.ErrConnectorRedirectUriInvalid},
		{name: "plain http scheme against https prefix", redirectUri: "http://oauth-redirect.googleusercontent.com/r/abc", expectedError: domains.ErrConnectorRedirectUriInvalid},
		{name: "prefix match with query parameters", redirectUri: "https://oauth-redirect.googleusercontent.com/r/abc?x=1", expectedError: domains.ErrConnectorRedirectUriInvalid},
		{name: "prefix match with bare question mark", redirectUri: "https://oauth-redirect.googleusercontent.com/r/abc?", expectedError: domains.ErrConnectorRedirectUriInvalid},
		{name: "parent traversal segment", redirectUri: "https://oauth-redirect.googleusercontent.com/r/../other", expectedError: domains.ErrConnectorRedirectUriInvalid},
		{name: "current-directory dot segment", redirectUri: "https://oauth-redirect.googleusercontent.com/r/./abc", expectedError: domains.ErrConnectorRedirectUriInvalid},
		{name: "lowercase percent-encoded parent traversal", redirectUri: "https://oauth-redirect.googleusercontent.com/r/%2e%2e/other", expectedError: domains.ErrConnectorRedirectUriInvalid},
		{name: "uppercase percent-encoded dot", redirectUri: "https://oauth-redirect.googleusercontent.com/r/%2E/abc", expectedError: domains.ErrConnectorRedirectUriInvalid},
		{name: "empty path segment", redirectUri: "https://oauth-redirect.googleusercontent.com/r/a//b", expectedError: domains.ErrConnectorRedirectUriInvalid},
		{name: "trailing slash in suffix", redirectUri: "https://oauth-redirect.googleusercontent.com/r/abc/", expectedError: domains.ErrConnectorRedirectUriInvalid},
		{name: "raw backslash in suffix", redirectUri: `https://oauth-redirect.googleusercontent.com/r/a\b`, expectedError: domains.ErrConnectorRedirectUriInvalid},
		{name: "lowercase percent-encoded slash", redirectUri: "https://oauth-redirect.googleusercontent.com/r/a%2fb", expectedError: domains.ErrConnectorRedirectUriInvalid},
		{name: "uppercase percent-encoded slash", redirectUri: "https://oauth-redirect.googleusercontent.com/r/a%2Fb", expectedError: domains.ErrConnectorRedirectUriInvalid},
		{name: "percent-encoded backslash", redirectUri: "https://oauth-redirect.googleusercontent.com/r/a%5cb", expectedError: domains.ErrConnectorRedirectUriInvalid},
		{name: "percent-encoded slash disguised by unencoded pipe", redirectUri: "https://oauth-redirect.googleusercontent.com/r%2fother|x", expectedError: domains.ErrConnectorRedirectUriInvalid},
		{name: "percent-encoded slash disguised by raw space", redirectUri: "https://oauth-redirect.googleusercontent.com/r/a%2fb c", expectedError: domains.ErrConnectorRedirectUriInvalid},
		{name: "percent-encoded dot disguised by unencoded pipe", redirectUri: "https://oauth-redirect.googleusercontent.com/r/foo%2e|x", expectedError: domains.ErrConnectorRedirectUriInvalid},
		{name: "unencoded pipe in suffix that escapes differently", redirectUri: "https://oauth-redirect.googleusercontent.com/r/a|b", expectedError: domains.ErrConnectorRedirectUriInvalid},
		{name: "fixed address with trailing slash does not act as prefix", redirectUri: "https://claude.ai/api/mcp/auth_callback/extra", expectedError: domains.ErrConnectorRedirectUriInvalid},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			registration, err := domains.NewConnectorClientRegistrationDomain(
				dto.ConnectorClientRegistrationDto{RedirectUris: []string{testCase.redirectUri}},
				trustedUris,
			)

			if testCase.expectedError == nil {
				require.NoError(t, err)
				connectorClient := registration.ToEntity("client-prefix", connectorRuleMoment)
				assert.Equal(t, []string{testCase.redirectUri}, connectorClient.RedirectUris)
				return
			}
			assert.ErrorIs(t, err, testCase.expectedError)
		})
	}
}

func TestConnectorClientRegistrationIgnoresMalformedTrustedRedirectUriPrefixes(t *testing.T) {
	testCases := []struct {
		name          string
		trustedUris   []string
		redirectUri   string
		expectedError error
	}{
		{
			name:          "domain root wildcard",
			trustedUris:   []string{"https://oauth-redirect.googleusercontent.com/*"},
			redirectUri:   "https://oauth-redirect.googleusercontent.com/r/abc",
			expectedError: domains.ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "plain http prefix with http redirect",
			trustedUris:   []string{"http://example.com/r/*"},
			redirectUri:   "http://example.com/r/abc",
			expectedError: domains.ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "plain http prefix with https redirect",
			trustedUris:   []string{"http://example.com/r/*"},
			redirectUri:   "https://example.com/r/abc",
			expectedError: domains.ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "asterisk without preceding slash",
			trustedUris:   []string{"https://example.com/r*"},
			redirectUri:   "https://example.com/r/abc",
			expectedError: domains.ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "asterisk without preceding slash matching sibling path",
			trustedUris:   []string{"https://example.com/r*"},
			redirectUri:   "https://example.com/rabc",
			expectedError: domains.ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "asterisk in middle of path",
			trustedUris:   []string{"https://example.com/*/cb"},
			redirectUri:   "https://example.com/a/cb",
			expectedError: domains.ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "multiple asterisks",
			trustedUris:   []string{"https://example.com/r/*/*"},
			redirectUri:   "https://example.com/r/*/b",
			expectedError: domains.ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "prefix rule with credentials",
			trustedUris:   []string{"https://user@example.com/r/*"},
			redirectUri:   "https://example.com/r/abc",
			expectedError: domains.ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "prefix rule with query before wildcard",
			trustedUris:   []string{"https://example.com/r/?a=1/*"},
			redirectUri:   "https://example.com/r/abc",
			expectedError: domains.ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "prefix rule with query after wildcard",
			trustedUris:   []string{"https://example.com/r/*?a=1"},
			redirectUri:   "https://example.com/r/abc",
			expectedError: domains.ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "prefix rule with fragment before wildcard",
			trustedUris:   []string{"https://example.com/r/#f/*"},
			redirectUri:   "https://example.com/r/abc",
			expectedError: domains.ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "prefix rule with fragment after wildcard",
			trustedUris:   []string{"https://example.com/r/*#f"},
			redirectUri:   "https://example.com/r/abc",
			expectedError: domains.ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "unparseable prefix rule",
			trustedUris:   []string{"https://example.com:badport/r/*"},
			redirectUri:   "https://example.com/r/abc",
			expectedError: domains.ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "prefix rule with empty host",
			trustedUris:   []string{"https:///r/*"},
			redirectUri:   "https:///r/abc",
			expectedError: domains.ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "prefix rule with traversal in path",
			trustedUris:   []string{"https://example.com/r/../*"},
			redirectUri:   "https://example.com/r/../abc",
			expectedError: domains.ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "prefix rule with empty path segment",
			trustedUris:   []string{"https://example.com/r//a/*"},
			redirectUri:   "https://example.com/r//a/abc",
			expectedError: domains.ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "prefix rule with encoded slash",
			trustedUris:   []string{"https://example.com/r%2fa/*"},
			redirectUri:   "https://example.com/r%2fa/abc",
			expectedError: domains.ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "prefix rule with encoded slash disguised by unencoded pipe",
			trustedUris:   []string{"https://example.com/r%2fa|b/*"},
			redirectUri:   "https://example.com/r/a%7Cb/abc",
			expectedError: domains.ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "prefix rule with backslash",
			trustedUris:   []string{`https://example.com/r\a/*`},
			redirectUri:   "https://example.com/r%5Ca/abc",
			expectedError: domains.ErrConnectorRedirectUriInvalid,
		},
		{
			name: "malformed rules alongside a valid prefix rule do not block the valid rule",
			trustedUris: []string{
				"https://example.com/*",
				"http://example.com/r/*",
				"https://oauth-redirect.googleusercontent.com/r/*",
			},
			redirectUri: "https://oauth-redirect.googleusercontent.com/r/abc",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := domains.NewConnectorClientRegistrationDomain(
				dto.ConnectorClientRegistrationDto{RedirectUris: []string{testCase.redirectUri}},
				testCase.trustedUris,
			)

			if testCase.expectedError == nil {
				assert.NoError(t, err)
				return
			}
			assert.ErrorIs(t, err, testCase.expectedError)
		})
	}
}

func TestConnectorClientMatchesPrefixRegisteredAddressOnlyVerbatim(t *testing.T) {
	trustedUris := []string{"https://oauth-redirect.googleusercontent.com/r/*"}
	connectorClient := domains.NewConnectorClientDomain(entities.ConnectorClient{
		RedirectUris: []string{
			"https://oauth-redirect.googleusercontent.com/r/connector-a",
			"https://oauth-redirect.googleusercontent.com/r%2fother|x",
		},
	}, trustedUris)

	testCases := []struct {
		name       string
		requested  string
		registered bool
	}{
		{name: "exact registered address under prefix", requested: "https://oauth-redirect.googleusercontent.com/r/connector-a", registered: true},
		{name: "sibling address under same prefix", requested: "https://oauth-redirect.googleusercontent.com/r/connector-b", registered: false},
		{name: "canonicalized form of raw-encoded stored address is refused", requested: "https://oauth-redirect.googleusercontent.com/r/other%7Cx", registered: false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := connectorClient.RegisteredRedirectUri(testCase.requested)

			if testCase.registered {
				assert.NoError(t, err)
				return
			}
			assert.ErrorIs(t, err, domains.ErrConnectorRedirectUriNotRegistered)
		})
	}
}

func TestConnectorAuthorizationRequestRevalidatesTrustedPrefixOnDecision(t *testing.T) {
	prefixTrusted := []string{"https://oauth-redirect.googleusercontent.com/r/*"}
	prefixRemoved := []string{"https://claude.ai/api/mcp/auth_callback"}

	testCases := []struct {
		name          string
		trustedUris   []string
		decide        func(authorizationRequest domains.ConnectorAuthorizationRequestDomain) (dto.ConnectorAuthorizationRedirectDto, error)
		expectedUrl   string
		expectedError error
	}{
		{
			name:        "approved while prefix is trusted",
			trustedUris: prefixTrusted,
			decide: func(authorizationRequest domains.ConnectorAuthorizationRequestDomain) (dto.ConnectorAuthorizationRedirectDto, error) {
				return authorizationRequest.ApprovalRedirect("the-code")
			},
			expectedUrl: "https://oauth-redirect.googleusercontent.com/r/connector-a?code=the-code&state=abc",
		},
		{
			name:        "denied while prefix is trusted",
			trustedUris: prefixTrusted,
			decide: func(authorizationRequest domains.ConnectorAuthorizationRequestDomain) (dto.ConnectorAuthorizationRedirectDto, error) {
				return authorizationRequest.DenialRedirect()
			},
			expectedUrl: "https://oauth-redirect.googleusercontent.com/r/connector-a?error=access_denied&state=abc",
		},
		{
			name:        "approved after prefix is removed from trusted list",
			trustedUris: prefixRemoved,
			decide: func(authorizationRequest domains.ConnectorAuthorizationRequestDomain) (dto.ConnectorAuthorizationRedirectDto, error) {
				return authorizationRequest.ApprovalRedirect("the-code")
			},
			expectedError: domains.ErrConnectorRedirectUriInvalid,
		},
		{
			name:        "denied after prefix is removed from trusted list",
			trustedUris: prefixRemoved,
			decide: func(authorizationRequest domains.ConnectorAuthorizationRequestDomain) (dto.ConnectorAuthorizationRedirectDto, error) {
				return authorizationRequest.DenialRedirect()
			},
			expectedError: domains.ErrConnectorRedirectUriInvalid,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			redirect, err := testCase.decide(domains.NewConnectorAuthorizationRequestDomain(
				entities.ConnectorAuthorizationRequest{
					RedirectUri: "https://oauth-redirect.googleusercontent.com/r/connector-a",
					State:       "abc",
				},
				testCase.trustedUris,
			))

			if testCase.expectedError != nil {
				assert.ErrorIs(t, err, testCase.expectedError)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, testCase.expectedUrl, redirect.RedirectTo)
		})
	}
}

func TestConnectorClientRegistrationRefusesMetadataANoSecretConnectorCannotUse(t *testing.T) {
	testCases := []struct {
		name            string
		registrationDto dto.ConnectorClientRegistrationDto
		expectedError   error
	}{
		{name: "a secret-based auth method", registrationDto: dto.ConnectorClientRegistrationDto{TokenEndpointAuthMethod: "client_secret_basic"}, expectedError: domains.ErrConnectorClientMetadataInvalid},
		{name: "auth method none given explicitly", registrationDto: dto.ConnectorClientRegistrationDto{TokenEndpointAuthMethod: "none"}},
		{name: "the two supported grants", registrationDto: dto.ConnectorClientRegistrationDto{GrantTypes: []string{"authorization_code", "refresh_token"}, ResponseTypes: []string{"code"}}},
		{name: "an unsupported grant", registrationDto: dto.ConnectorClientRegistrationDto{GrantTypes: []string{"client_credentials"}}, expectedError: domains.ErrConnectorClientMetadataInvalid},
		{name: "an unsupported response type", registrationDto: dto.ConnectorClientRegistrationDto{ResponseTypes: []string{"token"}}, expectedError: domains.ErrConnectorClientMetadataInvalid},
		{name: "a 128-character name", registrationDto: dto.ConnectorClientRegistrationDto{ClientName: strings.Repeat("名", 128)}},
		{name: "a 129-character name", registrationDto: dto.ConnectorClientRegistrationDto{ClientName: strings.Repeat("名", 129)}, expectedError: domains.ErrConnectorClientMetadataInvalid},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			registrationDto := testCase.registrationDto
			registrationDto.RedirectUris = []string{"http://localhost:33418/callback"}

			_, err := domains.NewConnectorClientRegistrationDomain(registrationDto, nil)

			if testCase.expectedError == nil {
				assert.NoError(t, err)
				return
			}
			assert.ErrorIs(t, err, testCase.expectedError)
		})
	}
}

func TestConnectorClientRegistrationNamesAnUnnamedConnector(t *testing.T) {
	testCases := []struct {
		name         string
		clientName   string
		expectedName string
	}{
		{name: "blank", clientName: "   ", expectedName: "未命名外掛"},
		{name: "padded", clientName: "  Claude Code  ", expectedName: "Claude Code"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			registration, err := domains.NewConnectorClientRegistrationDomain(dto.ConnectorClientRegistrationDto{
				RedirectUris: []string{"http://localhost:33418/callback"},
				ClientName:   testCase.clientName,
			}, nil)
			require.NoError(t, err)

			connectorClient := registration.ToEntity("client-A", connectorRuleMoment)

			assert.Equal(t, testCase.expectedName, connectorClient.ClientName)
			assert.Equal(t, "client-A", connectorClient.ClientIdentifier)
			assert.Equal(t, []string{"http://localhost:33418/callback"}, connectorClient.RedirectUris)
			assert.Equal(t, connectorRuleMoment, connectorClient.CreatedAt)
		})
	}
}

func TestConnectorClientRecognisesItsAddressesIgnoringOnlyALoopbackPort(t *testing.T) {
	connectorClient := domains.NewConnectorClientDomain(entities.ConnectorClient{
		RedirectUris: []string{"http://localhost:33418/callback", "http://127.0.0.1/cb?mode=a", trustedRedirectUris[0]},
	}, trustedRedirectUris)

	testCases := []struct {
		name       string
		requested  string
		registered bool
	}{
		{name: "exactly as registered", requested: "http://localhost:33418/callback", registered: true},
		{name: "another port", requested: "http://localhost:51000/callback", registered: true},
		{name: "no port", requested: "http://localhost/callback", registered: true},
		{name: "host in capitals", requested: "http://LOCALHOST:5/callback", registered: true},
		{name: "same query", requested: "http://127.0.0.1:9/cb?mode=a", registered: true},
		{name: "another path", requested: "http://localhost:33418/other", registered: false},
		{name: "another loopback host", requested: "http://127.0.0.1:33418/callback", registered: false},
		{name: "another query", requested: "http://127.0.0.1:9/cb?mode=b", registered: false},
		{name: "not loopback", requested: "http://example.com:33418/callback", registered: false},
		{name: "the trusted callback exactly", requested: "https://claude.ai/api/mcp/auth_callback", registered: true},
		{name: "the trusted callback on another port", requested: "https://claude.ai:8443/api/mcp/auth_callback", registered: false},
		{name: "the trusted callback with a query", requested: "https://claude.ai/api/mcp/auth_callback?x=1", registered: false},
		{name: "missing", requested: "", registered: false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := connectorClient.RegisteredRedirectUri(testCase.requested)

			if testCase.registered {
				assert.NoError(t, err)
				return
			}
			assert.ErrorIs(t, err, domains.ErrConnectorRedirectUriNotRegistered)
		})
	}
}

func TestConnectorAuthorizationStartSendsIncompleteRequestsBackToTheConnector(t *testing.T) {
	complete := dto.ConnectorAuthorizationStartDto{
		ResponseType: "code", ClientIdentifier: "client-A", RedirectUri: "http://localhost:51000/callback",
		CodeChallenge: rfcCodeChallenge, CodeChallengeMethod: "S256", State: "abc",
		Resource: "https://trading-mcp.coding-afternoon.com/mcp",
	}

	testCases := []struct {
		name             string
		change           func(startDto *dto.ConnectorAuthorizationStartDto)
		refused          bool
		expectedRedirect string
	}{
		{name: "complete", change: func(*dto.ConnectorAuthorizationStartDto) {}},
		{
			name:    "no challenge",
			change:  func(startDto *dto.ConnectorAuthorizationStartDto) { startDto.CodeChallenge = "" },
			refused: true, expectedRedirect: "error=invalid_request",
		},
		{
			name:    "plain challenge method",
			change:  func(startDto *dto.ConnectorAuthorizationStartDto) { startDto.CodeChallengeMethod = "plain" },
			refused: true, expectedRedirect: "error=invalid_request",
		},
		{
			name:    "not asking for a code",
			change:  func(startDto *dto.ConnectorAuthorizationStartDto) { startDto.ResponseType = "token" },
			refused: true, expectedRedirect: "error=invalid_request",
		},
		{
			name: "an overlong state",
			change: func(startDto *dto.ConnectorAuthorizationStartDto) {
				startDto.State = strings.Repeat("s", 2049)
			},
			refused: true, expectedRedirect: "error=invalid_request",
		},
		{
			name: "an overlong challenge",
			change: func(startDto *dto.ConnectorAuthorizationStartDto) {
				startDto.CodeChallenge = strings.Repeat("c", 129)
			},
			refused: true, expectedRedirect: "error=invalid_request",
		},
		{
			name:    "a challenge one character short",
			change:  func(startDto *dto.ConnectorAuthorizationStartDto) { startDto.CodeChallenge = strings.Repeat("c", 42) },
			refused: true, expectedRedirect: "error=invalid_request",
		},
		{
			name:    "a challenge one character long",
			change:  func(startDto *dto.ConnectorAuthorizationStartDto) { startDto.CodeChallenge = strings.Repeat("c", 44) },
			refused: true, expectedRedirect: "error=invalid_request",
		},
		{
			name: "a challenge in padded standard base64",
			change: func(startDto *dto.ConnectorAuthorizationStartDto) {
				startDto.CodeChallenge = strings.Repeat("c", 41) + "+="
			},
			refused: true, expectedRedirect: "error=invalid_request",
		},
		{
			name: "a base64url challenge of 43 characters",
			change: func(startDto *dto.ConnectorAuthorizationStartDto) {
				startDto.CodeChallenge = strings.Repeat("A", 41) + "-_"
			},
		},
		{
			name: "an overlong resource",
			change: func(startDto *dto.ConnectorAuthorizationStartDto) {
				startDto.Resource = strings.Repeat("r", 2049)
			},
			refused: true, expectedRedirect: "error=invalid_request",
		},
		{
			name:    "no resource",
			change:  func(startDto *dto.ConnectorAuthorizationStartDto) { startDto.Resource = "" },
			refused: true, expectedRedirect: "error=invalid_request&error_description=%E7%BC%BA%E5%B0%91%E5%B0%8D%E8%B1%A1%E6%9C%8D%E5%8B%99%EF%BC%88resource%EF%BC%89&state=abc",
		},
		{
			name:   "a loopback resource over plain http",
			change: func(startDto *dto.ConnectorAuthorizationStartDto) { startDto.Resource = "http://localhost:8787/mcp" },
		},
		{
			name:    "a malformed resource",
			change:  func(startDto *dto.ConnectorAuthorizationStartDto) { startDto.Resource = "trading-mcp" },
			refused: true, expectedRedirect: "error=invalid_target",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			startDto := complete
			testCase.change(&startDto)
			redirectUri, err := domains.NewConnectorRedirectUriDomain(startDto.RedirectUri, nil)
			require.NoError(t, err)

			refusal, refused := domains.NewConnectorAuthorizationStartDomain(startDto, redirectUri).RefusalRedirect()

			assert.Equal(t, testCase.refused, refused)
			if testCase.refused {
				assert.True(t, strings.HasPrefix(refusal.RedirectTo, "http://localhost:51000/callback?"))
				assert.Contains(t, refusal.RedirectTo, testCase.expectedRedirect)
			}
		})
	}
}

func TestConnectorAuthorizationStartEchoesTheStateOnlyWhenGiven(t *testing.T) {
	testCases := []struct {
		name     string
		state    string
		expected string
	}{
		{name: "with state", state: "abc", expected: "state=abc"},
		{name: "without state", state: "", expected: ""},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			redirectUri, err := domains.NewConnectorRedirectUriDomain("http://localhost:33418/callback", nil)
			require.NoError(t, err)

			refusal, _ := domains.NewConnectorAuthorizationStartDomain(
				dto.ConnectorAuthorizationStartDto{ResponseType: "code", State: testCase.state}, redirectUri,
			).RefusalRedirect()

			if testCase.expected == "" {
				assert.NotContains(t, refusal.RedirectTo, "state=")
				return
			}
			assert.Contains(t, refusal.RedirectTo, testCase.expected)
		})
	}
}

func TestConnectorAuthorizationStartRecordsTheRequestAsSent(t *testing.T) {
	redirectUri, err := domains.NewConnectorRedirectUriDomain("http://localhost:51000/callback", nil)
	require.NoError(t, err)

	authorizationRequest := domains.NewConnectorAuthorizationStartDomain(dto.ConnectorAuthorizationStartDto{
		ResponseType: "code", ClientIdentifier: "client-A", RedirectUri: "http://localhost:51000/callback",
		CodeChallenge: rfcCodeChallenge, CodeChallengeMethod: "S256", State: "abc", Resource: "https://mcp.example.com/mcp",
	}, redirectUri).ToEntity("request-1", connectorRuleMoment, 10*time.Minute)

	assert.Equal(t, entities.ConnectorAuthorizationRequest{
		RequestIdentifier:         "request-1",
		ConnectorClientIdentifier: "client-A",
		RedirectUri:               "http://localhost:51000/callback",
		CodeChallenge:             rfcCodeChallenge,
		State:                     "abc",
		Resource:                  "https://mcp.example.com/mcp",
		ExpiresAt:                 connectorRuleMoment.Add(10 * time.Minute),
		CreatedAt:                 connectorRuleMoment,
	}, authorizationRequest)
}

func TestConnectorAuthorizationRequestIsOpenUntilItExpiresOrIsDecided(t *testing.T) {
	decidedAt := connectorRuleMoment.Add(-time.Minute)

	testCases := []struct {
		name      string
		createdAt time.Time
		decidedAt *time.Time
		resource  string
		open      bool
	}{
		{name: "nine minutes old", createdAt: connectorRuleMoment.Add(-9 * time.Minute), resource: "https://mcp.example.com/mcp", open: true},
		{name: "exactly ten minutes old", createdAt: connectorRuleMoment.Add(-10 * time.Minute), resource: "https://mcp.example.com/mcp", open: false},
		{name: "already decided", createdAt: connectorRuleMoment.Add(-2 * time.Minute), decidedAt: &decidedAt, resource: "https://mcp.example.com/mcp", open: false},
		{name: "recorded without a resource", createdAt: connectorRuleMoment.Add(-time.Minute), open: false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			authorizationRequest := domains.NewConnectorAuthorizationRequestDomain(entities.ConnectorAuthorizationRequest{
				ExpiresAt: testCase.createdAt.Add(10 * time.Minute),
				DecidedAt: testCase.decidedAt,
				Resource:  testCase.resource,
			}, nil)

			assert.Equal(t, testCase.open, authorizationRequest.Open(connectorRuleMoment))
		})
	}
}

func TestConnectorAuthorizationRequestSendsTheBrowserBackWithTheDecision(t *testing.T) {
	testCases := []struct {
		name        string
		redirectUri string
		state       string
		decide      func(authorizationRequest domains.ConnectorAuthorizationRequestDomain) (dto.ConnectorAuthorizationRedirectDto, error)
		expected    string
	}{
		{
			name:        "approved to a trusted hosted callback",
			redirectUri: "https://claude.ai/api/mcp/auth_callback",
			state:       "abc",
			decide: func(authorizationRequest domains.ConnectorAuthorizationRequestDomain) (dto.ConnectorAuthorizationRedirectDto, error) {
				return authorizationRequest.ApprovalRedirect("the-code")
			},
			expected: "https://claude.ai/api/mcp/auth_callback?code=the-code&state=abc",
		},
		{
			name:        "approved",
			redirectUri: "http://localhost:51000/callback",
			state:       "abc",
			decide: func(authorizationRequest domains.ConnectorAuthorizationRequestDomain) (dto.ConnectorAuthorizationRedirectDto, error) {
				return authorizationRequest.ApprovalRedirect("the-code")
			},
			expected: "http://localhost:51000/callback?code=the-code&state=abc",
		},
		{
			name:        "denied",
			redirectUri: "http://localhost:51000/callback",
			state:       "abc",
			decide: func(authorizationRequest domains.ConnectorAuthorizationRequestDomain) (dto.ConnectorAuthorizationRedirectDto, error) {
				return authorizationRequest.DenialRedirect()
			},
			expected: "http://localhost:51000/callback?error=access_denied&state=abc",
		},
		{
			name:        "denied without state",
			redirectUri: "http://localhost:51000/callback",
			decide: func(authorizationRequest domains.ConnectorAuthorizationRequestDomain) (dto.ConnectorAuthorizationRedirectDto, error) {
				return authorizationRequest.DenialRedirect()
			},
			expected: "http://localhost:51000/callback?error=access_denied",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			redirect, err := testCase.decide(domains.NewConnectorAuthorizationRequestDomain(entities.ConnectorAuthorizationRequest{
				RedirectUri: testCase.redirectUri, State: testCase.state,
			}, trustedRedirectUris))

			require.NoError(t, err)
			assert.Equal(t, testCase.expected, redirect.RedirectTo)
		})
	}
}

func TestConnectorAuthorizationRequestRefusesToRedirectToAStoredUntrustedAddress(t *testing.T) {
	_, err := domains.NewConnectorAuthorizationRequestDomain(entities.ConnectorAuthorizationRequest{
		RedirectUri: "https://evil.example.com/cb",
	}, trustedRedirectUris).DenialRedirect()

	assert.ErrorIs(t, err, domains.ErrConnectorRedirectUriInvalid)
}

func TestConnectorAuthorizationRequestBindsTheCodeToEverythingItWasAskedWith(t *testing.T) {
	authorizationCode := domains.NewConnectorAuthorizationRequestDomain(entities.ConnectorAuthorizationRequest{
		ConnectorClientIdentifier: "client-A", RedirectUri: "http://localhost:51000/callback",
		CodeChallenge: rfcCodeChallenge, Resource: "https://mcp.example.com/mcp",
	}, nil).ToAuthorizationCode(7, "code-digest", connectorRuleMoment, 5*time.Minute)

	assert.Equal(t, entities.ConnectorAuthorizationCode{
		CodeDigest:                "code-digest",
		UserID:                    7,
		ConnectorClientIdentifier: "client-A",
		RedirectUri:               "http://localhost:51000/callback",
		CodeChallenge:             rfcCodeChallenge,
		Resource:                  "https://mcp.example.com/mcp",
		ExpiresAt:                 connectorRuleMoment.Add(5 * time.Minute),
		CreatedAt:                 connectorRuleMoment,
	}, authorizationCode)
}

func TestConnectorAuthorizationCodeExchangeNeedsEveryField(t *testing.T) {
	complete := dto.ConnectorAuthorizationCodeExchangeDto{
		Code: "the-code", RedirectUri: "http://localhost:51000/callback", ClientIdentifier: "client-A", CodeVerifier: rfcCodeVerifier,
	}

	testCases := []struct {
		name   string
		change func(exchangeDto *dto.ConnectorAuthorizationCodeExchangeDto)
		valid  bool
	}{
		{name: "complete", change: func(*dto.ConnectorAuthorizationCodeExchangeDto) {}, valid: true},
		{name: "no code", change: func(exchangeDto *dto.ConnectorAuthorizationCodeExchangeDto) { exchangeDto.Code = "" }},
		{name: "no verifier", change: func(exchangeDto *dto.ConnectorAuthorizationCodeExchangeDto) { exchangeDto.CodeVerifier = "" }},
		{name: "no redirect address", change: func(exchangeDto *dto.ConnectorAuthorizationCodeExchangeDto) { exchangeDto.RedirectUri = "" }},
		{name: "no client", change: func(exchangeDto *dto.ConnectorAuthorizationCodeExchangeDto) { exchangeDto.ClientIdentifier = "" }},
		{name: "a verifier of 42 characters", change: func(exchangeDto *dto.ConnectorAuthorizationCodeExchangeDto) {
			exchangeDto.CodeVerifier = strings.Repeat("v", 42)
		}},
		{name: "a verifier of 43 characters", valid: true, change: func(exchangeDto *dto.ConnectorAuthorizationCodeExchangeDto) {
			exchangeDto.CodeVerifier = strings.Repeat("v", 43)
		}},
		{name: "a verifier of 128 characters", valid: true, change: func(exchangeDto *dto.ConnectorAuthorizationCodeExchangeDto) {
			exchangeDto.CodeVerifier = strings.Repeat("v", 128)
		}},
		{name: "a verifier of 129 characters", change: func(exchangeDto *dto.ConnectorAuthorizationCodeExchangeDto) {
			exchangeDto.CodeVerifier = strings.Repeat("v", 129)
		}},
		{name: "a verifier using every unreserved character", valid: true, change: func(exchangeDto *dto.ConnectorAuthorizationCodeExchangeDto) {
			exchangeDto.CodeVerifier = "AZaz09-._~" + strings.Repeat("v", 33)
		}},
		{name: "a verifier with a reserved character", change: func(exchangeDto *dto.ConnectorAuthorizationCodeExchangeDto) {
			exchangeDto.CodeVerifier = strings.Repeat("v", 42) + "+"
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			exchangeDto := complete
			testCase.change(&exchangeDto)

			_, err := domains.NewConnectorAuthorizationCodeExchangeDomain(exchangeDto)

			if testCase.valid {
				assert.NoError(t, err)
				return
			}
			assert.ErrorIs(t, err, domains.ErrConnectorTokenRequestInvalid)
		})
	}
}

func TestConnectorAuthorizationCodeAcceptsOnlyItsOwnConnectorAddressAndVerifier(t *testing.T) {
	testCases := []struct {
		name             string
		resource         string
		clientIdentifier string
		redirectUri      string
		codeVerifier     string
		accepted         bool
	}{
		{name: "the right verifier", resource: "https://mcp.example.com/mcp", clientIdentifier: "client-A", redirectUri: "http://localhost:51000/callback", codeVerifier: rfcCodeVerifier, accepted: true},
		{name: "a wrong verifier", resource: "https://mcp.example.com/mcp", clientIdentifier: "client-A", redirectUri: "http://localhost:51000/callback", codeVerifier: strings.Repeat("w", 43)},
		{name: "a different port", resource: "https://mcp.example.com/mcp", clientIdentifier: "client-A", redirectUri: "http://localhost:33418/callback", codeVerifier: rfcCodeVerifier},
		{name: "a code bound to no resource", clientIdentifier: "client-A", redirectUri: "http://localhost:51000/callback", codeVerifier: rfcCodeVerifier},
		{name: "another connector", resource: "https://mcp.example.com/mcp", clientIdentifier: "client-B", redirectUri: "http://localhost:51000/callback", codeVerifier: rfcCodeVerifier},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			authorizationCode := domains.NewConnectorAuthorizationCodeDomain(entities.ConnectorAuthorizationCode{
				ConnectorClientIdentifier: "client-A", RedirectUri: "http://localhost:51000/callback",
				CodeChallenge: rfcCodeChallenge, Resource: testCase.resource,
			})
			exchange, err := domains.NewConnectorAuthorizationCodeExchangeDomain(dto.ConnectorAuthorizationCodeExchangeDto{
				Code: "the-code", ClientIdentifier: testCase.clientIdentifier, RedirectUri: testCase.redirectUri, CodeVerifier: testCase.codeVerifier,
			})
			require.NoError(t, err)

			assert.Equal(t, testCase.accepted, authorizationCode.Accepts(exchange))
		})
	}
}

func TestConnectorAuthorizationCodeExpiresAfterFiveMinutes(t *testing.T) {
	testCases := []struct {
		name     string
		issuedAt time.Time
		expired  bool
	}{
		{name: "four minutes old", issuedAt: connectorRuleMoment.Add(-4 * time.Minute), expired: false},
		{name: "exactly five minutes old", issuedAt: connectorRuleMoment.Add(-5 * time.Minute), expired: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			authorizationCode := domains.NewConnectorAuthorizationCodeDomain(entities.ConnectorAuthorizationCode{
				ExpiresAt: testCase.issuedAt.Add(5 * time.Minute),
			})

			assert.Equal(t, testCase.expired, authorizationCode.Expired(connectorRuleMoment))
		})
	}
}

func TestConnectorAuthorizationCodeOpensAChainRememberingTheConnectorAndAudience(t *testing.T) {
	session := domains.NewConnectorAuthorizationCodeDomain(entities.ConnectorAuthorizationCode{
		UserID: 7, ConnectorClientIdentifier: "client-A", Resource: "https://mcp.example.com/mcp",
	}).ToSession("refresh-digest", connectorRuleMoment, 30*24*time.Hour)

	assert.Equal(t, user.Session{
		UserID:                    7,
		ChainID:                   "refresh-digest",
		RefreshTokenDigest:        "refresh-digest",
		ExpiresAt:                 connectorRuleMoment.Add(30 * 24 * time.Hour),
		ConnectorClientIdentifier: "client-A",
		Audience:                  "https://mcp.example.com/mcp",
	}, session)
}

func TestSessionDomainRenewsOnlyThroughTheChannelThatOpenedIt(t *testing.T) {
	testCases := []struct {
		name                      string
		sessionClientIdentifier   string
		presentedClientIdentifier string
		held                      bool
	}{
		{name: "web session renewed on the web", held: true},
		{name: "connector session renewed by its connector", sessionClientIdentifier: "client-A", presentedClientIdentifier: "client-A", held: true},
		{name: "connector session renewed on the web", sessionClientIdentifier: "client-A", held: false},
		{name: "connector session renewed by another connector", sessionClientIdentifier: "client-A", presentedClientIdentifier: "client-B", held: false},
		{name: "web session renewed by a connector", presentedClientIdentifier: "client-A", held: false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			session := user.NewSessionDomain(user.Session{ConnectorClientIdentifier: testCase.sessionClientIdentifier})

			assert.Equal(t, testCase.held, session.HeldBy(testCase.presentedClientIdentifier))
		})
	}
}

func TestSessionDomainCarriesTheConnectorAndAudienceIntoTheRenewedSession(t *testing.T) {
	renewed := user.NewSessionDomain(user.Session{
		UserID: 7, ChainID: "chain-1", ConnectorClientIdentifier: "client-A", Audience: "https://mcp.example.com/mcp",
	}).Renewed("next-digest", connectorRuleMoment, time.Hour)

	assert.Equal(t, "client-A", renewed.ConnectorClientIdentifier)
	assert.Equal(t, "https://mcp.example.com/mcp", renewed.Audience)
}

func TestConnectorResourceMustBeAnAbsoluteSecureAddress(t *testing.T) {
	testCases := []struct {
		name     string
		resource string
		accepted bool
	}{
		{name: "the hosted connector server", resource: "https://trading-mcp.coding-afternoon.com/mcp", accepted: true},
		{name: "a loopback name over plain http", resource: "http://localhost:8787/mcp", accepted: true},
		{name: "a loopback address over plain http", resource: "http://127.0.0.1:8787/mcp", accepted: true},
		{name: "a new-style loopback address over plain http", resource: "http://[::1]:8787/mcp", accepted: true},
		{name: "a bare name", resource: "trading-mcp"},
		{name: "a path only", resource: "/mcp"},
		{name: "a reachable host over plain http", resource: "http://trading-mcp.example.com/mcp"},
		{name: "a fragment", resource: "https://trading-mcp.example.com/mcp#part"},
		{name: "an empty fragment", resource: "https://trading-mcp.example.com/mcp#"},
		{name: "a query", resource: "https://trading-mcp.example.com/mcp?tenant=x"},
		{name: "credentials", resource: "https://someone:secret@example.com/mcp"},
		{name: "another scheme", resource: "ftp://example.com/mcp"},
		{name: "no host", resource: "https:///mcp"},
		{name: "unparsable", resource: "https://exa mple.com/%zz"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := domains.NewConnectorResourceDomain(testCase.resource)

			if testCase.accepted {
				assert.NoError(t, err)
				return
			}
			assert.ErrorIs(t, err, domains.ErrConnectorResourceInvalid)
		})
	}
}

func TestConnectorAuthorizationStartSendsAMalformedResourceBackAsAnInvalidTarget(t *testing.T) {
	redirectUri, err := domains.NewConnectorRedirectUriDomain("http://localhost:33418/callback", nil)
	require.NoError(t, err)

	refusal, refused := domains.NewConnectorAuthorizationStartDomain(dto.ConnectorAuthorizationStartDto{
		ResponseType: "code", CodeChallenge: rfcCodeChallenge, CodeChallengeMethod: "S256", State: "s1",
		Resource: "http://trading-mcp.example.com/mcp",
	}, redirectUri).RefusalRedirect()

	assert.True(t, refused)
	assert.Equal(t, "http://localhost:33418/callback?"+url.Values{
		"error":             {"invalid_target"},
		"error_description": {domains.ErrConnectorResourceInvalid.Error()},
		"state":             {"s1"},
	}.Encode(), refusal.RedirectTo)
}

func TestConnectorAccessTokenClaimsCarryTheAudienceAndTheConnector(t *testing.T) {
	expiresAt := connectorRuleMoment.Add(15 * time.Minute)
	expected := user.AccessTokenClaimsVo{
		UserID: 7, Audience: "https://mcp.example.com/mcp", ConnectorClientIdentifier: "client-A", ExpiresAt: expiresAt,
	}

	fromCode := domains.NewConnectorAuthorizationCodeDomain(entities.ConnectorAuthorizationCode{
		UserID: 7, ConnectorClientIdentifier: "client-A", Resource: "https://mcp.example.com/mcp",
	}).ToAccessTokenClaims(expiresAt)
	fromSession := user.NewSessionDomain(user.Session{
		UserID: 7, ConnectorClientIdentifier: "client-A", Audience: "https://mcp.example.com/mcp",
	}).ToAccessTokenClaims(expiresAt)

	assert.Equal(t, expected, fromCode)
	assert.Equal(t, expected, fromSession)
}

func TestSessionDomainSpotsAConnectorChainWithoutAudience(t *testing.T) {
	testCases := []struct {
		name                    string
		sessionClientIdentifier string
		audience                string
		withoutAudience         bool
	}{
		{name: "web session", withoutAudience: false},
		{name: "connector session with audience", sessionClientIdentifier: "client-A", audience: "https://mcp.example.com/mcp", withoutAudience: false},
		{name: "connector session without audience", sessionClientIdentifier: "client-A", withoutAudience: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			session := user.NewSessionDomain(user.Session{
				ConnectorClientIdentifier: testCase.sessionClientIdentifier, Audience: testCase.audience,
			})

			assert.Equal(t, testCase.withoutAudience, session.ConnectorWithoutAudience())
		})
	}
}
