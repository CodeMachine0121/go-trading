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

func (u *OwnedConversationUseCase) Get(
	ctx context.Context, viewerID uint, id uint,
) (ConversationDomain, error) {
	conversation, err := u.conversationRepository.FindByID(ctx, id)
	if err != nil {
		return ConversationDomain{}, err
	}

	conversationDomain := conversation.ToDomain()

	return conversationDomain, conversationDomain.RequireOwnership(viewerID)
}

// Open returns the conversation a question goes into, a new one when none is named. One with an answer still being
// written is refused after ownership, so probing a stranger's reads as not found rather than busy.
func (u *OwnedConversationUseCase) Open(
	ctx context.Context, viewerID uint, id uint,
) (ConversationDomain, error) {
	if id == 0 {
		return NewConversationDomain(viewerID), nil
	}

	conversationDomain, err := u.Get(ctx, viewerID, id)
	if err != nil {
		return ConversationDomain{}, err
	}
	if conversationDomain.HasAnswerInFlight() {
		return ConversationDomain{}, AssistantAnswerInProgress()
	}

	return conversationDomain, nil
}

// Reserve stores the exchange in a single statement, as a new conversation or appended to its own, and returns the
// identifiers of both. Taking the exchange's from the store keeps questions asked at once apart.
func (u *OwnedConversationUseCase) Reserve(
	ctx context.Context, conversationDomain ConversationDomain, turn AssistantTurn,
) (conversationID uint, turnID uint, err error) {
	if conversationDomain.ID() != 0 {
		appendedTurn, appendError := u.conversationRepository.AppendTurn(
			ctx, conversationDomain.ID(), turn)

		return conversationDomain.ID(), appendedTurn.ID, appendError
	}

	startedConversation, err := u.conversationRepository.Save(
		ctx, conversationDomain.StartedWith(turn))
	if err != nil {
		return 0, 0, err
	}

	return startedConversation.ID, startedConversation.Turns[0].ID, nil
}
