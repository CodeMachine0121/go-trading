package assistant

import (
	"context"
)

type AssistantConversationApplication struct {
	assistantConversationService *AssistantConversationService
}

func NewAssistantConversationApplication(
	assistantConversationService *AssistantConversationService,
) *AssistantConversationApplication {
	return &AssistantConversationApplication{assistantConversationService: assistantConversationService}
}

// Ask returns where the answer will appear; the answer itself is written asynchronously.
func (assistantConversationApplication *AssistantConversationApplication) Ask(
	executionContext context.Context, askDto AssistantAskDto,
) (AssistantAnswerStartedDto, error) {
	return assistantConversationApplication.assistantConversationService.Ask(executionContext, askDto)
}

func (assistantConversationApplication *AssistantConversationApplication) ListConversations(
	executionContext context.Context, viewerID uint,
) ([]ConversationSummaryDto, error) {
	return assistantConversationApplication.assistantConversationService.ListConversations(
		executionContext, viewerID)
}

func (assistantConversationApplication *AssistantConversationApplication) GetConversation(
	executionContext context.Context, viewerID uint, id uint,
) (ConversationDto, error) {
	return assistantConversationApplication.assistantConversationService.GetConversation(
		executionContext, viewerID, id)
}
