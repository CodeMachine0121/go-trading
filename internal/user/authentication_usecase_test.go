package user

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestAuthenticationUseCase_IdentifyUser(t *testing.T) {
	t.Run("says who a proof belongs to", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.accessTokenProxy.EXPECT().UserIdentifiedBy("a-signed-token").Return(uint(7), nil).Once()
		fixture.userRepository.EXPECT().
			FindByID(mock.Anything, uint(7)).
			Return(aStoredUser(7, "james@example.com"), nil).Once()

		userDto, err := fixture.authenticationUseCase.IdentifyUser(t.Context(), "a-signed-token")

		require.NoError(t, err)
		assert.Equal(t, uint(7), userDto.ID)
		assert.Equal(t, "james@example.com", userDto.Email)
	})

	t.Run("a proof that is not one never reaches storage", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.accessTokenProxy.EXPECT().
			UserIdentifiedBy(mock.Anything).
			Return(uint(0), ErrAuthenticationRequired).Once()

		_, err := fixture.authenticationUseCase.IdentifyUser(t.Context(), "a-tampered-token")

		require.ErrorIs(t, err, ErrAuthenticationRequired)
	})

	t.Run("an empty proof is not presented to the signing side at all", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)

		_, err := fixture.authenticationUseCase.IdentifyUser(t.Context(), "")

		require.ErrorIs(t, err, ErrAuthenticationRequired)
	})

	t.Run("a valid proof for somebody who is gone means signing in again", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.accessTokenProxy.EXPECT().UserIdentifiedBy(mock.Anything).Return(uint(7), nil).Once()
		fixture.userRepository.EXPECT().
			FindByID(mock.Anything, uint(7)).
			Return(User{}, ErrUserNotFound).Once()

		_, err := fixture.authenticationUseCase.IdentifyUser(t.Context(), "a-signed-token")

		require.ErrorIs(t, err, ErrAuthenticationRequired)
		assert.Contains(t, err.Error(), "重新登入")
	})

	t.Run("storage being broken is not dressed up as an invalid proof", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		storageFailure := errors.New("find user: connection closed")
		fixture.accessTokenProxy.EXPECT().UserIdentifiedBy(mock.Anything).Return(uint(7), nil).Once()
		fixture.userRepository.EXPECT().
			FindByID(mock.Anything, uint(7)).
			Return(User{}, storageFailure).Once()

		_, err := fixture.authenticationUseCase.IdentifyUser(t.Context(), "a-signed-token")

		require.ErrorIs(t, err, storageFailure)
		assert.NotErrorIs(t, err, ErrAuthenticationRequired)
	})

	t.Run("answers somebody still waiting, and says what to do about it", func(t *testing.T) {
		// This check deliberately does not require activation, so a pending user can learn they
		// were let in.
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.accessTokenProxy.EXPECT().UserIdentifiedBy("a-signed-token").Return(uint(7), nil).Once()
		fixture.userRepository.EXPECT().
			FindByID(mock.Anything, uint(7)).
			Return(aStoredUser(7, "james@example.com"), nil).Once()

		userDto, err := fixture.authenticationUseCase.IdentifyUser(t.Context(), "a-signed-token")

		require.NoError(t, err)
		assert.False(t, userDto.IsEnabled)
		require.NotNil(t, userDto.ActivationInstruction)
		assert.Equal(t,
			"console access request：james@example.com", userDto.ActivationInstruction.Subject)
	})

	t.Run("stops saying it once they have been let in", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.accessTokenProxy.EXPECT().UserIdentifiedBy("a-signed-token").Return(uint(7), nil).Once()
		fixture.userRepository.EXPECT().
			FindByID(mock.Anything, uint(7)).
			Return(aLetInUser(7, "james@example.com"), nil).Once()

		userDto, err := fixture.authenticationUseCase.IdentifyUser(t.Context(), "a-signed-token")

		require.NoError(t, err)
		assert.True(t, userDto.IsEnabled)
		assert.Nil(t, userDto.ActivationInstruction)
	})
}

