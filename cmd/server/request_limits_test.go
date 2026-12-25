package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/config"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/security"
)

func TestClientAddressIsBelievedOnlyFromTrustedProxies(t *testing.T) {
	testCases := []struct {
		name            string
		trustedProxies  string
		clientIpHeaders string
		directPeer      string
		forwardedHeader string
		forwardedValue  string
		expectedAddress string
	}{
		{
			name:            "with no trusted proxy a forwarded address is ignored",
			directPeer:      "192.0.2.1:40000",
			forwardedHeader: "X-Forwarded-For",
			forwardedValue:  "1.2.3.4",
			expectedAddress: "192.0.2.1",
		},
		{
			name:            "the edge's address is believed when relayed by the ingress",
			trustedProxies:  "10.42.0.0/16",
			clientIpHeaders: "CF-Connecting-IP,X-Forwarded-For",
			directPeer:      "10.42.0.9:40000",
			forwardedHeader: "CF-Connecting-IP",
			forwardedValue:  "1.2.3.4",
			expectedAddress: "1.2.3.4",
		},
		{
			name:            "the same claim from outside the trusted range is ignored",
			trustedProxies:  "10.42.0.0/16",
			clientIpHeaders: "CF-Connecting-IP,X-Forwarded-For",
			directPeer:      "192.0.2.1:40000",
			forwardedHeader: "CF-Connecting-IP",
			forwardedValue:  "1.2.3.4",
			expectedAddress: "192.0.2.1",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			t.Setenv("TRUSTED_PROXY_CIDRS", testCase.trustedProxies)
			t.Setenv("CLIENT_IP_HEADERS", testCase.clientIpHeaders)
			engine := gin.New()
			applicationConfig := config.Load()
			guardRequests(engine, applicationConfig,
				security.NewJwtAccessTokenProxy(applicationConfig.Authentication.AccessTokenSigningKey))
			engine.GET("/client-address", func(ginContext *gin.Context) {
				ginContext.String(http.StatusOK, ginContext.ClientIP())
			})
			request := httptest.NewRequest(http.MethodGet, "/client-address", nil)
			request.RemoteAddr = testCase.directPeer
			request.Header.Set(testCase.forwardedHeader, testCase.forwardedValue)

			recorder := httptest.NewRecorder()
			engine.ServeHTTP(recorder, request)

			assert.Equal(t, testCase.expectedAddress, recorder.Body.String())
		})
	}
}

func TestCredentialRoutesHaveTheStricterAllowance(t *testing.T) {
	testCases := []struct {
		name          string
		method        string
		path          string
		clientAddress string
	}{
		{name: "registration", method: http.MethodPost, path: "/users", clientAddress: "198.51.100.1:40000"},
		{name: "sign-in", method: http.MethodPost, path: "/sessions", clientAddress: "198.51.100.2:40000"},
		{name: "session renewal", method: http.MethodPost, path: "/sessions/renewal", clientAddress: "198.51.100.3:40000"},
		{name: "password change", method: http.MethodPost, path: "/users/me/password", clientAddress: "198.51.100.4:40000"},
		{name: "connector registration", method: http.MethodPost, path: "/oauth/register", clientAddress: "198.51.100.5:40000"},
		{name: "connector authorization start", method: http.MethodGet, path: "/oauth/authorize?client_id=client-A",
			clientAddress: "198.51.100.7:40000"},
	}
	gin.SetMode(gin.TestMode)
	// One engine for every case, each from its own address, because building the routes is slow.
	engine := gin.New()
	// Admitted requests that reach storage meet no database; recovery turns that into a 500 so only the allowance is judged.
	engine.Use(gin.RecoveryWithWriter(io.Discard))
	registerRoutes(engine, nil, config.Load())

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {

			// Malformed bodies are refused before any storage is touched, yet still spend the allowance.
			recorders := make([]*httptest.ResponseRecorder, 0, 11)
			for range 11 {
				request := httptest.NewRequest(testCase.method, testCase.path, strings.NewReader("{"))
				request.RemoteAddr = testCase.clientAddress
				recorder := httptest.NewRecorder()
				engine.ServeHTTP(recorder, request)
				recorders = append(recorders, recorder)
			}

			for _, admitted := range recorders[:10] {
				assert.NotEqual(t, http.StatusTooManyRequests, admitted.Code)
			}
			assert.Equal(t, http.StatusTooManyRequests, recorders[10].Code)
			assert.Equal(t, "6", recorders[10].Header().Get("Retry-After"))
		})
	}
}

