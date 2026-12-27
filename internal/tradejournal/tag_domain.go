package tradejournal

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

const tradeTagNameMaximumLength = 64

type TradeTagDomain struct {
	kind TradeTagKindVo
	name string
}

func NewTradeTagDomain(writeDto TradeTagWriteDto) (TradeTagDomain, error) {
	kind := TradeTagKindVo(strings.TrimSpace(writeDto.Kind))
	if kind != TradeTagKindMistake && kind != TradeTagKindSetup {
		return TradeTagDomain{}, fmt.Errorf(
			"%w: 標籤種類只有失誤（mistake）與型態（setup）", ErrTradeTagValidation)
	}

	name := strings.TrimSpace(writeDto.Name)
	if name == "" {
		return TradeTagDomain{}, fmt.Errorf("%w: 標籤名稱不得為空白", ErrTradeTagValidation)
	}
	if utf8.RuneCountInString(name) > tradeTagNameMaximumLength {
		return TradeTagDomain{}, fmt.Errorf(
			"%w: 標籤名稱不得超過 %d 個字", ErrTradeTagValidation, tradeTagNameMaximumLength)
	}

	return TradeTagDomain{kind: kind, name: name}, nil
}

func (tradeTagDomain TradeTagDomain) Name() string {
	return tradeTagDomain.name
}

func (tradeTagDomain TradeTagDomain) ToEntity(ownerID uint) TradeTag {
	return TradeTag{OwnerID: ownerID, Kind: string(tradeTagDomain.kind), Name: tradeTagDomain.name}
}

var ErrTradeTagValidation = errors.New("trade tag validation failed")

// ErrTradeTagNotFound also covers tags owned by someone else.
var ErrTradeTagNotFound = errors.New("trade tag not found")

func TradeTagNotFound(id uint) error {
	return fmt.Errorf("%w: 找不到識別碼為 %d 的標籤", ErrTradeTagNotFound, id)
}

// ErrTradeTagNameConflict is scoped to one owner and one kind of tag.
var ErrTradeTagNameConflict = errors.New("trade tag name already in use")

// ErrTradeTagInUse keeps a tag that statistics still count from disappearing under them.
var ErrTradeTagInUse = errors.New("trade tag in use")

var ErrTradeJournalSettingValidation = errors.New("trade journal setting validation failed")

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

// TradeTagsDomain is the tags on one trade of either journal.
type TradeTagsDomain struct {
	tags []TradeTag
}

func NewTradeTagsDomain(tags []TradeTag) TradeTagsDomain {
	return TradeTagsDomain{tags: tags}
}

// WithKind replaces the tags of one kind and leaves the other alone, since setup tags and mistake tags are written at
// different moments.
func (tagsDomain TradeTagsDomain) WithKind(
	kind TradeTagKindVo, tags []TradeTag, validationError error,
) ([]TradeTag, error) {
	for _, tag := range tags {
		if tag.Kind != string(kind) {
			return nil, fmt.Errorf("%w: 標籤「%s」不能用在這裡", validationError, tag.Name)
		}
	}

	keptTags := slices.DeleteFunc(slices.Clone(tagsDomain.tags), func(tag TradeTag) bool {
		return tag.Kind == string(kind)
	})

	return slices.Concat(keptTags, tags), nil
}

// ToDtos tells the setup tags from the mistake tags; a tag of any other kind reads as a setup tag.
func (tagsDomain TradeTagsDomain) ToDtos() (setupTagDtos []TradeTagDto, mistakeTagDtos []TradeTagDto) {
	setupTagDtos, mistakeTagDtos = []TradeTagDto{}, []TradeTagDto{}
	for _, tag := range tagsDomain.tags {
		if tag.Kind == string(TradeTagKindMistake) {
			mistakeTagDtos = append(mistakeTagDtos, tag.ToDto())

			continue
		}
		setupTagDtos = append(setupTagDtos, tag.ToDto())
	}

	return setupTagDtos, mistakeTagDtos
}
