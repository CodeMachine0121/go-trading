package assistant

import (
	"context"
	"time"
)

// AssistantConversationService is the application layer's only entry point to the assistant; reading conversations back never touches the assistant or the daily allowance.
type AssistantConversationService struct {
	conversationRepository IConversationRepository
	ownedConversations     *OwnedConversationUseCase
	assistantProxy         IAssistantProxy
	capabilities           assistantCapabilities
	now                    func() time.Time
	recentMessageLimit     int
	queryLimit             int
	dailyUsageAllowance    int
	answerLengthLimit      int
	// replicaName marks the answers this replica writes, so only its vanishing marks them interrupted.
	replicaName string
}

func NewAssistantConversationService(
	conversationRepository IConversationRepository,
	assistantProxy IAssistantProxy,
	assistantQueries []IAssistantQuery,
	now func() time.Time,
	recentMessageLimit int,
	queryLimit int,
	dailyUsageAllowance int,
	answerLengthLimit int,
	replicaName string,
) *AssistantConversationService {
	return &AssistantConversationService{
		conversationRepository: conversationRepository,
		ownedConversations:     NewOwnedConversationUseCase(conversationRepository),
		assistantProxy:         assistantProxy,
		capabilities:           newAssistantCapabilities(assistantQueries),
		now:                    now,
		replicaName:            replicaName,
		recentMessageLimit:     recentMessageLimit,
		queryLimit:             queryLimit,
		dailyUsageAllowance:    dailyUsageAllowance,
		answerLengthLimit:      answerLengthLimit,
	}
}

// Ask validates the question, reserves the answer's place, and writes the answer in the background, returning where it will appear; checks run cheapest first and nothing is stored until all pass.
func (assistantConversationService *AssistantConversationService) Ask(
	executionContext context.Context, askDto AssistantAskDto,
) (AssistantAnswerStartedDto, error) {
	ask, askError := NewAssistantAskDomain(askDto.Question)
	if askError != nil {
		return AssistantAnswerStartedDto{}, askError
	}

	now := assistantConversationService.now()
	allowance := NewDailyUsageAllowanceDomain(assistantConversationService.dailyUsageAllowance, now)
	usageToday, sumError := assistantConversationService.conversationRepository.SumUsageBetween(
		executionContext, allowance.StartOfDay(), allowance.ResetsAt())
	if sumError != nil {
		return AssistantAnswerStartedDto{}, sumError
	}
	if exhaustedError := allowance.CheckRemaining(usageToday); exhaustedError != nil {
		return AssistantAnswerStartedDto{}, exhaustedError
	}

	conversation, openError := assistantConversationService.ownedConversations.Open(
		executionContext, askDto.ViewerID, askDto.ConversationID)
	if openError != nil {
		return AssistantAnswerStartedDto{}, openError
	}

	exchange := NewAssistantExchangeDomain(
		ask.Question(),
		conversation.RecentMessages(assistantConversationService.recentMessageLimit),
		assistantConversationService.capabilities.declarations,
		assistantConversationService.queryLimit,
		assistantConversationService.answerLengthLimit,
	)

	conversationID, turnID, reserveError := assistantConversationService.ownedConversations.Reserve(
		executionContext, conversation, exchange.ToStartedTurn(now, assistantConversationService.replicaName))
	if reserveError != nil {
		return AssistantAnswerStartedDto{}, reserveError
	}

	go assistantAnswerWriter{
		conversationRepository: assistantConversationService.conversationRepository,
		assistantProxy:         assistantConversationService.assistantProxy,
		capabilities:           assistantConversationService.capabilities,
		origin: AssistantQueryOriginVo{
			ViewerID: askDto.ViewerID, ConversationID: conversationID, TurnID: turnID,
		},
		exchange: exchange,
	}.write()

	return AssistantAnswerStartedDto{
		ConversationID: conversationID,
		TurnID:         turnID,
		Status:         string(AssistantTurnRunning),
	}, nil
}

// ListConversations returns this person's conversations, most recently active first; ownership is filtered by the store.
func (assistantConversationService *AssistantConversationService) ListConversations(
	executionContext context.Context, viewerID uint,
) ([]ConversationSummaryDto, error) {
	conversations, findError := assistantConversationService.conversationRepository.FindAllOwnedBy(
		executionContext, viewerID)
	if findError != nil {
		return nil, findError
	}

	summaryDtos := make([]ConversationSummaryDto, 0, len(conversations))
	for _, conversation := range conversations {
		summaryDtos = append(summaryDtos, conversation.ToDomain().ToSummaryDto())
	}

	return summaryDtos, nil
}

// GetConversation returns one of this person's conversations with every message.
func (assistantConversationService *AssistantConversationService) GetConversation(
	executionContext context.Context, viewerID uint, id uint,
) (ConversationDto, error) {
	conversation, findError := assistantConversationService.ownedConversations.Get(executionContext, viewerID, id)
	if findError != nil {
		return ConversationDto{}, findError
	}

	return conversation.ToDto(), nil
}

// FailInterruptedWork marks answers left running by replicas no longer alive as failed and returns how many.
func (assistantConversationService *AssistantConversationService) FailInterruptedWork(
	executionContext context.Context, liveReplicaNames []string,
) (int, error) {
	return assistantConversationService.conversationRepository.FailRunningTurnsOutside(
		executionContext, liveReplicaNames, AssistantAnswerInterruptedByRestart())
}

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
