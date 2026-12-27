package user

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

// signInMoment is the fixed clock reading so expiries are nameable values.
var signInMoment = time.Date(2026, 9, 5, 8, 0, 0, 0, time.UTC)

// Expiries are written out rather than computed so tests assert the requirement, not the code's
// arithmetic.
var (
	accessTokenExpiry  = time.Date(2026, 9, 5, 8, 15, 0, 0, time.UTC)
	refreshTokenExpiry = time.Date(2026, 10, 5, 8, 0, 0, 0, time.UTC)
)

var sessionLifetimes = SessionLifetimesVo{
	AccessToken:  15 * time.Minute,
	RefreshToken: 30 * 24 * time.Hour,
}

// activationPolicy uses a stand-in mailbox; the tests only care that the subject follows the
// setting.
var activationPolicy = AccountActivationPolicyVo{
	RequestMailbox: "gatekeeper@example.com",
	SubjectPrefix:  "console access request",
}

// lockoutPolicy uses the shipped defaults so "the third wrong password" means the same here.
var lockoutPolicy = SignInLockoutPolicyVo{
	FailureThreshold: 3,
	LockoutDuration:  7 * 24 * time.Hour,
}

var lockoutExpiry = time.Date(2026, 9, 12, 8, 0, 0, 0, time.UTC)

// signInOutcomeRecorder captures the standing each sign-in writes, so tests assert values rather
// than calls and unrelated tests need no extra expectations.
type signInOutcomeRecorder struct {
	states  []SignInLockoutStateVo
	userIDs []uint
	// observedCounts is the streak each write was guarded on.
	observedCounts []int
	failure        error
	// staleWrites is how many upcoming writes are refused as stale, simulating concurrent attempts.
	staleWrites int
}

func (recorder *signInOutcomeRecorder) only(t *testing.T) SignInLockoutStateVo {
	t.Helper()
	require.Len(t, recorder.states, 1, "一次登入只該寫回一次狀態")

	return recorder.states[0]
}

type userUseCaseUnderTest struct {
	userUseCase           *UserUseCase
	authenticationUseCase *AuthenticationUseCase
	signInOutcome         *signInOutcomeRecorder
	userRepository        *MockUserRepository
	sessionRepository     *MockSessionRepository
	passwordProofProxy    *MockPasswordProofProxy
	accessTokenProxy      *MockAccessTokenProxy
	refreshTokenProxy     *MockRefreshTokenProxy
}

// newUserUseCaseUnderTest uses the real domain service, mocking only stores, cryptographic
// proxies and the clock.
func newUserUseCaseUnderTest(
	t *testing.T, lifetimes SessionLifetimesVo,
) userUseCaseUnderTest {
	userRepository := NewMockUserRepository(t)
	sessionRepository := NewMockSessionRepository(t)
	passwordProofProxy := NewMockPasswordProofProxy(t)
	accessTokenProxy := NewMockAccessTokenProxy(t)
	refreshTokenProxy := NewMockRefreshTokenProxy(t)

	signInOutcome := &signInOutcomeRecorder{}
	userRepository.EXPECT().
		SaveSignInLockoutState(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ context.Context, userID uint, observedFailedSignInCount int,
			state SignInLockoutStateVo,
		) error {
			if signInOutcome.failure != nil {
				return signInOutcome.failure
			}
			if signInOutcome.staleWrites > 0 {
				signInOutcome.staleWrites--

				return ErrSignInLockoutStateStale
			}
			signInOutcome.userIDs = append(signInOutcome.userIDs, userID)
			signInOutcome.observedCounts = append(
				signInOutcome.observedCounts, observedFailedSignInCount)
			signInOutcome.states = append(signInOutcome.states, state)

			return nil
		}).Maybe()

	return userUseCaseUnderTest{
		signInOutcome: signInOutcome,
		userUseCase: NewUserUseCase(
			userRepository, sessionRepository, passwordProofProxy,
			accessTokenProxy, refreshTokenProxy, func() time.Time { return signInMoment }, lifetimes,
			activationPolicy, lockoutPolicy, nil),
		authenticationUseCase: NewAuthenticationUseCase(userRepository, accessTokenProxy, activationPolicy, nil),
		userRepository:        userRepository,
		sessionRepository:     sessionRepository,
		passwordProofProxy:    passwordProofProxy,
		accessTokenProxy:      accessTokenProxy,
		refreshTokenProxy:     refreshTokenProxy,
	}
}

// The digest deliberately differs from the value, since the tests check which of the two travels
// where.
func aMintedRefreshToken() RefreshTokenVo {
	return RefreshTokenVo{Value: "a-refresh-token", Digest: "a-refresh-token-digest"}
}

func (fixture userUseCaseUnderTest) expectSessionOpened() {
	fixture.refreshTokenProxy.EXPECT().Mint().Return(aMintedRefreshToken(), nil).Once()
	fixture.accessTokenProxy.EXPECT().
		Issue(mock.Anything).
		Return(AccessTokenVo{AccessToken: "a-signed-token", ExpiresAt: accessTokenExpiry}, nil).Once()
	fixture.sessionRepository.EXPECT().
		Save(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, session Session) (Session, error) {
			session.ID = 11
			return session, nil
		}).Once()
}

func aRegistrationDto() UserRegistrationDto {
	return UserRegistrationDto{Email: "James@Example.com", Password: "correct horse"}
}

func aStoredUser(id uint, email string) User {
	return User{
		ID:            id,
		Email:         email,
		PasswordProof: "a-password-proof",
		CreatedAt:     signInMoment,
		UpdatedAt:     signInMoment,
	}
}

func aLetInUser(id uint, email string) User {
	user := aStoredUser(id, email)
	user.IsEnabled = true

	return user
}

func TestUserUseCaseRegisterUser(t *testing.T) {
	t.Run("turns the password into a proof and stores what came back", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.passwordProofProxy.EXPECT().Prove("correct horse").Return("a-password-proof", nil).Once()
		fixture.userRepository.EXPECT().
			Save(mock.Anything, mock.Anything).
			RunAndReturn(func(_ context.Context, user User) (User, error) {
				assert.Equal(t, uint(0), user.ID, "還不存在的使用者不帶自己的識別碼")
				assert.Equal(t, "james@example.com", user.Email)
				assert.Equal(t, "a-password-proof", user.PasswordProof)

				return aStoredUser(7, user.Email), nil
			}).Once()

		userDto, err := fixture.userUseCase.RegisterUser(t.Context(), aRegistrationDto())

		require.NoError(t, err)
		assert.Equal(t, uint(7), userDto.ID)
		assert.Equal(t, "james@example.com", userDto.Email)
	})

	t.Run("nobody arrives already let in", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.passwordProofProxy.EXPECT().Prove(mock.Anything).Return("a-password-proof", nil).Once()
		fixture.userRepository.EXPECT().
			Save(mock.Anything, mock.Anything).
			RunAndReturn(func(_ context.Context, user User) (User, error) {
				// Registration cannot set activation, so rows always arrive pending.
				assert.False(t, user.IsEnabled)

				return aStoredUser(7, user.Email), nil
			}).Once()

		userDto, err := fixture.userUseCase.RegisterUser(t.Context(), aRegistrationDto())

		require.NoError(t, err)
		assert.False(t, userDto.IsEnabled)
	})

	t.Run("says where to write and what to put in the subject", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.passwordProofProxy.EXPECT().Prove(mock.Anything).Return("a-password-proof", nil).Once()
		fixture.userRepository.EXPECT().
			Save(mock.Anything, mock.Anything).
			RunAndReturn(func(_ context.Context, user User) (User, error) {
				return aStoredUser(7, user.Email), nil
			}).Once()

		// The subject must carry the normalised stored address, since that is what the inbox reader
		// matches on.
		userDto, err := fixture.userUseCase.RegisterUser(t.Context(), aRegistrationDto())

		require.NoError(t, err)
		require.NotNil(t, userDto.ActivationInstruction)
		assert.Equal(t, "gatekeeper@example.com", userDto.ActivationInstruction.RequestMailbox)
		assert.Equal(t,
			"console access request：james@example.com", userDto.ActivationInstruction.Subject)
	})

	t.Run("refuses an address that is not one without touching anything", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)

		registrationDto := aRegistrationDto()
		registrationDto.Email = "not-an-email"

		_, err := fixture.userUseCase.RegisterUser(t.Context(), registrationDto)

		require.ErrorIs(t, err, ErrUserValidation)
	})

	t.Run("refuses a password that breaks a rule without deriving anything", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)

		registrationDto := aRegistrationDto()
		registrationDto.Password = "short"

		_, err := fixture.userUseCase.RegisterUser(t.Context(), registrationDto)

		require.ErrorIs(t, err, ErrUserValidation)
	})

	t.Run("stores nothing when the proof cannot be derived", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		deriveFailure := errors.New("derive password proof: boom")
		fixture.passwordProofProxy.EXPECT().Prove(mock.Anything).Return("", deriveFailure).Once()

		_, err := fixture.userUseCase.RegisterUser(t.Context(), aRegistrationDto())

		require.ErrorIs(t, err, deriveFailure)
	})

	t.Run("hands back an address somebody already holds as its own refusal", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.passwordProofProxy.EXPECT().Prove(mock.Anything).Return("a-password-proof", nil).Once()
		fixture.userRepository.EXPECT().
			Save(mock.Anything, mock.Anything).
			Return(User{}, EmailAlreadyRegistered("james@example.com")).Once()

		_, err := fixture.userUseCase.RegisterUser(t.Context(), aRegistrationDto())

		require.ErrorIs(t, err, ErrEmailAlreadyRegistered)
		assert.Contains(t, err.Error(), "james@example.com")
	})

	t.Run("hands back a storage failure as itself", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		storageFailure := errors.New("save user: connection closed")
		fixture.passwordProofProxy.EXPECT().Prove(mock.Anything).Return("a-password-proof", nil).Once()
		fixture.userRepository.EXPECT().
			Save(mock.Anything, mock.Anything).
			Return(User{}, storageFailure).Once()

		_, err := fixture.userUseCase.RegisterUser(t.Context(), aRegistrationDto())

		require.ErrorIs(t, err, storageFailure)
	})
}

