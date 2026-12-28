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
func (u *TradeJournalSettingUseCase) GetSetting(
	ctx context.Context, userID uint,
) (TradeJournalSettingDto, error) {
	setting, _, err := u.tradeJournalSettingRepository.FindByUser(
		ctx, userID)
	if err != nil {
		return TradeJournalSettingDto{}, err
	}

	return setting.ToDto(), nil
}

func (u *TradeJournalSettingUseCase) SaveFeeRates(
	ctx context.Context, userID uint, writeDto TradeJournalSettingWriteDto,
) (TradeJournalSettingDto, error) {
	setting, _, err := u.tradeJournalSettingRepository.FindByUser(
		ctx, userID)
	if err != nil {
		return TradeJournalSettingDto{}, err
	}

	updatedSetting, err := setting.ToDomain().WithFeeRates(writeDto)
	if err != nil {
		return TradeJournalSettingDto{}, err
	}

	savedSetting, err := u.tradeJournalSettingRepository.SaveFeeRates(
		ctx, updatedSetting.ToEntity(userID))
	if err != nil {
		return TradeJournalSettingDto{}, err
	}

	return savedSetting.ToDto(), nil
}

// ListTags hands out the default mistake tags the first time only, so tags the person deleted stay deleted.
func (u *TradeJournalSettingUseCase) ListTags(
	ctx context.Context, ownerID uint,
) ([]TradeTagDto, error) {
	setting, _, err := u.tradeJournalSettingRepository.FindByUser(
		ctx, ownerID)
	if err != nil {
		return nil, err
	}

	if setting.ToDomain().NeedsDefaultMistakeTags() {
		if seedError := u.tradeTagRepository.CreateIfAbsent(
			ctx, setting.ToDomain().DefaultMistakeTags(ownerID)); seedError != nil {
			return nil, seedError
		}

		if markError := u.tradeJournalSettingRepository.MarkDefaultMistakeTagsSeeded(
			ctx, ownerID, u.now()); markError != nil {
			return nil, markError
		}
	}

	tags, err := u.tradeTagRepository.ListByOwner(ctx, ownerID)
	if err != nil {
		return nil, err
	}

	tagDtos := make([]TradeTagDto, 0, len(tags))
	for _, tag := range tags {
		tagDtos = append(tagDtos, tag.ToDto())
	}

	return tagDtos, nil
}

func (u *TradeJournalSettingUseCase) CreateTag(
	ctx context.Context, ownerID uint, writeDto TradeTagWriteDto,
) (TradeTagDto, error) {
	tagDomain, err := NewTradeTagDomain(writeDto)
	if err != nil {
		return TradeTagDto{}, err
	}

	createdTag, err := u.tradeTagRepository.Create(
		ctx, tagDomain.ToEntity(ownerID))
	if err != nil {
		return TradeTagDto{}, err
	}

	return createdTag.ToDto(), nil
}

// RenameTag keeps the tag's kind; the trades carrying it follow the new name because they point at the tag.
func (u *TradeJournalSettingUseCase) RenameTag(
	ctx context.Context, ownerID uint, id uint, name string,
) (TradeTagDto, error) {
	tag, err := u.findOwnedTag(ctx, ownerID, id)
	if err != nil {
		return TradeTagDto{}, err
	}

	tagDomain, err := NewTradeTagDomain(TradeTagWriteDto{Kind: tag.Kind, Name: name})
	if err != nil {
		return TradeTagDto{}, err
	}

	renamedTag, err := u.tradeTagRepository.Rename(
		ctx, id, tagDomain.Name())
	if err != nil {
		return TradeTagDto{}, err
	}

	return renamedTag.ToDto(), nil
}

func (u *TradeJournalSettingUseCase) DeleteTag(
	ctx context.Context, ownerID uint, id uint,
) error {
	if _, err := u.findOwnedTag(ctx, ownerID, id); err != nil {
		return err
	}

	contractCarryingCount, err := u.contractTradeRecordRepository.CountByTag(
		ctx, id)
	if err != nil {
		return err
	}
	spotCarryingCount, err := u.spotTradeRecordRepository.CountByTag(
		ctx, id)
	if err != nil {
		return err
	}

	// Tags are shared by both journals, so a tag still on any trade of either stays.
	carryingCount := contractCarryingCount + spotCarryingCount
	if carryingCount > 0 {
		return fmt.Errorf("%w: 還有 %d 筆交易貼著它，請先從交易上移除或改名",
			ErrTradeTagInUse, carryingCount)
	}

	return u.tradeTagRepository.Delete(ctx, id)
}

func (u *TradeJournalSettingUseCase) findOwnedTag(
	ctx context.Context, ownerID uint, id uint,
) (TradeTag, error) {
	tag, err := u.tradeTagRepository.FindByID(ctx, id)
	if err != nil {
		return TradeTag{}, err
	}
	if tag.OwnerID != ownerID {
		return TradeTag{}, TradeTagNotFound(id)
	}

	return tag, nil
}
