package requestadmission

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// newShippedRequestAdmissionApplication uses the shipped defaults with a frozen clock, so nothing refills mid-test.
func newShippedRequestAdmissionApplication(t *testing.T) *RequestAdmissionApplication {
	mockController := gomock.NewController(t)
	accessTokenReader := NewMockAccessTokenReader(mockController)
	accessTokenReader.EXPECT().UserIdentifiedBy("user-1-token").Return(uint(1), nil).AnyTimes()
	accessTokenReader.EXPECT().UserIdentifiedBy("user-2-token").Return(uint(2), nil).AnyTimes()
	accessTokenReader.EXPECT().UserIdentifiedBy(gomock.Any()).
		Return(uint(0), errors.New("the token does not hold")).AnyTimes()
	now := func() time.Time { return time.Date(2026, 9, 25, 8, 0, 0, 0, time.UTC) }

	return NewRequestAdmissionApplication(NewRequestAdmissionService(
		accessTokenReader,
		now,
		RequestBudgetVo{RequestsPerMinute: 600, Burst: 120},
		RequestBudgetVo{RequestsPerMinute: 10, Burst: 10},
		RequestBudgetVo{RequestsPerMinute: 60, Burst: 20},
		RequestBudgetVo{RequestsPerMinute: 600, Burst: 120},
		LiveStreamCapacityVo{PerRequester: 20, Total: 1000},
	))
}

type throttledRouteUnderTest struct {
	engine          *gin.Engine
	handlerRunCount *int
	boundToken      *string
}

func newThrottledRouteUnderTest(t *testing.T) throttledRouteUnderTest {
	gin.SetMode(gin.TestMode)
	requestRateLimitMiddleware := NewRequestRateLimitMiddleware(
		newShippedRequestAdmissionApplication(t), "/oauth/introspection")

	handlerRunCount := 0
	boundToken := ""
	countingHandler := func(ginContext *gin.Context) {
		handlerRunCount++
		ginContext.Status(http.StatusOK)
	}
	introspectionHandler := func(ginContext *gin.Context) {
		var form struct {
			Token string `form:"token"`
		}
		require.NoError(t, ginContext.ShouldBind(&form))
		boundToken = form.Token
		handlerRunCount++
		ginContext.Status(http.StatusOK)
	}
	engine := gin.New()
	engine.Use(requestRateLimitMiddleware.Handle)
	engine.GET("/k-candles", countingHandler)
	engine.POST("/sessions", requestRateLimitMiddleware.HandleCredentialRequest, countingHandler)
	engine.POST("/oauth/token", requestRateLimitMiddleware.HandleConnectorTokenRequest, countingHandler)
	engine.POST("/oauth/introspection", requestRateLimitMiddleware.HandleIntrospectionRequest, introspectionHandler)

	return throttledRouteUnderTest{
		engine:          engine,
		handlerRunCount: &handlerRunCount,
		boundToken:      &boundToken,
	}
}

func TestRequestRateLimitRefusesASpentAllowanceWithTheWait(t *testing.T) {
	testCases := []struct {
		name               string
		method             string
		path               string
		earlierRequests    int
		expectedStatus     int
		expectedRetryAfter string
		expectedMessage    string
	}{
		{name: "within the burst", method: http.MethodGet, path: "/k-candles", earlierRequests: 119,
			expectedStatus: http.StatusOK},
		{name: "past the burst", method: http.MethodGet, path: "/k-candles", earlierRequests: 120,
			expectedStatus: http.StatusTooManyRequests, expectedRetryAfter: "1",
			expectedMessage: "請求太頻繁，請 1 秒後再試"},
		{name: "the tenth sign-in", method: http.MethodPost, path: "/sessions", earlierRequests: 9,
			expectedStatus: http.StatusOK},
		{name: "the eleventh sign-in", method: http.MethodPost, path: "/sessions", earlierRequests: 10,
			expectedStatus: http.StatusTooManyRequests, expectedRetryAfter: "6",
			expectedMessage: "請求太頻繁，請 6 秒後再試"},
		{name: "the twentieth connector token request", method: http.MethodPost, path: "/oauth/token",
			earlierRequests: 19, expectedStatus: http.StatusOK},
		{name: "the twenty-first connector token request", method: http.MethodPost, path: "/oauth/token",
			earlierRequests: 20, expectedStatus: http.StatusTooManyRequests, expectedRetryAfter: "1",
			expectedMessage: "請求太頻繁，請 1 秒後再試"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			routeUnderTest := newThrottledRouteUnderTest(t)
			for range testCase.earlierRequests {
				routeUnderTest.engine.ServeHTTP(httptest.NewRecorder(),
					httptest.NewRequest(testCase.method, testCase.path, nil))
			}
			handlerRunsBefore := *routeUnderTest.handlerRunCount

			recorder := httptest.NewRecorder()
			routeUnderTest.engine.ServeHTTP(recorder, httptest.NewRequest(testCase.method, testCase.path, nil))

			assert.Equal(t, testCase.expectedStatus, recorder.Code)
			assert.Equal(t, testCase.expectedRetryAfter, recorder.Header().Get("Retry-After"))
			if testCase.expectedStatus == http.StatusTooManyRequests {
				assert.Equal(t, handlerRunsBefore, *routeUnderTest.handlerRunCount, "the handler ran anyway")
				var body map[string]string
				require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &body))
				assert.Equal(t, testCase.expectedMessage, body["message"])
			}
		})
	}
}

