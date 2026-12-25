package user

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewEmailDomainNormalisesTheAddressTheSameWayEveryTime(t *testing.T) {
	testCases := []struct {
		name          string
		email         string
		expectedValue string
	}{
		{
			name:          "an ordinary address is kept as it was written",
			email:         "james@example.com",
			expectedValue: "james@example.com",
		},
		{
			name:          "the blanks around an address are not part of it",
			email:         "  james@example.com  ",
			expectedValue: "james@example.com",
		},
		{
			name:          "capitals are the same address as lower case",
			email:         "James@Example.com",
			expectedValue: "james@example.com",
		},
		{
			name:          "full-width blanks are blanks too",
			email:         "　JAMES@Example.com　",
			expectedValue: "james@example.com",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			emailDomain, err := NewEmailDomain(testCase.email)

			require.NoError(t, err)
			assert.Equal(t, testCase.expectedValue, emailDomain.Value())
		})
	}
}

func TestNewEmailDomainRefusesAnAddressThatIsNotOne(t *testing.T) {
	testCases := []struct {
		name             string
		email            string
		expectedFragment string
	}{
		{
			name:             "nothing at all",
			email:            "",
			expectedFragment: "必須給一個電子郵件",
		},
		{
			name:             "only blanks says nothing was given, not that it is malformed",
			email:            "   ",
			expectedFragment: "必須給一個電子郵件",
		},
		{
			name:             "only full-width blanks",
			email:            "　",
			expectedFragment: "必須給一個電子郵件",
		},
		{
			name:             "a word is not an address",
			email:            "not-an-email",
			expectedFragment: "格式",
		},
		{
			name:             "nothing after the at sign",
			email:            "james@",
			expectedFragment: "格式",
		},
		{
			name:             "nothing before the at sign",
			email:            "@example.com",
			expectedFragment: "格式",
		},
		{
			name:             "a blank inside the address",
			email:            "james example@x.com",
			expectedFragment: "格式",
		},
		{
			name:             "an address book line is not an account",
			email:            "James Hsueh <james@example.com>",
			expectedFragment: "格式",
		},
		{
			name:             "an address carrying the one byte PostgreSQL will not hold",
			email:            "james@example.com\x00",
			expectedFragment: "空字元",
		},
		{
			name:             "an address longer than any address can be",
			email:            strings.Repeat("a", 320) + "@example.com",
			expectedFragment: "320",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := NewEmailDomain(testCase.email)

			require.ErrorIs(t, err, ErrUserValidation)
			assert.Contains(t, err.Error(), testCase.expectedFragment)
		})
	}
}

func aRegistration() UserRegistrationDto {
	return UserRegistrationDto{Email: "James@Example.com", Password: "correct horse"}
}

func TestNewUserRegistrationDomainBuildsTheRowThatWillBeStored(t *testing.T) {
	registration, err := NewUserRegistrationDomain(aRegistration())
	require.NoError(t, err)

	user := registration.ToEntity("a-password-proof")

	assert.Equal(t, "james@example.com", user.Email, "存進去的是正規化之後的那一個拼法")
	assert.Equal(t, "a-password-proof", user.PasswordProof)
	assert.Equal(t, uint(0), user.ID, "還不存在的使用者不帶自己的識別碼")
}

func TestNewUserRegistrationDomainHandsThePasswordOnForTheOneUseItHas(t *testing.T) {
	registration, err := NewUserRegistrationDomain(aRegistration())
	require.NoError(t, err)

	assert.Equal(t, "correct horse", registration.Password())
}

func TestNewUserRegistrationDomainRefusesEitherHalfAndReportsTheAddressFirst(t *testing.T) {
	testCases := []struct {
		name             string
		registrationDto  UserRegistrationDto
		expectedFragment string
	}{
		{
			name: "an address that is not one",
			registrationDto: UserRegistrationDto{
				Email: "not-an-email", Password: "correct horse"},
			expectedFragment: "格式",
		},
		{
			name: "a password below the fewest characters allowed",
			registrationDto: UserRegistrationDto{
				Email: "james@example.com", Password: "short"},
			expectedFragment: "至少要 8 個字元",
		},
		{
			name: "both wrong reports the address, because that is what has to be fixed either way",
			registrationDto: UserRegistrationDto{
				Email: "not-an-email", Password: "short"},
			expectedFragment: "格式",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := NewUserRegistrationDomain(testCase.registrationDto)

			require.ErrorIs(t, err, ErrUserValidation)
			assert.Contains(t, err.Error(), testCase.expectedFragment)
		})
	}
}
