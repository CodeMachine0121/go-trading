package tradejournal

import (
	"context"
	"fmt"
	"time"
)

// TradeJournalSettingService owns a person's fee rates and trade tags.
type TradeJournalSettingService struct {
	tradeJournalSettingRepository ITradeJournalSettingRepository
	tradeTagRepository            ITradeTagRepository
	contractTradeRecordRepository IContractTradeRecordRepository
	spotTradeRecordRepository     ISpotTradeRecordRepository
	now                           func() time.Time
}

func NewTradeJournalSettingService(
	tradeJournalSettingRepository ITradeJournalSettingRepository,
	tradeTagRepository ITradeTagRepository,
	contractTradeRecordRepository IContractTradeRecordRepository,
	spotTradeRecordRepository ISpotTradeRecordRepository,
	now func() time.Time,
) *TradeJournalSettingService {
	return &TradeJournalSettingService{
		tradeJournalSettingRepository: tradeJournalSettingRepository,
		tradeTagRepository:            tradeTagRepository,
		contractTradeRecordRepository: contractTradeRecordRepository,
		spotTradeRecordRepository:     spotTradeRecordRepository,
		now:                           now,
	}
}

// GetSetting answers null rates for a person who never set any, which is their ordinary state.
func (tradeJournalSettingService *TradeJournalSettingService) GetSetting(
	executionContext context.Context, userID uint,
) (TradeJournalSettingDto, error) {
	setting, _, findError := tradeJournalSettingService.tradeJournalSettingRepository.FindOneByUser(
		executionContext, userID)
	if findError != nil {
		return TradeJournalSettingDto{}, findError
	}

	return setting.ToDto(), nil
}

func (tradeJournalSettingService *TradeJournalSettingService) SaveFeeRates(
	executionContext context.Context, userID uint, writeDto TradeJournalSettingWriteDto,
) (TradeJournalSettingDto, error) {
	setting, _, findError := tradeJournalSettingService.tradeJournalSettingRepository.FindOneByUser(
		executionContext, userID)
	if findError != nil {
		return TradeJournalSettingDto{}, findError
	}

	updatedSetting, validationError := NewTradeJournalSettingDomain(setting).WithFeeRates(writeDto)
	if validationError != nil {
		return TradeJournalSettingDto{}, validationError
	}

	savedSetting, saveError := tradeJournalSettingService.tradeJournalSettingRepository.SaveFeeRates(
		executionContext, updatedSetting.ToEntity(userID))
	if saveError != nil {
		return TradeJournalSettingDto{}, saveError
	}

	return savedSetting.ToDto(), nil
}

// ListTags hands out the default mistake tags the first time only, so tags the person deleted stay deleted.
func (tradeJournalSettingService *TradeJournalSettingService) ListTags(
	executionContext context.Context, ownerID uint,
) ([]TradeTagDto, error) {
	setting, _, findError := tradeJournalSettingService.tradeJournalSettingRepository.FindOneByUser(
		executionContext, ownerID)
	if findError != nil {
		return nil, findError
	}

	if NewTradeJournalSettingDomain(setting).NeedsDefaultMistakeTags() {
		defaultTags := make([]TradeTag, 0, len(DefaultMistakeTagNames))
		for _, name := range DefaultMistakeTagNames {
			defaultTags = append(defaultTags, TradeTag{
				OwnerID: ownerID, Kind: string(TradeTagKindMistake), Name: name,
			})
		}

		if seedError := tradeJournalSettingService.tradeTagRepository.CreateIfAbsent(
			executionContext, defaultTags); seedError != nil {
			return nil, seedError
		}

		if markError := tradeJournalSettingService.tradeJournalSettingRepository.MarkDefaultMistakeTagsSeeded(
			executionContext, ownerID, tradeJournalSettingService.now()); markError != nil {
			return nil, markError
		}
	}

	tags, listError := tradeJournalSettingService.tradeTagRepository.FindAllByOwner(executionContext, ownerID)
	if listError != nil {
		return nil, listError
	}

	tagDtos := make([]TradeTagDto, 0, len(tags))
	for _, tag := range tags {
		tagDtos = append(tagDtos, tag.ToDto())
	}

	return tagDtos, nil
}

func (tradeJournalSettingService *TradeJournalSettingService) CreateTag(
	executionContext context.Context, ownerID uint, writeDto TradeTagWriteDto,
) (TradeTagDto, error) {
	tagDomain, validationError := NewTradeTagDomain(writeDto)
	if validationError != nil {
		return TradeTagDto{}, validationError
	}

	createdTag, createError := tradeJournalSettingService.tradeTagRepository.Create(
		executionContext, tagDomain.ToEntity(ownerID))
	if createError != nil {
		return TradeTagDto{}, createError
	}

	return createdTag.ToDto(), nil
}

