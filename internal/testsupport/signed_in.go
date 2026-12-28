package testsupport

import (
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/mock"

	"github.com/CodeMachine0121/go-trading/internal/user"
)

// The tests of user itself open their door with newGuard: inside its package they cannot import a folder that imports
// user.

// ActivationPolicy uses a stand-in address: the tests are about the subject being assembled from the setting.
var ActivationPolicy = user.AccountActivationPolicyVo{
	RequestMailbox: "gatekeeper@example.com",
	SubjectPrefix:  "console access request",
}

// SignedInViewerID is who every signed-in request of these tests comes from.
const SignedInViewerID = uint(1)

// SignedInProof's content is irrelevant; the mocked token proxy resolves it.
const SignedInProof = "Bearer a-proof"

// DoorOpenFor builds the real authentication middleware with a proof resolving to viewerID, so routes are proven to be
// actually guarded.
func DoorOpenFor(t *testing.T, viewerID uint) gin.HandlerFunc {

	userRepository := user.NewMockUserRepository(t)
	userRepository.EXPECT().FindByID(mock.Anything, viewerID).
		Return(user.User{
			ID: viewerID, Email: "viewer@example.com",
			// Enabled, because tests using this door are about the route; being disabled is tested beside the
			// middleware.
			IsEnabled: true,
		}, nil).Maybe()

	accessTokenProxy := user.NewMockAccessTokenProxy(t)
	accessTokenProxy.EXPECT().UserIdentifiedBy("a-proof").Return(viewerID, nil).Maybe()

	return user.NewAuthenticationMiddleware(
		user.NewAuthenticationUseCase(userRepository, accessTokenProxy, ActivationPolicy, nil),
	).Handle
}
