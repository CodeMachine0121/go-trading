package user

import (
	"context"
	"errors"
)

// AuthenticationUseCase says whose access token a request carries, and whether that user may go on.
type AuthenticationUseCase struct {
	userRepository     IUserRepository
	accessTokenProxy   IAccessTokenProxy
	activationPolicy   AccountActivationPolicyVo
	userIdentityMemory *UserIdentityMemory
}

func NewAuthenticationUseCase(
	userRepository IUserRepository,
	accessTokenProxy IAccessTokenProxy,
	activationPolicy AccountActivationPolicyVo,
	userIdentityMemory *UserIdentityMemory,
) *AuthenticationUseCase {
	return &AuthenticationUseCase{
		userRepository:     userRepository,
		accessTokenProxy:   accessTokenProxy,
		activationPolicy:   activationPolicy,
		userIdentityMemory: userIdentityMemory,
	}
}

// IdentifyUser resolves a token's user even if not yet activated, so a waiting user can check their status.
func (authenticationUseCase *AuthenticationUseCase) IdentifyUser(
	executionContext context.Context, accessToken string,
) (UserDto, error) {
	if accessToken == "" {
		return UserDto{}, ErrAuthenticationRequired
	}

	userID, identifyError := authenticationUseCase.accessTokenProxy.UserIdentifiedBy(accessToken)
	if identifyError != nil {
		return UserDto{}, identifyError
	}

	user, findError := authenticationUseCase.identifiedUserByID(executionContext, userID)
	if findError != nil {
		return UserDto{}, findError
	}

	return NewAccountActivationDomain(user, authenticationUseCase.activationPolicy).ToUserDto(), nil
}

// IdentifyActivatedUser is the single activation check every endpoint uses; identification happens first so a broken token is not reported as "not activated".
func (authenticationUseCase *AuthenticationUseCase) IdentifyActivatedUser(
	executionContext context.Context, accessToken string,
) (UserDto, error) {
	if accessToken == "" {
		return UserDto{}, ErrAuthenticationRequired
	}

	userID, identifyError := authenticationUseCase.accessTokenProxy.UserIdentifiedBy(accessToken)
	if identifyError != nil {
		return UserDto{}, identifyError
	}

	return authenticationUseCase.activatedUserByID(executionContext, userID)
}

// IdentifyActivatedWebUser refuses connector tokens, so a connector cannot act where only the user in the browser may.
func (authenticationUseCase *AuthenticationUseCase) IdentifyActivatedWebUser(
	executionContext context.Context, accessToken string,
) (UserDto, error) {
	if accessToken == "" {
		return UserDto{}, ErrAuthenticationRequired
	}

	claims, claimsError := authenticationUseCase.accessTokenProxy.ClaimsOf(accessToken)
	if claimsError != nil {
		return UserDto{}, claimsError
	}
	if claims.BelongsToConnector() {
		return UserDto{}, ErrAuthenticationRequired
	}

	return authenticationUseCase.activatedUserByID(executionContext, claims.UserID)
}

// IdentifyActivatedAdministrator checks activation first, so a pending administrator gets the activation instruction rather than a refusal.
func (authenticationUseCase *AuthenticationUseCase) IdentifyActivatedAdministrator(
	executionContext context.Context, accessToken string,
) (UserDto, error) {
	userDto, identifyError := authenticationUseCase.IdentifyActivatedUser(executionContext, accessToken)
	if identifyError != nil {
		return UserDto{}, identifyError
	}
	if !userDto.IsAdmin {
		return UserDto{}, ErrAdministratorRequired
	}

	return userDto, nil
}

func (authenticationUseCase *AuthenticationUseCase) activatedUserByID(
	executionContext context.Context, userID uint,
) (UserDto, error) {
	user, identifyError := authenticationUseCase.identifiedUserByID(executionContext, userID)
	if identifyError != nil {
		return UserDto{}, identifyError
	}

	activation := NewAccountActivationDomain(user, authenticationUseCase.activationPolicy)
	if activation.IsPending() {
		return UserDto{}, activation.NotActivatedError()
	}

	return activation.ToUserDto(), nil
}

// identifiedUserByID reads the user through userIdentityMemory when enabled so activated lookups avoid repeating DB reads while pending and missing accounts are never cached.
func (authenticationUseCase *AuthenticationUseCase) identifiedUserByID(
	executionContext context.Context, userID uint,
) (User, error) {
	user, findError := authenticationUseCase.userIdentityMemory.RecallOrFetch(
		executionContext,
		userID,
		func(fetchContext context.Context) (User, error) {
			return authenticationUseCase.userRepository.FindByID(fetchContext, userID)
		},
	)
	if errors.Is(findError, ErrUserNotFound) {
		return User{}, ErrAuthenticationRequired
	}
	if findError != nil {
		return User{}, findError
	}

	return user, nil
}