// RenameTag keeps the tag's kind; the trades carrying it follow the new name because they point at the tag.
func (tradeJournalSettingService *TradeJournalSettingService) RenameTag(
	executionContext context.Context, ownerID uint, id uint, name string,
) (TradeTagDto, error) {
	tag, findError := tradeJournalSettingService.findOwnedTag(executionContext, ownerID, id)
	if findError != nil {
		return TradeTagDto{}, findError
	}

	tagDomain, validationError := NewTradeTagDomain(TradeTagWriteDto{Kind: tag.Kind, Name: name})
	if validationError != nil {
		return TradeTagDto{}, validationError
	}

	renamedTag, renameError := tradeJournalSettingService.tradeTagRepository.Rename(
		executionContext, id, tagDomain.Name())
	if renameError != nil {
		return TradeTagDto{}, renameError
	}

	return renamedTag.ToDto(), nil
}

func (tradeJournalSettingService *TradeJournalSettingService) DeleteTag(
	executionContext context.Context, ownerID uint, id uint,
) error {
	if _, findError := tradeJournalSettingService.findOwnedTag(executionContext, ownerID, id); findError != nil {
		return findError
	}

	contractCarryingCount, contractCountError := tradeJournalSettingService.contractTradeRecordRepository.CountByTag(
		executionContext, id)
	if contractCountError != nil {
		return contractCountError
	}
	spotCarryingCount, spotCountError := tradeJournalSettingService.spotTradeRecordRepository.CountByTag(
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

	return tradeJournalSettingService.tradeTagRepository.Delete(executionContext, id)
}

func (tradeJournalSettingService *TradeJournalSettingService) findOwnedTag(
	executionContext context.Context, ownerID uint, id uint,
) (TradeTag, error) {
	tag, findError := tradeJournalSettingService.tradeTagRepository.FindOne(executionContext, id)
	if findError != nil {
		return TradeTag{}, findError
	}
	if tag.OwnerID != ownerID {
		return TradeTag{}, TradeTagNotFound(id)
	}

	return tag, nil
}

type TradeJournalSettingApplication struct {
	tradeJournalSettingService *TradeJournalSettingService
}

func NewTradeJournalSettingApplication(
	tradeJournalSettingService *TradeJournalSettingService,
) *TradeJournalSettingApplication {
	return &TradeJournalSettingApplication{tradeJournalSettingService: tradeJournalSettingService}
}

func (tradeJournalSettingApplication *TradeJournalSettingApplication) GetSetting(
	executionContext context.Context, userID uint,
) (TradeJournalSettingDto, error) {
	return tradeJournalSettingApplication.tradeJournalSettingService.GetSetting(executionContext, userID)
}

func (tradeJournalSettingApplication *TradeJournalSettingApplication) SaveFeeRates(
	executionContext context.Context, userID uint, writeDto TradeJournalSettingWriteDto,
) (TradeJournalSettingDto, error) {
	return tradeJournalSettingApplication.tradeJournalSettingService.SaveFeeRates(executionContext, userID, writeDto)
}

func (tradeJournalSettingApplication *TradeJournalSettingApplication) ListTags(
	executionContext context.Context, ownerID uint,
) ([]TradeTagDto, error) {
	return tradeJournalSettingApplication.tradeJournalSettingService.ListTags(executionContext, ownerID)
}

func (tradeJournalSettingApplication *TradeJournalSettingApplication) CreateTag(
	executionContext context.Context, ownerID uint, writeDto TradeTagWriteDto,
) (TradeTagDto, error) {
	return tradeJournalSettingApplication.tradeJournalSettingService.CreateTag(executionContext, ownerID, writeDto)
}

func (tradeJournalSettingApplication *TradeJournalSettingApplication) RenameTag(
	executionContext context.Context, ownerID uint, id uint, name string,
) (TradeTagDto, error) {
	return tradeJournalSettingApplication.tradeJournalSettingService.RenameTag(executionContext, ownerID, id, name)
}

func (tradeJournalSettingApplication *TradeJournalSettingApplication) DeleteTag(
	executionContext context.Context, ownerID uint, id uint,
) error {
	return tradeJournalSettingApplication.tradeJournalSettingService.DeleteTag(executionContext, ownerID, id)
}
