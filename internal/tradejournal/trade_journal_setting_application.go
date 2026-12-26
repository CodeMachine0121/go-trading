package tradejournal

import (
	"context"
)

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
