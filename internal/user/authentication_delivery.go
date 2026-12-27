package user

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/utilities/bearerheader"
)

// Unexported and read only through CurrentUserID so no handler can misspell the key.
const currentUserKey = "currentUserID"

// AuthenticationMiddleware resolves the bearer token to a user; any invalid token answers 401 (sign in again), while a recognised but not-yet-activated account answers 403.
type AuthenticationMiddleware struct {
	authenticationUseCase *AuthenticationUseCase
}

func NewAuthenticationMiddleware(authenticationUseCase *AuthenticationUseCase) *AuthenticationMiddleware {
	return &AuthenticationMiddleware{authenticationUseCase: authenticationUseCase}
}

// Handle lets through only identified, activated users; activation is decided by the domain, not here.
func (authenticationMiddleware *AuthenticationMiddleware) Handle(ginContext *gin.Context) {
	userDto, identifyError := authenticationMiddleware.authenticationUseCase.IdentifyActivatedUser(
		ginContext.Request.Context(), bearerTokenOf(ginContext))
	authenticationMiddleware.admitOrRefuse(ginContext, userDto, identifyError)
}

// HandleWebSignIn also refuses connector tokens, for the routes only the user in the browser may use.
func (authenticationMiddleware *AuthenticationMiddleware) HandleWebSignIn(ginContext *gin.Context) {
	userDto, identifyError := authenticationMiddleware.authenticationUseCase.IdentifyActivatedWebUser(
		ginContext.Request.Context(), bearerTokenOf(ginContext))
	authenticationMiddleware.admitOrRefuse(ginContext, userDto, identifyError)
}

// HandleAdministrator admits connector tokens too, since an administrator may work through a plugin.
func (authenticationMiddleware *AuthenticationMiddleware) HandleAdministrator(ginContext *gin.Context) {
	userDto, identifyError := authenticationMiddleware.authenticationUseCase.IdentifyActivatedAdministrator(
		ginContext.Request.Context(), bearerTokenOf(ginContext))
	if errors.Is(identifyError, ErrAdministratorRequired) {
		ginContext.AbortWithStatusJSON(http.StatusForbidden, gin.H{"message": identifyError.Error()})
		return
	}
	authenticationMiddleware.admitOrRefuse(ginContext, userDto, identifyError)
}

func (authenticationMiddleware *AuthenticationMiddleware) admitOrRefuse(
	ginContext *gin.Context, userDto UserDto, identifyError error,
) {
	// 403, not 401: callers treat 401 as "sign in again", which cannot help an account awaiting activation; the instruction comes from the domain error.
	var notActivated AccountNotActivatedError
	if errors.As(identifyError, &notActivated) {
		ginContext.AbortWithStatusJSON(http.StatusForbidden, gin.H{
			"message":               notActivated.Error(),
			"activationInstruction": notActivated.Instruction,
		})
		return
	}

	if identifyError != nil {
		ginContext.AbortWithStatusJSON(http.StatusUnauthorized,
			gin.H{"message": ErrAuthenticationRequired.Error()})
		return
	}

	// Only the ID is stored, since every user reaching a handler is already activated.
	ginContext.Set(currentUserKey, userDto.ID)
	ginContext.Next()
}

// CurrentUserID returns the requesting user's ID; the middleware guarantees it is set before any handler runs.
func CurrentUserID(ginContext *gin.Context) uint {
	// A missing or mistyped value yields zero, which downstream models already refuse.
	identifier, _ := ginContext.Value(currentUserKey).(uint)

	return identifier
}

func bearerTokenOf(ginContext *gin.Context) string {
	return bearerheader.AccessToken(ginContext.GetHeader("Authorization"))
}
