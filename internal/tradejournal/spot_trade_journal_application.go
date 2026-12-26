package tradejournal

import (
	"context"
)

type SpotTradeJournalApplication struct {
	spotTradeJournalService *SpotTradeJournalService
	tradeJournalLinkService *TradeJournalLinkService
}

func NewSpotTradeJournalApplication(
	spotTradeJournalService *SpotTradeJournalService,
	tradeJournalLinkService *TradeJournalLinkService,
) *SpotTradeJournalApplication {
	return &SpotTradeJournalApplication{
		spotTradeJournalService: spotTradeJournalService,
		tradeJournalLinkService: tradeJournalLinkService,
	}
}

// RecordTrade still records a trade whose link round was forgotten since the page opened, only without its source.
func (journalApplication *SpotTradeJournalApplication) RecordTrade(
	executionContext context.Context, viewerID uint, writeDto SpotTradeRecordWriteDto,
) (SpotTradeRecordDto, error) {
	linkRound := journalApplication.tradeJournalLinkService.FindOwnedRoundIfRemembered(
		executionContext, viewerID, writeDto.JournalLinkIdentifier)

	return journalApplication.spotTradeJournalService.RecordTrade(executionContext, viewerID, writeDto, linkRound)
}

func (journalApplication *SpotTradeJournalApplication) AddFill(
	executionContext context.Context, viewerID uint, id uint, fillDto SpotTradeFillWriteDto,
) (SpotTradeRecordDto, error) {
	return journalApplication.spotTradeJournalService.AddFill(executionContext, viewerID, id, fillDto)
}

func (journalApplication *SpotTradeJournalApplication) AddFills(
	executionContext context.Context, viewerID uint, id uint, fillDtos []SpotTradeFillWriteDto,
) (SpotTradeRecordDto, error) {
	return journalApplication.spotTradeJournalService.AddFills(executionContext, viewerID, id, fillDtos)
}

func (journalApplication *SpotTradeJournalApplication) AmendFill(
	executionContext context.Context, viewerID uint, id uint, fillID uint, fillDto SpotTradeFillWriteDto,
) (SpotTradeRecordDto, error) {
	return journalApplication.spotTradeJournalService.AmendFill(executionContext, viewerID, id, fillID, fillDto)
}

func (journalApplication *SpotTradeJournalApplication) RemoveFill(
	executionContext context.Context, viewerID uint, id uint, fillID uint,
) (SpotTradeRecordDto, error) {
	return journalApplication.spotTradeJournalService.RemoveFill(executionContext, viewerID, id, fillID)
}

func (journalApplication *SpotTradeJournalApplication) AmendPlan(
	executionContext context.Context, viewerID uint, id uint, planDto SpotTradePlanWriteDto,
) (SpotTradeRecordDto, error) {
	return journalApplication.spotTradeJournalService.AmendPlan(executionContext, viewerID, id, planDto)
}

func (journalApplication *SpotTradeJournalApplication) AddNote(
	executionContext context.Context, viewerID uint, id uint, content string,
) (SpotTradeRecordDto, error) {
	return journalApplication.spotTradeJournalService.AddNote(executionContext, viewerID, id, content)
}

func (journalApplication *SpotTradeJournalApplication) WriteReview(
	executionContext context.Context, viewerID uint, id uint, reviewDto SpotTradeReviewWriteDto,
) (SpotTradeRecordDto, error) {
	return journalApplication.spotTradeJournalService.WriteReview(executionContext, viewerID, id, reviewDto)
}

func (journalApplication *SpotTradeJournalApplication) AssignSetupTags(
	executionContext context.Context, viewerID uint, id uint, setupTagIDs []uint,
) (SpotTradeRecordDto, error) {
	return journalApplication.spotTradeJournalService.AssignSetupTags(executionContext, viewerID, id, setupTagIDs)
}

func (journalApplication *SpotTradeJournalApplication) DeleteTrade(
	executionContext context.Context, viewerID uint, id uint,
) error {
	return journalApplication.spotTradeJournalService.DeleteTrade(executionContext, viewerID, id)
}

func (journalApplication *SpotTradeJournalApplication) GetTrade(
	executionContext context.Context, viewerID uint, id uint,
) (SpotTradeRecordDto, error) {
	return journalApplication.spotTradeJournalService.GetTrade(executionContext, viewerID, id)
}

func (journalApplication *SpotTradeJournalApplication) ListTrades(
	executionContext context.Context, viewerID uint, queryDto SpotTradeListQueryDto,
) (SpotTradeRecordPageDto, error) {
	return journalApplication.spotTradeJournalService.ListTrades(executionContext, viewerID, queryDto)
}

func (journalApplication *SpotTradeJournalApplication) GetStatistics(
	executionContext context.Context, viewerID uint, period string,
) (SpotTradeStatisticsDto, error) {
	return journalApplication.spotTradeJournalService.GetStatistics(executionContext, viewerID, period)
}

func (journalApplication *SpotTradeJournalApplication) PrepareJournalLink(
	executionContext context.Context, viewerID uint, journalLinkIdentifier string,
) (SpotTradePrefillDto, error) {
	linkRound, linkError := journalApplication.tradeJournalLinkService.FindOwnedRound(
		executionContext, viewerID, journalLinkIdentifier)
	if linkError != nil {
		return SpotTradePrefillDto{}, linkError
	}

	return journalApplication.spotTradeJournalService.PrepareJournalLink(executionContext, viewerID, linkRound)
}
