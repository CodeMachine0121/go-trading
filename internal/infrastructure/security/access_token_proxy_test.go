package security

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/user"
)

const signingKey = "test-signing-key"

var tokenExpiry = time.Date(2099, 9, 6, 8, 0, 0, 0, time.UTC)

func TestAccessTokenProxy_IssuesAProofItCanReadBack(t *testing.T) {
	accessTokenProxy := NewAccessTokenProxy(signingKey)

	accessTokenVo, err := accessTokenProxy.Issue(user.AccessTokenClaimsVo{UserID: 7, ExpiresAt: tokenExpiry})
	require.NoError(t, err)

	assert.NotEmpty(t, accessTokenVo.AccessToken)
	assert.Equal(t, tokenExpiry, accessTokenVo.ExpiresAt)

	userID, err := accessTokenProxy.UserIdentifiedBy(accessTokenVo.AccessToken)

	require.NoError(t, err)
	assert.Equal(t, uint(7), userID)
}

func TestAccessTokenProxy_RefusesEveryProofThatIsNotOne(t *testing.T) {
	accessTokenProxy := NewAccessTokenProxy(signingKey)
	issuedToken, issueError := accessTokenProxy.Issue(user.AccessTokenClaimsVo{UserID: 7, ExpiresAt: tokenExpiry})
	require.NoError(t, issueError)

	expiredToken, expiredError := accessTokenProxy.Issue(
		user.AccessTokenClaimsVo{UserID: 7, ExpiresAt: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)})
	require.NoError(t, expiredError)

	otherKeyProxy := NewAccessTokenProxy("another-signing-key")
	otherKeyToken, otherKeyError := otherKeyProxy.Issue(user.AccessTokenClaimsVo{UserID: 7, ExpiresAt: tokenExpiry})
	require.NoError(t, otherKeyError)

	testCases := []struct {
		name        string
		accessToken string
	}{
		{name: "nothing at all", accessToken: ""},
		{name: "something that was never a token", accessToken: "not.a.token"},
		{
			name:        "altered after it was signed",
			accessToken: tamperedTail(issuedToken.AccessToken),
		},
		{
			name:        "perfectly signed, but its moment has passed",
			accessToken: expiredToken.AccessToken,
		},
		{name: "signed with somebody else's key", accessToken: otherKeyToken.AccessToken},
		{
			name:        "one that claims it needs no signature at all",
			accessToken: unsignedTokenFor("7"),
		},
		{
			// Same key, different method: accepting it would let the token choose how it is checked.
			name:        "one signed by a method this system does not use",
			accessToken: tokenSignedWithAnotherMethod(t, "7"),
		},
		{
			name:        "one carrying something that is not an identifier",
			accessToken: mustIssueForSubject(t, "not-a-number"),
		},
		{
			name:        "one carrying an identifier nobody can hold",
			accessToken: mustIssueForSubject(t, "0"),
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := accessTokenProxy.UserIdentifiedBy(testCase.accessToken)

			require.ErrorIs(t, err, user.ErrAuthenticationRequired)
		})
	}
}

func TestAccessTokenProxy_WithNoKeyRefusesToSignAnything(t *testing.T) {
	accessTokenProxy := NewAccessTokenProxy("")

	_, err := accessTokenProxy.Issue(user.AccessTokenClaimsVo{UserID: 7, ExpiresAt: tokenExpiry})

	require.ErrorIs(t, err, user.ErrAccessTokenUnavailable,
		"沒有鑰匙時簽出一份沒簽章的憑證，等於任何人都能自己寫一份")
}

func TestAccessTokenProxy_WithNoKeyRecognisesNobody(t *testing.T) {
	signedElsewhere, issueError := NewAccessTokenProxy(signingKey).Issue(user.AccessTokenClaimsVo{UserID: 7, ExpiresAt: tokenExpiry})
	require.NoError(t, issueError)

	_, err := NewAccessTokenProxy("").UserIdentifiedBy(signedElsewhere.AccessToken)

	require.ErrorIs(t, err, user.ErrAuthenticationRequired)
}

// tamperedTail breaks the signature without changing the token's shape.
func tamperedTail(accessToken string) string {
	lastCharacter := accessToken[len(accessToken)-1]
	replacement := byte('A')
	if lastCharacter == 'A' {
		replacement = 'B'
	}

	return accessToken[:len(accessToken)-1] + string(replacement)
}

// unsignedTokenFor builds an alg-none token.
func unsignedTokenFor(subject string) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	claims, _ := json.Marshal(map[string]string{"sub": subject})

	return header + "." + base64.RawURLEncoding.EncodeToString(claims) + "."
}

// mustIssueForSubject rebuilds a real token's payload with an arbitrary subject.
func mustIssueForSubject(t *testing.T, subject string) string {
	t.Helper()

	claims, err := json.Marshal(map[string]any{
		"sub": subject,
		"exp": tokenExpiry.Unix(),
	})
	require.NoError(t, err)

	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payload := base64.RawURLEncoding.EncodeToString(claims)

	return header + "." + payload + "." + signatureOf(header+"."+payload)
}