func aSignInDto() SignInDto {
	return SignInDto{Email: "　JAMES@Example.com　", Password: "correct horse"}
}

func TestUserUseCaseSignIn(t *testing.T) {
	t.Run("hands back both halves of the session it opened", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.userRepository.EXPECT().
			FindOneByEmail(mock.Anything, "james@example.com").
			Return(aStoredUser(7, "james@example.com"), nil).Once()
		fixture.passwordProofProxy.EXPECT().
			Matches("correct horse", "a-password-proof").
			Return(true).Once()
		fixture.refreshTokenProxy.EXPECT().Mint().Return(aMintedRefreshToken(), nil).Once()
		fixture.accessTokenProxy.EXPECT().
			Issue(AccessTokenClaimsVo{UserID: 7, ExpiresAt: accessTokenExpiry}).
			Return(AccessTokenVo{AccessToken: "a-signed-token", ExpiresAt: accessTokenExpiry}, nil).Once()
		fixture.sessionRepository.EXPECT().
			Save(mock.Anything, mock.Anything).
			RunAndReturn(func(_ context.Context, session Session) (Session, error) {
				session.ID = 11
				return session, nil
			}).Once()

		sessionTokensDto, err := fixture.userUseCase.SignIn(t.Context(), aSignInDto())

		require.NoError(t, err)
		assert.Equal(t, "a-signed-token", sessionTokensDto.AccessToken)
		assert.Equal(t, accessTokenExpiry, sessionTokensDto.ExpiresAt)
		// The value goes to the holder and only the digest is stored.
		assert.Equal(t, "a-refresh-token", sessionTokensDto.RefreshToken)
		assert.Equal(t, refreshTokenExpiry, sessionTokensDto.RefreshTokenExpiresAt)
	})

	t.Run("lets in somebody who has not been let in yet", func(t *testing.T) {
		// Pending users still get a session so they can see their own standing.
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.userRepository.EXPECT().
			FindOneByEmail(mock.Anything, mock.Anything).
			Return(aStoredUser(7, "james@example.com"), nil).Once()
		fixture.passwordProofProxy.EXPECT().Matches(mock.Anything, mock.Anything).Return(true).Once()
		fixture.refreshTokenProxy.EXPECT().Mint().Return(aMintedRefreshToken(), nil).Once()
		fixture.accessTokenProxy.EXPECT().
			Issue(mock.Anything).
			Return(AccessTokenVo{AccessToken: "a-signed-token"}, nil).Once()
		fixture.sessionRepository.EXPECT().
			Save(mock.Anything, mock.Anything).
			RunAndReturn(func(_ context.Context, session Session) (Session, error) {
				session.ID = 11
				return session, nil
			}).Once()

		sessionTokensDto, err := fixture.userUseCase.SignIn(t.Context(), aSignInDto())

		require.NoError(t, err)
		assert.Equal(t, "a-signed-token", sessionTokensDto.AccessToken)
	})

	t.Run("stores a session holding the digest, never the proof itself", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.userRepository.EXPECT().
			FindOneByEmail(mock.Anything, mock.Anything).
			Return(aStoredUser(7, "james@example.com"), nil).Once()
		fixture.passwordProofProxy.EXPECT().Matches(mock.Anything, mock.Anything).Return(true).Once()
		fixture.refreshTokenProxy.EXPECT().Mint().Return(aMintedRefreshToken(), nil).Once()
		fixture.accessTokenProxy.EXPECT().
			Issue(mock.Anything).
			Return(AccessTokenVo{AccessToken: "a-signed-token"}, nil).Once()
		fixture.sessionRepository.EXPECT().
			Save(mock.Anything, mock.Anything).
			RunAndReturn(func(_ context.Context, session Session) (Session, error) {
				assert.Equal(t, uint(0), session.ID, "還不存在的登入階段不帶自己的識別碼")
				assert.Equal(t, uint(7), session.UserID)
				assert.Equal(t, "a-refresh-token-digest", session.RefreshTokenDigest)
				assert.NotEqual(t, "a-refresh-token", session.RefreshTokenDigest,
					"留存的必須是算不回去的那一份，不是續用憑證本身")
				assert.Equal(t, refreshTokenExpiry, session.ExpiresAt)
				assert.Nil(t, session.RevokedAt)
				assert.NotEmpty(t, session.ChainID)

				return session, nil
			}).Once()

		_, err := fixture.userUseCase.SignIn(t.Context(), aSignInDto())

		require.NoError(t, err)
	})

	t.Run("a shorter access token expires sooner", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, SessionLifetimesVo{
			AccessToken: time.Hour, RefreshToken: 30 * 24 * time.Hour})
		fixture.userRepository.EXPECT().
			FindOneByEmail(mock.Anything, mock.Anything).
			Return(aStoredUser(7, "james@example.com"), nil).Once()
		fixture.passwordProofProxy.EXPECT().Matches(mock.Anything, mock.Anything).Return(true).Once()
		fixture.refreshTokenProxy.EXPECT().Mint().Return(aMintedRefreshToken(), nil).Once()
		fixture.accessTokenProxy.EXPECT().
			Issue(AccessTokenClaimsVo{UserID: 7, ExpiresAt: time.Date(2026, 9, 5, 9, 0, 0, 0, time.UTC)}).
			Return(AccessTokenVo{AccessToken: "a-signed-token"}, nil).Once()
		fixture.sessionRepository.EXPECT().
			Save(mock.Anything, mock.Anything).
			RunAndReturn(func(_ context.Context, session Session) (Session, error) {
				return session, nil
			}).Once()

		_, err := fixture.userUseCase.SignIn(t.Context(), aSignInDto())

		require.NoError(t, err)
	})

	t.Run("nothing is minted or stored when the pair does not match", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.userRepository.EXPECT().
			FindOneByEmail(mock.Anything, mock.Anything).
			Return(aStoredUser(7, "james@example.com"), nil).Once()
		fixture.passwordProofProxy.EXPECT().Matches(mock.Anything, mock.Anything).Return(false).Once()

		_, err := fixture.userUseCase.SignIn(t.Context(), aSignInDto())

		require.ErrorIs(t, err, ErrCredentialsRejected)
	})

	t.Run("a session that cannot be signed for leaves no session behind", func(t *testing.T) {
		// Signing before writing avoids storing a session whose proofs were never handed out.
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.userRepository.EXPECT().
			FindOneByEmail(mock.Anything, mock.Anything).
			Return(aStoredUser(7, "james@example.com"), nil).Once()
		fixture.passwordProofProxy.EXPECT().Matches(mock.Anything, mock.Anything).Return(true).Once()
		fixture.refreshTokenProxy.EXPECT().Mint().Return(aMintedRefreshToken(), nil).Once()
		fixture.accessTokenProxy.EXPECT().
			Issue(mock.Anything).
			Return(AccessTokenVo{}, ErrAccessTokenUnavailable).Once()

		_, err := fixture.userUseCase.SignIn(t.Context(), aSignInDto())

		require.ErrorIs(t, err, ErrAccessTokenUnavailable)
	})

	t.Run("a proof that cannot be minted stores nothing and signs nothing", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		mintFailure := errors.New("mint refresh token: no randomness")
		fixture.userRepository.EXPECT().
			FindOneByEmail(mock.Anything, mock.Anything).
			Return(aStoredUser(7, "james@example.com"), nil).Once()
		fixture.passwordProofProxy.EXPECT().Matches(mock.Anything, mock.Anything).Return(true).Once()
		fixture.refreshTokenProxy.EXPECT().Mint().Return(RefreshTokenVo{}, mintFailure).Once()

		_, err := fixture.userUseCase.SignIn(t.Context(), aSignInDto())

		require.ErrorIs(t, err, mintFailure)
	})

	t.Run("storage failing to open the session is not a wrong password", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		storageFailure := errors.New("save session: connection closed")
		fixture.userRepository.EXPECT().
			FindOneByEmail(mock.Anything, mock.Anything).
			Return(aStoredUser(7, "james@example.com"), nil).Once()
		fixture.passwordProofProxy.EXPECT().Matches(mock.Anything, mock.Anything).Return(true).Once()
		fixture.refreshTokenProxy.EXPECT().Mint().Return(aMintedRefreshToken(), nil).Once()
		fixture.accessTokenProxy.EXPECT().
			Issue(mock.Anything).
			Return(AccessTokenVo{AccessToken: "a-signed-token"}, nil).Once()
		fixture.sessionRepository.EXPECT().
			Save(mock.Anything, mock.Anything).
			Return(Session{}, storageFailure).Once()

		_, err := fixture.userUseCase.SignIn(t.Context(), aSignInDto())

		require.ErrorIs(t, err, storageFailure)
		assert.NotErrorIs(t, err, ErrCredentialsRejected)
	})

	t.Run("an address nobody holds is still put through the check", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.userRepository.EXPECT().
			FindOneByEmail(mock.Anything, mock.Anything).
			Return(User{}, ErrUserNotFound).Once()
		// The comparison still runs with no account, so response timing does not reveal whether the
		// address is registered.
		fixture.passwordProofProxy.EXPECT().Matches("correct horse", "").Return(false).Once()

		_, err := fixture.userUseCase.SignIn(t.Context(), aSignInDto())

		require.ErrorIs(t, err, ErrCredentialsRejected)
	})

	t.Run("both failures say exactly the same sentence", func(t *testing.T) {
		wrongPassword := newUserUseCaseUnderTest(t, sessionLifetimes)
		wrongPassword.userRepository.EXPECT().
			FindOneByEmail(mock.Anything, mock.Anything).
			Return(aStoredUser(7, "james@example.com"), nil).Once()
		wrongPassword.passwordProofProxy.EXPECT().
			Matches(mock.Anything, mock.Anything).Return(false).Once()

		noSuchAccount := newUserUseCaseUnderTest(t, sessionLifetimes)
		noSuchAccount.userRepository.EXPECT().
			FindOneByEmail(mock.Anything, mock.Anything).
			Return(User{}, ErrUserNotFound).Once()
		noSuchAccount.passwordProofProxy.EXPECT().
			Matches(mock.Anything, mock.Anything).Return(false).Once()

		_, wrongPasswordError := wrongPassword.userUseCase.SignIn(t.Context(), aSignInDto())
		_, noSuchAccountError := noSuchAccount.userUseCase.SignIn(t.Context(), aSignInDto())

		assert.Equal(t, "電子郵件或密碼不正確", wrongPasswordError.Error())
		assert.Equal(t, wrongPasswordError.Error(), noSuchAccountError.Error())
	})

	t.Run("a sign-in that cannot even be read never reaches storage", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)

		_, err := fixture.userUseCase.SignIn(
			t.Context(), SignInDto{Email: "not-an-email", Password: "correct horse"})

		require.ErrorIs(t, err, ErrCredentialsRejected)
	})

	t.Run("a password shorter than registering allows still signs in when it matches", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.userRepository.EXPECT().
			FindOneByEmail(mock.Anything, mock.Anything).
			Return(aStoredUser(7, "james@example.com"), nil).Once()
		fixture.passwordProofProxy.EXPECT().Matches("1234567", "a-password-proof").Return(true).Once()
		fixture.expectSessionOpened()

		_, err := fixture.userUseCase.SignIn(
			t.Context(), SignInDto{Email: "james@example.com", Password: "1234567"})

		require.NoError(t, err, "長度規則管的是密碼設得成什麼，不是它現在對不對")
	})

	t.Run("storage being broken is not dressed up as a wrong password", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		storageFailure := errors.New("find user by email: connection closed")
		fixture.userRepository.EXPECT().
			FindOneByEmail(mock.Anything, mock.Anything).
			Return(User{}, storageFailure).Once()

		_, err := fixture.userUseCase.SignIn(t.Context(), aSignInDto())

		require.ErrorIs(t, err, storageFailure)
		assert.NotErrorIs(t, err, ErrCredentialsRejected,
			"把系統壞掉說成密碼錯，會讓人一直重打一組本來就正確的密碼")
	})

}

