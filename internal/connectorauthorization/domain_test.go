package connectorauthorization

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/user"
)

var connectorRuleMoment = time.Date(2026, 9, 27, 8, 0, 0, 0, time.UTC)

var trustedRedirectUris = []string{"https://claude.ai/api/mcp/auth_callback"}

const (
	rfcCodeVerifier  = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	rfcCodeChallenge = "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
)

func TestConnectorClientRegistrationDomain_AcceptsLoopbackHttpAndTrustedHttpsAddresses(t *testing.T) {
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
		{name: "a trusted callback with another path", redirectUris: []string{"https://claude.ai/api/mcp/other"}, expectedError: ErrConnectorRedirectUriInvalid},
		{name: "a trusted callback with a port", redirectUris: []string{"https://claude.ai:8443/api/mcp/auth_callback"}, expectedError: ErrConnectorRedirectUriInvalid},
		{name: "a trusted callback over plain http", redirectUris: []string{"http://claude.ai/api/mcp/auth_callback"}, expectedError: ErrConnectorRedirectUriInvalid},
		{name: "a trusted callback with a query", redirectUris: []string{"https://claude.ai/api/mcp/auth_callback?x=1"}, expectedError: ErrConnectorRedirectUriInvalid},
		{name: "a public site", redirectUris: []string{"https://evil.example.com/cb"}, expectedError: ErrConnectorRedirectUriInvalid},
		{name: "loopback over https", redirectUris: []string{"https://localhost:33418/callback"}, expectedError: ErrConnectorRedirectUriInvalid},
		{name: "a plain http public host", redirectUris: []string{"http://example.com/cb"}, expectedError: ErrConnectorRedirectUriInvalid},
		{name: "no address at all", redirectUris: nil, expectedError: ErrConnectorRedirectUriInvalid},
		{name: "a fragment", redirectUris: []string{"http://localhost:1/cb#frag"}, expectedError: ErrConnectorRedirectUriInvalid},
		{name: "an empty fragment", redirectUris: []string{"http://localhost:1/cb#"}, expectedError: ErrConnectorRedirectUriInvalid},
		{name: "credentials in the address", redirectUris: []string{"http://user@localhost/cb"}, expectedError: ErrConnectorRedirectUriInvalid},
		{name: "an unparseable address", redirectUris: []string{"http://localhost:port/cb"}, expectedError: ErrConnectorRedirectUriInvalid},
		{name: "an overlong address", redirectUris: []string{"http://localhost/" + strings.Repeat("a", 2048)}, expectedError: ErrConnectorRedirectUriInvalid},
		{name: "one bad among good", redirectUris: []string{"http://localhost/cb", "https://evil.example.com"}, expectedError: ErrConnectorRedirectUriInvalid},
		{
			name:          "eleven addresses",
			redirectUris:  []string{"http://localhost/1", "http://localhost/2", "http://localhost/3", "http://localhost/4", "http://localhost/5", "http://localhost/6", "http://localhost/7", "http://localhost/8", "http://localhost/9", "http://localhost/10", "http://localhost/11"},
			expectedError: ErrConnectorRedirectUriInvalid,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := NewConnectorClientRegistrationDomain(
				ConnectorClientRegistrationDto{RedirectUris: testCase.redirectUris}, trustedRedirectUris)

			if testCase.expectedError == nil {
				assert.NoError(t, err)
				return
			}
			assert.ErrorIs(t, err, testCase.expectedError)
		})
	}
}

