package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/user"
)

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
	sessionLifetimes := user.SessionLifetimesVo{
		AccessToken:  deps.settings.Authentication.AccessTokenLifetime,
		RefreshToken: deps.settings.Authentication.RefreshTokenLifetime,
	}
	userService, userIdentityMemory, authenticationMiddleware := user.Register(engine, user.Deps{
		Users:            deps.stored.user,
		Sessions:         deps.stored.session,
		PasswordProofs:   deps.outside.passwordProof,
		AccessTokens:     deps.outside.accessToken,
		RefreshTokens:    deps.outside.refreshToken,
		Now:              deps.clock.Now,
		SessionLifetimes: sessionLifetimes,
		AccountActivationPolicy: user.AccountActivationPolicyVo{
			RequestMailbox: deps.settings.AccountActivation.RequestMailbox,
			SubjectPrefix:  deps.settings.AccountActivation.SubjectPrefix,
		},
		SignInLockoutPolicy: user.SignInLockoutPolicyVo{
			FailureThreshold: deps.settings.SignInLockout.FailureThreshold,
			LockoutDuration:  deps.settings.SignInLockout.LockoutDuration,
		},
		UserCacheTtl:      deps.settings.Authentication.UserCacheTtl,
		CredentialRequest: deps.credentialRequest,
	})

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
