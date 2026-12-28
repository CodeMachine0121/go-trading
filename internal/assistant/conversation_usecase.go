package assistant

import (
	"context"
	"time"
)

// AssistantConversationUseCase is the only way in to the assistant; reading conversations back never touches the
// assistant or the daily allowance.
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

// Ask validates the question, reserves the answer's place, and writes the answer in the background, returning where it
// will appear; checks run cheapest first and nothing is stored until all pass.
func (u *AssistantConversationUseCase) Ask(
	ctx context.Context, askDto AssistantAskDto,
) (AssistantAnswerStartedDto, error) {
	ask, err := NewAssistantAskDomain(askDto.Question)
	if err != nil {
		return AssistantAnswerStartedDto{}, err
	}

	now := u.now()
	allowance := NewDailyUsageAllowanceDomain(u.dailyUsageAllowance, now)
	usageToday, err := u.conversationRepository.SumUsageBetween(
		ctx, allowance.StartOfDay(), allowance.ResetsAt())
	if err != nil {
		return AssistantAnswerStartedDto{}, err
	}
	if exhaustedError := allowance.CheckRemaining(usageToday); exhaustedError != nil {
		return AssistantAnswerStartedDto{}, exhaustedError
	}

	conversation, err := u.ownedConversations.Open(
		ctx, askDto.ViewerID, askDto.ConversationID)
	if err != nil {
		return AssistantAnswerStartedDto{}, err
	}

	exchange := NewAssistantExchangeDomain(
		ask.Question(),
		conversation.RecentMessages(u.recentMessageLimit),
		u.capabilities.declarations,
		u.queryLimit,
		u.answerLengthLimit,
	)

	conversationID, turnID, err := u.ownedConversations.Reserve(
		ctx, conversation, exchange.ToStartedTurn(now, u.replicaName))
	if err != nil {
		return AssistantAnswerStartedDto{}, err
	}

	go assistantAnswerWriter{
		conversationRepository: u.conversationRepository,
		assistantProxy:         u.assistantProxy,
		capabilities:           u.capabilities,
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

// List returns this person's conversations, most recently active first; ownership is filtered by the store.
func (u *AssistantConversationUseCase) List(
	ctx context.Context, viewerID uint,
) ([]ConversationSummaryDto, error) {
	conversations, err := u.conversationRepository.ListByOwner(
		ctx, viewerID)
	if err != nil {
		return nil, err
	}

	summaryDtos := make([]ConversationSummaryDto, 0, len(conversations))
	for _, conversation := range conversations {
		summaryDtos = append(summaryDtos, conversation.ToDomain().ToSummaryDto())
	}

	return summaryDtos, nil
}

// Get returns one of this person's conversations with every message.
func (u *AssistantConversationUseCase) Get(
	ctx context.Context, viewerID uint, id uint,
) (ConversationDto, error) {
	conversation, err := u.ownedConversations.Get(ctx, viewerID, id)
	if err != nil {
		return ConversationDto{}, err
	}

	return conversation.ToDto(), nil
}

// FailInterruptedWork marks answers left running by replicas no longer alive as failed and returns how many.
func (u *AssistantConversationUseCase) FailInterruptedWork(
	ctx context.Context, liveReplicaNames []string,
) (int, error) {
	return u.conversationRepository.FailRunningTurnsOutside(
		ctx, liveReplicaNames, AssistantAnswerInterruptedByRestart())
}