// Connector token exchange has its own 60/min (burst 20) allowance isolated from password brute-force limits.
func TestConnectorTokenRouteHasDedicatedAllowanceIsolatedFromSessions(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(gin.RecoveryWithWriter(io.Discard))
	registerRoutes(engine, nil, config.Load())

	clientAddress := "198.51.100.6:40000"
	for attempt := range 20 {
		request := httptest.NewRequest(http.MethodPost, "/oauth/token", strings.NewReader("grant_type=invalid"))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		request.RemoteAddr = clientAddress
		recorder := httptest.NewRecorder()
		engine.ServeHTTP(recorder, request)
		assert.NotEqual(t, http.StatusTooManyRequests, recorder.Code, "attempt %d", attempt+1)
	}

	exceededRequest := httptest.NewRequest(http.MethodPost, "/oauth/token", strings.NewReader("grant_type=invalid"))
	exceededRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	exceededRequest.RemoteAddr = clientAddress
	exceededRecorder := httptest.NewRecorder()
	engine.ServeHTTP(exceededRecorder, exceededRequest)
	assert.Equal(t, http.StatusTooManyRequests, exceededRecorder.Code)
	assert.Equal(t, "1", exceededRecorder.Header().Get("Retry-After"))

	// Exhausting /oauth/token must not touch /sessions from the same client IP.
	sessionRequest := httptest.NewRequest(http.MethodPost, "/sessions", strings.NewReader("{"))
	sessionRequest.RemoteAddr = clientAddress
	sessionRecorder := httptest.NewRecorder()
	engine.ServeHTTP(sessionRecorder, sessionRequest)
	assert.NotEqual(t, http.StatusTooManyRequests, sessionRecorder.Code)
}

// Introspection keys valid tokens by verified user ID on an isolated ledger and contains invalid-token floods under the caller IP without affecting valid users or general routes.
func TestIntrospectionIsolatesUsersAndInvalidTokensBehindOneAddress(t *testing.T) {
	const signingKey = "introspection-rate-limit-test-key"
	t.Setenv("AUTH_ACCESS_TOKEN_SIGNING_KEY", signingKey)
	t.Setenv("RATE_LIMIT_INTROSPECTION_BURST", "5")
	t.Setenv("RATE_LIMIT_INTROSPECTION_REQUESTS_PER_MINUTE", "60")

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(gin.RecoveryWithWriter(io.Discard))
	registerRoutes(engine, nil, config.Load())

	tokenIssuer := security.NewJwtAccessTokenProxy(signingKey)
	user1Token, err := tokenIssuer.Issue(vo.AccessTokenClaimsVo{
		UserID:                    1,
		Audience:                  "https://mcp.example.com",
		ConnectorClientIdentifier: "client-A",
		ExpiresAt:                 time.Now().Add(15 * time.Minute),
	})
	require.NoError(t, err)
	user2Token, err := tokenIssuer.Issue(vo.AccessTokenClaimsVo{
		UserID:                    2,
		Audience:                  "https://mcp.example.com",
		ConnectorClientIdentifier: "client-A",
		ExpiresAt:                 time.Now().Add(15 * time.Minute),
	})
	require.NoError(t, err)

	mcpAddress := "198.51.100.7:40000"
	postIntrospection := func(token string) *httptest.ResponseRecorder {
		form := url.Values{"token": {token}}
		request := httptest.NewRequest(http.MethodPost, "/oauth/introspection", strings.NewReader(form.Encode()))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		request.RemoteAddr = mcpAddress
		recorder := httptest.NewRecorder()
		engine.ServeHTTP(recorder, request)
		return recorder
	}

	// Exhaust User 1's 5-burst introspection allowance.
	for attempt := range 5 {
		recorder := postIntrospection(user1Token.AccessToken)
		assert.NotEqual(t, http.StatusTooManyRequests, recorder.Code, "user 1 attempt %d", attempt+1)
	}
	user1Exceeded := postIntrospection(user1Token.AccessToken)
	assert.Equal(t, http.StatusTooManyRequests, user1Exceeded.Code)
	assert.Equal(t, "1", user1Exceeded.Header().Get("Retry-After"))

	// User 2 behind the same MCP IP still has a full introspection bucket.
	user2Admitted := postIntrospection(user2Token.AccessToken)
	assert.NotEqual(t, http.StatusTooManyRequests, user2Admitted.Code)

	// Flood invalid tokens until the IP bucket on the introspection ledger is exhausted.
	for attempt := range 5 {
		recorder := postIntrospection("not-a-valid-jwt")
		assert.Equal(t, http.StatusOK, recorder.Code, "invalid token attempt %d", attempt+1)
	}
	invalidExceeded := postIntrospection("not-a-valid-jwt")
	assert.Equal(t, http.StatusTooManyRequests, invalidExceeded.Code)

	// Valid User 2 and general routes from the same IP remain completely unaffected.
	user2StillAdmitted := postIntrospection(user2Token.AccessToken)
	assert.NotEqual(t, http.StatusTooManyRequests, user2StillAdmitted.Code)

	healthRequest := httptest.NewRequest(http.MethodGet, "/health", nil)
	healthRequest.RemoteAddr = mcpAddress
	healthRecorder := httptest.NewRecorder()
	engine.ServeHTTP(healthRecorder, healthRequest)
	assert.Equal(t, http.StatusOK, healthRecorder.Code)
}