func aStoredSession() Session {
	return Session{
		ID:                 11,
		UserID:             7,
		ChainID:            "a-chain",
		RefreshTokenDigest: "a-refresh-token-digest",
		ExpiresAt:          refreshTokenExpiry,
		CreatedAt:          signInMoment,
	}
}

func aRenewal() SessionRenewalDto {
	return SessionRenewalDto{RefreshToken: "a-refresh-token"}
}

func (fixture userUseCaseUnderTest) expectDigestLookup() {
	fixture.refreshTokenProxy.EXPECT().
		DigestOf("a-refresh-token").
		Return("a-refresh-token-digest").Once()
}

func TestUserUseCaseRenewSession(t *testing.T) {
	t.Run("trades the proof for a fresh pair", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.expectDigestLookup()
		fixture.sessionRepository.EXPECT().
			FindOneByDigest(mock.Anything, "a-refresh-token-digest").
			Return(aStoredSession(), nil).Once()
		fixture.userRepository.EXPECT().
			FindOne(mock.Anything, uint(7)).
			Return(aStoredUser(7, "james@example.com"), nil).Once()
		fixture.refreshTokenProxy.EXPECT().
			Mint().
			Return(RefreshTokenVo{Value: "a-newer-token", Digest: "a-newer-digest"}, nil).Once()
		fixture.accessTokenProxy.EXPECT().
			Issue(AccessTokenClaimsVo{UserID: 7, ExpiresAt: accessTokenExpiry}).
			Return(AccessTokenVo{AccessToken: "a-newer-signed-token", ExpiresAt: accessTokenExpiry}, nil).Once()
		fixture.sessionRepository.EXPECT().
			Rotate(mock.Anything, uint(11), mock.Anything).
			RunAndReturn(func(_ context.Context, _ uint, next Session) (Session, error) {
				next.ID = 12
				return next, nil
			}).Once()

		sessionTokensDto, err := fixture.userUseCase.RenewSession(t.Context(), aRenewal())

		require.NoError(t, err)
		assert.Equal(t, "a-newer-signed-token", sessionTokensDto.AccessToken)
		assert.Equal(t, "a-newer-token", sessionTokensDto.RefreshToken,
			"換回來的必須是新的那一份——回舊的等於這次換發沒有發生")
		assert.Equal(t, refreshTokenExpiry, sessionTokensDto.RefreshTokenExpiresAt)
	})

	t.Run("the successor stays on the same chain and starts its clock again", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.expectDigestLookup()
		fixture.sessionRepository.EXPECT().
			FindOneByDigest(mock.Anything, mock.Anything).
			Return(aStoredSession(), nil).Once()
		fixture.userRepository.EXPECT().
			FindOne(mock.Anything, mock.Anything).
			Return(aStoredUser(7, "james@example.com"), nil).Once()
		fixture.refreshTokenProxy.EXPECT().
			Mint().
			Return(RefreshTokenVo{Value: "a-newer-token", Digest: "a-newer-digest"}, nil).Once()
		fixture.accessTokenProxy.EXPECT().
			Issue(mock.Anything).
			Return(AccessTokenVo{AccessToken: "a-newer-signed-token"}, nil).Once()
		fixture.sessionRepository.EXPECT().
			Rotate(mock.Anything, uint(11), mock.Anything).
			RunAndReturn(func(_ context.Context, _ uint, next Session) (Session, error) {
				assert.Equal(t, "a-chain", next.ChainID,
					"同一次登入換發下來的每一段共用一條鏈——換了鏈，登出就撤不乾淨")
				assert.Equal(t, uint(7), next.UserID)
				assert.Equal(t, "a-newer-digest", next.RefreshTokenDigest)
				assert.Equal(t, refreshTokenExpiry, next.ExpiresAt,
					"到期時刻從換發當下重算，不沿用舊的")
				assert.Nil(t, next.RevokedAt)
				assert.Equal(t, uint(0), next.ID)

				return next, nil
			}).Once()

		_, err := fixture.userUseCase.RenewSession(t.Context(), aRenewal())

		require.NoError(t, err)
	})

	t.Run("a proof matching nothing is refused without tearing anything down", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.expectDigestLookup()
		fixture.sessionRepository.EXPECT().
			FindOneByDigest(mock.Anything, mock.Anything).
			Return(Session{}, ErrSessionNotFound).Once()

		_, err := fixture.userUseCase.RenewSession(t.Context(), aRenewal())

		require.ErrorIs(t, err, ErrAuthenticationRequired)
	})

	t.Run("a proof that was already used tears down the whole chain", func(t *testing.T) {
		// A reused refresh token means two copies exist, so the whole session is ended for both
		// holders.
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		revokedAt := signInMoment
		revokedSession := aStoredSession()
		revokedSession.RevokedAt = &revokedAt
		fixture.expectDigestLookup()
		fixture.sessionRepository.EXPECT().
			FindOneByDigest(mock.Anything, mock.Anything).
			Return(revokedSession, nil).Once()
		fixture.sessionRepository.EXPECT().RevokeChain(mock.Anything, "a-chain").Return(nil).Once()

		_, err := fixture.userUseCase.RenewSession(t.Context(), aRenewal())

		require.ErrorIs(t, err, ErrAuthenticationRequired)
	})

	t.Run("an expired proof is refused without tearing the chain down", func(t *testing.T) {
		// Expiry is not theft, so the session chain is left intact.
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		expiredSession := aStoredSession()
		expiredSession.ExpiresAt = signInMoment.Add(-time.Second)
		fixture.expectDigestLookup()
		fixture.sessionRepository.EXPECT().
			FindOneByDigest(mock.Anything, mock.Anything).
			Return(expiredSession, nil).Once()

		_, err := fixture.userUseCase.RenewSession(t.Context(), aRenewal())

		require.ErrorIs(t, err, ErrAuthenticationRequired)
	})

	t.Run("a proof for somebody who is gone is refused", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.expectDigestLookup()
		fixture.sessionRepository.EXPECT().
			FindOneByDigest(mock.Anything, mock.Anything).
			Return(aStoredSession(), nil).Once()
		fixture.userRepository.EXPECT().
			FindOne(mock.Anything, uint(7)).
			Return(User{}, ErrUserNotFound).Once()

		_, err := fixture.userUseCase.RenewSession(t.Context(), aRenewal())

		require.ErrorIs(t, err, ErrAuthenticationRequired)
	})

	t.Run("every way of failing says exactly the same sentence", func(t *testing.T) {
		notFound := newUserUseCaseUnderTest(t, sessionLifetimes)
		notFound.expectDigestLookup()
		notFound.sessionRepository.EXPECT().
			FindOneByDigest(mock.Anything, mock.Anything).
			Return(Session{}, ErrSessionNotFound).Once()

		expired := newUserUseCaseUnderTest(t, sessionLifetimes)
		expiredSession := aStoredSession()
		expiredSession.ExpiresAt = signInMoment.Add(-time.Second)
		expired.expectDigestLookup()
		expired.sessionRepository.EXPECT().
			FindOneByDigest(mock.Anything, mock.Anything).
			Return(expiredSession, nil).Once()

		gone := newUserUseCaseUnderTest(t, sessionLifetimes)
		gone.expectDigestLookup()
		gone.sessionRepository.EXPECT().
			FindOneByDigest(mock.Anything, mock.Anything).
			Return(aStoredSession(), nil).Once()
		gone.userRepository.EXPECT().
			FindOne(mock.Anything, mock.Anything).
			Return(User{}, ErrUserNotFound).Once()

		_, notFoundError := notFound.userUseCase.RenewSession(t.Context(), aRenewal())
		_, expiredError := expired.userUseCase.RenewSession(t.Context(), aRenewal())
		_, goneError := gone.userUseCase.RenewSession(t.Context(), aRenewal())

		assert.Equal(t, "請重新登入", notFoundError.Error())
		assert.Equal(t, notFoundError.Error(), expiredError.Error())
		assert.Equal(t, notFoundError.Error(), goneError.Error())
	})

	t.Run("an empty proof never reaches storage", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)

		_, err := fixture.userUseCase.RenewSession(t.Context(), SessionRenewalDto{})

		require.ErrorIs(t, err, ErrAuthenticationRequired)
	})

	t.Run("storage being broken is not a reason to sign in again", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		storageFailure := errors.New("find session: connection closed")
		fixture.expectDigestLookup()
		fixture.sessionRepository.EXPECT().
			FindOneByDigest(mock.Anything, mock.Anything).
			Return(Session{}, storageFailure).Once()

		_, err := fixture.userUseCase.RenewSession(t.Context(), aRenewal())

		require.ErrorIs(t, err, storageFailure)
		assert.NotErrorIs(t, err, ErrAuthenticationRequired)
	})

	t.Run("storage failing on the owner lookup is not a reason to sign in again", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		storageFailure := errors.New("find user: connection closed")
		fixture.expectDigestLookup()
		fixture.sessionRepository.EXPECT().
			FindOneByDigest(mock.Anything, mock.Anything).
			Return(aStoredSession(), nil).Once()
		fixture.userRepository.EXPECT().
			FindOne(mock.Anything, uint(7)).
			Return(User{}, storageFailure).Once()

		_, err := fixture.userUseCase.RenewSession(t.Context(), aRenewal())

		require.ErrorIs(t, err, storageFailure)
		assert.NotErrorIs(t, err, ErrAuthenticationRequired)
	})

	t.Run("failing to tear down a stolen chain is reported, not swallowed", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		revokeFailure := errors.New("revoke session chain: connection closed")
		revokedAt := signInMoment
		revokedSession := aStoredSession()
		revokedSession.RevokedAt = &revokedAt
		fixture.expectDigestLookup()
		fixture.sessionRepository.EXPECT().
			FindOneByDigest(mock.Anything, mock.Anything).
			Return(revokedSession, nil).Once()
		fixture.sessionRepository.EXPECT().
			RevokeChain(mock.Anything, mock.Anything).
			Return(revokeFailure).Once()

		_, err := fixture.userUseCase.RenewSession(t.Context(), aRenewal())

		require.ErrorIs(t, err, revokeFailure)
		assert.NotErrorIs(t, err, ErrAuthenticationRequired)
	})

	t.Run("a rotation the store refuses tears the chain down", func(t *testing.T) {
		// A concurrent renewal or sign-out can land between read and write; the store reporting it
		// already ended counts as reuse.
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.expectDigestLookup()
		fixture.sessionRepository.EXPECT().
			FindOneByDigest(mock.Anything, mock.Anything).
			Return(aStoredSession(), nil).Once()
		fixture.userRepository.EXPECT().
			FindOne(mock.Anything, mock.Anything).
			Return(aStoredUser(7, "james@example.com"), nil).Once()
		fixture.refreshTokenProxy.EXPECT().Mint().Return(aMintedRefreshToken(), nil).Once()
		fixture.accessTokenProxy.EXPECT().
			Issue(mock.Anything).
			Return(AccessTokenVo{AccessToken: "a-newer-signed-token"}, nil).Once()
		fixture.sessionRepository.EXPECT().
			Rotate(mock.Anything, mock.Anything, mock.Anything).
			Return(Session{}, ErrSessionAlreadyRotated).Once()
		fixture.sessionRepository.EXPECT().RevokeChain(mock.Anything, "a-chain").Return(nil).Once()

		_, err := fixture.userUseCase.RenewSession(t.Context(), aRenewal())

		require.ErrorIs(t, err, ErrAuthenticationRequired)
	})

	t.Run("failing to tear the chain down after a refused rotation is reported", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		revokeFailure := errors.New("revoke session chain: connection closed")
		fixture.expectDigestLookup()
		fixture.sessionRepository.EXPECT().
			FindOneByDigest(mock.Anything, mock.Anything).
			Return(aStoredSession(), nil).Once()
		fixture.userRepository.EXPECT().
			FindOne(mock.Anything, mock.Anything).
			Return(aStoredUser(7, "james@example.com"), nil).Once()
		fixture.refreshTokenProxy.EXPECT().Mint().Return(aMintedRefreshToken(), nil).Once()
		fixture.accessTokenProxy.EXPECT().
			Issue(mock.Anything).
			Return(AccessTokenVo{AccessToken: "a-newer-signed-token"}, nil).Once()
		fixture.sessionRepository.EXPECT().
			Rotate(mock.Anything, mock.Anything, mock.Anything).
			Return(Session{}, ErrSessionAlreadyRotated).Once()
		fixture.sessionRepository.EXPECT().
			RevokeChain(mock.Anything, mock.Anything).
			Return(revokeFailure).Once()

		_, err := fixture.userUseCase.RenewSession(t.Context(), aRenewal())

		require.ErrorIs(t, err, revokeFailure)
		assert.NotErrorIs(t, err, ErrAuthenticationRequired)
	})

	t.Run("a rotation that fails for any other reason leaves the chain alone", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		rotateFailure := errors.New("save renewed session: connection closed")
		fixture.expectDigestLookup()
		fixture.sessionRepository.EXPECT().
			FindOneByDigest(mock.Anything, mock.Anything).
			Return(aStoredSession(), nil).Once()
		fixture.userRepository.EXPECT().
			FindOne(mock.Anything, mock.Anything).
			Return(aStoredUser(7, "james@example.com"), nil).Once()
		fixture.refreshTokenProxy.EXPECT().
			Mint().
			Return(RefreshTokenVo{Value: "a-newer-token", Digest: "a-newer-digest"}, nil).Once()
		fixture.accessTokenProxy.EXPECT().
			Issue(mock.Anything).
			Return(AccessTokenVo{AccessToken: "a-newer-signed-token"}, nil).Once()
		fixture.sessionRepository.EXPECT().
			Rotate(mock.Anything, mock.Anything, mock.Anything).
			Return(Session{}, rotateFailure).Once()

		_, err := fixture.userUseCase.RenewSession(t.Context(), aRenewal())

		require.ErrorIs(t, err, rotateFailure)
	})

	t.Run("a renewal that cannot be signed for rotates nothing", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.expectDigestLookup()
		fixture.sessionRepository.EXPECT().
			FindOneByDigest(mock.Anything, mock.Anything).
			Return(aStoredSession(), nil).Once()
		fixture.userRepository.EXPECT().
			FindOne(mock.Anything, mock.Anything).
			Return(aStoredUser(7, "james@example.com"), nil).Once()
		fixture.refreshTokenProxy.EXPECT().Mint().Return(aMintedRefreshToken(), nil).Once()
		fixture.accessTokenProxy.EXPECT().
			Issue(mock.Anything).
			Return(AccessTokenVo{}, ErrAccessTokenUnavailable).Once()

		_, err := fixture.userUseCase.RenewSession(t.Context(), aRenewal())

		require.ErrorIs(t, err, ErrAccessTokenUnavailable)
	})
}