// tokenSignedWithAnotherMethod signs with the same key but a different HMAC size.
func tokenSignedWithAnotherMethod(t *testing.T, subject string) string {
	t.Helper()

	signedToken, err := jwt.NewWithClaims(jwt.SigningMethodHS512, jwt.RegisteredClaims{
		Subject:   subject,
		ExpiresAt: jwt.NewNumericDate(tokenExpiry),
	}).SignedString([]byte(signingKey))
	require.NoError(t, err)

	return signedToken
}

func signatureOf(signingInput string) string {
	return base64.RawURLEncoding.EncodeToString(hmacSha256([]byte(signingKey), signingInput))
}

func hmacSha256(key []byte, message string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(message))

	return mac.Sum(nil)
}

func TestAccessTokenProxy_WritesTheAudienceOnlyWhenThereIsOne(t *testing.T) {
	testCases := []struct {
		name     string
		audience string
	}{
		{name: "a connector token", audience: "https://mcp.example.com/mcp"},
		{name: "a web token", audience: ""},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			accessTokenProxy := NewAccessTokenProxy(signingKey)
			accessTokenVo, err := accessTokenProxy.Issue(
				user.AccessTokenClaimsVo{UserID: 7, Audience: testCase.audience, ExpiresAt: tokenExpiry})
			require.NoError(t, err)

			claims, err := accessTokenProxy.ClaimsOf(accessTokenVo.AccessToken)

			require.NoError(t, err)
			assert.Equal(t, user.AccessTokenClaimsVo{UserID: 7, Audience: testCase.audience, ExpiresAt: tokenExpiry}, claims)
			assert.Equal(t, testCase.audience != "", strings.Contains(decodedPayload(t, accessTokenVo.AccessToken), `"aud"`))
		})
	}
}

func TestAccessTokenProxy_WritesTheConnectorOnlyWhenThereIsOne(t *testing.T) {
	testCases := []struct {
		name                      string
		connectorClientIdentifier string
	}{
		{name: "a connector token", connectorClientIdentifier: "client-A"},
		{name: "a web token", connectorClientIdentifier: ""},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			accessTokenProxy := NewAccessTokenProxy(signingKey)
			issuedClaims := user.AccessTokenClaimsVo{
				UserID: 7, Audience: "https://mcp.example.com/mcp",
				ConnectorClientIdentifier: testCase.connectorClientIdentifier, ExpiresAt: tokenExpiry,
			}
			accessTokenVo, err := accessTokenProxy.Issue(issuedClaims)
			require.NoError(t, err)

			claims, err := accessTokenProxy.ClaimsOf(accessTokenVo.AccessToken)

			require.NoError(t, err)
			assert.Equal(t, issuedClaims, claims)
			assert.Equal(t, testCase.connectorClientIdentifier != "",
				strings.Contains(decodedPayload(t, accessTokenVo.AccessToken), `"client_id":"client-A"`))
		})
	}
}

func TestAccessTokenProxy_AcceptsAConnectorTokenForTheServiceItself(t *testing.T) {
	accessTokenProxy := NewAccessTokenProxy(signingKey)
	accessTokenVo, err := accessTokenProxy.Issue(
		user.AccessTokenClaimsVo{UserID: 7, Audience: "https://mcp.example.com/mcp", ExpiresAt: tokenExpiry})
	require.NoError(t, err)

	userID, err := accessTokenProxy.UserIdentifiedBy(accessTokenVo.AccessToken)

	require.NoError(t, err)
	assert.Equal(t, uint(7), userID)
}

func TestAccessTokenProxy_ReadsNoClaimsFromAnInvalidToken(t *testing.T) {
	expired, issueError := NewAccessTokenProxy(signingKey).Issue(
		user.AccessTokenClaimsVo{UserID: 7, ExpiresAt: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)})
	require.NoError(t, issueError)
	noSubject, signError := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		ExpiresAt: jwt.NewNumericDate(tokenExpiry),
	}).SignedString([]byte(signingKey))
	require.NoError(t, signError)
	noExpiry, noExpirySignError := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		Subject: "7",
	}).SignedString([]byte(signingKey))
	require.NoError(t, noExpirySignError)

	testCases := []struct {
		name             string
		accessTokenProxy *AccessTokenProxy
		accessToken      string
	}{
		{name: "expired", accessTokenProxy: NewAccessTokenProxy(signingKey), accessToken: expired.AccessToken},
		{name: "no subject", accessTokenProxy: NewAccessTokenProxy(signingKey), accessToken: noSubject},
		{name: "no expiry", accessTokenProxy: NewAccessTokenProxy(signingKey), accessToken: noExpiry},
		{name: "no key configured", accessTokenProxy: NewAccessTokenProxy(""), accessToken: expired.AccessToken},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := testCase.accessTokenProxy.ClaimsOf(testCase.accessToken)

			assert.ErrorIs(t, err, user.ErrAuthenticationRequired)
		})
	}
}

func decodedPayload(t *testing.T, accessToken string) string {
	t.Helper()
	segments := strings.Split(accessToken, ".")
	require.Len(t, segments, 3)
	payload, err := base64.RawURLEncoding.DecodeString(segments[1])
	require.NoError(t, err)

	return string(payload)
}
