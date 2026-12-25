package user

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

type UserHandler struct {
	userApplication *UserApplication
}

func NewUserHandler(userApplication *UserApplication) *UserHandler {
	return &UserHandler{userApplication: userApplication}
}

// RegisterUser handles POST /users.
func (userHandler *UserHandler) RegisterUser(ginContext *gin.Context) {
	var userRegistrationRequest UserRegistrationRequest

	if bindError := ginContext.ShouldBindJSON(&userRegistrationRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	userDto, err := userHandler.userApplication.RegisterUser(
		ginContext.Request.Context(), userRegistrationRequest.ToRegistrationDto())
	if err != nil {
		userHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusCreated, userDto)
}

// SignIn handles POST /sessions.
// SignIn stays 200 rather than 201 because a session has no address to look it up at; it is reachable only via its renewal proof.
func (userHandler *UserHandler) SignIn(ginContext *gin.Context) {
	var signInRequest SignInRequest

	if bindError := ginContext.ShouldBindJSON(&signInRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	sessionTokensDto, err := userHandler.userApplication.SignIn(
		ginContext.Request.Context(), signInRequest.ToSignInDto())
	if err != nil {
		userHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, sessionTokensDto)
}

// RenewSession handles POST /sessions/renewal.
// POST because the renewal proof must travel in a body, and clients and intermediaries drop DELETE bodies.
func (userHandler *UserHandler) RenewSession(ginContext *gin.Context) {
	var sessionRenewalRequest SessionRenewalRequest

	if bindError := ginContext.ShouldBindJSON(&sessionRenewalRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	sessionTokensDto, err := userHandler.userApplication.RenewSession(
		ginContext.Request.Context(), sessionRenewalRequest.ToRenewalDto())
	if err != nil {
		userHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, sessionTokensDto)
}

// RevokeSession handles POST /sessions/revocation.
// Answers 204 whether or not anything was ended, since the requested state holds either way; only a lookup failure errors.
func (userHandler *UserHandler) RevokeSession(ginContext *gin.Context) {
	var sessionRenewalRequest SessionRenewalRequest

	if bindError := ginContext.ShouldBindJSON(&sessionRenewalRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	if err := userHandler.userApplication.RevokeSession(
		ginContext.Request.Context(), sessionRenewalRequest.ToRenewalDto()); err != nil {
		userHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.Status(http.StatusNoContent)
}

// GetCurrentUser handles GET /users/me.
func (userHandler *UserHandler) GetCurrentUser(ginContext *gin.Context) {
	userDto, err := userHandler.userApplication.IdentifyUser(
		ginContext.Request.Context(), bearerTokenOf(ginContext))
	if err != nil {
		userHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, userDto)
}

// ChangePassword handles POST /users/me/password.
// Answers 204 because nothing is returned, and the account comes from the token rather than the body.
func (userHandler *UserHandler) ChangePassword(ginContext *gin.Context) {
	var passwordChangeRequest PasswordChangeRequest

	if bindError := ginContext.ShouldBindJSON(&passwordChangeRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	if err := userHandler.userApplication.ChangePassword(
		ginContext.Request.Context(),
		CurrentUserID(ginContext),
		passwordChangeRequest.ToPasswordChangeDto(),
	); err != nil {
		userHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.Status(http.StatusNoContent)
}

// respondWithError maps only this feature's own errors.
func (userHandler *UserHandler) respondWithError(ginContext *gin.Context, err error) {
	if errors.Is(err, ErrUserValidation) {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		return
	}
	if errors.Is(err, ErrEmailAlreadyRegistered) {
		ginContext.JSON(http.StatusConflict, gin.H{"message": err.Error()})
		return
	}
	// Both are 401 but kept as two errors because the remedies differ: retype the password or sign in again.
	if errors.Is(err, ErrCredentialsRejected) ||
		errors.Is(err, ErrAuthenticationRequired) {
		ginContext.JSON(http.StatusUnauthorized, gin.H{"message": err.Error()})
		return
	}
	// 429, not 401 (which sends callers to sign in again) nor 423; the unlock time is also returned as its own field so callers need not parse the message.
	var signInLocked SignInLockedError
	if errors.As(err, &signInLocked) {
		ginContext.JSON(http.StatusTooManyRequests, gin.H{
			"message":     signInLocked.Error(),
			"lockedUntil": signInLocked.LockedUntil.UTC().Format(time.RFC3339),
		})
		return
	}
	// 403, not 401: callers treat 401 as "sign in again", but here only the current password field needs fixing.
	if errors.Is(err, ErrCurrentPasswordRejected) {
		ginContext.JSON(http.StatusForbidden, gin.H{"message": err.Error()})
		return
	}
	// A missing signing key is a system failure; the caller's password was right.
	if errors.Is(err, ErrAccessTokenUnavailable) {
		ginContext.JSON(http.StatusServiceUnavailable, gin.H{"message": err.Error()})
		return
	}

	ginContext.JSON(http.StatusBadGateway, gin.H{"message": err.Error()})
}

// UserRegistrationRequest marks no field binding-required so the domain, not the binder, words every refusal.
type UserRegistrationRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// ToRegistrationDto passes both fields on untouched; trimming and password rules belong to the domain.
func (userRegistrationRequest UserRegistrationRequest) ToRegistrationDto() UserRegistrationDto {
	return UserRegistrationDto(userRegistrationRequest)
}
