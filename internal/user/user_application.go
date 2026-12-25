package user

import (
	"context"
)

type UserApplication struct {
	userService *UserService
}

func NewUserApplication(userService *UserService) *UserApplication {
	return &UserApplication{userService: userService}
}

func (userApplication *UserApplication) RegisterUser(
	executionContext context.Context, registrationDto UserRegistrationDto,
) (UserDto, error) {
	return userApplication.userService.RegisterUser(executionContext, registrationDto)
}

func (userApplication *UserApplication) SignIn(
	executionContext context.Context, signInDto SignInDto,
) (SessionTokensDto, error) {
	return userApplication.userService.SignIn(executionContext, signInDto)
}

func (userApplication *UserApplication) RenewSession(
	executionContext context.Context, renewalDto SessionRenewalDto,
) (SessionTokensDto, error) {
	return userApplication.userService.RenewSession(executionContext, renewalDto)
}

func (userApplication *UserApplication) RevokeSession(
	executionContext context.Context, renewalDto SessionRenewalDto,
) error {
	return userApplication.userService.RevokeSession(executionContext, renewalDto)
}

func (userApplication *UserApplication) IdentifyUser(
	executionContext context.Context, accessToken string,
) (UserDto, error) {
	return userApplication.userService.IdentifyUser(executionContext, accessToken)
}

// IdentifyActivatedUser also requires activation; IdentifyUser stays separate because a pending
// user must still be able to view themselves.
func (userApplication *UserApplication) IdentifyActivatedUser(
	executionContext context.Context, accessToken string,
) (UserDto, error) {
	return userApplication.userService.IdentifyActivatedUser(executionContext, accessToken)
}

func (userApplication *UserApplication) IdentifyActivatedAdministrator(
	executionContext context.Context, accessToken string,
) (UserDto, error) {
	return userApplication.userService.IdentifyActivatedAdministrator(executionContext, accessToken)
}

func (userApplication *UserApplication) IdentifyActivatedWebUser(
	executionContext context.Context, accessToken string,
) (UserDto, error) {
	return userApplication.userService.IdentifyActivatedWebUser(executionContext, accessToken)
}

func (userApplication *UserApplication) ChangePassword(
	executionContext context.Context, userID uint, passwordChangeDto PasswordChangeDto,
) error {
	return userApplication.userService.ChangePassword(
		executionContext, userID, passwordChangeDto)
}
