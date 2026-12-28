package assistant

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/user"
)

// pendingRevisionRefusals also name the rewrite's own refusals, since confirming carries the rewrite out.
var pendingRevisionRefusals = refusalStatuses{
	{http.StatusNotFound, []error{
		ErrAssistantPendingRevisionNotFound,
		strategyscript.ErrStrategyScriptNotFound,
		tradingstrategy.ErrTradingStrategyNotFound,
	}},
	{http.StatusConflict, []error{
		ErrAssistantPendingRevisionResolved,
		ErrAssistantPendingRevisionStale,
		strategyscript.ErrStrategyScriptNameConflict,
		strategyscript.ErrStrategyScriptBotRunning,
		strategyscript.ErrStrategyScriptFromMarketplace,
		tradingstrategy.ErrTradingStrategyNameConflict,
		tradingstrategy.ErrTradingStrategyBotRunning,
	}},
	{http.StatusBadRequest, []error{
		strategyscript.ErrStrategyScriptValidation,
		tradingstrategy.ErrTradingStrategyValidation,
		ErrAssistantQueryArgument,
		strategyscript.ErrStrategyScriptNotYours,
		strategyscript.ErrStrategyScriptMarketDataKindMismatch,
	}},
}

// AssistantPendingRevisionHandler serves /chat/pending-revisions, where a person confirms or rejects a change the
// assistant proposed.
type AssistantPendingRevisionHandler struct {
	assistantRevisionUseCase *AssistantRevisionUseCase
}

func NewAssistantPendingRevisionHandler(
	assistantRevisionUseCase *AssistantRevisionUseCase,
) *AssistantPendingRevisionHandler {
	return &AssistantPendingRevisionHandler{assistantRevisionUseCase: assistantRevisionUseCase}
}

// Confirm handles POST /chat/pending-revisions/:id/confirm.
func (h *AssistantPendingRevisionHandler) Confirm(
	ginContext *gin.Context,
) {
	h.resolve(ginContext,
		h.assistantRevisionUseCase.Confirm)
}

// Reject handles POST /chat/pending-revisions/:id/reject.
func (h *AssistantPendingRevisionHandler) Reject(
	ginContext *gin.Context,
) {
	h.resolve(ginContext,
		h.assistantRevisionUseCase.Reject)
}

// resolve is shared by confirming and rejecting, which differ only in the use case they call.
func (h *AssistantPendingRevisionHandler) resolve(
	ginContext *gin.Context,
	resolution func(ctx context.Context, viewerID uint, id uint) (AssistantPendingRevisionDto, error),
) {
	id, idIsReadable := pathIDOf(ginContext)
	if !idIsReadable {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "待確認修改識別碼必須是正整數"})
		return
	}

	pendingRevisionDto, err := resolution(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id)
	if err != nil {
		pendingRevisionRefusals.respond(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, pendingRevisionDto)
}