func TestUserUseCaseRevokeSession(t *testing.T) {
	t.Run("ends the whole sign-in, not just the proof presented", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.expectDigestLookup()
		fixture.sessionRepository.EXPECT().
			FindOneByDigest(mock.Anything, "a-refresh-token-digest").
			Return(aStoredSession(), nil).Once()
		fixture.sessionRepository.EXPECT().RevokeChain(mock.Anything, "a-chain").Return(nil).Once()

		require.NoError(t, fixture.userUseCase.RevokeSession(t.Context(), aRenewal()))
	})

	t.Run("a proof matching nothing is success, because the outcome is already true", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.expectDigestLookup()
		fixture.sessionRepository.EXPECT().
			FindOneByDigest(mock.Anything, mock.Anything).
			Return(Session{}, ErrSessionNotFound).Once()

		require.NoError(t, fixture.userUseCase.RevokeSession(t.Context(), aRenewal()))
	})

	t.Run("signing out twice is success both times", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		revokedAt := signInMoment
		revokedSession := aStoredSession()
		revokedSession.RevokedAt = &revokedAt
		fixture.expectDigestLookup()
		fixture.sessionRepository.EXPECT().
			FindOneByDigest(mock.Anything, mock.Anything).
			Return(revokedSession, nil).Once()
		fixture.sessionRepository.EXPECT().RevokeChain(mock.Anything, "a-chain").Return(nil).Once()

		require.NoError(t, fixture.userUseCase.RevokeSession(t.Context(), aRenewal()))
	})

	t.Run("an expired proof still ends its sign-in", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		expiredSession := aStoredSession()
		expiredSession.ExpiresAt = signInMoment.Add(-time.Second)
		fixture.expectDigestLookup()
		fixture.sessionRepository.EXPECT().
			FindOneByDigest(mock.Anything, mock.Anything).
			Return(expiredSession, nil).Once()
		fixture.sessionRepository.EXPECT().RevokeChain(mock.Anything, "a-chain").Return(nil).Once()

		require.NoError(t, fixture.userUseCase.RevokeSession(t.Context(), aRenewal()))
	})

	t.Run("an empty proof never reaches storage", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)

		require.NoError(t, fixture.userUseCase.RevokeSession(t.Context(), SessionRenewalDto{}))
	})

	t.Run("storage being broken is reported", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		storageFailure := errors.New("find session: connection closed")
		fixture.expectDigestLookup()
		fixture.sessionRepository.EXPECT().
			FindOneByDigest(mock.Anything, mock.Anything).
			Return(Session{}, storageFailure).Once()

		require.ErrorIs(t, fixture.userUseCase.RevokeSession(t.Context(), aRenewal()), storageFailure)
	})

	t.Run("failing to end the chain is reported", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		revokeFailure := errors.New("revoke session chain: connection closed")
		fixture.expectDigestLookup()
		fixture.sessionRepository.EXPECT().
			FindOneByDigest(mock.Anything, mock.Anything).
			Return(aStoredSession(), nil).Once()
		fixture.sessionRepository.EXPECT().RevokeChain(mock.Anything, mock.Anything).Return(revokeFailure).Once()

		require.ErrorIs(t, fixture.userUseCase.RevokeSession(t.Context(), aRenewal()), revokeFailure)
	})
}

