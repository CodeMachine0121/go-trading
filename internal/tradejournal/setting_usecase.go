package tradejournal

import (
	"context"
	"fmt"
	"time"
)

// TradeJournalSettingUseCase owns a person's fee rates and trade tags.
type TradeJournalSettingUseCase struct {
	tradeJournalSettingRepository ITradeJournalSettingRepository
	tradeTagRepository            ITradeTagRepository
	contractTradeRecordRepository IContractTradeRecordRepository
	spotTradeRecordRepository     ISpotTradeRecordRepository
	now                           func() time.Time
}

func NewTradeJournalSettingUseCase(
	tradeJournalSettingRepository ITradeJournalSettingRepository,
	tradeTagRepository ITradeTagRepository,
	contractTradeRecordRepository IContractTradeRecordRepository,
	spotTradeRecordRepository ISpotTradeRecordRepository,
	now func() time.Time,
) *TradeJournalSettingUseCase {
	return &TradeJournalSettingUseCase{
		tradeJournalSettingRepository: tradeJournalSettingRepository,
		tradeTagRepository:            tradeTagRepository,
		contractTradeRecordRepository: contractTradeRecordRepository,
		spotTradeRecordRepository:     spotTradeRecordRepository,
		now:                           now,
	}
}

// GetSetting answers null rates for a person who never set any, which is their ordinary state.
func (tradeJournalSettingUseCase *TradeJournalSettingUseCase) GetSetting(
	executionContext context.Context, userID uint,
) (TradeJournalSettingDto, error) {
	setting, _, findError := tradeJournalSettingUseCase.tradeJournalSettingRepository.FindOneByUser(
		executionContext, userID)
	if findError != nil {
		return TradeJournalSettingDto{}, findError
	}

	return setting.ToDto(), nil
}

func (tradeJournalSettingUseCase *TradeJournalSettingUseCase) SaveFeeRates(
	executionContext context.Context, userID uint, writeDto TradeJournalSettingWriteDto,
) (TradeJournalSettingDto, error) {
	setting, _, findError := tradeJournalSettingUseCase.tradeJournalSettingRepository.FindOneByUser(
		executionContext, userID)
	if findError != nil {
		return TradeJournalSettingDto{}, findError
	}

	updatedSetting, validationError := setting.ToDomain().WithFeeRates(writeDto)
	if validationError != nil {
		return TradeJournalSettingDto{}, validationError
	}

	savedSetting, saveError := tradeJournalSettingUseCase.tradeJournalSettingRepository.SaveFeeRates(
		executionContext, updatedSetting.ToEntity(userID))
	if saveError != nil {
		return TradeJournalSettingDto{}, saveError
	}

	return savedSetting.ToDto(), nil
}

// ListTags hands out the default mistake tags the first time only, so tags the person deleted stay deleted.
func (tradeJournalSettingUseCase *TradeJournalSettingUseCase) ListTags(
	executionContext context.Context, ownerID uint,
) ([]TradeTagDto, error) {
	setting, _, findError := tradeJournalSettingUseCase.tradeJournalSettingRepository.FindOneByUser(
		executionContext, ownerID)
	if findError != nil {
		return nil, findError
	}

	if setting.ToDomain().NeedsDefaultMistakeTags() {
		if seedError := tradeJournalSettingUseCase.tradeTagRepository.CreateIfAbsent(
			executionContext, setting.ToDomain().DefaultMistakeTags(ownerID)); seedError != nil {
			return nil, seedError
		}

		if markError := tradeJournalSettingUseCase.tradeJournalSettingRepository.MarkDefaultMistakeTagsSeeded(
			executionContext, ownerID, tradeJournalSettingUseCase.now()); markError != nil {
			return nil, markError
		}
	}

	tags, listError := tradeJournalSettingUseCase.tradeTagRepository.FindAllByOwner(executionContext, ownerID)
	if listError != nil {
		return nil, listError
	}

	tagDtos := make([]TradeTagDto, 0, len(tags))
	for _, tag := range tags {
		tagDtos = append(tagDtos, tag.ToDto())
	}

	return tagDtos, nil
}

func (tradeJournalSettingUseCase *TradeJournalSettingUseCase) CreateTag(
	executionContext context.Context, ownerID uint, writeDto TradeTagWriteDto,
) (TradeTagDto, error) {
	tagDomain, validationError := NewTradeTagDomain(writeDto)
	if validationError != nil {
		return TradeTagDto{}, validationError
	}

	createdTag, createError := tradeJournalSettingUseCase.tradeTagRepository.Create(
		executionContext, tagDomain.ToEntity(ownerID))
	if createError != nil {
		return TradeTagDto{}, createError
	}

	return createdTag.ToDto(), nil
}

// RenameTag keeps the tag's kind; the trades carrying it follow the new name because they point at the tag.
func (tradeJournalSettingUseCase *TradeJournalSettingUseCase) RenameTag(
	executionContext context.Context, ownerID uint, id uint, name string,
) (TradeTagDto, error) {
	tag, findError := tradeJournalSettingUseCase.findOwnedTag(executionContext, ownerID, id)
	if findError != nil {
		return TradeTagDto{}, findError
	}

	tagDomain, validationError := NewTradeTagDomain(TradeTagWriteDto{Kind: tag.Kind, Name: name})
	if validationError != nil {
		return TradeTagDto{}, validationError
	}

	renamedTag, renameError := tradeJournalSettingUseCase.tradeTagRepository.Rename(
		executionContext, id, tagDomain.Name())
	if renameError != nil {
		return TradeTagDto{}, renameError
	}

	return renamedTag.ToDto(), nil
}

func (tradeJournalSettingUseCase *TradeJournalSettingUseCase) DeleteTag(
	executionContext context.Context, ownerID uint, id uint,
) error {
	if _, findError := tradeJournalSettingUseCase.findOwnedTag(executionContext, ownerID, id); findError != nil {
		return findError
	}

	contractCarryingCount, contractCountError := tradeJournalSettingUseCase.contractTradeRecordRepository.CountByTag(
		executionContext, id)
	if contractCountError != nil {
		return contractCountError
	}
	spotCarryingCount, spotCountError := tradeJournalSettingUseCase.spotTradeRecordRepository.CountByTag(
		executionContext, id)
	if spotCountError != nil {
		return spotCountError
	}

	// Tags are shared by both journals, so a tag still on any trade of either stays.
	carryingCount := contractCarryingCount + spotCarryingCount
	if carryingCount > 0 {
		return fmt.Errorf("%w: 還有 %d 筆交易貼著它，請先從交易上移除或改名",
			ErrTradeTagInUse, carryingCount)
	}

	return tradeJournalSettingUseCase.tradeTagRepository.Delete(executionContext, id)
}

func (tradeJournalSettingUseCase *TradeJournalSettingUseCase) findOwnedTag(
	executionContext context.Context, ownerID uint, id uint,
) (TradeTag, error) {
	tag, findError := tradeJournalSettingUseCase.tradeTagRepository.FindOne(executionContext, id)
	if findError != nil {
		return TradeTag{}, findError
	}
	if tag.OwnerID != ownerID {
		return TradeTag{}, TradeTagNotFound(id)
	}

	return tag, nil
}
