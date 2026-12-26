package user

import (
	"errors"
	"fmt"
	"net/mail"
	"strings"
)

// ErrUserValidation wraps a message naming the broken rule.
var ErrUserValidation = errors.New("user validation failed")

// ErrEmailAlreadyRegistered is kept apart from validation failures because the content is valid.
var ErrEmailAlreadyRegistered = errors.New("email already registered")

// ErrUserNotFound never reaches sign-in callers; it only signals an empty lookup internally.
var ErrUserNotFound = errors.New("user not found")

// ErrCredentialsRejected is the single, unwrapped message for every failed sign-in so
// registered emails cannot be probed.
var ErrCredentialsRejected = errors.New("電子郵件或密碼不正確")

// ErrCurrentPasswordRejected is specific, unlike ErrCredentialsRejected, because the caller
// is already authenticated, and is distinct from ErrUserValidation so the error lands under
// the right field.
var ErrCurrentPasswordRejected = errors.New("目前的密碼不正確")

// ErrAuthenticationRequired covers missing, tampered, expired and orphaned tokens alike so
// nothing leaks about a token and the remedy is always to sign in again.
var ErrAuthenticationRequired = errors.New("請重新登入")

// ErrAccessTokenUnavailable means no signing key is configured; refusing is the only safe
// alternative to issuing forgeable tokens.
var ErrAccessTokenUnavailable = errors.New("access token cannot be issued")

func EmailAlreadyRegistered(email string) error {
	return fmt.Errorf("%w: 電子郵件「%s」已經有人用了", ErrEmailAlreadyRegistered, email)
}

// ErrAdministratorRequired refuses an activated user who is not an administrator.
var ErrAdministratorRequired = errors.New("這是管理員功能")

// emailMaxLength is the longest deliverable email address.
const emailMaxLength = 320

// EmailDomain is the single place an address is normalised, so registration and sign-in can never disagree on spelling.
// The whole address, local part included, is lowercased by convention even though the standard allows case-sensitive local parts.
type EmailDomain struct {
	value string
}

// NewEmailDomain trims and lowercases before judging, so an all-blank address is reported as missing rather than malformed.
func NewEmailDomain(email string) (EmailDomain, error) {
	normalizedEmail := strings.ToLower(strings.TrimSpace(email))
	if normalizedEmail == "" {
		return EmailDomain{}, fmt.Errorf("%w: 必須給一個電子郵件", ErrUserValidation)
	}

	if strings.ContainsRune(normalizedEmail, '\x00') {
		return EmailDomain{}, fmt.Errorf(
			"%w: 電子郵件不得包含空字元（NUL）", ErrUserValidation)
	}

	if len(normalizedEmail) > emailMaxLength {
		return EmailDomain{}, fmt.Errorf(
			"%w: 電子郵件長度上限為 %d 個位元組", ErrUserValidation, emailMaxLength)
	}

	// Use the standard parser, but require the parsed address to equal the input so display-name forms like `Name <a@b>` are refused.
	parsedAddress, parseError := mail.ParseAddress(normalizedEmail)
	if parseError != nil || parsedAddress.Address != normalizedEmail {
		return EmailDomain{}, fmt.Errorf(
			"%w: 「%s」不是一個電子郵件的格式", ErrUserValidation, normalizedEmail)
	}

	return EmailDomain{value: normalizedEmail}, nil
}

// Value is trimmed and lowercased.
func (emailDomain EmailDomain) Value() string {
	return emailDomain.value
}

// UserRegistrationDomain reuses the email and password models and adds only their order and
// the row conversion.
type UserRegistrationDomain struct {
	email    EmailDomain
	password PasswordDomain
}

// NewUserRegistrationDomain reports an invalid email before an invalid password, since the
// email is the account.
func NewUserRegistrationDomain(registrationDto UserRegistrationDto) (UserRegistrationDomain, error) {
	email, emailError := NewEmailDomain(registrationDto.Email)
	if emailError != nil {
		return UserRegistrationDomain{}, emailError
	}

	password, passwordError := NewPasswordDomain(registrationDto.Password)
	if passwordError != nil {
		return UserRegistrationDomain{}, passwordError
	}

	return UserRegistrationDomain{email: email, password: password}, nil
}

func (userRegistrationDomain UserRegistrationDomain) Password() string {
	return userRegistrationDomain.password.Value()
}

// ToEntity takes the password hash as an argument because hashing is infrastructure;
// timestamps are set by the store.
func (userRegistrationDomain UserRegistrationDomain) ToEntity(passwordProof string) User {
	return User{
		Email:         userRegistrationDomain.email.Value(),
		PasswordProof: passwordProof,
	}
}