func TestUserUseCaseChangePassword(t *testing.T) {
	const userID = uint(7)

	storedUser := User{
		ID:            userID,
		Email:         "james@example.com",
		PasswordProof: "the-stored-proof",
	}

	t.Run("the right current password replaces the proof and ends every session", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.userRepository.EXPECT().FindOne(mock.Anything, userID).Return(storedUser, nil).Once()
		fixture.passwordProofProxy.EXPECT().
			Matches("correct horse", "the-stored-proof").
			Return(true).Once()
		fixture.passwordProofProxy.EXPECT().
			Prove("battery staple").
			Return("the-new-proof", nil).Once()
		fixture.userRepository.EXPECT().
			ChangePasswordProof(mock.Anything, userID, "the-new-proof").
			Return(nil).Once()

		err := fixture.userUseCase.ChangePassword(context.Background(), userID,
			PasswordChangeDto{CurrentPassword: "correct horse", NewPassword: "battery staple"})

		require.NoError(t, err)
	})

	t.Run("the wrong current password is refused and nothing is written", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.userRepository.EXPECT().FindOne(mock.Anything, userID).Return(storedUser, nil).Once()
		fixture.passwordProofProxy.EXPECT().
			Matches("wrong horse", "the-stored-proof").
			Return(false).Once()

		err := fixture.userUseCase.ChangePassword(context.Background(), userID,
			PasswordChangeDto{CurrentPassword: "wrong horse", NewPassword: "battery staple"})

		// No Prove or ChangePasswordProof expectation is set, so reaching either fails the test.
		require.ErrorIs(t, err, ErrCurrentPasswordRejected)
	})

	// Must differ from the sign-in refusal, since one leads back to sign-in and the other back to
	// the form.
	t.Run("a wrong current password is not the refusal a failed sign-in gives", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.userRepository.EXPECT().FindOne(mock.Anything, userID).Return(storedUser, nil).Once()
		fixture.passwordProofProxy.EXPECT().Matches(mock.Anything, mock.Anything).Return(false).Once()

		err := fixture.userUseCase.ChangePassword(context.Background(), userID,
			PasswordChangeDto{CurrentPassword: "wrong horse", NewPassword: "battery staple"})

		assert.NotErrorIs(t, err, ErrCredentialsRejected)
		assert.NotErrorIs(t, err, ErrAuthenticationRequired)
	})

	t.Run("a user the identifier matches nobody is told to sign in again", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.userRepository.EXPECT().
			FindOne(mock.Anything, userID).
			Return(User{}, ErrUserNotFound).Once()

		err := fixture.userUseCase.ChangePassword(context.Background(), userID,
			PasswordChangeDto{CurrentPassword: "correct horse", NewPassword: "battery staple"})

		require.ErrorIs(t, err, ErrAuthenticationRequired)
	})

	// A storage failure must not be reported as a wrong password.
	t.Run("storage failing to answer is reported as itself", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		storageFailure := errors.New("the database is not there")
		fixture.userRepository.EXPECT().
			FindOne(mock.Anything, userID).
			Return(User{}, storageFailure).Once()

		err := fixture.userUseCase.ChangePassword(context.Background(), userID,
			PasswordChangeDto{CurrentPassword: "correct horse", NewPassword: "battery staple"})

		require.ErrorIs(t, err, storageFailure)
		assert.NotErrorIs(t, err, ErrCurrentPasswordRejected)
	})

	t.Run("a proof that cannot be derived fails the change", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		proveFailure := errors.New("the password is longer than the scheme reads")
		fixture.userRepository.EXPECT().FindOne(mock.Anything, userID).Return(storedUser, nil).Once()
		fixture.passwordProofProxy.EXPECT().Matches(mock.Anything, mock.Anything).Return(true).Once()
		fixture.passwordProofProxy.EXPECT().
			Prove("battery staple").
			Return("", proveFailure).Once()

		err := fixture.userUseCase.ChangePassword(context.Background(), userID,
			PasswordChangeDto{CurrentPassword: "correct horse", NewPassword: "battery staple"})

		require.ErrorIs(t, err, proveFailure)
	})

	t.Run("a write that fails is reported and leaves the change undone", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		writeFailure := errors.New("the transaction rolled back")
		fixture.userRepository.EXPECT().FindOne(mock.Anything, userID).Return(storedUser, nil).Once()
		fixture.passwordProofProxy.EXPECT().Matches(mock.Anything, mock.Anything).Return(true).Once()
		fixture.passwordProofProxy.EXPECT().Prove(mock.Anything).Return("the-new-proof", nil).Once()
		fixture.userRepository.EXPECT().
			ChangePasswordProof(mock.Anything, userID, "the-new-proof").
			Return(writeFailure).Once()

		err := fixture.userUseCase.ChangePassword(context.Background(), userID,
			PasswordChangeDto{CurrentPassword: "correct horse", NewPassword: "battery staple"})

		require.ErrorIs(t, err, writeFailure)
	})

	// Rule violations are refused before any read or comparison; no mocks are set up, so reaching
	// one fails.
	t.Run("an unacceptable new password is refused without touching anything", func(t *testing.T) {
		testCases := []struct {
			name            string
			newPassword     string
			expectedMessage string
		}{
			{name: "too short", newPassword: "1234567", expectedMessage: "密碼至少要 8 個字元"},
			{name: "empty", newPassword: "", expectedMessage: "必須給一組密碼"},
			{
				name:            "too long in bytes",
				newPassword:     strings.Repeat("密", 25),
				expectedMessage: "密碼長度上限為 72 個位元組",
			},
			{
				name:            "the same as the current one",
				newPassword:     "correct horse",
				expectedMessage: "新密碼不得與目前的密碼相同",
			},
		}

		for _, testCase := range testCases {
			t.Run(testCase.name, func(t *testing.T) {
				fixture := newUserUseCaseUnderTest(t, sessionLifetimes)

				err := fixture.userUseCase.ChangePassword(context.Background(), userID,
					PasswordChangeDto{
						CurrentPassword: "correct horse",
						NewPassword:     testCase.newPassword,
					})

				require.ErrorIs(t, err, ErrUserValidation)
				assert.Contains(t, err.Error(), testCase.expectedMessage)
			})
		}
	})

	// The user ID comes from the token, not from anything the caller sent.
	t.Run("the password changed is the one belonging to the identifier given", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		const otherUserID = uint(9)
		fixture.userRepository.EXPECT().
			FindOne(mock.Anything, otherUserID).
			Return(User{ID: otherUserID, PasswordProof: "another-proof"}, nil).Once()
		fixture.passwordProofProxy.EXPECT().
			Matches("correct horse", "another-proof").
			Return(true).Once()
		fixture.passwordProofProxy.EXPECT().Prove(mock.Anything).Return("the-new-proof", nil).Once()
		fixture.userRepository.EXPECT().
			ChangePasswordProof(mock.Anything, otherUserID, "the-new-proof").
			Return(nil).Once()

		err := fixture.userUseCase.ChangePassword(context.Background(), otherUserID,
			PasswordChangeDto{CurrentPassword: "correct horse", NewPassword: "battery staple"})

		require.NoError(t, err)
	})
}

