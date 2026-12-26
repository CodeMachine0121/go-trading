package tradejournal

// TradeTagSelectionDomain picks the tags a person asked for out of what storage found, answering not found for any that is missing or somebody else's.
type TradeTagSelectionDomain struct {
	tagsByID map[uint]TradeTag
}

func NewTradeTagSelectionDomain(foundTags []TradeTag, ownerID uint) TradeTagSelectionDomain {
	tagsByID := map[uint]TradeTag{}
	for _, tag := range foundTags {
		if tag.OwnerID == ownerID {
			tagsByID[tag.ID] = tag
		}
	}

	return TradeTagSelectionDomain{tagsByID: tagsByID}
}

// Select keeps the order asked for, so the tags read back the way the person listed them.
func (selectionDomain TradeTagSelectionDomain) Select(tagIDs []uint) ([]TradeTag, error) {
	selectedTags := make([]TradeTag, 0, len(tagIDs))
	for _, tagID := range tagIDs {
		tag, isOwned := selectionDomain.tagsByID[tagID]
		if !isOwned {
			return nil, TradeTagNotFound(tagID)
		}
		selectedTags = append(selectedTags, tag)
	}

	return selectedTags, nil
}