func TestPreflightRequestsSpendNoAllowance(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	registerRoutes(engine, nil, config.Load())

	for range 130 {
		preflight := httptest.NewRequest(http.MethodOptions, "/k-candles", nil)
		preflight.Header.Set("Origin", "http://localhost:3000")
		recorder := httptest.NewRecorder()
		engine.ServeHTTP(recorder, preflight)
		assert.Equal(t, http.StatusNoContent, recorder.Code)
	}

	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/health", nil))
	assert.Equal(t, http.StatusOK, recorder.Code)
}

func TestLiveRoutesHoldALiveStreamPlace(t *testing.T) {
	testCases := []struct {
		name string
		path string
	}{
		{name: "spot", path: "/k-candles/live"},
		{name: "contract", path: "/contract-k-candles/live"},
	}
	gin.SetMode(gin.TestMode)
	handlerNames := make([]string, 0)
	engine := gin.New()
	engine.Use(func(ginContext *gin.Context) { handlerNames = ginContext.HandlerNames() })
	registerRoutes(engine, nil, config.Load())

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			// No symbol, so the follow is refused before any market is touched.
			engine.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, testCase.path, nil))

			assert.True(t, slices.ContainsFunc(handlerNames, func(handlerName string) bool {
				return strings.Contains(handlerName, "LiveStreamLimitMiddleware")
			}), "the live stream cap is not mounted on %s", testCase.path)
		})
	}
}

// TestInvalidTrustedProxiesStopStartup re-runs itself as a child, since the refusal ends the process.
func TestInvalidTrustedProxiesStopStartup(t *testing.T) {
	if os.Getenv("GUARD_REQUESTS_CHILD") == "1" {
		applicationConfig := config.Load()
		guardRequests(gin.New(), applicationConfig,
			security.NewJwtAccessTokenProxy(applicationConfig.Authentication.AccessTokenSigningKey))
		return
	}

	child := exec.Command(os.Args[0], "-test.run=^TestInvalidTrustedProxiesStopStartup$")
	child.Env = append(os.Environ(), "GUARD_REQUESTS_CHILD=1", "TRUSTED_PROXY_CIDRS=not-a-range")
	runError := child.Run()

	var exitError *exec.ExitError
	require.ErrorAs(t, runError, &exitError)
	assert.NotEqual(t, 0, exitError.ExitCode())
}