func anAccountWithStanding(failedSignInCount int, lockedUntil *time.Time) User {
	user := aStoredUser(7, "james@example.com")
	user.FailedSignInCount = failedSignInCount
	user.LockedUntil = lockedUntil

	return user
}

func shutUntilMoment(moment time.Time) *time.Time {
	return &moment
}

func TestUserUseCaseSignInLockout(t *testing.T) {
	t.Run("a wrong password on a clean account is counted and nothing more", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.userRepository.EXPECT().
			FindOneByEmail(mock.Anything, mock.Anything).
			Return(anAccountWithStanding(0, nil), nil).Once()
		fixture.passwordProofProxy.EXPECT().Matches(mock.Anything, mock.Anything).Return(false).Once()

		_, err := fixture.userUseCase.SignIn(t.Context(), aSignInDto())

		require.ErrorIs(t, err, ErrCredentialsRejected)
		state := fixture.signInOutcome.only(t)
		assert.Equal(t, 1, state.FailedSignInCount)
		assert.Nil(t, state.LockedUntil, "第一次猜錯還不該被鎖住")
	})

	t.Run("the third wrong password shuts the account for a week", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.userRepository.EXPECT().
			FindOneByEmail(mock.Anything, mock.Anything).
			Return(anAccountWithStanding(2, nil), nil).Once()
		fixture.passwordProofProxy.EXPECT().Matches(mock.Anything, mock.Anything).Return(false).Once()

		_, err := fixture.userUseCase.SignIn(t.Context(), aSignInDto())

		// The attempt that reaches the threshold is itself refused.
		require.ErrorIs(t, err, ErrCredentialsRejected)
		state := fixture.signInOutcome.only(t)
		assert.Equal(t, 3, state.FailedSignInCount)
		require.NotNil(t, state.LockedUntil)
		assert.Equal(t, lockoutExpiry, *state.LockedUntil)
	})

	t.Run("getting the third one right shuts nothing and clears the streak", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.userRepository.EXPECT().
			FindOneByEmail(mock.Anything, mock.Anything).
			Return(anAccountWithStanding(2, nil), nil).Once()
		fixture.passwordProofProxy.EXPECT().Matches(mock.Anything, mock.Anything).Return(true).Once()
		fixture.expectSessionOpened()

		_, err := fixture.userUseCase.SignIn(t.Context(), aSignInDto())

		require.NoError(t, err)
		state := fixture.signInOutcome.only(t)
		assert.Equal(t, 0, state.FailedSignInCount)
		assert.Nil(t, state.LockedUntil)
	})

	t.Run("a shut account is refused without its password being looked at", func(t *testing.T) {
		// No password proxy expectation is set: the lock is checked before the slow comparison, and
		// a locked account never reaches counting, so retries cannot extend the lock.
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.userRepository.EXPECT().
			FindOneByEmail(mock.Anything, mock.Anything).
			Return(anAccountWithStanding(3, shutUntilMoment(lockoutExpiry)), nil).Once()

		_, err := fixture.userUseCase.SignIn(t.Context(), aSignInDto())

		require.ErrorIs(t, err, ErrSignInLocked)
		var locked SignInLockedError
		require.ErrorAs(t, err, &locked)
		assert.Equal(t, lockoutExpiry, locked.LockedUntil)
		assert.Empty(t, fixture.signInOutcome.states, "鎖住期間不該再寫回任何狀態")
	})

	t.Run("the right password during the lock is refused just the same", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.userRepository.EXPECT().
			FindOneByEmail(mock.Anything, mock.Anything).
			Return(anAccountWithStanding(3, shutUntilMoment(lockoutExpiry)), nil).Once()

		_, err := fixture.userUseCase.SignIn(t.Context(), aSignInDto())

		require.ErrorIs(t, err, ErrSignInLocked)
		assert.Empty(t, fixture.signInOutcome.states)
	})

	t.Run("a lock ending exactly now lets the right password through", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.userRepository.EXPECT().
			FindOneByEmail(mock.Anything, mock.Anything).
			Return(anAccountWithStanding(3, shutUntilMoment(signInMoment)), nil).Once()
		fixture.passwordProofProxy.EXPECT().Matches(mock.Anything, mock.Anything).Return(true).Once()
		fixture.expectSessionOpened()

		_, err := fixture.userUseCase.SignIn(t.Context(), aSignInDto())

		require.NoError(t, err)
		state := fixture.signInOutcome.only(t)
		assert.Equal(t, 0, state.FailedSignInCount)
		assert.Nil(t, state.LockedUntil)
	})

	t.Run("the first wrong password after a served lock counts as one again", func(t *testing.T) {
		// Otherwise a user who waited out the lock would get one attempt back instead of three.
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.userRepository.EXPECT().
			FindOneByEmail(mock.Anything, mock.Anything).
			Return(anAccountWithStanding(3, shutUntilMoment(signInMoment.Add(-time.Second))), nil).Once()
		fixture.passwordProofProxy.EXPECT().Matches(mock.Anything, mock.Anything).Return(false).Once()

		_, err := fixture.userUseCase.SignIn(t.Context(), aSignInDto())

		require.ErrorIs(t, err, ErrCredentialsRejected)
		state := fixture.signInOutcome.only(t)
		assert.Equal(t, 1, state.FailedSignInCount)
		assert.Nil(t, state.LockedUntil)
	})

	t.Run("an address nobody has registered is never shut and leaves nothing behind",
		func(t *testing.T) {
			// Still pays for the comparison so timing does not reveal whether the address exists.
			fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
			fixture.userRepository.EXPECT().
				FindOneByEmail(mock.Anything, mock.Anything).
				Return(User{}, ErrUserNotFound).Times(5)
			fixture.passwordProofProxy.EXPECT().
				Matches(mock.Anything, mock.Anything).
				Return(false).Times(5)

			for range 5 {
				_, err := fixture.userUseCase.SignIn(t.Context(), aSignInDto())

				require.ErrorIs(t, err, ErrCredentialsRejected)
				require.NotErrorIs(t, err, ErrSignInLocked,
					"不存在的電子郵件試幾次都不該變成被鎖住的那句話")
			}
			assert.Empty(t, fixture.signInOutcome.states,
				"沒有這個帳號，就沒有任何東西該被記下來")
		})

	t.Run("somebody nobody has let in is shut just the same", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		waiting := anAccountWithStanding(2, nil)
		waiting.IsEnabled = false
		fixture.userRepository.EXPECT().
			FindOneByEmail(mock.Anything, mock.Anything).
			Return(waiting, nil).Once()
		fixture.passwordProofProxy.EXPECT().Matches(mock.Anything, mock.Anything).Return(false).Once()

		_, err := fixture.userUseCase.SignIn(t.Context(), aSignInDto())

		require.ErrorIs(t, err, ErrCredentialsRejected)
		state := fixture.signInOutcome.only(t)
		assert.Equal(t, 3, state.FailedSignInCount)
		assert.NotNil(t, state.LockedUntil)
	})

	t.Run("a store that cannot remember the failure fails the sign-in", func(t *testing.T) {
		// Swallowing the error would silently disable the lock while the store is unwell.
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.signInOutcome.failure = errors.New("store is unwell")
		fixture.userRepository.EXPECT().
			FindOneByEmail(mock.Anything, mock.Anything).
			Return(anAccountWithStanding(2, nil), nil).Once()
		fixture.passwordProofProxy.EXPECT().Matches(mock.Anything, mock.Anything).Return(false).Once()

		_, err := fixture.userUseCase.SignIn(t.Context(), aSignInDto())

		require.Error(t, err)
		assert.NotErrorIs(t, err, ErrCredentialsRejected,
			"記不下來與密碼不對是兩件事，回同一句會讓這道鎖悄悄消失")
	})

	t.Run("a store that cannot remember the success hands out no session", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.signInOutcome.failure = errors.New("store is unwell")
		fixture.userRepository.EXPECT().
			FindOneByEmail(mock.Anything, mock.Anything).
			Return(anAccountWithStanding(2, nil), nil).Once()
		fixture.passwordProofProxy.EXPECT().Matches(mock.Anything, mock.Anything).Return(true).Once()

		sessionTokensDto, err := fixture.userUseCase.SignIn(t.Context(), aSignInDto())

		require.Error(t, err)
		assert.Empty(t, sessionTokensDto.AccessToken)
	})
}

