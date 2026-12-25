package controller_test

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/user"
)

const signedInViewerID = uint(1)

// signedInProof's content is irrelevant; the mocked token proxy resolves it.
const signedInProof = "Bearer a-proof"

// doorOpenFor builds the real authentication middleware with a proof resolving to viewerID, so routes are proven to be actually guarded.
func doorOpenFor(t *testing.T, viewerID uint) gin.HandlerFunc {
	mockController := gomock.NewController(t)

	userRepository := user.NewMockUserRepository(mockController)
	userRepository.EXPECT().FindOne(gomock.Any(), viewerID).
		Return(user.User{
			ID: viewerID, Email: "viewer@example.com",
			// Enabled, because tests using this door are about the route; being disabled is tested beside the middleware.
			IsEnabled: true,
		}, nil).AnyTimes()

	accessTokenProxy := user.NewMockAccessTokenProxy(mockController)
	accessTokenProxy.EXPECT().UserIdentifiedBy("a-proof").Return(viewerID, nil).AnyTimes()

	now := func() time.Time { return time.Date(2026, 9, 10, 8, 0, 0, 0, time.UTC) }

	return user.NewAuthenticationMiddleware(
		user.NewUserApplication(
			user.NewUserService(
				userRepository,
				user.NewMockSessionRepository(mockController),
				user.NewMockPasswordProofProxy(mockController),
				accessTokenProxy,
				user.NewMockRefreshTokenProxy(mockController),
				now,
				user.SessionLifetimesVo{AccessToken: 15 * time.Minute, RefreshToken: 30 * 24 * time.Hour},
				testActivationPolicy,
				user.SignInLockoutPolicyVo{FailureThreshold: 3, LockoutDuration: 7 * 24 * time.Hour},
				nil,
			),
		),
	).Handle
}

// requestWithoutProof sends what a visitor who never signed in would send.
func requestWithoutProof(engine *gin.Engine, method string, target string, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, target, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)

	return recorder
}
