package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/controller"
	"github.com/CodeMachine0121/go-trading/internal/controller/middlewares"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
)

const userIdentityCacheCapacity = 10000

// userDeps is what the user feature needs of the rest of the program.
type userDeps struct {
	foundation
	credentialRequest gin.HandlerFunc
}

// userFeature is what the user feature offers to the others.
type userFeature struct {
	service          *service.UserService
	identityMemory   *service.UserIdentityMemory
	sessionLifetimes vo.SessionLifetimesVo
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
	userIdentityMemory := service.NewUserIdentityMemory(
		deps.clock.Now,
		deps.settings.Authentication.UserCacheTtl,
		userIdentityCacheCapacity,
	)

	sessionLifetimes := vo.SessionLifetimesVo{
		AccessToken:  deps.settings.Authentication.AccessTokenLifetime,
		RefreshToken: deps.settings.Authentication.RefreshTokenLifetime,
	}
	userService := service.NewUserService(
		deps.stored.user,
		deps.stored.session,
		deps.outside.passwordProof,
		deps.outside.accessToken,
		deps.outside.refreshToken,
		deps.clock.Now,
		sessionLifetimes,
		vo.AccountActivationPolicyVo{
			RequestMailbox: deps.settings.AccountActivation.RequestMailbox,
			SubjectPrefix:  deps.settings.AccountActivation.SubjectPrefix,
		},
		vo.SignInLockoutPolicyVo{
			FailureThreshold: deps.settings.SignInLockout.FailureThreshold,
			LockoutDuration:  deps.settings.SignInLockout.LockoutDuration,
		},
		userIdentityMemory,
	)
	userApplication := application.NewUserApplication(userService)

	authenticationMiddleware := middlewares.NewAuthenticationMiddleware(userApplication)

	userController := controller.NewUserController(userApplication)

	engine.POST("/users", deps.credentialRequest, userController.RegisterUser)
	engine.POST("/sessions", deps.credentialRequest, userController.SignIn)
	// POSTs rather than DELETE because the refresh token must travel in a body.
	engine.POST("/sessions/renewal", deps.credentialRequest, userController.RenewSession)
	engine.POST("/sessions/revocation", userController.RevokeSession)
	// Not behind requiresSignIn: it reads the token itself and would give the same rejection anyway.
	engine.GET("/users/me", userController.GetCurrentUser)
	// Behind requiresSignIn so a bad token is not confused with a wrong current password.
	engine.POST("/users/me/password", deps.credentialRequest, authenticationMiddleware.Handle,
		userController.ChangePassword)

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
