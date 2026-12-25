package user

import (
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/mock/gomock"
)

const signedInViewerID = uint(1)

// signedInProof's content is irrelevant; the mocked token proxy resolves it.
const signedInProof = "Bearer a-proof"

// doorOpenFor builds the real authentication middleware with a proof resolving to viewerID, so routes are proven to be actually guarded.
func doorOpenFor(t *testing.T, viewerID uint) gin.HandlerFunc {
	mockController := gomock.NewController(t)

	userRepository := NewMockUserRepository(mockController)
	userRepository.EXPECT().FindOne(gomock.Any(), viewerID).
		Return(User{
			ID: viewerID, Email: "viewer@example.com",
			// Enabled, because tests using this door are about the route; being disabled is tested beside the middleware.
			IsEnabled: true,
		}, nil).AnyTimes()

	accessTokenProxy := NewMockAccessTokenProxy(mockController)
	accessTokenProxy.EXPECT().UserIdentifiedBy("a-proof").Return(viewerID, nil).AnyTimes()

	now := func() time.Time { return time.Date(2026, 9, 10, 8, 0, 0, 0, time.UTC) }

	return NewAuthenticationMiddleware(
		NewUserApplication(
			NewUserService(
				userRepository,
				NewMockSessionRepository(mockController),
				NewMockPasswordProofProxy(mockController),
				accessTokenProxy,
				NewMockRefreshTokenProxy(mockController),
				now,
				SessionLifetimesVo{AccessToken: 15 * time.Minute, RefreshToken: 30 * 24 * time.Hour},
				testActivationPolicy,
				SignInLockoutPolicyVo{FailureThreshold: 3, LockoutDuration: 7 * 24 * time.Hour},
				nil,
			),
		),
	).Handle
}
