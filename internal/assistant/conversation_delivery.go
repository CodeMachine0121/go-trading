package assistant

import (
	"errors"
	"math"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/user"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

type AssistantConversationHandler struct {
	assistantConversationApplication *AssistantConversationApplication
}

func NewAssistantConversationHandler(
	assistantConversationApplication *AssistantConversationApplication,
) *AssistantConversationHandler {
	return &AssistantConversationHandler{
		assistantConversationApplication: assistantConversationApplication,
	}
}

// Ask handles POST /chat, answering 202 because the answer is only reserved, not yet written.
func (assistantConversationHandler *AssistantConversationHandler) Ask(ginContext *gin.Context) {
	var assistantAskRequest AssistantAskRequest

	if bindError := ginContext.ShouldBindJSON(&assistantAskRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	answerStartedDto, err := assistantConversationHandler.assistantConversationApplication.Ask(
		ginContext.Request.Context(), assistantAskRequest.ToAskDto(user.CurrentUserID(ginContext)))
	if err != nil {
		assistantConversationHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusAccepted, answerStartedDto)
}

// ListConversations handles GET /chat/conversations.
func (assistantConversationHandler *AssistantConversationHandler) ListConversations(ginContext *gin.Context) {
	summaryDtos, err := assistantConversationHandler.assistantConversationApplication.ListConversations(
		ginContext.Request.Context(), user.CurrentUserID(ginContext))
	if err != nil {
		assistantConversationHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, summaryDtos)
}

// GetConversation handles GET /chat/conversations/:id.
func (assistantConversationHandler *AssistantConversationHandler) GetConversation(ginContext *gin.Context) {
	id, idIsReadable := assistantConversationHandler.readID(ginContext)
	if !idIsReadable {
		return
	}

	conversationDto, err := assistantConversationHandler.assistantConversationApplication.GetConversation(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id)
	if err != nil {
		assistantConversationHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, conversationDto)
}

// readID answers a bad request itself when the path ID is unreadable or zero (zero means "no conversation yet"); false means the response was already sent.
func (assistantConversationHandler *AssistantConversationHandler) readID(
	ginContext *gin.Context,
) (uint, bool) {
	id, parseError := strconv.ParseUint(ginContext.Param("id"), 10, strconv.IntSize)
	if parseError != nil || id == 0 || id > math.MaxInt64 {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "對話識別碼必須是正整數"})
		return 0, false
	}

	return uint(id), true
}

// respondWithError maps each domain error to a distinct status because the caller's remedy differs; assistant failures surface on the exchange itself, not here.
func (assistantConversationHandler *AssistantConversationHandler) respondWithError(
	ginContext *gin.Context, err error,
) {
	if errors.Is(err, ErrAssistantAskEmpty) {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		return
	}
	if errors.Is(err, ErrConversationNotFound) {
		ginContext.JSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}
	if errors.Is(err, ErrDailyUsageAllowanceExhausted) {
		ginContext.JSON(http.StatusTooManyRequests, gin.H{"message": err.Error()})
		return
	}
	if errors.Is(err, ErrAssistantAnswerInProgress) {
		ginContext.JSON(http.StatusConflict, gin.H{"message": err.Error()})
		return
	}

	ginContext.JSON(http.StatusBadGateway, gin.H{"message": err.Error()})
}
