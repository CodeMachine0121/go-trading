package user

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

// Matched with a case-insensitive prefix because HTTP compares the scheme name case-insensitively.
const bearerScheme = "bearer "

type UserController struct {
	userApplication *UserApplication
}

func NewUserController(userApplication *UserApplication) *UserController {
	return &UserController{userApplication: userApplication}
}

// RegisterUser handles POST /users.
func (userController *UserController) RegisterUser(ginContext *gin.Context) {
	var userRegistrationRequest UserRegistrationRequest

	if bindError := ginContext.ShouldBindJSON(&userRegistrationRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	userDto, err := userController.userApplication.RegisterUser(
		ginContext.Request.Context(), userRegistrationRequest.ToRegistrationDto())
	if err != nil {
		userController.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusCreated, userDto)
}

// SignIn handles POST /sessions.
// SignIn stays 200 rather than 201 because a session has no address to look it up at; it is reachable only via its renewal proof.
func (userController *UserController) SignIn(ginContext *gin.Context) {
	var signInRequest SignInRequest

	if bindError := ginContext.ShouldBindJSON(&signInRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	sessionTokensDto, err := userController.userApplication.SignIn(
		ginContext.Request.Context(), signInRequest.ToSignInDto())
	if err != nil {
		userController.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, sessionTokensDto)
}

// RenewSession handles POST /sessions/renewal.
// POST because the renewal proof must travel in a body, and clients and intermediaries drop DELETE bodies.
func (userController *UserController) RenewSession(ginContext *gin.Context) {
	var sessionRenewalRequest SessionRenewalRequest

	if bindError := ginContext.ShouldBindJSON(&sessionRenewalRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	sessionTokensDto, err := userController.userApplication.RenewSession(
		ginContext.Request.Context(), sessionRenewalRequest.ToRenewalDto())
	if err != nil {
		userController.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, sessionTokensDto)
}

// RevokeSession handles POST /sessions/revocation.
// Answers 204 whether or not anything was ended, since the requested state holds either way; only a lookup failure errors.
func (userController *UserController) RevokeSession(ginContext *gin.Context) {
	var sessionRenewalRequest SessionRenewalRequest

	if bindError := ginContext.ShouldBindJSON(&sessionRenewalRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	if err := userController.userApplication.RevokeSession(
		ginContext.Request.Context(), sessionRenewalRequest.ToRenewalDto()); err != nil {
		userController.respondWithError(ginContext, err)
		return
	}

	ginContext.Status(http.StatusNoContent)
}

// GetCurrentUser handles GET /users/me.
func (userController *UserController) GetCurrentUser(ginContext *gin.Context) {
	userDto, err := userController.userApplication.IdentifyUser(
		ginContext.Request.Context(), userController.readAccessToken(ginContext))
	if err != nil {
		userController.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, userDto)
}

// ChangePassword handles POST /users/me/password.
// Answers 204 because nothing is returned, and the account comes from the token rather than the body.
func (userController *UserController) ChangePassword(ginContext *gin.Context) {
	var passwordChangeRequest PasswordChangeRequest

	if bindError := ginContext.ShouldBindJSON(&passwordChangeRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	if err := userController.userApplication.ChangePassword(
		ginContext.Request.Context(),
		CurrentUserID(ginContext),
		passwordChangeRequest.ToPasswordChangeDto(),
	); err != nil {
		userController.respondWithError(ginContext, err)
		return
	}

	ginContext.Status(http.StatusNoContent)
}

// readAccessToken returns an empty string when the header is missing or not a bearer token, leaving rejection to the domain.
func (userController *UserController) readAccessToken(ginContext *gin.Context) string {
	authorization := ginContext.GetHeader("Authorization")
	if !strings.HasPrefix(strings.ToLower(authorization), bearerScheme) {
		return ""
	}

	return strings.TrimSpace(authorization[len(bearerScheme):])
}

// respondWithError maps only this feature's own errors.
func (userController *UserController) respondWithError(ginContext *gin.Context, err error) {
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
