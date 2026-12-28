package user

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSignInDomain_LooksTheAccountUpByTheSameSpellingItWasStoredAs(t *testing.T) {
	testCases := []struct {
		name          string
		email         string
		expectedEmail string
	}{
		{
			name:          "an ordinary address",
			email:         "james@example.com",
			expectedEmail: "james@example.com",
		},
		{
			name:          "capitals and blanks are the same account",
			email:         "　JAMES@Example.com　",
			expectedEmail: "james@example.com",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			signInDomain, err := NewSignInDomain(
				SignInDto{Email: testCase.email, Password: "correct horse"})

			require.NoError(t, err)
			assert.Equal(t, testCase.expectedEmail, signInDomain.Email())
			assert.Equal(t, "correct horse", signInDomain.Password())
		})
	}
}

func TestSignInDomain_RefusesEverythingWithTheOneRefusalASignInHas(t *testing.T) {
	testCases := []struct {
		name      string
		signInDto SignInDto
	}{
		{
			name:      "no address",
			signInDto: SignInDto{Email: "", Password: "correct horse"},
		},
		{
			name:      "an address that is not one says nothing about whether it is registered",
			signInDto: SignInDto{Email: "not-an-email", Password: "correct horse"},
		},
		{
			name:      "no password",
			signInDto: SignInDto{Email: "james@example.com", Password: ""},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := NewSignInDomain(testCase.signInDto)

			require.ErrorIs(t, err, ErrCredentialsRejected)
			assert.NotErrorIs(t, err, ErrUserValidation,
				"登入不得告訴外面是哪一條規則沒過——那是在描述一個他沒有的帳號")
		})
	}
}

func TestSignInDomain_SaysTheSameSentenceWhicheverHalfIsWrong(t *testing.T) {
	_, missingAddressError := NewSignInDomain(
		SignInDto{Email: "", Password: "correct horse"})
	_, malformedAddressError := NewSignInDomain(
		SignInDto{Email: "not-an-email", Password: "correct horse"})
	_, err := NewSignInDomain(
		SignInDto{Email: "james@example.com", Password: ""})

	assert.Equal(t, "電子郵件或密碼不正確", missingAddressError.Error())
	assert.Equal(t, missingAddressError.Error(), malformedAddressError.Error())
	assert.Equal(t, missingAddressError.Error(), err.Error())
}

// Sign-in doesn't apply the password-setting length rules, which would mislabel a wrong password and lock accounts out
// if the minimum rose.
func TestSignInDomain_DoesNotJudgeThePasswordAgainstTheRulesForSettingOne(t *testing.T) {
	signInDomain, err := NewSignInDomain(
		SignInDto{Email: "james@example.com", Password: "1234567"})

	require.NoError(t, err)
	assert.Equal(t, "1234567", signInDomain.Password())
}

// tiring is the shipped policy so "the third wrong password" means the real third.
var tiring = SignInLockoutPolicyVo{
	FailureThreshold: 3,
	LockoutDuration:  7 * 24 * time.Hour,
}

// attemptMoment and aWeekOn are written out rather than computed so assertions check the requirement, not the code's
// arithmetic.
var (
	attemptMoment = time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)
	aWeekOn       = time.Date(2026, 1, 8, 8, 0, 0, 0, time.UTC)
)

// anAccount carries only the streak and the lock end.
func anAccount(failedSignInCount int, lockedUntil *time.Time) User {
	return User{ID: 7, Email: "james@example.com", FailedSignInCount: failedSignInCount,
		LockedUntil: lockedUntil}
}

func shutUntil(moment time.Time) *time.Time {
	return &moment
}