func TestIntrospectionMiddlewareExtractsFormTokenPreservesBindingAndIsolatesGeneralLedger(t *testing.T) {
	routeUnderTest := newThrottledRouteUnderTest(t)
	newFormIntrospectionRequest := func(token string) *http.Request {
		form := url.Values{"token": {token}}
		request := httptest.NewRequest(http.MethodPost, "/oauth/introspection", strings.NewReader(form.Encode()))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		request.RemoteAddr = "198.51.100.50:40000"
		return request
	}

	// Spend all 120 tokens for user 1 via form-encoded body.
	for range 120 {
		recorder := httptest.NewRecorder()
		routeUnderTest.engine.ServeHTTP(recorder, newFormIntrospectionRequest("user-1-token"))
		require.Equal(t, http.StatusOK, recorder.Code)
		assert.Equal(t, "user-1-token", *routeUnderTest.boundToken)
	}

	// 121st request for user 1 is rejected with 429.
	user1Exceeded := httptest.NewRecorder()
	routeUnderTest.engine.ServeHTTP(user1Exceeded, newFormIntrospectionRequest("user-1-token"))
	assert.Equal(t, http.StatusTooManyRequests, user1Exceeded.Code)
	assert.Equal(t, "1", user1Exceeded.Header().Get("Retry-After"))

	// User 2 behind the same IP still succeeds via form body AND via Authorization Bearer.
	user2Recorder := httptest.NewRecorder()
	routeUnderTest.engine.ServeHTTP(user2Recorder, newFormIntrospectionRequest("user-2-token"))
	assert.Equal(t, http.StatusOK, user2Recorder.Code)
	assert.Equal(t, "user-2-token", *routeUnderTest.boundToken)

	// Invalid-token flood exhausts the IP bucket on the introspection ledger, NOT the general ledger.
	for range 120 {
		recorder := httptest.NewRecorder()
		routeUnderTest.engine.ServeHTTP(recorder, newFormIntrospectionRequest("bad-token"))
		require.Equal(t, http.StatusOK, recorder.Code)
	}
	invalidExceeded := httptest.NewRecorder()
	routeUnderTest.engine.ServeHTTP(invalidExceeded, newFormIntrospectionRequest("bad-token"))
	assert.Equal(t, http.StatusTooManyRequests, invalidExceeded.Code)

	// General route from the exact same IP is completely unaffected.
	generalRequest := httptest.NewRequest(http.MethodGet, "/k-candles", nil)
	generalRequest.RemoteAddr = "198.51.100.50:40000"
	generalRecorder := httptest.NewRecorder()
	routeUnderTest.engine.ServeHTTP(generalRecorder, generalRequest)
	assert.Equal(t, http.StatusOK, generalRecorder.Code)
}

const bodyLimitBytes = 1024 << 10

