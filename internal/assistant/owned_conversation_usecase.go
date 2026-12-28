package assistant

import "context"

// OwnedConversationUseCase opens and continues conversations as their owner; someone else's reads as not found, because a
// transcript can contain their algorithms.
type OwnedConversationUseCase struct {
	conversationRepository IConversationRepository
}

func NewOwnedConversationUseCase(conversationRepository IConversationRepository) *OwnedConversationUseCase {
	return &OwnedConversationUseCase{conversationRepository: conversationRepository}
}

func (ownedConversationUseCase *OwnedConversationUseCase) Get(
	executionContext context.Context, viewerID uint, id uint,
) (ConversationDomain, error) {
	conversation, findError := ownedConversationUseCase.conversationRepository.FindByID(executionContext, id)
	if findError != nil {
		return ConversationDomain{}, findError
	}

	conversationDomain := conversation.ToDomain()

	return conversationDomain, conversationDomain.RequireOwnership(viewerID)
}

// Open returns the conversation a question goes into, a new one when none is named. One with an answer still being
// written is refused after ownership, so probing a stranger's reads as not found rather than busy.
func (ownedConversationUseCase *OwnedConversationUseCase) Open(
	executionContext context.Context, viewerID uint, id uint,
) (ConversationDomain, error) {
	if id == 0 {
		return NewConversationDomain(viewerID), nil
	}

	conversationDomain, findError := ownedConversationUseCase.Get(executionContext, viewerID, id)
	if findError != nil {
		return ConversationDomain{}, findError
	}
	if conversationDomain.HasAnswerInFlight() {
		return ConversationDomain{}, AssistantAnswerInProgress()
	}

	return conversationDomain, nil
}

// Reserve stores the exchange in a single statement, as a new conversation or appended to its own, and returns the
// identifiers of both. Taking the exchange's from the store keeps questions asked at once apart.
func (ownedConversationUseCase *OwnedConversationUseCase) Reserve(
	executionContext context.Context, conversationDomain ConversationDomain, turn AssistantTurn,
) (conversationID uint, turnID uint, err error) {
	if conversationDomain.ID() != 0 {
		appendedTurn, appendError := ownedConversationUseCase.conversationRepository.AppendTurn(
			executionContext, conversationDomain.ID(), turn)

		return conversationDomain.ID(), appendedTurn.ID, appendError
	}

	startedConversation, saveError := ownedConversationUseCase.conversationRepository.Save(
		executionContext, conversationDomain.StartedWith(turn))
	if saveError != nil {
		return 0, 0, saveError
	}

	return startedConversation.ID, startedConversation.Turns[0].ID, nil
}