func TestSignInLockoutDomain_RefusesAnAttemptOnlyWhileTheAccountIsStillShut(t *testing.T) {
	testCases := []struct {
		name              string
		failedSignInCount int
		lockedUntil       *time.Time
		expectedRefused   bool
	}{
		{
			name:              "an account nobody has ever shut lets the attempt through",
			failedSignInCount: 0,
			lockedUntil:       nil,
			expectedRefused:   false,
		},
		{
			name:              "an account with a streak but no lock lets the attempt through",
			failedSignInCount: 2,
			lockedUntil:       nil,
			expectedRefused:   false,
		},
		{
			name:              "an account shut until later is refused",
			failedSignInCount: 3,
			lockedUntil:       shutUntil(attemptMoment.Add(72 * time.Hour)),
			expectedRefused:   true,
		},
		{
			// A lock ending at eight is over at eight.
			name:              "an account whose lock ends exactly now is let through",
			failedSignInCount: 3,
			lockedUntil:       shutUntil(attemptMoment),
			expectedRefused:   false,
		},
		{
			name:              "an account with one second of lock left is refused",
			failedSignInCount: 3,
			lockedUntil:       shutUntil(attemptMoment.Add(time.Second)),
			expectedRefused:   true,
		},
		{
			name:              "an account whose lock has run out is let through",
			failedSignInCount: 3,
			lockedUntil:       shutUntil(attemptMoment.Add(-time.Second)),
			expectedRefused:   false,
		},
		{
			// An unknown address arrives as a zero-valued row and must pass, so it isn't refused differently from a
			// wrong password.
			name:              "an address that is nobody's account is let through",
			failedSignInCount: 0,
			lockedUntil:       nil,
			expectedRefused:   false,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			lockout := NewSignInLockoutDomain(
				anAccount(testCase.failedSignInCount, testCase.lockedUntil), tiring, attemptMoment)

			refusal := lockout.Refusal()

			if !testCase.expectedRefused {
				assert.NoError(t, refusal)
				return
			}
			require.Error(t, refusal)
			assert.ErrorIs(t, refusal, ErrSignInLocked)
		})
	}
}

func TestSignInLockoutDomain_SaysWhenARefusedAttemptMayTryAgain(t *testing.T) {
	lockout := NewSignInLockoutDomain(
		anAccount(3, shutUntil(aWeekOn)), tiring, attemptMoment)

	refusal := lockout.Refusal()

	var locked SignInLockedError
	require.ErrorAs(t, refusal, &locked)
	assert.Equal(t, aWeekOn, locked.LockedUntil)
	assert.Contains(t, refusal.Error(), "2026-01-08",
		"被鎖住的人要看得到什麼時候能再試，否則他只會每隔幾分鐘回來試一次")
}

func TestSignInLockoutDomain_CountsAWrongPasswordAndShutsTheAccountOnTheThird(t *testing.T) {
	testCases := []struct {
		name                string
		failedSignInCount   int
		lockedUntil         *time.Time
		expectedCount       int
		expectedLockedUntil *time.Time
	}{
		{
			name:                "the first wrong password is only counted",
			failedSignInCount:   0,
			lockedUntil:         nil,
			expectedCount:       1,
			expectedLockedUntil: nil,
		},
		{
			name:                "the second wrong password is only counted",
			failedSignInCount:   1,
			lockedUntil:         nil,
			expectedCount:       2,
			expectedLockedUntil: nil,
		},
		{
			name:                "the third wrong password shuts the account for a week",
			failedSignInCount:   2,
			lockedUntil:         nil,
			expectedCount:       3,
			expectedLockedUntil: shutUntil(aWeekOn),
		},
		{
			// An expired lock's leftover count resets, so a served lock gives back three attempts rather than one.
			name:                "the first wrong password after a served lock counts as one again",
			failedSignInCount:   3,
			lockedUntil:         shutUntil(attemptMoment.Add(-time.Second)),
			expectedCount:       1,
			expectedLockedUntil: nil,
		},
		{
			// Counts above a lowered threshold still lock, which an exact-equality check would miss.
			name:                "a count already past the threshold still shuts the account",
			failedSignInCount:   5,
			lockedUntil:         nil,
			expectedCount:       6,
			expectedLockedUntil: shutUntil(aWeekOn),
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			lockout := NewSignInLockoutDomain(
				anAccount(testCase.failedSignInCount, testCase.lockedUntil), tiring, attemptMoment)

			state := lockout.AfterFailure()

			assert.Equal(t, testCase.expectedCount, state.FailedSignInCount)
			if testCase.expectedLockedUntil == nil {
				assert.Nil(t, state.LockedUntil, "還沒到門檻就不該被鎖住")
				return
			}
			require.NotNil(t, state.LockedUntil)
			assert.Equal(t, *testCase.expectedLockedUntil, *state.LockedUntil)
		})
	}
}

