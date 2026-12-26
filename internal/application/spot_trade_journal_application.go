package application

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/tradejournal"
)

type SpotTradeJournalApplication struct {
	spotTradeJournalService *service.SpotTradeJournalService
	tradeJournalLinkService *service.TradeJournalLinkService
}

func NewSpotTradeJournalApplication(
	spotTradeJournalService *service.SpotTradeJournalService,
	tradeJournalLinkService *service.TradeJournalLinkService,
) *SpotTradeJournalApplication {
	return &SpotTradeJournalApplication{
		spotTradeJournalService: spotTradeJournalService,
		tradeJournalLinkService: tradeJournalLinkService,
	}
}

// RecordTrade still records a trade whose link round was forgotten since the page opened, only without its source.
func (journalApplication *SpotTradeJournalApplication) RecordTrade(
	executionContext context.Context, viewerID uint, writeDto tradejournal.SpotTradeRecordWriteDto,
) (tradejournal.SpotTradeRecordDto, error) {
	linkRound := journalApplication.tradeJournalLinkService.FindOwnedRoundIfRemembered(
		executionContext, viewerID, writeDto.JournalLinkIdentifier)

	return journalApplication.spotTradeJournalService.RecordTrade(executionContext, viewerID, writeDto, linkRound)
}

func (journalApplication *SpotTradeJournalApplication) AddFill(
	executionContext context.Context, viewerID uint, id uint, fillDto tradejournal.SpotTradeFillWriteDto,
) (tradejournal.SpotTradeRecordDto, error) {
	return journalApplication.spotTradeJournalService.AddFill(executionContext, viewerID, id, fillDto)
}

func (journalApplication *SpotTradeJournalApplication) AddFills(
	executionContext context.Context, viewerID uint, id uint, fillDtos []tradejournal.SpotTradeFillWriteDto,
) (tradejournal.SpotTradeRecordDto, error) {
	return journalApplication.spotTradeJournalService.AddFills(executionContext, viewerID, id, fillDtos)
}

func (journalApplication *SpotTradeJournalApplication) AmendFill(
	executionContext context.Context, viewerID uint, id uint, fillID uint, fillDto tradejournal.SpotTradeFillWriteDto,
) (tradejournal.SpotTradeRecordDto, error) {
	return journalApplication.spotTradeJournalService.AmendFill(executionContext, viewerID, id, fillID, fillDto)
}

func (journalApplication *SpotTradeJournalApplication) RemoveFill(
	executionContext context.Context, viewerID uint, id uint, fillID uint,
) (tradejournal.SpotTradeRecordDto, error) {
	return journalApplication.spotTradeJournalService.RemoveFill(executionContext, viewerID, id, fillID)
}

func (journalApplication *SpotTradeJournalApplication) AmendPlan(
	executionContext context.Context, viewerID uint, id uint, planDto tradejournal.SpotTradePlanWriteDto,
) (tradejournal.SpotTradeRecordDto, error) {
	return journalApplication.spotTradeJournalService.AmendPlan(executionContext, viewerID, id, planDto)
}

func (journalApplication *SpotTradeJournalApplication) AddNote(
	executionContext context.Context, viewerID uint, id uint, content string,
) (tradejournal.SpotTradeRecordDto, error) {
	return journalApplication.spotTradeJournalService.AddNote(executionContext, viewerID, id, content)
}

func (journalApplication *SpotTradeJournalApplication) WriteReview(
	executionContext context.Context, viewerID uint, id uint, reviewDto tradejournal.SpotTradeReviewWriteDto,
) (tradejournal.SpotTradeRecordDto, error) {
	return journalApplication.spotTradeJournalService.WriteReview(executionContext, viewerID, id, reviewDto)
}

func (journalApplication *SpotTradeJournalApplication) AssignSetupTags(
	executionContext context.Context, viewerID uint, id uint, setupTagIDs []uint,
) (tradejournal.SpotTradeRecordDto, error) {
	return journalApplication.spotTradeJournalService.AssignSetupTags(executionContext, viewerID, id, setupTagIDs)
}

func (journalApplication *SpotTradeJournalApplication) DeleteTrade(
	executionContext context.Context, viewerID uint, id uint,
) error {
	return journalApplication.spotTradeJournalService.DeleteTrade(executionContext, viewerID, id)
}

func (journalApplication *SpotTradeJournalApplication) GetTrade(
	executionContext context.Context, viewerID uint, id uint,
) (tradejournal.SpotTradeRecordDto, error) {
	return journalApplication.spotTradeJournalService.GetTrade(executionContext, viewerID, id)
}

func (journalApplication *SpotTradeJournalApplication) ListTrades(
	executionContext context.Context, viewerID uint, queryDto tradejournal.SpotTradeListQueryDto,
) (tradejournal.SpotTradeRecordPageDto, error) {
	return journalApplication.spotTradeJournalService.ListTrades(executionContext, viewerID, queryDto)
}

func (journalApplication *SpotTradeJournalApplication) GetStatistics(
	executionContext context.Context, viewerID uint, period string,
) (tradejournal.SpotTradeStatisticsDto, error) {
	return journalApplication.spotTradeJournalService.GetStatistics(executionContext, viewerID, period)
}

func (journalApplication *SpotTradeJournalApplication) PrepareJournalLink(
	executionContext context.Context, viewerID uint, journalLinkIdentifier string,
) (tradejournal.SpotTradePrefillDto, error) {
	linkRound, linkError := journalApplication.tradeJournalLinkService.FindOwnedRound(
		executionContext, viewerID, journalLinkIdentifier)
	if linkError != nil {
		return tradejournal.SpotTradePrefillDto{}, linkError
	}

	return journalApplication.spotTradeJournalService.PrepareJournalLink(executionContext, viewerID, linkRound)
}
