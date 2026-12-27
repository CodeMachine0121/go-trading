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

type AssistantPendingRevisionHandler struct {
	assistantRevisionApplication *AssistantRevisionApplication
}

func NewAssistantPendingRevisionHandler(
	assistantRevisionApplication *AssistantRevisionApplication,
) *AssistantPendingRevisionHandler {
	return &AssistantPendingRevisionHandler{assistantRevisionApplication: assistantRevisionApplication}
}

// ConfirmPendingRevision handles POST /chat/pending-revisions/:id/confirm.
func (assistantPendingRevisionHandler *AssistantPendingRevisionHandler) ConfirmPendingRevision(
	ginContext *gin.Context,
) {
	assistantPendingRevisionHandler.resolve(ginContext,
		assistantPendingRevisionHandler.assistantRevisionApplication.ConfirmPendingRevision)
}

// RejectPendingRevision handles POST /chat/pending-revisions/:id/reject.
func (assistantPendingRevisionHandler *AssistantPendingRevisionHandler) RejectPendingRevision(
	ginContext *gin.Context,
) {
	assistantPendingRevisionHandler.resolve(ginContext,
		assistantPendingRevisionHandler.assistantRevisionApplication.RejectPendingRevision)
}

// resolve is shared by confirming and rejecting, which differ only in the use case they call.
func (assistantPendingRevisionHandler *AssistantPendingRevisionHandler) resolve(
	ginContext *gin.Context,
	resolution func(executionContext context.Context, viewerID uint, id uint) (AssistantPendingRevisionDto, error),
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