func TestSignInLockoutDomain_ClearsEverythingWhenTheRightPasswordArrives(t *testing.T) {
	testCases := []struct {
		name              string
		failedSignInCount int
		lockedUntil       *time.Time
	}{
		{name: "after a clean record", failedSignInCount: 0, lockedUntil: nil},
		{name: "after two wrong passwords", failedSignInCount: 2, lockedUntil: nil},
		{
			name:              "after a lock that has run out",
			failedSignInCount: 3,
			lockedUntil:       shutUntil(attemptMoment.Add(-time.Second)),
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			lockout := NewSignInLockoutDomain(
				anAccount(testCase.failedSignInCount, testCase.lockedUntil), tiring, attemptMoment)

			state := lockout.AfterSuccess()

			// Success resets a streak of any length.
			assert.Equal(t, 0, state.FailedSignInCount)
			assert.Nil(t, state.LockedUntil)
		})
	}
}

func TestSignInLockedError_IsRecognisedWithoutUnwrappingIt(t *testing.T) {
	// Both errors.Is and errors.As must work so the status code and message stay together.
	err := error(SignInLockedError{LockedUntil: aWeekOn})

	assert.True(t, errors.Is(err, ErrSignInLocked))
	assert.False(t, errors.Is(err, ErrCredentialsRejected),
		"被鎖住與密碼不對是兩種拒絕，呼叫端要分得出來")
}

func TestPasswordDomain_AcceptsAPasswordWithinBothLimits(t *testing.T) {
	testCases := []struct {
		name     string
		password string
	}{
		{name: "an ordinary password", password: "correct horse"},
		{name: "exactly the fewest characters allowed", password: "12345678"},
		{
			name:     "blanks are part of a password, so they are neither trimmed nor refused",
			password: "        ",
		},
		{name: "exactly the most bytes allowed", password: strings.Repeat("a", 72)},
		{
			name:     "twenty-four Chinese characters are exactly the most bytes allowed",
			password: strings.Repeat("密", 24),
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			passwordDomain, err := NewPasswordDomain(testCase.password)

			require.NoError(t, err)
			assert.Equal(t, testCase.password, passwordDomain.Value(),
				"密碼一個字都不能被動到——動了它，今天設得起來的密碼明天就登不進去")
		})
	}
}

func TestPasswordDomain_RefusesAPasswordOutsideEitherLimit(t *testing.T) {
	testCases := []struct {
		name             string
		password         string
		expectedFragment string
	}{
		{
			name:             "nothing at all",
			password:         "",
			expectedFragment: "必須給一組密碼",
		},
		{
			name:             "one character short of the fewest allowed",
			password:         "1234567",
			expectedFragment: "至少要 8 個字元",
		},
		{
			name:             "the fewest allowed counts characters, not bytes",
			password:         "密碼短",
			expectedFragment: "至少要 8 個字元",
		},
		{
			name:             "one byte past the most allowed",
			password:         strings.Repeat("a", 73),
			expectedFragment: "72",
		},
		{
			name:             "twenty-five Chinese characters are three bytes past the most allowed",
			password:         strings.Repeat("密", 25),
			expectedFragment: "72",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := NewPasswordDomain(testCase.password)

			require.ErrorIs(t, err, ErrUserValidation)
			assert.Contains(t, err.Error(), testCase.expectedFragment)
		})
	}
}