func TestUserUseCaseLockingAnAccountLeavesWhoeverIsAlreadyInsideAlone(t *testing.T) {
	// The lock only blocks new sign-ins, not existing sessions; these tests guard against someone
	// later making renewal check the lock.
	t.Run("a shut account still renews its proof of identity", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.expectDigestLookup()
		fixture.sessionRepository.EXPECT().
			FindOneByDigest(mock.Anything, "a-refresh-token-digest").
			Return(aStoredSession(), nil).Once()
		fixture.userRepository.EXPECT().
			FindOne(mock.Anything, uint(7)).
			Return(anAccountWithStanding(3, shutUntilMoment(lockoutExpiry)), nil).Once()
		fixture.refreshTokenProxy.EXPECT().
			Mint().
			Return(RefreshTokenVo{Value: "a-newer-token", Digest: "a-newer-digest"}, nil).Once()
		fixture.accessTokenProxy.EXPECT().
			Issue(AccessTokenClaimsVo{UserID: 7, ExpiresAt: accessTokenExpiry}).
			Return(AccessTokenVo{AccessToken: "a-newer-signed-token", ExpiresAt: accessTokenExpiry}, nil).Once()
		fixture.sessionRepository.EXPECT().
			Rotate(mock.Anything, uint(11), mock.Anything).
			RunAndReturn(func(_ context.Context, _ uint, next Session) (Session, error) {
				next.ID = 12
				return next, nil
			}).Once()

		sessionTokensDto, err := fixture.userUseCase.RenewSession(t.Context(), aRenewal())

		require.NoError(t, err)
		assert.NotErrorIs(t, err, ErrSignInLocked)
		assert.Equal(t, "a-newer-signed-token", sessionTokensDto.AccessToken)
	})

	t.Run("a shut account can still sign itself out", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.expectDigestLookup()
		fixture.sessionRepository.EXPECT().
			FindOneByDigest(mock.Anything, "a-refresh-token-digest").
			Return(aStoredSession(), nil).Once()
		fixture.sessionRepository.EXPECT().RevokeChain(mock.Anything, "a-chain").Return(nil).Once()

		require.NoError(t, fixture.userUseCase.RevokeSession(t.Context(), aRenewal()))
	})
}