func TestConnectorClientRegistrationDomain_AcceptsTrustedRedirectUriPrefixes(t *testing.T) {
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
		{name: "bare prefix without trailing segment", redirectUri: "https://oauth-redirect.googleusercontent.com/r/", expectedError: ErrConnectorRedirectUriInvalid},
		{name: "same host with no path", redirectUri: "https://oauth-redirect.googleusercontent.com", expectedError: ErrConnectorRedirectUriInvalid},
		{name: "same host with different path", redirectUri: "https://oauth-redirect.googleusercontent.com/other/abc", expectedError: ErrConnectorRedirectUriInvalid},
		{name: "unexpected custom port", redirectUri: "https://oauth-redirect.googleusercontent.com:8443/r/abc", expectedError: ErrConnectorRedirectUriInvalid},
		{name: "missing port against explicit-port prefix", redirectUri: "https://example.com/r/abc", expectedError: ErrConnectorRedirectUriInvalid},
		{name: "plain http scheme against https prefix", redirectUri: "http://oauth-redirect.googleusercontent.com/r/abc", expectedError: ErrConnectorRedirectUriInvalid},
		{name: "prefix match with query parameters", redirectUri: "https://oauth-redirect.googleusercontent.com/r/abc?x=1", expectedError: ErrConnectorRedirectUriInvalid},
		{name: "prefix match with bare question mark", redirectUri: "https://oauth-redirect.googleusercontent.com/r/abc?", expectedError: ErrConnectorRedirectUriInvalid},
		{name: "parent traversal segment", redirectUri: "https://oauth-redirect.googleusercontent.com/r/../other", expectedError: ErrConnectorRedirectUriInvalid},
		{name: "current-directory dot segment", redirectUri: "https://oauth-redirect.googleusercontent.com/r/./abc", expectedError: ErrConnectorRedirectUriInvalid},
		{name: "lowercase percent-encoded parent traversal", redirectUri: "https://oauth-redirect.googleusercontent.com/r/%2e%2e/other", expectedError: ErrConnectorRedirectUriInvalid},
		{name: "uppercase percent-encoded dot", redirectUri: "https://oauth-redirect.googleusercontent.com/r/%2E/abc", expectedError: ErrConnectorRedirectUriInvalid},
		{name: "empty path segment", redirectUri: "https://oauth-redirect.googleusercontent.com/r/a//b", expectedError: ErrConnectorRedirectUriInvalid},
		{name: "trailing slash in suffix", redirectUri: "https://oauth-redirect.googleusercontent.com/r/abc/", expectedError: ErrConnectorRedirectUriInvalid},
		{name: "raw backslash in suffix", redirectUri: `https://oauth-redirect.googleusercontent.com/r/a\b`, expectedError: ErrConnectorRedirectUriInvalid},
		{name: "lowercase percent-encoded slash", redirectUri: "https://oauth-redirect.googleusercontent.com/r/a%2fb", expectedError: ErrConnectorRedirectUriInvalid},
		{name: "uppercase percent-encoded slash", redirectUri: "https://oauth-redirect.googleusercontent.com/r/a%2Fb", expectedError: ErrConnectorRedirectUriInvalid},
		{name: "percent-encoded backslash", redirectUri: "https://oauth-redirect.googleusercontent.com/r/a%5cb", expectedError: ErrConnectorRedirectUriInvalid},
		{name: "percent-encoded slash disguised by unencoded pipe", redirectUri: "https://oauth-redirect.googleusercontent.com/r%2fother|x", expectedError: ErrConnectorRedirectUriInvalid},
		{name: "percent-encoded slash disguised by raw space", redirectUri: "https://oauth-redirect.googleusercontent.com/r/a%2fb c", expectedError: ErrConnectorRedirectUriInvalid},
		{name: "percent-encoded dot disguised by unencoded pipe", redirectUri: "https://oauth-redirect.googleusercontent.com/r/foo%2e|x", expectedError: ErrConnectorRedirectUriInvalid},
		{name: "unencoded pipe in suffix that escapes differently", redirectUri: "https://oauth-redirect.googleusercontent.com/r/a|b", expectedError: ErrConnectorRedirectUriInvalid},
		{name: "fixed address with trailing slash does not act as prefix", redirectUri: "https://claude.ai/api/mcp/auth_callback/extra", expectedError: ErrConnectorRedirectUriInvalid},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			registration, err := NewConnectorClientRegistrationDomain(
				ConnectorClientRegistrationDto{RedirectUris: []string{testCase.redirectUri}},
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

func TestConnectorClientRegistrationDomain_IgnoresMalformedTrustedRedirectUriPrefixes(t *testing.T) {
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
			expectedError: ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "plain http prefix with http redirect",
			trustedUris:   []string{"http://example.com/r/*"},
			redirectUri:   "http://example.com/r/abc",
			expectedError: ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "plain http prefix with https redirect",
			trustedUris:   []string{"http://example.com/r/*"},
			redirectUri:   "https://example.com/r/abc",
			expectedError: ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "asterisk without preceding slash",
			trustedUris:   []string{"https://example.com/r*"},
			redirectUri:   "https://example.com/r/abc",
			expectedError: ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "asterisk without preceding slash matching sibling path",
			trustedUris:   []string{"https://example.com/r*"},
			redirectUri:   "https://example.com/rabc",
			expectedError: ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "asterisk in middle of path",
			trustedUris:   []string{"https://example.com/*/cb"},
			redirectUri:   "https://example.com/a/cb",
			expectedError: ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "multiple asterisks",
			trustedUris:   []string{"https://example.com/r/*/*"},
			redirectUri:   "https://example.com/r/*/b",
			expectedError: ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "prefix rule with credentials",
			trustedUris:   []string{"https://user@example.com/r/*"},
			redirectUri:   "https://example.com/r/abc",
			expectedError: ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "prefix rule with query before wildcard",
			trustedUris:   []string{"https://example.com/r/?a=1/*"},
			redirectUri:   "https://example.com/r/abc",
			expectedError: ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "prefix rule with query after wildcard",
			trustedUris:   []string{"https://example.com/r/*?a=1"},
			redirectUri:   "https://example.com/r/abc",
			expectedError: ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "prefix rule with fragment before wildcard",
			trustedUris:   []string{"https://example.com/r/#f/*"},
			redirectUri:   "https://example.com/r/abc",
			expectedError: ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "prefix rule with fragment after wildcard",
			trustedUris:   []string{"https://example.com/r/*#f"},
			redirectUri:   "https://example.com/r/abc",
			expectedError: ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "unparseable prefix rule",
			trustedUris:   []string{"https://example.com:badport/r/*"},
			redirectUri:   "https://example.com/r/abc",
			expectedError: ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "prefix rule with empty host",
			trustedUris:   []string{"https:///r/*"},
			redirectUri:   "https:///r/abc",
			expectedError: ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "prefix rule with traversal in path",
			trustedUris:   []string{"https://example.com/r/../*"},
			redirectUri:   "https://example.com/r/../abc",
			expectedError: ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "prefix rule with empty path segment",
			trustedUris:   []string{"https://example.com/r//a/*"},
			redirectUri:   "https://example.com/r//a/abc",
			expectedError: ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "prefix rule with encoded slash",
			trustedUris:   []string{"https://example.com/r%2fa/*"},
			redirectUri:   "https://example.com/r%2fa/abc",
			expectedError: ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "prefix rule with encoded slash disguised by unencoded pipe",
			trustedUris:   []string{"https://example.com/r%2fa|b/*"},
			redirectUri:   "https://example.com/r/a%7Cb/abc",
			expectedError: ErrConnectorRedirectUriInvalid,
		},
		{
			name:          "prefix rule with backslash",
			trustedUris:   []string{`https://example.com/r\a/*`},
			redirectUri:   "https://example.com/r%5Ca/abc",
			expectedError: ErrConnectorRedirectUriInvalid,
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
			_, err := NewConnectorClientRegistrationDomain(
				ConnectorClientRegistrationDto{RedirectUris: []string{testCase.redirectUri}},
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

func TestConnectorClientDomain_MatchesPrefixRegisteredAddressOnlyVerbatim(t *testing.T) {
	trustedUris := []string{"https://oauth-redirect.googleusercontent.com/r/*"}
	connectorClient := NewConnectorClientDomain(ConnectorClient{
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
			assert.ErrorIs(t, err, ErrConnectorRedirectUriNotRegistered)
		})
	}
}

func TestConnectorAuthorizationRequestDomain_RevalidatesTrustedPrefixOnDecision(t *testing.T) {
	prefixTrusted := []string{"https://oauth-redirect.googleusercontent.com/r/*"}
	prefixRemoved := []string{"https://claude.ai/api/mcp/auth_callback"}

	testCases := []struct {
		name          string
		trustedUris   []string
		decide        func(authorizationRequest ConnectorAuthorizationRequestDomain) (ConnectorAuthorizationRedirectDto, error)
		expectedUrl   string
		expectedError error
	}{
		{
			name:        "approved while prefix is trusted",
			trustedUris: prefixTrusted,
			decide: func(authorizationRequest ConnectorAuthorizationRequestDomain) (ConnectorAuthorizationRedirectDto, error) {
				return authorizationRequest.ApprovalRedirect("the-code")
			},
			expectedUrl: "https://oauth-redirect.googleusercontent.com/r/connector-a?code=the-code&state=abc",
		},
		{
			name:        "denied while prefix is trusted",
			trustedUris: prefixTrusted,
			decide: func(authorizationRequest ConnectorAuthorizationRequestDomain) (ConnectorAuthorizationRedirectDto, error) {
				return authorizationRequest.DenialRedirect()
			},
			expectedUrl: "https://oauth-redirect.googleusercontent.com/r/connector-a?error=access_denied&state=abc",
		},
		{
			name:        "approved after prefix is removed from trusted list",
			trustedUris: prefixRemoved,
			decide: func(authorizationRequest ConnectorAuthorizationRequestDomain) (ConnectorAuthorizationRedirectDto, error) {
				return authorizationRequest.ApprovalRedirect("the-code")
			},
			expectedError: ErrConnectorRedirectUriInvalid,
		},
		{
			name:        "denied after prefix is removed from trusted list",
			trustedUris: prefixRemoved,
			decide: func(authorizationRequest ConnectorAuthorizationRequestDomain) (ConnectorAuthorizationRedirectDto, error) {
				return authorizationRequest.DenialRedirect()
			},
			expectedError: ErrConnectorRedirectUriInvalid,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			redirect, err := testCase.decide(NewConnectorAuthorizationRequestDomain(
				ConnectorAuthorizationRequest{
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

func TestConnectorClientRegistrationDomain_RefusesMetadataANoSecretConnectorCannotUse(t *testing.T) {
	testCases := []struct {
		name            string
		registrationDto ConnectorClientRegistrationDto
		expectedError   error
	}{
		{name: "a secret-based auth method", registrationDto: ConnectorClientRegistrationDto{TokenEndpointAuthMethod: "client_secret_basic"}, expectedError: ErrConnectorClientMetadataInvalid},
		{name: "auth method none given explicitly", registrationDto: ConnectorClientRegistrationDto{TokenEndpointAuthMethod: "none"}},
		{name: "the two supported grants", registrationDto: ConnectorClientRegistrationDto{GrantTypes: []string{"authorization_code", "refresh_token"}, ResponseTypes: []string{"code"}}},
		{name: "an unsupported grant", registrationDto: ConnectorClientRegistrationDto{GrantTypes: []string{"client_credentials"}}, expectedError: ErrConnectorClientMetadataInvalid},
		{name: "an unsupported response type", registrationDto: ConnectorClientRegistrationDto{ResponseTypes: []string{"token"}}, expectedError: ErrConnectorClientMetadataInvalid},
		{name: "a 128-character name", registrationDto: ConnectorClientRegistrationDto{ClientName: strings.Repeat("名", 128)}},
		{name: "a 129-character name", registrationDto: ConnectorClientRegistrationDto{ClientName: strings.Repeat("名", 129)}, expectedError: ErrConnectorClientMetadataInvalid},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			registrationDto := testCase.registrationDto
			registrationDto.RedirectUris = []string{"http://localhost:33418/callback"}

			_, err := NewConnectorClientRegistrationDomain(registrationDto, nil)

			if testCase.expectedError == nil {
				assert.NoError(t, err)
				return
			}
			assert.ErrorIs(t, err, testCase.expectedError)
		})
	}
}

func TestConnectorClientRegistrationDomain_NamesAnUnnamedConnector(t *testing.T) {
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
			registration, err := NewConnectorClientRegistrationDomain(ConnectorClientRegistrationDto{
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

func TestConnectorClientDomain_RecognisesItsAddressesIgnoringOnlyALoopbackPort(t *testing.T) {
	connectorClient := NewConnectorClientDomain(ConnectorClient{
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
			assert.ErrorIs(t, err, ErrConnectorRedirectUriNotRegistered)
		})
	}
}

func TestConnectorAuthorizationStartDomain_SendsIncompleteRequestsBackToTheConnector(t *testing.T) {
	complete := ConnectorAuthorizationStartDto{
		ResponseType: "code", ClientIdentifier: "client-A", RedirectUri: "http://localhost:51000/callback",
		CodeChallenge: rfcCodeChallenge, CodeChallengeMethod: "S256", State: "abc",
		Resource: "https://trading-mcp.coding-afternoon.com/mcp",
	}

	testCases := []struct {
		name             string
		change           func(startDto *ConnectorAuthorizationStartDto)
		refused          bool
		expectedRedirect string
	}{
		{name: "complete", change: func(*ConnectorAuthorizationStartDto) {}},
		{
			name:    "no challenge",
			change:  func(startDto *ConnectorAuthorizationStartDto) { startDto.CodeChallenge = "" },
			refused: true, expectedRedirect: "error=invalid_request",
		},
		{
			name:    "plain challenge method",
			change:  func(startDto *ConnectorAuthorizationStartDto) { startDto.CodeChallengeMethod = "plain" },
			refused: true, expectedRedirect: "error=invalid_request",
		},
		{
			name:    "not asking for a code",
			change:  func(startDto *ConnectorAuthorizationStartDto) { startDto.ResponseType = "token" },
			refused: true, expectedRedirect: "error=invalid_request",
		},
		{
			name: "an overlong state",
			change: func(startDto *ConnectorAuthorizationStartDto) {
				startDto.State = strings.Repeat("s", 2049)
			},
			refused: true, expectedRedirect: "error=invalid_request",
		},
		{
			name: "an overlong challenge",
			change: func(startDto *ConnectorAuthorizationStartDto) {
				startDto.CodeChallenge = strings.Repeat("c", 129)
			},
			refused: true, expectedRedirect: "error=invalid_request",
		},
		{
			name:    "a challenge one character short",
			change:  func(startDto *ConnectorAuthorizationStartDto) { startDto.CodeChallenge = strings.Repeat("c", 42) },
			refused: true, expectedRedirect: "error=invalid_request",
		},
		{
			name:    "a challenge one character long",
			change:  func(startDto *ConnectorAuthorizationStartDto) { startDto.CodeChallenge = strings.Repeat("c", 44) },
			refused: true, expectedRedirect: "error=invalid_request",
		},
		{
			name: "a challenge in padded standard base64",
			change: func(startDto *ConnectorAuthorizationStartDto) {
				startDto.CodeChallenge = strings.Repeat("c", 41) + "+="
			},
			refused: true, expectedRedirect: "error=invalid_request",
		},
		{
			name: "a base64url challenge of 43 characters",
			change: func(startDto *ConnectorAuthorizationStartDto) {
				startDto.CodeChallenge = strings.Repeat("A", 41) + "-_"
			},
		},
		{
			name: "an overlong resource",
			change: func(startDto *ConnectorAuthorizationStartDto) {
				startDto.Resource = strings.Repeat("r", 2049)
			},
			refused: true, expectedRedirect: "error=invalid_request",
		},
		{
			name:    "no resource",
			change:  func(startDto *ConnectorAuthorizationStartDto) { startDto.Resource = "" },
			refused: true, expectedRedirect: "error=invalid_request&error_description=%E7%BC%BA%E5%B0%91%E5%B0%8D%E8%B1%A1%E6%9C%8D%E5%8B%99%EF%BC%88resource%EF%BC%89&state=abc",
		},
		{
			name:   "a loopback resource over plain http",
			change: func(startDto *ConnectorAuthorizationStartDto) { startDto.Resource = "http://localhost:8787/mcp" },
		},
		{
			name:    "a malformed resource",
			change:  func(startDto *ConnectorAuthorizationStartDto) { startDto.Resource = "trading-mcp" },
			refused: true, expectedRedirect: "error=invalid_target",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			startDto := complete
			testCase.change(&startDto)
			redirectUri, err := NewConnectorRedirectUriDomain(startDto.RedirectUri, nil)
			require.NoError(t, err)

			refusal, refused := NewConnectorAuthorizationStartDomain(startDto, redirectUri).RefusalRedirect()

			assert.Equal(t, testCase.refused, refused)
			if testCase.refused {
				assert.True(t, strings.HasPrefix(refusal.RedirectTo, "http://localhost:51000/callback?"))
				assert.Contains(t, refusal.RedirectTo, testCase.expectedRedirect)
			}
		})
	}
}

func TestConnectorAuthorizationStartDomain_EchoesTheStateOnlyWhenGiven(t *testing.T) {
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
			redirectUri, err := NewConnectorRedirectUriDomain("http://localhost:33418/callback", nil)
			require.NoError(t, err)

			refusal, _ := NewConnectorAuthorizationStartDomain(
				ConnectorAuthorizationStartDto{ResponseType: "code", State: testCase.state}, redirectUri,
			).RefusalRedirect()

			if testCase.expected == "" {
				assert.NotContains(t, refusal.RedirectTo, "state=")
				return
			}
			assert.Contains(t, refusal.RedirectTo, testCase.expected)
		})
	}
}

func TestConnectorAuthorizationStartDomain_RecordsTheRequestAsSent(t *testing.T) {
	redirectUri, err := NewConnectorRedirectUriDomain("http://localhost:51000/callback", nil)
	require.NoError(t, err)

	authorizationRequest := NewConnectorAuthorizationStartDomain(ConnectorAuthorizationStartDto{
		ResponseType: "code", ClientIdentifier: "client-A", RedirectUri: "http://localhost:51000/callback",
		CodeChallenge: rfcCodeChallenge, CodeChallengeMethod: "S256", State: "abc", Resource: "https://mcp.example.com/mcp",
	}, redirectUri).ToEntity("request-1", connectorRuleMoment, 10*time.Minute)

	assert.Equal(t, ConnectorAuthorizationRequest{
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

func TestConnectorAuthorizationRequestDomain_IsOpenUntilItExpiresOrIsDecided(t *testing.T) {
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
			authorizationRequest := NewConnectorAuthorizationRequestDomain(ConnectorAuthorizationRequest{
				ExpiresAt: testCase.createdAt.Add(10 * time.Minute),
				DecidedAt: testCase.decidedAt,
				Resource:  testCase.resource,
			}, nil)

			assert.Equal(t, testCase.open, authorizationRequest.IsOpen(connectorRuleMoment))
		})
	}
}

func TestConnectorAuthorizationRequestDomain_SendsTheBrowserBackWithTheDecision(t *testing.T) {
	testCases := []struct {
		name        string
		redirectUri string
		state       string
		decide      func(authorizationRequest ConnectorAuthorizationRequestDomain) (ConnectorAuthorizationRedirectDto, error)
		expected    string
	}{
		{
			name:        "approved to a trusted hosted callback",
			redirectUri: "https://claude.ai/api/mcp/auth_callback",
			state:       "abc",
			decide: func(authorizationRequest ConnectorAuthorizationRequestDomain) (ConnectorAuthorizationRedirectDto, error) {
				return authorizationRequest.ApprovalRedirect("the-code")
			},
			expected: "https://claude.ai/api/mcp/auth_callback?code=the-code&state=abc",
		},
		{
			name:        "approved",
			redirectUri: "http://localhost:51000/callback",
			state:       "abc",
			decide: func(authorizationRequest ConnectorAuthorizationRequestDomain) (ConnectorAuthorizationRedirectDto, error) {
				return authorizationRequest.ApprovalRedirect("the-code")
			},
			expected: "http://localhost:51000/callback?code=the-code&state=abc",
		},
		{
			name:        "denied",
			redirectUri: "http://localhost:51000/callback",
			state:       "abc",
			decide: func(authorizationRequest ConnectorAuthorizationRequestDomain) (ConnectorAuthorizationRedirectDto, error) {
				return authorizationRequest.DenialRedirect()
			},
			expected: "http://localhost:51000/callback?error=access_denied&state=abc",
		},
		{
			name:        "denied without state",
			redirectUri: "http://localhost:51000/callback",
			decide: func(authorizationRequest ConnectorAuthorizationRequestDomain) (ConnectorAuthorizationRedirectDto, error) {
				return authorizationRequest.DenialRedirect()
			},
			expected: "http://localhost:51000/callback?error=access_denied",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			redirect, err := testCase.decide(NewConnectorAuthorizationRequestDomain(ConnectorAuthorizationRequest{
				RedirectUri: testCase.redirectUri, State: testCase.state,
			}, trustedRedirectUris))

			require.NoError(t, err)
			assert.Equal(t, testCase.expected, redirect.RedirectTo)
		})
	}
}

func TestConnectorAuthorizationRequestDomain_RefusesToRedirectToAStoredUntrustedAddress(t *testing.T) {
	_, err := NewConnectorAuthorizationRequestDomain(ConnectorAuthorizationRequest{
		RedirectUri: "https://evil.example.com/cb",
	}, trustedRedirectUris).DenialRedirect()

	assert.ErrorIs(t, err, ErrConnectorRedirectUriInvalid)
}

func TestConnectorAuthorizationRequestDomain_BindsTheCodeToEverythingItWasAskedWith(t *testing.T) {
	authorizationCode := NewConnectorAuthorizationRequestDomain(ConnectorAuthorizationRequest{
		ConnectorClientIdentifier: "client-A", RedirectUri: "http://localhost:51000/callback",
		CodeChallenge: rfcCodeChallenge, Resource: "https://mcp.example.com/mcp",
	}, nil).ToAuthorizationCode(7, "code-digest", connectorRuleMoment, 5*time.Minute)

	assert.Equal(t, ConnectorAuthorizationCode{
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

func TestConnectorAuthorizationCodeExchangeDomain_NeedsEveryField(t *testing.T) {
	complete := ConnectorAuthorizationCodeExchangeDto{
		Code: "the-code", RedirectUri: "http://localhost:51000/callback", ClientIdentifier: "client-A", CodeVerifier: rfcCodeVerifier,
	}

	testCases := []struct {
		name   string
		change func(exchangeDto *ConnectorAuthorizationCodeExchangeDto)
		valid  bool
	}{
		{name: "complete", change: func(*ConnectorAuthorizationCodeExchangeDto) {}, valid: true},
		{name: "no code", change: func(exchangeDto *ConnectorAuthorizationCodeExchangeDto) { exchangeDto.Code = "" }},
		{name: "no verifier", change: func(exchangeDto *ConnectorAuthorizationCodeExchangeDto) { exchangeDto.CodeVerifier = "" }},
		{name: "no redirect address", change: func(exchangeDto *ConnectorAuthorizationCodeExchangeDto) { exchangeDto.RedirectUri = "" }},
		{name: "no client", change: func(exchangeDto *ConnectorAuthorizationCodeExchangeDto) { exchangeDto.ClientIdentifier = "" }},
		{name: "a verifier of 42 characters", change: func(exchangeDto *ConnectorAuthorizationCodeExchangeDto) {
			exchangeDto.CodeVerifier = strings.Repeat("v", 42)
		}},
		{name: "a verifier of 43 characters", valid: true, change: func(exchangeDto *ConnectorAuthorizationCodeExchangeDto) {
			exchangeDto.CodeVerifier = strings.Repeat("v", 43)
		}},
		{name: "a verifier of 128 characters", valid: true, change: func(exchangeDto *ConnectorAuthorizationCodeExchangeDto) {
			exchangeDto.CodeVerifier = strings.Repeat("v", 128)
		}},
		{name: "a verifier of 129 characters", change: func(exchangeDto *ConnectorAuthorizationCodeExchangeDto) {
			exchangeDto.CodeVerifier = strings.Repeat("v", 129)
		}},
		{name: "a verifier using every unreserved character", valid: true, change: func(exchangeDto *ConnectorAuthorizationCodeExchangeDto) {
			exchangeDto.CodeVerifier = "AZaz09-._~" + strings.Repeat("v", 33)
		}},
		{name: "a verifier with a reserved character", change: func(exchangeDto *ConnectorAuthorizationCodeExchangeDto) {
			exchangeDto.CodeVerifier = strings.Repeat("v", 42) + "+"
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			exchangeDto := complete
			testCase.change(&exchangeDto)

			_, err := NewConnectorAuthorizationCodeExchangeDomain(exchangeDto)

			if testCase.valid {
				assert.NoError(t, err)
				return
			}
			assert.ErrorIs(t, err, ErrConnectorTokenRequestInvalid)
		})
	}
}

func TestConnectorAuthorizationCode_AcceptsOnlyItsOwnConnectorAddressAndVerifier(t *testing.T) {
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
			authorizationCode := ConnectorAuthorizationCode{
				ConnectorClientIdentifier: "client-A", RedirectUri: "http://localhost:51000/callback",
				CodeChallenge: rfcCodeChallenge, Resource: testCase.resource,
			}.ToDomain()
			exchange, err := NewConnectorAuthorizationCodeExchangeDomain(ConnectorAuthorizationCodeExchangeDto{
				Code: "the-code", ClientIdentifier: testCase.clientIdentifier, RedirectUri: testCase.redirectUri, CodeVerifier: testCase.codeVerifier,
			})
			require.NoError(t, err)

			assert.Equal(t, testCase.accepted, authorizationCode.CanBeExchangedBy(exchange))
		})
	}
}

func TestConnectorAuthorizationCode_ExpiresAfterFiveMinutes(t *testing.T) {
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
			authorizationCode := ConnectorAuthorizationCode{
				ExpiresAt: testCase.issuedAt.Add(5 * time.Minute),
			}.ToDomain()

			assert.Equal(t, testCase.expired, authorizationCode.IsExpired(connectorRuleMoment))
		})
	}
}

func TestConnectorAuthorizationCode_OpensAChainRememberingTheConnectorAndAudience(t *testing.T) {
	session := ConnectorAuthorizationCode{
		UserID: 7, ConnectorClientIdentifier: "client-A", Resource: "https://mcp.example.com/mcp",
	}.ToDomain().ToSession("refresh-digest", connectorRuleMoment, 30*24*time.Hour)

	assert.Equal(t, user.Session{
		UserID:                    7,
		ChainID:                   "refresh-digest",
		RefreshTokenDigest:        "refresh-digest",
		ExpiresAt:                 connectorRuleMoment.Add(30 * 24 * time.Hour),
		ConnectorClientIdentifier: "client-A",
		Audience:                  "https://mcp.example.com/mcp",
	}, session)
}

func TestSessionDomain_RenewsOnlyThroughTheChannelThatOpenedIt(t *testing.T) {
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
			session := user.Session{ConnectorClientIdentifier: testCase.sessionClientIdentifier}.ToDomain()

			assert.Equal(t, testCase.held, session.IsHeldBy(testCase.presentedClientIdentifier))
		})
	}
}