func TestPasswordChangeDomain_JudgesTheNewPasswordByTheSameRulesAsCreatingAnAccount(t *testing.T) {
	testCases := []struct {
		name        string
		newPassword string
	}{
		{
			name:        "an ordinary password is accepted",
			newPassword: "battery staple",
		},
		{
			name:        "exactly eight characters is enough",
			newPassword: "12345678",
		},
		{
			name:        "exactly seventy-two bytes is not too long",
			newPassword: strings.Repeat("密", 24),
		},
		{
			name:        "blanks are part of a password, so a password of blanks is a password",
			newPassword: "        ",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			passwordChange, err := NewPasswordChangeDomain(PasswordChangeDto{
				CurrentPassword: "correct horse",
				NewPassword:     testCase.newPassword,
			})

			require.NoError(t, err)
			assert.Equal(t, testCase.newPassword, passwordChange.NewPassword())
			assert.Equal(t, "correct horse", passwordChange.CurrentPassword())
		})
	}
}

func TestPasswordChangeDomain_RefusesANewPasswordThatBreaksARule(t *testing.T) {
	testCases := []struct {
		name            string
		newPassword     string
		expectedMessage string
	}{
		{
			name:            "no password at all",
			newPassword:     "",
			expectedMessage: "必須給一組密碼",
		},
		{
			name:            "one character short of the minimum",
			newPassword:     "1234567",
			expectedMessage: "密碼至少要 8 個字元",
		},
		{
			name:            "three bytes over the maximum, which is one Chinese character over",
			newPassword:     strings.Repeat("密", 25),
			expectedMessage: "密碼長度上限為 72 個位元組",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := NewPasswordChangeDomain(PasswordChangeDto{
				CurrentPassword: "correct horse",
				NewPassword:     testCase.newPassword,
			})

			require.ErrorIs(t, err, ErrUserValidation)
			assert.Contains(t, err.Error(), testCase.expectedMessage)
		})
	}
}

func TestPasswordChangeDomain_RefusesARepeatedPassword(t *testing.T) {
	testCases := []struct {
		name             string
		repeatedPassword string
		wantMessage      string
	}{
		{
			// Reusing the same password would leave the user believing it changed.
			name:             "an acceptable password is refused as a repeat",
			repeatedPassword: "correct horse",
			wantMessage:      "新密碼不得與目前的密碼相同",
		},
		{
			// The unacceptable-password refusal wins over the repeat, since it must be fixed either way.
			name:             "an unacceptable password is refused as unacceptable first",
			repeatedPassword: "short",
			wantMessage:      "密碼至少要 8 個字元",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := NewPasswordChangeDomain(PasswordChangeDto{
				CurrentPassword: testCase.repeatedPassword,
				NewPassword:     testCase.repeatedPassword,
			})

			require.ErrorIs(t, err, ErrUserValidation)
			assert.Contains(t, err.Error(), testCase.wantMessage)
		})
	}
}

// Passwords are compared exactly, so a case-only difference is a real change.
func TestPasswordChangeDomain_TreatsADifferenceInCaseAsADifferentPassword(t *testing.T) {
	passwordChange, err := NewPasswordChangeDomain(PasswordChangeDto{
		CurrentPassword: "correct horse",
		NewPassword:     "Correct horse",
	})

	require.NoError(t, err)
	assert.Equal(t, "Correct horse", passwordChange.NewPassword())
}

// The current password isn't judged by today's rules, which would lock out users whose password predates a rule change.
func TestPasswordChangeDomain_DoesNotJudgeTheCurrentPassword(t *testing.T) {
	passwordChange, err := NewPasswordChangeDomain(PasswordChangeDto{
		CurrentPassword: "old",
		NewPassword:     "battery staple",
	})

	require.NoError(t, err)
	assert.Equal(t, "old", passwordChange.CurrentPassword())
}
