package assistant

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/user"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

// conversationRefusals tell the refusals apart because the caller's remedy differs; the assistant's own failures are shown
// on the exchange itself, not here.
var conversationRefusals = refusalStatuses{
	{http.StatusBadRequest, []error{ErrAssistantAskEmpty}},
	{http.StatusNotFound, []error{ErrConversationNotFound}},
	{http.StatusTooManyRequests, []error{ErrDailyUsageAllowanceExhausted}},
	{http.StatusConflict, []error{ErrAssistantAnswerInProgress}},
}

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
		conversationRefusals.respond(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusAccepted, answerStartedDto)
}

// ListConversations handles GET /chat/conversations.
func (assistantConversationHandler *AssistantConversationHandler) ListConversations(ginContext *gin.Context) {
	summaryDtos, err := assistantConversationHandler.assistantConversationApplication.ListConversations(
		ginContext.Request.Context(), user.CurrentUserID(ginContext))
	if err != nil {
		conversationRefusals.respond(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, summaryDtos)
}

// GetConversation handles GET /chat/conversations/:id.
func (assistantConversationHandler *AssistantConversationHandler) GetConversation(ginContext *gin.Context) {
	id, idIsReadable := pathIDOf(ginContext)
	if !idIsReadable {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "對話識別碼必須是正整數"})
		return
	}

	conversationDto, err := assistantConversationHandler.assistantConversationApplication.GetConversation(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id)
	if err != nil {
		conversationRefusals.respond(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, conversationDto)
}