func TestUserUseCaseSignInCountsEveryWrongPasswordWhenTheyArriveTogether(t *testing.T) {
	t.Run("a streak that moved underneath is counted against what it says now", func(t *testing.T) {
		// A concurrent attempt lands between reading the streak and writing it; overwriting with
		// the stale count would lose guesses.
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.signInOutcome.staleWrites = 1
		fixture.userRepository.EXPECT().
			FindOneByEmail(mock.Anything, mock.Anything).
			Return(anAccountWithStanding(0, nil), nil).Once()
		fixture.passwordProofProxy.EXPECT().Matches(mock.Anything, mock.Anything).Return(false).Once()
		fixture.userRepository.EXPECT().
			FindOne(mock.Anything, uint(7)).
			Return(anAccountWithStanding(1, nil), nil).Once()

		_, err := fixture.userUseCase.SignIn(t.Context(), aSignInDto())

		require.ErrorIs(t, err, ErrCredentialsRejected)
		state := fixture.signInOutcome.only(t)
		assert.Equal(t, 2, state.FailedSignInCount,
			"要從它現在真正的數字往上加，不是從我們讀到的那個")
		assert.Equal(t, []int{1}, fixture.signInOutcome.observedCounts,
			"寫入必須守在讀到的那個數字上，否則就是覆蓋別人的計數")
	})

	t.Run("the third of three arriving together still shuts the account", func(t *testing.T) {
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.signInOutcome.staleWrites = 1
		fixture.userRepository.EXPECT().
			FindOneByEmail(mock.Anything, mock.Anything).
			Return(anAccountWithStanding(0, nil), nil).Once()
		fixture.passwordProofProxy.EXPECT().Matches(mock.Anything, mock.Anything).Return(false).Once()
		fixture.userRepository.EXPECT().
			FindOne(mock.Anything, uint(7)).
			Return(anAccountWithStanding(2, nil), nil).Once()

		_, err := fixture.userUseCase.SignIn(t.Context(), aSignInDto())

		require.ErrorIs(t, err, ErrCredentialsRejected)
		state := fixture.signInOutcome.only(t)
		assert.Equal(t, 3, state.FailedSignInCount)
		require.NotNil(t, state.LockedUntil, "並行進來的猜測一樣要觸發鎖定")
		assert.Equal(t, lockoutExpiry, *state.LockedUntil)
	})

	t.Run("an account somebody else just shut is left exactly as they shut it", func(t *testing.T) {
		// Counting on top would push the lock's end further out, letting anyone who knows an
		// address lock its owner out forever.
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.signInOutcome.staleWrites = 1
		fixture.userRepository.EXPECT().
			FindOneByEmail(mock.Anything, mock.Anything).
			Return(anAccountWithStanding(2, nil), nil).Once()
		fixture.passwordProofProxy.EXPECT().Matches(mock.Anything, mock.Anything).Return(false).Once()
		fixture.userRepository.EXPECT().
			FindOne(mock.Anything, uint(7)).
			Return(anAccountWithStanding(3, shutUntilMoment(lockoutExpiry)), nil).Once()

		_, err := fixture.userUseCase.SignIn(t.Context(), aSignInDto())

		require.ErrorIs(t, err, ErrCredentialsRejected)
		assert.Empty(t, fixture.signInOutcome.states,
			"已經被鎖住了就不再寫——再寫一次會把解除時刻往後推")
	})

	t.Run("a store that cannot be looked at again fails the sign-in", func(t *testing.T) {
		// If the re-read fails the guess is uncounted, so an error is returned rather than a plain
		// wrong-password refusal.
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.signInOutcome.staleWrites = 1
		fixture.userRepository.EXPECT().
			FindOneByEmail(mock.Anything, mock.Anything).
			Return(anAccountWithStanding(0, nil), nil).Once()
		fixture.passwordProofProxy.EXPECT().Matches(mock.Anything, mock.Anything).Return(false).Once()
		fixture.userRepository.EXPECT().
			FindOne(mock.Anything, uint(7)).
			Return(User{}, errors.New("store is unwell")).Once()

		_, err := fixture.userUseCase.SignIn(t.Context(), aSignInDto())

		require.Error(t, err)
		assert.NotErrorIs(t, err, ErrCredentialsRejected)
	})

	t.Run("an attempt nobody could count fails the sign-in rather than vanishing", func(t *testing.T) {
		// Exhausting retries is an error, since an uncounted attempt would leave the lock short.
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.signInOutcome.staleWrites = 99
		fixture.userRepository.EXPECT().
			FindOneByEmail(mock.Anything, mock.Anything).
			Return(anAccountWithStanding(0, nil), nil).Once()
		fixture.passwordProofProxy.EXPECT().Matches(mock.Anything, mock.Anything).Return(false).Once()
		fixture.userRepository.EXPECT().
			FindOne(mock.Anything, uint(7)).
			Return(anAccountWithStanding(1, nil), nil).Maybe()

		_, err := fixture.userUseCase.SignIn(t.Context(), aSignInDto())

		require.Error(t, err)
		assert.NotErrorIs(t, err, ErrCredentialsRejected)
	})

	t.Run("running out of looks against a shut account is not a failure", func(t *testing.T) {
		// Every lost round means another attempt was counted, so a locked account at the end
		// accounts for this attempt too.
		fixture := newUserUseCaseUnderTest(t, sessionLifetimes)
		fixture.signInOutcome.staleWrites = 99
		fixture.userRepository.EXPECT().
			FindOneByEmail(mock.Anything, mock.Anything).
			Return(anAccountWithStanding(0, nil), nil).Once()
		fixture.passwordProofProxy.EXPECT().Matches(mock.Anything, mock.Anything).Return(false).Once()
		mock.InOrder(
			fixture.userRepository.EXPECT().
				FindOne(mock.Anything, uint(7)).
				Return(anAccountWithStanding(1, nil), nil).Times(2),
			fixture.userRepository.EXPECT().
				FindOne(mock.Anything, uint(7)).
				Return(anAccountWithStanding(3, shutUntilMoment(lockoutExpiry)), nil).Once(),
		)

		_, err := fixture.userUseCase.SignIn(t.Context(), aSignInDto())

		require.ErrorIs(t, err, ErrCredentialsRejected,
			"帳號已經被別人鎖住了，這一次就是一次單純的密碼錯誤")
	})
}