func TestSessionDomain_CarriesTheConnectorAndAudienceIntoTheRenewedSession(t *testing.T) {
	renewed := user.Session{
		UserID: 7, ChainID: "chain-1", ConnectorClientIdentifier: "client-A", Audience: "https://mcp.example.com/mcp",
	}.ToDomain().Renewed("next-digest", connectorRuleMoment, time.Hour)

	assert.Equal(t, "client-A", renewed.ConnectorClientIdentifier)
	assert.Equal(t, "https://mcp.example.com/mcp", renewed.Audience)
}

func TestConnectorResourceDomain_MustBeAnAbsoluteSecureAddress(t *testing.T) {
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
			_, err := NewConnectorResourceDomain(testCase.resource)

			if testCase.accepted {
				assert.NoError(t, err)
				return
			}
			assert.ErrorIs(t, err, ErrConnectorResourceInvalid)
		})
	}
}

func TestConnectorAuthorizationStartDomain_SendsAMalformedResourceBackAsAnInvalidTarget(t *testing.T) {
	redirectUri, err := NewConnectorRedirectUriDomain("http://localhost:33418/callback", nil)
	require.NoError(t, err)

	refusal, refused := NewConnectorAuthorizationStartDomain(ConnectorAuthorizationStartDto{
		ResponseType: "code", CodeChallenge: rfcCodeChallenge, CodeChallengeMethod: "S256", State: "s1",
		Resource: "http://trading-mcp.example.com/mcp",
	}, redirectUri).RefusalRedirect()

	assert.True(t, refused)
	assert.Equal(t, "http://localhost:33418/callback?"+url.Values{
		"error":             {"invalid_target"},
		"error_description": {ErrConnectorResourceInvalid.Error()},
		"state":             {"s1"},
	}.Encode(), refusal.RedirectTo)
}