func TestAuthenticationUseCase_IdentifyActivatedUser(t *testing.T) {
	t.Run("hands over somebody who has been let in", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.accessTokenProxy.EXPECT().UserIdentifiedBy("a-signed-token").Return(uint(7), nil).Once()
		fixture.userRepository.EXPECT().
			FindByID(mock.Anything, uint(7)).
			Return(aLetInUser(7, "james@example.com"), nil).Once()

		userDto, err := fixture.authenticationUseCase.IdentifyActivatedUser(t.Context(), "a-signed-token")

		require.NoError(t, err)
		assert.Equal(t, uint(7), userDto.ID)
		assert.True(t, userDto.IsEnabled)
	})

	t.Run("refuses somebody still waiting, carrying what to do about it", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.accessTokenProxy.EXPECT().UserIdentifiedBy("a-signed-token").Return(uint(7), nil).Once()
		fixture.userRepository.EXPECT().
			FindByID(mock.Anything, uint(7)).
			Return(aStoredUser(7, "james@example.com"), nil).Once()

		_, err := fixture.authenticationUseCase.IdentifyActivatedUser(t.Context(), "a-signed-token")

		require.ErrorIs(t, err, ErrAccountNotActivated)

		var notActivated AccountNotActivatedError
		require.ErrorAs(t, err, &notActivated)
		assert.Equal(t, "gatekeeper@example.com", notActivated.Instruction.RequestMailbox)
		assert.Equal(t,
			"console access request：james@example.com", notActivated.Instruction.Subject)
	})

	t.Run("not being let in is never reported as needing to sign in", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.accessTokenProxy.EXPECT().UserIdentifiedBy("a-signed-token").Return(uint(7), nil).Once()
		fixture.userRepository.EXPECT().
			FindByID(mock.Anything, uint(7)).
			Return(aStoredUser(7, "james@example.com"), nil).Once()

		_, err := fixture.authenticationUseCase.IdentifyActivatedUser(t.Context(), "a-signed-token")

		assert.NotErrorIs(t, err, ErrAuthenticationRequired)
	})

	t.Run("a proof nobody can read is refused before activation is looked at", func(t *testing.T) {
		testCases := []struct {
			name        string
			accessToken string
			proofFails  bool
		}{
			{name: "nothing was presented", accessToken: ""},
			{name: "the proof was tampered with", accessToken: "a-tampered-token", proofFails: true},
		}

		for _, testCase := range testCases {
			t.Run(testCase.name, func(t *testing.T) {
				fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
				if testCase.proofFails {
					fixture.accessTokenProxy.EXPECT().
						UserIdentifiedBy(mock.Anything).
						Return(uint(0), ErrAuthenticationRequired).Once()
				}

				_, err := fixture.authenticationUseCase.IdentifyActivatedUser(
					t.Context(), testCase.accessToken)

				// Activation cannot be reported for an account that was never identified.
				require.ErrorIs(t, err, ErrAuthenticationRequired)
				assert.NotErrorIs(t, err, ErrAccountNotActivated)
			})
		}
	})

	t.Run("a valid proof for somebody who is gone means signing in again", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.accessTokenProxy.EXPECT().UserIdentifiedBy(mock.Anything).Return(uint(7), nil).Once()
		fixture.userRepository.EXPECT().
			FindByID(mock.Anything, uint(7)).
			Return(User{}, ErrUserNotFound).Once()

		_, err := fixture.authenticationUseCase.IdentifyActivatedUser(t.Context(), "a-signed-token")

		require.ErrorIs(t, err, ErrAuthenticationRequired)
		assert.NotErrorIs(t, err, ErrAccountNotActivated)
	})

	t.Run("storage being broken is not dressed up as either refusal", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		storageFailure := errors.New("find user: connection closed")
		fixture.accessTokenProxy.EXPECT().UserIdentifiedBy(mock.Anything).Return(uint(7), nil).Once()
		fixture.userRepository.EXPECT().
			FindByID(mock.Anything, uint(7)).
			Return(User{}, storageFailure).Once()

		_, err := fixture.authenticationUseCase.IdentifyActivatedUser(t.Context(), "a-signed-token")

		require.ErrorIs(t, err, storageFailure)
		assert.NotErrorIs(t, err, ErrAuthenticationRequired)
		assert.NotErrorIs(t, err, ErrAccountNotActivated)
	})

	t.Run("the same proof starts working the moment somebody is let in", func(t *testing.T) {
		// Standing is read fresh each time rather than signed into the token, so activation applies
		// without re-sign-in.
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.accessTokenProxy.EXPECT().
			UserIdentifiedBy("a-signed-token").Return(uint(7), nil).Times(2)
		mock.InOrder(
			fixture.userRepository.EXPECT().
				FindByID(mock.Anything, uint(7)).
				Return(aStoredUser(7, "james@example.com"), nil).Once(),
			fixture.userRepository.EXPECT().
				FindByID(mock.Anything, uint(7)).
				Return(aLetInUser(7, "james@example.com"), nil).Once(),
		)

		_, beforeError := fixture.authenticationUseCase.IdentifyActivatedUser(
			t.Context(), "a-signed-token")
		userDto, afterError := fixture.authenticationUseCase.IdentifyActivatedUser(
			t.Context(), "a-signed-token")

		require.ErrorIs(t, beforeError, ErrAccountNotActivated)
		require.NoError(t, afterError)
		assert.True(t, userDto.IsEnabled)
	})
}

func TestAuthenticationUseCase_IdentifyActivatedWebUser(t *testing.T) {
	testCases := []struct {
		name                      string
		audience                  string
		connectorClientIdentifier string
		expectedError             error
	}{
		{name: "a web sign-in is handed over", audience: ""},
		{name: "a connector's sign-in is refused as needing to sign in",
			audience: "https://mcp.example.com", expectedError: ErrAuthenticationRequired},
		{name: "a connector's sign-in without audience is still refused by its connector mark",
			connectorClientIdentifier: "client-A", expectedError: ErrAuthenticationRequired},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
			fixture.accessTokenProxy.EXPECT().ClaimsOf("a-signed-token").Return(AccessTokenClaimsVo{
				UserID: 7, Audience: testCase.audience, ConnectorClientIdentifier: testCase.connectorClientIdentifier,
				ExpiresAt: accessTokenExpiry,
			}, nil).Once()
			fixture.userRepository.EXPECT().FindByID(mock.Anything, uint(7)).
				Return(aLetInUser(7, "james@example.com"), nil).Maybe()

			userDto, err := fixture.authenticationUseCase.IdentifyActivatedWebUser(t.Context(), "a-signed-token")

			if testCase.expectedError != nil {
				require.ErrorIs(t, err, testCase.expectedError)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, uint(7), userDto.ID)
		})
	}

	t.Run("no proof at all is refused without reading any", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)

		_, err := fixture.authenticationUseCase.IdentifyActivatedWebUser(t.Context(), "")

		require.ErrorIs(t, err, ErrAuthenticationRequired)
	})

	t.Run("a proof nobody can read is refused", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.accessTokenProxy.EXPECT().ClaimsOf("a-tampered-token").
			Return(AccessTokenClaimsVo{}, ErrAuthenticationRequired).Once()

		_, err := fixture.authenticationUseCase.IdentifyActivatedWebUser(t.Context(), "a-tampered-token")

		require.ErrorIs(t, err, ErrAuthenticationRequired)
	})
}