func TestRequestBodyLimitAcceptsUpToTheLimitAndRefusesBeyond(t *testing.T) {
	testCases := []struct {
		name              string
		bodyBytes         int
		declaredLength    bool
		expectedStatus    int
		expectedMessage   string
		expectedReadBytes int
	}{
		{name: "an ordinary script", bodyBytes: 200 << 10, declaredLength: true,
			expectedStatus: http.StatusOK, expectedReadBytes: 200 << 10},
		{name: "exactly the limit", bodyBytes: bodyLimitBytes, declaredLength: true,
			expectedStatus: http.StatusOK, expectedReadBytes: bodyLimitBytes},
		{name: "one byte over, declared", bodyBytes: bodyLimitBytes + 1, declaredLength: true,
			expectedStatus: http.StatusRequestEntityTooLarge, expectedMessage: "送入的內容太大，上限為 1024 KB"},
		{name: "over, undeclared, is cut off at the limit", bodyBytes: bodyLimitBytes + 1,
			expectedStatus: http.StatusBadRequest, expectedReadBytes: bodyLimitBytes},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			readBytes := 0
			engine := gin.New()
			engine.Use(NewRequestBodyLimitMiddleware(bodyLimitBytes).Handle)
			engine.POST("/strategy-scripts", func(ginContext *gin.Context) {
				body, readError := io.ReadAll(ginContext.Request.Body)
				readBytes = len(body)
				if readError != nil {
					ginContext.Status(http.StatusBadRequest)
					return
				}
				ginContext.Status(http.StatusOK)
			})
			request := httptest.NewRequest(http.MethodPost, "/strategy-scripts",
				strings.NewReader(strings.Repeat("a", testCase.bodyBytes)))
			if !testCase.declaredLength {
				// Unknown length, as a chunked upload arrives.
				request.ContentLength = -1
			}

			recorder := httptest.NewRecorder()
			engine.ServeHTTP(recorder, request)

			assert.Equal(t, testCase.expectedStatus, recorder.Code)
			assert.Equal(t, testCase.expectedReadBytes, readBytes)
			if testCase.expectedMessage != "" {
				var response map[string]string
				require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
				assert.Equal(t, testCase.expectedMessage, response["message"])
			}
		})
	}
}

// The same headers are read by the sign-in guard of user; its tests expect the same of each.
func TestTheLimitTakesTheTokenOutOfTheHeader(t *testing.T) {
	tests := []struct {
		name          string
		authorization string
		expectedToken string
	}{
		{"the usual spelling", "Bearer a-token", "a-token"},
		{"lower case", "bearer a-token", "a-token"},
		{"upper case", "BEARER a-token", "a-token"},
		{"mixed case", "bEaReR a-token", "a-token"},
		{"the token keeps its case", "Bearer A-Token", "A-Token"},
		{"white space around the token", "Bearer \t  a-token \t ", "a-token"},
		{"Unicode white space around the token", "Bearer \u00a0\u3000a-token\u2003\u0085", "a-token"},
		{"white space inside the token stays", "Bearer a token\tof parts", "a token\tof parts"},
		{"a character without width is no white space", "Bearer \u200ba-token", "\u200ba-token"},
		{"a token that is not ASCII", "Bearer 代幣", "代幣"},
		{"bytes that are not UTF-8", "Bearer \xff\xfe", "\xff\xfe"},
		{"a second scheme belongs to the token", "Bearer Bearer a-token", "Bearer a-token"},
		{"no header", "", ""},
		{"only white space", "   ", ""},
		{"the scheme alone", "Bearer", ""},
		{"the scheme and white space", "Bearer  \t\u3000", ""},
		{"white space before the scheme", " Bearer a-token", ""},
		{"a tab after the scheme", "Bearer\ta-token", ""},
		{"Unicode white space after the scheme", "Bearer\u00a0a-token", ""},
		{"a colon after the scheme", "Bearer: a-token", ""},
		{"no scheme", "a-token", ""},
		{"another scheme", "Basic YWJjOmRlZg==", ""},
		{"a longer scheme", "Bearers a-token", ""},
		{"wide letters are another scheme", "\uff22earer a-token", ""},
		{"a look-alike letter is another scheme", "\u0412earer a-token", ""},
		{"a letter with an accent is another scheme", "Be\u0301arer a-token", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			readTokens := []string{}
			accessTokenReader := NewMockAccessTokenReader(gomock.NewController(t))
			accessTokenReader.EXPECT().UserIdentifiedBy(gomock.Any()).DoAndReturn(func(token string) (uint, error) {
				readTokens = append(readTokens, token)
				return 1, nil
			}).AnyTimes()
			budget := RequestBudgetVo{RequestsPerMinute: 60, Burst: 1}
			engine := gin.New()
			engine.GET("/k-candles", NewRequestRateLimitMiddleware(NewRequestAdmissionApplication(NewRequestAdmissionService(
				accessTokenReader,
				func() time.Time { return time.Date(2026, 9, 25, 8, 0, 0, 0, time.UTC) },
				budget, budget, budget, budget,
				LiveStreamCapacityVo{PerRequester: 1, Total: 1},
			)), "/oauth/introspection").Handle)
			request := httptest.NewRequest(http.MethodGet, "/k-candles", nil)
			if tt.authorization != "" {
				request.Header.Set("Authorization", tt.authorization)
			}

			engine.ServeHTTP(httptest.NewRecorder(), request)

			// A request without a token counts against its address and nobody reads one.
			expectedTokens := []string{}
			if tt.expectedToken != "" {
				expectedTokens = append(expectedTokens, tt.expectedToken)
			}
			assert.Equal(t, expectedTokens, readTokens)
		})
	}
}
