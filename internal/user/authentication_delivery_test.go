package user

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

// doorActivationPolicy is a stand-in inbox; these tests are about the refusal, not the address.
var doorActivationPolicy = AccountActivationPolicyVo{
	RequestMailbox: "gatekeeper@example.com",
	SubjectPrefix:  "console access request",
}

type doorUnderTest struct {
	engine          *gin.Engine
	handlerRunCount *int
}

// newGuard builds the real middleware, mocking only the user store and the token reader. Only a good "a-proof" names
// storedUser.
func newGuard(t *testing.T, storedUser User, proofIsGood bool) *AuthenticationMiddleware {

	userRepository := NewMockUserRepository(t)
	accessTokenProxy := NewMockAccessTokenProxy(t)

	if proofIsGood {
		accessTokenProxy.EXPECT().UserIdentifiedBy("a-proof").
			Return(storedUser.ID, nil).Maybe()
		userRepository.EXPECT().FindByID(mock.Anything, storedUser.ID).
			Return(storedUser, nil).Maybe()
	}

	return NewAuthenticationMiddleware(NewAuthenticationUseCase(userRepository, accessTokenProxy, doorActivationPolicy, nil))
}

func newDoorUnderTest(t *testing.T, storedUser User, proofIsGood bool) doorUnderTest {
	gin.SetMode(gin.TestMode)
	handlerRunCount := 0
	engine := gin.New()
	engine.GET("/behind-the-door", newGuard(t, storedUser, proofIsGood).Handle, func(ginContext *gin.Context) {
		handlerRunCount++
		ginContext.JSON(http.StatusOK, gin.H{"viewerId": CurrentUserID(ginContext)})
	})

	return doorUnderTest{engine: engine, handlerRunCount: &handlerRunCount}
}

func (d doorUnderTest) knock(authorization string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, "/behind-the-door", nil)
	if authorization != "" {
		request.Header.Set("Authorization", authorization)
	}

	recorder := httptest.NewRecorder()
	d.engine.ServeHTTP(recorder, request)

	return recorder
}

func TestAuthenticationUseCase_TheDoorLetsInSomebodyWhoHasBeenLetIn(t *testing.T) {
	door := newDoorUnderTest(t,
		User{ID: 7, Email: "alice@example.com", IsEnabled: true}, true)

	recorder := door.knock("Bearer a-proof")

	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, 1, *door.handlerRunCount)
	assert.JSONEq(t, `{"viewerId":7}`, recorder.Body.String())
}

func TestAuthenticationUseCase_TheDoorTurnsAwaySomebodyStillWaitingToBeLetIn(t *testing.T) {
	door := newDoorUnderTest(t, User{ID: 7, Email: "alice@example.com"}, true)

	recorder := door.knock("Bearer a-proof")

	// 403, not 401: the sign-in is valid, so sending them to sign in again cannot help.
	require.Equal(t, http.StatusForbidden, recorder.Code)
	assert.Equal(t, 0, *door.handlerRunCount)
}

