package assistant

import (
	"context"
	"time"
)

// AssistantConversationUseCase is the only way in to the assistant; reading conversations back never touches the assistant or the daily allowance.
type AssistantConversationUseCase struct {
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

func NewAssistantConversationUseCase(
	conversationRepository IConversationRepository,
	assistantProxy IAssistantProxy,
	assistantQueries []IAssistantQuery,
	now func() time.Time,
	recentMessageLimit int,
	queryLimit int,
	dailyUsageAllowance int,
	answerLengthLimit int,
	replicaName string,
) *AssistantConversationUseCase {
	return &AssistantConversationUseCase{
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
func (assistantConversationUseCase *AssistantConversationUseCase) Ask(
	executionContext context.Context, askDto AssistantAskDto,
) (AssistantAnswerStartedDto, error) {
	ask, askError := NewAssistantAskDomain(askDto.Question)
	if askError != nil {
		return AssistantAnswerStartedDto{}, askError
	}

	now := assistantConversationUseCase.now()
	allowance := NewDailyUsageAllowanceDomain(assistantConversationUseCase.dailyUsageAllowance, now)
	usageToday, sumError := assistantConversationUseCase.conversationRepository.SumUsageBetween(
		executionContext, allowance.StartOfDay(), allowance.ResetsAt())
	if sumError != nil {
		return AssistantAnswerStartedDto{}, sumError
	}
	if exhaustedError := allowance.CheckRemaining(usageToday); exhaustedError != nil {
		return AssistantAnswerStartedDto{}, exhaustedError
	}

	conversation, openError := assistantConversationUseCase.ownedConversations.Open(
		executionContext, askDto.ViewerID, askDto.ConversationID)
	if openError != nil {
		return AssistantAnswerStartedDto{}, openError
	}

	exchange := NewAssistantExchangeDomain(
		ask.Question(),
		conversation.RecentMessages(assistantConversationUseCase.recentMessageLimit),
		assistantConversationUseCase.capabilities.declarations,
		assistantConversationUseCase.queryLimit,
		assistantConversationUseCase.answerLengthLimit,
	)

	conversationID, turnID, reserveError := assistantConversationUseCase.ownedConversations.Reserve(
		executionContext, conversation, exchange.ToStartedTurn(now, assistantConversationUseCase.replicaName))
	if reserveError != nil {
		return AssistantAnswerStartedDto{}, reserveError
	}

	go assistantAnswerWriter{
		conversationRepository: assistantConversationUseCase.conversationRepository,
		assistantProxy:         assistantConversationUseCase.assistantProxy,
		capabilities:           assistantConversationUseCase.capabilities,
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
func (assistantConversationUseCase *AssistantConversationUseCase) ListConversations(
	executionContext context.Context, viewerID uint,
) ([]ConversationSummaryDto, error) {
	conversations, findError := assistantConversationUseCase.conversationRepository.FindAllOwnedBy(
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
func (assistantConversationUseCase *AssistantConversationUseCase) GetConversation(
	executionContext context.Context, viewerID uint, id uint,
) (ConversationDto, error) {
	conversation, findError := assistantConversationUseCase.ownedConversations.Get(executionContext, viewerID, id)
	if findError != nil {
		return ConversationDto{}, findError
	}

	return conversation.ToDto(), nil
}

// FailInterruptedWork marks answers left running by replicas no longer alive as failed and returns how many.
func (assistantConversationUseCase *AssistantConversationUseCase) FailInterruptedWork(
	executionContext context.Context, liveReplicaNames []string,
) (int, error) {
	return assistantConversationUseCase.conversationRepository.FailRunningTurnsOutside(
		executionContext, liveReplicaNames, AssistantAnswerInterruptedByRestart())
}
