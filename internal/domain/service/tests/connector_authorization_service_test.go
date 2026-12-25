package service_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/user"
)

func TestIntrospectionAndTheRequestAfterItReadTheUserOnce(t *testing.T) {
	baseTime := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	sessionLifetimes := user.SessionLifetimesVo{
		AccessToken:  15 * time.Minute,
		RefreshToken: 30 * 24 * time.Hour,
	}
	activationPolicy := user.AccountActivationPolicyVo{
		RequestMailbox: "ops@example.com",
		SubjectPrefix:  "activation",
	}
	lockoutPolicy := user.SignInLockoutPolicyVo{
		FailureThreshold: 3,
		LockoutDuration:  7 * 24 * time.Hour,
	}

	mockController := gomock.NewController(t)
	userRepository := user.NewMockUserRepository(mockController)
	accessTokenProxy := user.NewMockAccessTokenProxy(mockController)
	now := func() time.Time { return baseTime }
	clockProxy := mocks.NewMockIClockProxy(mockController)
	clockProxy.EXPECT().Now().Return(baseTime).AnyTimes()

	sharedMemory := user.NewUserIdentityMemory(now, 30*time.Second, 100)
	userService := user.NewUserService(
		userRepository,
		user.NewMockSessionRepository(mockController),
		user.NewMockPasswordProofProxy(mockController),
		accessTokenProxy,
		user.NewMockRefreshTokenProxy(mockController),
		now,
		sessionLifetimes,
		activationPolicy,
		lockoutPolicy,
		sharedMemory,
	)
	connectorService := service.NewConnectorAuthorizationService(
		mocks.NewMockIConnectorClientRepository(mockController),
		mocks.NewMockIConnectorAuthorizationRequestRepository(mockController),
		mocks.NewMockIConnectorAuthorizationCodeRepository(mockController),
		user.NewMockSessionRepository(mockController),
		userRepository,
		accessTokenProxy,
		user.NewMockRefreshTokenProxy(mockController),
		user.NewMockOpaqueIdentifierProxy(mockController),
		clockProxy,
		sessionLifetimes,
		vo.ConnectorAuthorizationPolicyVo{
			PublicBaseUrl:   "https://api.example.com",
			FrontendBaseUrl: "https://web.example.com",
			RequestLifetime: 10 * time.Minute,
			CodeLifetime:    5 * time.Minute,
		},
		sharedMemory,
		userService,
	)

	accessTokenProxy.EXPECT().ClaimsOf("connector-jwt").Return(user.AccessTokenClaimsVo{
		UserID:                    7,
		Audience:                  "https://mcp.example.com",
		ConnectorClientIdentifier: "client-A",
		ExpiresAt:                 baseTime.Add(15 * time.Minute),
	}, nil).Times(1)
	accessTokenProxy.EXPECT().UserIdentifiedBy("connector-jwt").Return(uint(7), nil).Times(1)
	// Only ONE database lookup across introspection + immediate authenticated API call!
	userRepository.EXPECT().FindOne(gomock.Any(), uint(7)).
		Return(user.User{ID: 7, Email: "alice@example.com", IsEnabled: true}, nil).Times(1)

	introspectionDto, introspectError := connectorService.IntrospectAccessToken(t.Context(), "connector-jwt")
	require.NoError(t, introspectError)
	assert.True(t, introspectionDto.Active)

	userDto, identifyError := userService.IdentifyActivatedUser(t.Context(), "connector-jwt")
	require.NoError(t, identifyError)
	assert.Equal(t, uint(7), userDto.ID)
}