func TestAuthenticationUseCase_TheDoorTellsAWaitingPersonWhereToWriteAndWhatToPutInTheSubject(t *testing.T) {
	door := newDoorUnderTest(t, User{ID: 7, Email: "alice@example.com"}, true)

	recorder := door.knock("Bearer a-proof")

	require.Equal(t, http.StatusForbidden, recorder.Code)

	var refusal struct {
		Message               string `json:"message"`
		ActivationInstruction struct {
			RequestMailbox string `json:"requestMailbox"`
			Subject        string `json:"subject"`
		} `json:"activationInstruction"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &refusal))

	assert.Equal(t, "帳號尚未開通，請寄信申請開通", refusal.Message)
	assert.Equal(t, "gatekeeper@example.com", refusal.ActivationInstruction.RequestMailbox)
	assert.Equal(t,
		"console access request：alice@example.com", refusal.ActivationInstruction.Subject)
}

func TestAuthenticationUseCase_TheDoorTurnsAwayAnUnprovenRequestWithADifferentAnswer(t *testing.T) {
	testCases := []struct {
		name          string
		authorization string
	}{
		{name: "no header at all", authorization: ""},
		{name: "a scheme this system does not speak", authorization: "Basic a-proof"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			door := newDoorUnderTest(t, User{ID: 7}, false)

			recorder := door.knock(testCase.authorization)

			require.Equal(t, http.StatusUnauthorized, recorder.Code)
			assert.Equal(t, 0, *door.handlerRunCount)
			// Callers must be able to tell the two refusals apart by status alone.
			assert.JSONEq(t, `{"message":"請重新登入"}`, recorder.Body.String())
		})
	}
}

func TestAuthenticationUseCase_TheDoorReadsTheSchemeWithoutRegardToCase(t *testing.T) {
	door := newDoorUnderTest(t,
		User{ID: 7, Email: "alice@example.com", IsEnabled: true}, true)

	recorder := door.knock("bearer a-proof")

	assert.Equal(t, http.StatusOK, recorder.Code)
}

// The same headers are read by request admission; its tests expect the same of each.
func TestAuthenticationUseCase_TheDoorTakesTheTokenOutOfTheHeader(t *testing.T) {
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
			accessTokenProxy := NewMockAccessTokenProxy(t)
			accessTokenProxy.EXPECT().UserIdentifiedBy(mock.Anything).RunAndReturn(func(token string) (uint, error) {
				readTokens = append(readTokens, token)
				return 0, ErrAuthenticationRequired
			}).Maybe()
			engine := gin.New()
			engine.GET("/behind-the-door", NewAuthenticationMiddleware(NewAuthenticationUseCase(nil, accessTokenProxy, doorActivationPolicy, nil)).Handle)

			recorder := doorUnderTest{engine: engine}.knock(tt.authorization)

			assert.Equal(t, http.StatusUnauthorized, recorder.Code)
			// A request without a token is refused before anybody reads one.
			expectedTokens := []string{}
			if tt.expectedToken != "" {
				expectedTokens = append(expectedTokens, tt.expectedToken)
			}
			assert.Equal(t, expectedTokens, readTokens)
		})
	}
}

func TestAuthenticationUseCase_TheWebOnlyDoorTurnsAwayAConnectorsSignIn(t *testing.T) {
	testCases := []struct {
		name                      string
		audience                  string
		connectorClientIdentifier string
		expectedStatus            int
	}{
		{name: "a web sign-in is let in", audience: "", expectedStatus: http.StatusOK},
		{name: "a connector's sign-in is refused", audience: "https://mcp.example.com",
			expectedStatus: http.StatusUnauthorized},
		{name: "a connector's sign-in without audience is refused", connectorClientIdentifier: "client-A",
			expectedStatus: http.StatusUnauthorized},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			storedUser := User{ID: 7, Email: "alice@example.com", IsEnabled: true}
			userRepository := NewMockUserRepository(t)
			userRepository.EXPECT().FindByID(mock.Anything, storedUser.ID).Return(storedUser, nil).Maybe()
			accessTokenProxy := NewMockAccessTokenProxy(t)
			accessTokenProxy.EXPECT().ClaimsOf("a-proof").Return(AccessTokenClaimsVo{
				UserID: storedUser.ID, Audience: testCase.audience,
				ConnectorClientIdentifier: testCase.connectorClientIdentifier, ExpiresAt: time.Now().Add(time.Minute),
			}, nil).Maybe()

			middleware := NewAuthenticationMiddleware(NewAuthenticationUseCase(userRepository, accessTokenProxy, doorActivationPolicy, nil))
			handlerRunCount := 0
			engine := gin.New()
			engine.POST("/web-only", middleware.HandleWebSignIn, func(ginContext *gin.Context) {
				handlerRunCount++
				ginContext.Status(http.StatusOK)
			})

			request := httptest.NewRequest(http.MethodPost, "/web-only", nil)
			request.Header.Set("Authorization", "Bearer a-proof")
			recorder := httptest.NewRecorder()
			engine.ServeHTTP(recorder, request)

			assert.Equal(t, testCase.expectedStatus, recorder.Code)
			assert.Equal(t, testCase.expectedStatus == http.StatusOK, handlerRunCount == 1)
		})
	}
}

// administratorDoorFor mounts the real administrator guard; connector and browser tokens resolve alike through the
// token reader.
func administratorDoorFor(t *testing.T, storedUser User) *gin.Engine {
	gin.SetMode(gin.TestMode)
	userRepository := NewMockUserRepository(t)
	accessTokenProxy := NewMockAccessTokenProxy(t)
	accessTokenProxy.EXPECT().UserIdentifiedBy("a-proof").Return(storedUser.ID, nil).Maybe()
	userRepository.EXPECT().FindByID(mock.Anything, storedUser.ID).Return(storedUser, nil).Maybe()

	middleware := NewAuthenticationMiddleware(NewAuthenticationUseCase(userRepository, accessTokenProxy, doorActivationPolicy, nil))

	engine := gin.New()
	engine.GET("/screening", middleware.HandleAdministrator, func(ginContext *gin.Context) {
		ginContext.JSON(http.StatusOK, gin.H{"viewerId": CurrentUserID(ginContext)})
	})

	return engine
}

func knockOnTheScreeningDoor(engine *gin.Engine) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, "/screening", nil)
	request.Header.Set("Authorization", "Bearer a-proof")
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)

	return recorder
}

func TestAuthenticationUseCase_TheAdministratorDoor(t *testing.T) {
	testCases := []struct {
		name         string
		user         User
		expectedCode int
		expectedBody string
	}{
		{name: "an activated administrator goes in",
			user:         User{ID: 7, Email: "admin@example.com", IsEnabled: true, IsAdmin: true},
			expectedCode: http.StatusOK, expectedBody: `{"viewerId":7}`},
		{name: "an activated user who is not an administrator is told it is an administrator feature",
			user:         User{ID: 8, Email: "alice@example.com", IsEnabled: true},
			expectedCode: http.StatusForbidden, expectedBody: `{"message":"這是管理員功能"}`},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			recorder := knockOnTheScreeningDoor(administratorDoorFor(t, testCase.user))

			require.Equal(t, testCase.expectedCode, recorder.Code)
			assert.JSONEq(t, testCase.expectedBody, recorder.Body.String())
		})
	}
}

func TestAuthenticationUseCase_TheAdministratorDoorSendsAWaitingAdministratorToActivationFirst(t *testing.T) {
	recorder := knockOnTheScreeningDoor(administratorDoorFor(t,
		User{ID: 7, Email: "admin@example.com", IsAdmin: true}))

	require.Equal(t, http.StatusForbidden, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "activationInstruction")
}