func TestConnectorAuthorizationCode_ConnectorAccessTokenClaimsCarryTheAudienceAndTheConnector(t *testing.T) {
	expiresAt := connectorRuleMoment.Add(15 * time.Minute)
	expected := user.AccessTokenClaimsVo{
		UserID: 7, Audience: "https://mcp.example.com/mcp", ConnectorClientIdentifier: "client-A", ExpiresAt: expiresAt,
	}

	fromCode := ConnectorAuthorizationCode{
		UserID: 7, ConnectorClientIdentifier: "client-A", Resource: "https://mcp.example.com/mcp",
	}.ToDomain().ToAccessTokenClaims(expiresAt)
	fromSession := user.Session{
		UserID: 7, ConnectorClientIdentifier: "client-A", Audience: "https://mcp.example.com/mcp",
	}.ToDomain().ToAccessTokenClaims(expiresAt)

	assert.Equal(t, expected, fromCode)
	assert.Equal(t, expected, fromSession)
}

func TestSessionDomain_SpotsAConnectorChainWithoutAudience(t *testing.T) {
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
			session := user.Session{
				ConnectorClientIdentifier: testCase.sessionClientIdentifier, Audience: testCase.audience,
			}.ToDomain()

			assert.Equal(t, testCase.withoutAudience, session.IsConnectorWithoutAudience())
		})
	}
}
