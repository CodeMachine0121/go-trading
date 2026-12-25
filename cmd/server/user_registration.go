package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/user"
)

const userIdentityCacheCapacity = 10000

// userDeps is what the user feature needs of the rest of the program.
type userDeps struct {
	foundation
	credentialRequest gin.HandlerFunc
}

// userFeature is what the user feature offers to the others.
type userFeature struct {
	service          *user.UserService
	identityMemory   *user.UserIdentityMemory
	sessionLifetimes user.SessionLifetimesVo
	guards           signInGuards
}

// signInGuards stand before every route except health, sign-in and connector authorization: each needs an activated
// sign-in, reading market data included.
type signInGuards struct {
	requiresSignIn        gin.HandlerFunc
	requiresWebSignIn     gin.HandlerFunc
	requiresAdministrator gin.HandlerFunc
}

func (deps userDeps) register(engine gin.IRouter) userFeature {
	userIdentityMemory := user.NewUserIdentityMemory(
		deps.clock.Now,
		deps.settings.Authentication.UserCacheTtl,
		userIdentityCacheCapacity,
	)

	sessionLifetimes := user.SessionLifetimesVo{
		AccessToken:  deps.settings.Authentication.AccessTokenLifetime,
		RefreshToken: deps.settings.Authentication.RefreshTokenLifetime,
	}
	userService := user.NewUserService(
		deps.stored.user,
		deps.stored.session,
		deps.outside.passwordProof,
		deps.outside.accessToken,
		deps.outside.refreshToken,
		deps.clock.Now,
		sessionLifetimes,
		user.AccountActivationPolicyVo{
			RequestMailbox: deps.settings.AccountActivation.RequestMailbox,
			SubjectPrefix:  deps.settings.AccountActivation.SubjectPrefix,
		},
		user.SignInLockoutPolicyVo{
			FailureThreshold: deps.settings.SignInLockout.FailureThreshold,
			LockoutDuration:  deps.settings.SignInLockout.LockoutDuration,
		},
		userIdentityMemory,
	)
	userApplication := user.NewUserApplication(userService)

	authenticationMiddleware := user.NewAuthenticationMiddleware(userApplication)

	userHandler := user.NewUserHandler(userApplication)

	engine.POST("/users", deps.credentialRequest, userHandler.RegisterUser)
	engine.POST("/sessions", deps.credentialRequest, userHandler.SignIn)
	// POSTs rather than DELETE because the refresh token must travel in a body.
	engine.POST("/sessions/renewal", deps.credentialRequest, userHandler.RenewSession)
	engine.POST("/sessions/revocation", userHandler.RevokeSession)
	// Not behind requiresSignIn: it reads the token itself and would give the same rejection anyway.
	engine.GET("/users/me", userHandler.GetCurrentUser)
	// Behind requiresSignIn so a bad token is not confused with a wrong current password.
	engine.POST("/users/me/password", deps.credentialRequest, authenticationMiddleware.Handle,
		userHandler.ChangePassword)

	return userFeature{
		service:          userService,
		identityMemory:   userIdentityMemory,
		sessionLifetimes: sessionLifetimes,
		guards: signInGuards{
			requiresSignIn:        authenticationMiddleware.Handle,
			requiresWebSignIn:     authenticationMiddleware.HandleWebSignIn,
			requiresAdministrator: authenticationMiddleware.HandleAdministrator,
		},
	}
}
