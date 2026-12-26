package service

import (
	"context"
	"fmt"
	"time"

	domaininterface "github.com/CodeMachine0121/go-trading/internal/domain/interface"
	"github.com/CodeMachine0121/go-trading/internal/tradejournal"
)

// TradeJournalSettingService owns a person's fee rates and trade tags.
type TradeJournalSettingService struct {
	tradeJournalSettingRepository domaininterface.ITradeJournalSettingRepository
	tradeTagRepository            domaininterface.ITradeTagRepository
	contractTradeRecordRepository domaininterface.IContractTradeRecordRepository
	spotTradeRecordRepository     domaininterface.ISpotTradeRecordRepository
	now                           func() time.Time
}

func NewTradeJournalSettingService(
	tradeJournalSettingRepository domaininterface.ITradeJournalSettingRepository,
	tradeTagRepository domaininterface.ITradeTagRepository,
	contractTradeRecordRepository domaininterface.IContractTradeRecordRepository,
	spotTradeRecordRepository domaininterface.ISpotTradeRecordRepository,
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
) (tradejournal.TradeJournalSettingDto, error) {
	setting, _, findError := tradeJournalSettingService.tradeJournalSettingRepository.FindOneByUser(
		executionContext, userID)
	if findError != nil {
		return tradejournal.TradeJournalSettingDto{}, findError
	}

	return setting.ToDto(), nil
}

func (tradeJournalSettingService *TradeJournalSettingService) SaveFeeRates(
	executionContext context.Context, userID uint, writeDto tradejournal.TradeJournalSettingWriteDto,
) (tradejournal.TradeJournalSettingDto, error) {
	setting, _, findError := tradeJournalSettingService.tradeJournalSettingRepository.FindOneByUser(
		executionContext, userID)
	if findError != nil {
		return tradejournal.TradeJournalSettingDto{}, findError
	}

	updatedSetting, validationError := tradejournal.NewTradeJournalSettingDomain(setting).WithFeeRates(writeDto)
	if validationError != nil {
		return tradejournal.TradeJournalSettingDto{}, validationError
	}

	savedSetting, saveError := tradeJournalSettingService.tradeJournalSettingRepository.SaveFeeRates(
		executionContext, updatedSetting.ToEntity(userID))
	if saveError != nil {
		return tradejournal.TradeJournalSettingDto{}, saveError
	}

	return savedSetting.ToDto(), nil
}

// ListTags hands out the default mistake tags the first time only, so tags the person deleted stay deleted.
func (tradeJournalSettingService *TradeJournalSettingService) ListTags(
	executionContext context.Context, ownerID uint,
) ([]tradejournal.TradeTagDto, error) {
	setting, _, findError := tradeJournalSettingService.tradeJournalSettingRepository.FindOneByUser(
		executionContext, ownerID)
	if findError != nil {
		return nil, findError
	}

	if tradejournal.NewTradeJournalSettingDomain(setting).NeedsDefaultMistakeTags() {
		defaultTags := make([]tradejournal.TradeTag, 0, len(tradejournal.DefaultMistakeTagNames))
		for _, name := range tradejournal.DefaultMistakeTagNames {
			defaultTags = append(defaultTags, tradejournal.TradeTag{
				OwnerID: ownerID, Kind: string(tradejournal.TradeTagKindMistake), Name: name,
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

	tagDtos := make([]tradejournal.TradeTagDto, 0, len(tags))
	for _, tag := range tags {
		tagDtos = append(tagDtos, tag.ToDto())
	}

	return tagDtos, nil
}

func (tradeJournalSettingService *TradeJournalSettingService) CreateTag(
	executionContext context.Context, ownerID uint, writeDto tradejournal.TradeTagWriteDto,
) (tradejournal.TradeTagDto, error) {
	tagDomain, validationError := tradejournal.NewTradeTagDomain(writeDto)
	if validationError != nil {
		return tradejournal.TradeTagDto{}, validationError
	}

	createdTag, createError := tradeJournalSettingService.tradeTagRepository.Create(
		executionContext, tagDomain.ToEntity(ownerID))
	if createError != nil {
		return tradejournal.TradeTagDto{}, createError
	}

	return createdTag.ToDto(), nil
}

// RenameTag keeps the tag's kind; the trades carrying it follow the new name because they point at the tag.
func (tradeJournalSettingService *TradeJournalSettingService) RenameTag(
	executionContext context.Context, ownerID uint, id uint, name string,
) (tradejournal.TradeTagDto, error) {
	tag, findError := tradeJournalSettingService.findOwnedTag(executionContext, ownerID, id)
	if findError != nil {
		return tradejournal.TradeTagDto{}, findError
	}

	tagDomain, validationError := tradejournal.NewTradeTagDomain(tradejournal.TradeTagWriteDto{Kind: tag.Kind, Name: name})
	if validationError != nil {
		return tradejournal.TradeTagDto{}, validationError
	}

	renamedTag, renameError := tradeJournalSettingService.tradeTagRepository.Rename(
		executionContext, id, tagDomain.Name())
	if renameError != nil {
		return tradejournal.TradeTagDto{}, renameError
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
			tradejournal.ErrTradeTagInUse, carryingCount)
	}

	return tradeJournalSettingService.tradeTagRepository.Delete(executionContext, id)
}

func (tradeJournalSettingService *TradeJournalSettingService) findOwnedTag(
	executionContext context.Context, ownerID uint, id uint,
) (tradejournal.TradeTag, error) {
	tag, findError := tradeJournalSettingService.tradeTagRepository.FindOne(executionContext, id)
	if findError != nil {
		return tradejournal.TradeTag{}, findError
	}
	if tag.OwnerID != ownerID {
		return tradejournal.TradeTag{}, tradejournal.TradeTagNotFound(id)
	}

	return tag, nil
}
