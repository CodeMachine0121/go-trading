package service_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
)

func TestIntrospectionAndTheRequestAfterItReadTheUserOnce(t *testing.T) {
	baseTime := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	sessionLifetimes := vo.SessionLifetimesVo{
		AccessToken:  15 * time.Minute,
		RefreshToken: 30 * 24 * time.Hour,
	}
	activationPolicy := vo.AccountActivationPolicyVo{
		RequestMailbox: "ops@example.com",
		SubjectPrefix:  "activation",
	}
	lockoutPolicy := vo.SignInLockoutPolicyVo{
		FailureThreshold: 3,
		LockoutDuration:  7 * 24 * time.Hour,
	}

	mockController := gomock.NewController(t)
	userRepository := mocks.NewMockIUserRepository(mockController)
	accessTokenProxy := mocks.NewMockIAccessTokenProxy(mockController)
	now := func() time.Time { return baseTime }
	clockProxy := mocks.NewMockIClockProxy(mockController)
	clockProxy.EXPECT().Now().Return(baseTime).AnyTimes()

	sharedMemory := service.NewUserIdentityMemory(now, 30*time.Second, 100)
	userService := service.NewUserService(
		userRepository,
		mocks.NewMockISessionRepository(mockController),
		mocks.NewMockIPasswordProofProxy(mockController),
		accessTokenProxy,
		mocks.NewMockIRefreshTokenProxy(mockController),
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
		mocks.NewMockISessionRepository(mockController),
		userRepository,
		accessTokenProxy,
		mocks.NewMockIRefreshTokenProxy(mockController),
		mocks.NewMockIOpaqueIdentifierProxy(mockController),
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

	accessTokenProxy.EXPECT().ClaimsOf("connector-jwt").Return(vo.AccessTokenClaimsVo{
		UserID:                    7,
		Audience:                  "https://mcp.example.com",
		ConnectorClientIdentifier: "client-A",
		ExpiresAt:                 baseTime.Add(15 * time.Minute),
	}, nil).Times(1)
	accessTokenProxy.EXPECT().UserIdentifiedBy("connector-jwt").Return(uint(7), nil).Times(1)
	// Only ONE database lookup across introspection + immediate authenticated API call!
	userRepository.EXPECT().FindOne(gomock.Any(), uint(7)).
		Return(entities.User{ID: 7, Email: "alice@example.com", IsEnabled: true}, nil).Times(1)

	introspectionDto, introspectError := connectorService.IntrospectAccessToken(t.Context(), "connector-jwt")
	require.NoError(t, introspectError)
	assert.True(t, introspectionDto.Active)

	userDto, identifyError := userService.IdentifyActivatedUser(t.Context(), "connector-jwt")
	require.NoError(t, identifyError)
	assert.Equal(t, uint(7), userDto.ID)
}
