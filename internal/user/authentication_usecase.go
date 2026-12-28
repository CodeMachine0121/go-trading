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
func (u *AuthenticationUseCase) IdentifyUser(
	ctx context.Context, accessToken string,
) (UserDto, error) {
	if accessToken == "" {
		return UserDto{}, ErrAuthenticationRequired
	}

	userID, err := u.accessTokenProxy.UserIdentifiedBy(accessToken)
	if err != nil {
		return UserDto{}, err
	}

	user, err := u.identifiedUserByID(ctx, userID)
	if err != nil {
		return UserDto{}, err
	}

	return NewAccountActivationDomain(user, u.activationPolicy).ToUserDto(), nil
}

// IdentifyActivatedUser is the single activation check every endpoint uses; identification happens first so a broken
// token is not reported as "not activated".
func (u *AuthenticationUseCase) IdentifyActivatedUser(
	ctx context.Context, accessToken string,
) (UserDto, error) {
	if accessToken == "" {
		return UserDto{}, ErrAuthenticationRequired
	}

	userID, err := u.accessTokenProxy.UserIdentifiedBy(accessToken)
	if err != nil {
		return UserDto{}, err
	}

	return u.activatedUserByID(ctx, userID)
}

// IdentifyActivatedWebUser refuses connector tokens, so a connector cannot act where only the user in the browser may.
func (u *AuthenticationUseCase) IdentifyActivatedWebUser(
	ctx context.Context, accessToken string,
) (UserDto, error) {
	if accessToken == "" {
		return UserDto{}, ErrAuthenticationRequired
	}

	claims, err := u.accessTokenProxy.ClaimsOf(accessToken)
	if err != nil {
		return UserDto{}, err
	}
	if claims.BelongsToConnector() {
		return UserDto{}, ErrAuthenticationRequired
	}

	return u.activatedUserByID(ctx, claims.UserID)
}

// IdentifyActivatedAdministrator checks activation first, so a pending administrator gets the activation instruction
// rather than a refusal.
func (u *AuthenticationUseCase) IdentifyActivatedAdministrator(
	ctx context.Context, accessToken string,
) (UserDto, error) {
	userDto, err := u.IdentifyActivatedUser(ctx, accessToken)
	if err != nil {
		return UserDto{}, err
	}
	if !userDto.IsAdmin {
		return UserDto{}, ErrAdministratorRequired
	}

	return userDto, nil
}

func (u *AuthenticationUseCase) activatedUserByID(
	ctx context.Context, userID uint,
) (UserDto, error) {
	user, err := u.identifiedUserByID(ctx, userID)
	if err != nil {
		return UserDto{}, err
	}

	activation := NewAccountActivationDomain(user, u.activationPolicy)
	if activation.IsPending() {
		return UserDto{}, activation.NotActivatedError()
	}

	return activation.ToUserDto(), nil
}

// identifiedUserByID reads the user through userIdentityMemory when enabled so activated lookups avoid repeating DB
// reads while pending and missing accounts are never cached.
func (u *AuthenticationUseCase) identifiedUserByID(
	ctx context.Context, userID uint,
) (User, error) {
	user, err := u.userIdentityMemory.RecallOrFetch(
		ctx,
		userID,
		func(fetchContext context.Context) (User, error) {
			return u.userRepository.FindByID(fetchContext, userID)
		},
	)
	if errors.Is(err, ErrUserNotFound) {
		return User{}, ErrAuthenticationRequired
	}
	if err != nil {
		return User{}, err
	}

	return user, nil
}
