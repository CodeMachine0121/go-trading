package user

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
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

// newDoorUnderTest mounts the real middleware, mocking only the user store and the token reader.
func newDoorUnderTest(t *testing.T, storedUser User, proofIsGood bool) doorUnderTest {
	gin.SetMode(gin.TestMode)
	mockController := gomock.NewController(t)

	userRepository := NewMockUserRepository(mockController)
	accessTokenProxy := NewMockAccessTokenProxy(mockController)

	if proofIsGood {
		accessTokenProxy.EXPECT().UserIdentifiedBy("a-proof").
			Return(storedUser.ID, nil).AnyTimes()
		userRepository.EXPECT().FindOne(gomock.Any(), storedUser.ID).
			Return(storedUser, nil).AnyTimes()
	}

	middleware := NewAuthenticationMiddleware(
		NewUserApplication(
			NewUserService(
				userRepository,
				NewMockSessionRepository(mockController),
				NewMockPasswordProofProxy(mockController),
				accessTokenProxy,
				NewMockRefreshTokenProxy(mockController),
				nil,
				SessionLifetimesVo{AccessToken: 15 * time.Minute, RefreshToken: 30 * 24 * time.Hour},
				doorActivationPolicy,
				SignInLockoutPolicyVo{FailureThreshold: 3, LockoutDuration: 7 * 24 * time.Hour},
				nil,
			),
		),
	)

	handlerRunCount := 0
	engine := gin.New()
	engine.GET("/behind-the-door", middleware.Handle, func(ginContext *gin.Context) {
		handlerRunCount++
		ginContext.JSON(http.StatusOK, gin.H{"viewerId": CurrentUserID(ginContext)})
	})

	return doorUnderTest{engine: engine, handlerRunCount: &handlerRunCount}
}

func (door doorUnderTest) knock(authorization string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, "/behind-the-door", nil)
	if authorization != "" {
		request.Header.Set("Authorization", authorization)
	}

	recorder := httptest.NewRecorder()
	door.engine.ServeHTTP(recorder, request)

	return recorder
}

func TestTheDoorLetsInSomebodyWhoHasBeenLetIn(t *testing.T) {
	door := newDoorUnderTest(t,
		User{ID: 7, Email: "alice@example.com", IsEnabled: true}, true)

	recorder := door.knock("Bearer a-proof")

	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, 1, *door.handlerRunCount)
	assert.JSONEq(t, `{"viewerId":7}`, recorder.Body.String())
}

func TestTheDoorTurnsAwaySomebodyStillWaitingToBeLetIn(t *testing.T) {
	door := newDoorUnderTest(t, User{ID: 7, Email: "alice@example.com"}, true)

	recorder := door.knock("Bearer a-proof")

	// 403, not 401: the sign-in is valid, so sending them to sign in again cannot help.
	require.Equal(t, http.StatusForbidden, recorder.Code)
	assert.Equal(t, 0, *door.handlerRunCount)
}

func TestTheDoorTellsAWaitingPersonWhereToWriteAndWhatToPutInTheSubject(t *testing.T) {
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

func TestTheDoorTurnsAwayAnUnprovenRequestWithADifferentAnswer(t *testing.T) {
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

func TestTheDoorReadsTheSchemeWithoutRegardToCase(t *testing.T) {
	door := newDoorUnderTest(t,
		User{ID: 7, Email: "alice@example.com", IsEnabled: true}, true)

	recorder := door.knock("bearer a-proof")

	assert.Equal(t, http.StatusOK, recorder.Code)
}

func TestTheWebOnlyDoorTurnsAwayAConnectorsSignIn(t *testing.T) {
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
			mockController := gomock.NewController(t)
			storedUser := User{ID: 7, Email: "alice@example.com", IsEnabled: true}
			userRepository := NewMockUserRepository(mockController)
			userRepository.EXPECT().FindOne(gomock.Any(), storedUser.ID).Return(storedUser, nil).AnyTimes()
			accessTokenProxy := NewMockAccessTokenProxy(mockController)
			accessTokenProxy.EXPECT().ClaimsOf("a-proof").Return(AccessTokenClaimsVo{
				UserID: storedUser.ID, Audience: testCase.audience,
				ConnectorClientIdentifier: testCase.connectorClientIdentifier, ExpiresAt: time.Now().Add(time.Minute),
			}, nil).AnyTimes()

			middleware := NewAuthenticationMiddleware(
				NewUserApplication(
					NewUserService(
						userRepository,
						NewMockSessionRepository(mockController),
						NewMockPasswordProofProxy(mockController),
						accessTokenProxy,
						NewMockRefreshTokenProxy(mockController),
						nil,
						SessionLifetimesVo{AccessToken: 15 * time.Minute, RefreshToken: 30 * 24 * time.Hour},
						doorActivationPolicy,
						SignInLockoutPolicyVo{FailureThreshold: 3, LockoutDuration: 7 * 24 * time.Hour},
						nil,
					),
				),
			)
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

// administratorDoorFor mounts the real administrator guard; connector and browser tokens resolve alike through the token reader.
func administratorDoorFor(t *testing.T, storedUser User) *gin.Engine {
	gin.SetMode(gin.TestMode)
	mockController := gomock.NewController(t)
	userRepository := NewMockUserRepository(mockController)
	accessTokenProxy := NewMockAccessTokenProxy(mockController)
	accessTokenProxy.EXPECT().UserIdentifiedBy("a-proof").Return(storedUser.ID, nil).AnyTimes()
	userRepository.EXPECT().FindOne(gomock.Any(), storedUser.ID).Return(storedUser, nil).AnyTimes()

	middleware := NewAuthenticationMiddleware(NewUserApplication(NewUserService(
		userRepository, NewMockSessionRepository(mockController), NewMockPasswordProofProxy(mockController),
		accessTokenProxy, NewMockRefreshTokenProxy(mockController), nil,
		SessionLifetimesVo{AccessToken: 15 * time.Minute, RefreshToken: 30 * 24 * time.Hour}, doorActivationPolicy,
		SignInLockoutPolicyVo{FailureThreshold: 3, LockoutDuration: 7 * 24 * time.Hour}, nil)))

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

func TestTheAdministratorDoor(t *testing.T) {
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

func TestTheAdministratorDoorSendsAWaitingAdministratorToActivationFirst(t *testing.T) {
	recorder := knockOnTheScreeningDoor(administratorDoorFor(t,
		User{ID: 7, Email: "admin@example.com", IsAdmin: true}))

	require.Equal(t, http.StatusForbidden, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "activationInstruction")
}
