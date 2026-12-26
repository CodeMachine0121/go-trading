package assistant

import (
	"context"
	"time"
)

// AssistantConversationService is the application layer's only entry point to the assistant; reading conversations back never touches the assistant or the daily allowance.
type AssistantConversationService struct {
	conversationRepository IConversationRepository
	assistantProxy         IAssistantProxy
	assistantQueries       []IAssistantQuery
	now                    func() time.Time
	// declarations are computed once so the declared and reachable capability lists are the same.
	declarations        []AssistantQueryDeclarationVo
	recentMessageLimit  int
	queryLimit          int
	dailyUsageAllowance int
	answerLengthLimit   int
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
	declarations := make([]AssistantQueryDeclarationVo, 0, len(assistantQueries))
	for _, assistantQuery := range assistantQueries {
		declarations = append(declarations, AssistantQueryDeclarationVo{
			Name:           assistantQuery.Name(),
			Description:    assistantQuery.Description(),
			ArgumentSchema: assistantQuery.ArgumentSchema(),
		})
	}

	return &AssistantConversationService{
		conversationRepository: conversationRepository,
		assistantProxy:         assistantProxy,
		assistantQueries:       assistantQueries,
		now:                    now,
		replicaName:            replicaName,
		declarations:           declarations,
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
	allowance := NewDailyUsageAllowanceDomain(
		assistantConversationService.dailyUsageAllowance, now)

	usageToday, sumError := assistantConversationService.conversationRepository.SumUsageBetween(
		executionContext, allowance.StartOfDay(), allowance.ResetsAt())
	if sumError != nil {
		return AssistantAnswerStartedDto{}, sumError
	}

	if allowance.Exhausted(usageToday) {
		return AssistantAnswerStartedDto{}, DailyUsageAllowanceExhausted(
			allowance.Allowance(), allowance.ResetsAt())
	}

	recentMessages, recentMessagesError := assistantConversationService.recentMessagesOf(
		executionContext, askDto.ViewerID, askDto.ConversationID)
	if recentMessagesError != nil {
		return AssistantAnswerStartedDto{}, recentMessagesError
	}

	exchange := NewAssistantExchangeDomain(
		ask.Question(),
		recentMessages,
		assistantConversationService.declarations,
		assistantConversationService.queryLimit,
		assistantConversationService.answerLengthLimit,
	)

	conversationID, turnID, startError := assistantConversationService.start(
		executionContext, askDto.ViewerID, askDto.ConversationID, exchange.ToStartedTurn(now, assistantConversationService.replicaName))
	if startError != nil {
		return AssistantAnswerStartedDto{}, startError
	}

	go assistantAnswerWriter{
		assistantConversationService: assistantConversationService,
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
		summaryDtos = append(summaryDtos, NewConversationDomain(conversation).ToSummaryDto())
	}

	return summaryDtos, nil
}

// GetConversation returns one of this person's conversations with every message; someone else's reads as not found because transcripts can contain their algorithms.
func (assistantConversationService *AssistantConversationService) GetConversation(
	executionContext context.Context, viewerID uint, id uint,
) (ConversationDto, error) {
	conversation, findError := assistantConversationService.conversationRepository.FindOne(executionContext, id)
	if findError != nil {
		return ConversationDto{}, findError
	}

	conversationDomain := NewConversationDomain(conversation)
	if ownershipError := conversationDomain.RequireOwnership(viewerID); ownershipError != nil {
		return ConversationDto{}, ownershipError
	}

	return conversationDomain.ToDto(), nil
}

// recentMessagesOf returns what the assistant may remember of the question's conversation, and is the single place that rejects someone else's conversation or one with an answer still in flight.
func (assistantConversationService *AssistantConversationService) recentMessagesOf(
	executionContext context.Context, viewerID uint, conversationId uint,
) ([]AssistantMessageVo, error) {
	if conversationId == 0 {
		return make([]AssistantMessageVo, 0), nil
	}

	conversation, findError := assistantConversationService.conversationRepository.FindOne(
		executionContext, conversationId)
	if findError != nil {
		return nil, findError
	}

	conversationDomain := NewConversationDomain(conversation)
	if ownershipError := conversationDomain.RequireOwnership(viewerID); ownershipError != nil {
		return nil, ownershipError
	}

	// Checked after ownership so probing a stranger's conversation reads as not found rather than busy.
	if conversationDomain.HasAnswerInFlight() {
		return nil, AssistantAnswerInProgress()
	}

	return conversationDomain.RecentMessages(
		assistantConversationService.recentMessageLimit), nil
}

// writeAnswer loops round trips until an answer; lookups are checked before text because the assistant often narrates alongside a lookup, and an empty reply after the query limit counts as no answer.
func (assistantConversationService *AssistantConversationService) writeAnswer(
	executionContext context.Context, origin AssistantQueryOriginVo, exchange AssistantExchangeDomain,
) (AssistantExchangeDomain, string, error) {
	for {
		reply, replyError := assistantConversationService.assistantProxy.Reply(
			executionContext, exchange.Request())
		if replyError != nil {
			return exchange, "", AssistantUnavailable(replyError)
		}

		exchange = exchange.RecordUsage(reply.Usage)

		// 先檢查查詢請求再看回答，否則「我先看一下…」會被當成答案而提前結束。
		allowedCalls := exchange.AllowedCalls(reply.QueryCalls)
		if len(allowedCalls) > 0 {
			exchange = exchange.RecordRound(
				reply.Answer,
				assistantConversationService.runAssistantQueries(executionContext, origin, allowedCalls))

			continue
		}

		if reply.Answer != "" {
			return exchange, reply.Answer, nil
		}

		return exchange, "", AssistantAnsweredNothing()
	}
}

// runAssistantQueries runs lookups in the order asked; every request gets a result, refusals included, as the assistant's interface requires.
func (assistantConversationService *AssistantConversationService) runAssistantQueries(
	executionContext context.Context, origin AssistantQueryOriginVo, calls []AssistantQueryCallVo,
) []AssistantQueryExchangeVo {
	exchanges := make([]AssistantQueryExchangeVo, 0, len(calls))
	for _, call := range calls {
		outcome, rejected := assistantConversationService.runAssistantQuery(executionContext, origin, call)
		exchanges = append(exchanges, AssistantQueryExchangeVo{
			Call:     call,
			Outcome:  outcome,
			Rejected: rejected,
		})
	}

	return exchanges
}

// runAssistantQuery turns refusals into data for the assistant rather than failures, so one bad lookup does not discard the ones that succeeded.
func (assistantConversationService *AssistantConversationService) runAssistantQuery(
	executionContext context.Context, origin AssistantQueryOriginVo, call AssistantQueryCallVo,
) (string, bool) {
	for _, assistantQuery := range assistantConversationService.assistantQueries {
		if assistantQuery.Name() != call.Name {
			continue
		}

		outcome, runError := assistantQuery.Run(executionContext, origin, call.Arguments)
		if runError != nil {
			return AssistantReadableReason(runError), true
		}

		return outcome, false
	}

	return "系統沒有「" + call.Name + "」這個能力。請改用已提供的能力，或告知使用者這件事辦不到。", true
}

// start reserves the answer's place in a single statement (new conversation or appended exchange) and uses the store-assigned exchange ID, avoiding races; it runs on the asker's context.
func (assistantConversationService *AssistantConversationService) start(
	executionContext context.Context, viewerID uint, conversationId uint, turn AssistantTurn,
) (uint, uint, error) {
	if conversationId != 0 {
		appendedTurn, appendError := assistantConversationService.conversationRepository.AppendTurn(
			executionContext, conversationId, turn)
		if appendError != nil {
			return 0, 0, appendError
		}

		return conversationId, appendedTurn.ID, nil
	}

	startedConversation, saveError := assistantConversationService.conversationRepository.Save(
		executionContext,
		Conversation{
			OwnerID:      viewerID,
			LastActiveAt: turn.CreatedAt,
			Turns:        []AssistantTurn{turn},
		})
	if saveError != nil {
		return 0, 0, saveError
	}

	return startedConversation.ID, startedConversation.Turns[0].ID, nil
}

// FailInterruptedAnswers marks answers left running by replicas no longer alive as failed and returns how many.
func (assistantConversationService *AssistantConversationService) FailInterruptedAnswers(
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
