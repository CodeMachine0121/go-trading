package tradejournal

import "context"

// OwnedTradeTagUseCase finds the tags a person put on a trade; both journals share a person's tags.
type OwnedTradeTagUseCase struct {
	tradeTagRepository ITradeTagRepository
}

func NewOwnedTradeTagUseCase(tradeTagRepository ITradeTagRepository) *OwnedTradeTagUseCase {
	return &OwnedTradeTagUseCase{tradeTagRepository: tradeTagRepository}
}

// ListByIDs answers not found for any tag that is missing or somebody else's.
func (ownedTradeTagUseCase *OwnedTradeTagUseCase) ListByIDs(
	executionContext context.Context, viewerID uint, tagIDs []uint,
) ([]TradeTag, error) {
	foundTags, findError := ownedTradeTagUseCase.tradeTagRepository.FindByIDs(executionContext, tagIDs)
	if findError != nil {
		return nil, findError
	}

	return NewTradeTagSelectionDomain(foundTags, viewerID).Select(tagIDs)
}
