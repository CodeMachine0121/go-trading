package assistant

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/user"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

// conversationRefusals tell the refusals apart because the caller's remedy differs; the assistant's own failures are
// shown on the exchange itself, not here.
var conversationRefusals = refusalStatuses{
	{http.StatusBadRequest, []error{ErrAssistantAskEmpty}},
	{http.StatusNotFound, []error{ErrConversationNotFound}},
	{http.StatusTooManyRequests, []error{ErrDailyUsageAllowanceExhausted}},
	{http.StatusConflict, []error{ErrAssistantAnswerInProgress}},
}

// AssistantConversationHandler serves /chat: asking, and reading back one's own conversations.
type AssistantConversationHandler struct {
	assistantConversationUseCase *AssistantConversationUseCase
}

func NewAssistantConversationHandler(
	assistantConversationUseCase *AssistantConversationUseCase,
) *AssistantConversationHandler {
	return &AssistantConversationHandler{
		assistantConversationUseCase: assistantConversationUseCase,
	}
}

// Ask handles POST /chat, answering 202 because the answer is only reserved, not yet written.
func (h *AssistantConversationHandler) Ask(ginContext *gin.Context) {
	var assistantAskRequest AssistantAskRequest

	if err := ginContext.ShouldBindJSON(&assistantAskRequest); err != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(err, wiretypename.Models).Error()})
		return
	}

	answerStartedDto, err := h.assistantConversationUseCase.Ask(
		ginContext.Request.Context(), assistantAskRequest.ToAskDto(user.CurrentUserID(ginContext)))
	if err != nil {
		conversationRefusals.respond(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusAccepted, answerStartedDto)
}

// List handles GET /chat/conversations.
func (h *AssistantConversationHandler) List(ginContext *gin.Context) {
	summaryDtos, err := h.assistantConversationUseCase.List(
		ginContext.Request.Context(), user.CurrentUserID(ginContext))
	if err != nil {
		conversationRefusals.respond(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, summaryDtos)
}

// Get handles GET /chat/conversations/:id.
func (h *AssistantConversationHandler) Get(ginContext *gin.Context) {
	id, idIsReadable := pathIDOf(ginContext)
	if !idIsReadable {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "對話識別碼必須是正整數"})
		return
	}

	conversationDto, err := h.assistantConversationUseCase.Get(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id)
	if err != nil {
		conversationRefusals.respond(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, conversationDto)
}
