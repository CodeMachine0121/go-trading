package models

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/tradejournal"
	"github.com/CodeMachine0121/go-trading/internal/utilities/submitteddecimal"
)

// SpotTradeRecordRequest names no owner, since the owner comes from the token.
type SpotTradeRecordRequest struct {
	Symbol       string               `json:"symbol"`
	FirstBuyFill SpotTradeFillRequest `json:"firstBuyFill"`
	Plan         SpotTradePlanRequest `json:"plan"`
	// Leverage and Direction are read only so a spot trade that names either can be refused.
	Leverage          submitteddecimal.OptionalSubmittedDecimalVo `json:"leverage"`
	Direction         string                                      `json:"direction"`
	TradingStrategyID *uint                                       `json:"tradingStrategyId"`
	SetupTagIDs       []uint                                      `json:"setupTagIds"`
	// JournalLinkIdentifier is the round a bot message's link named, when the trade started there.
	JournalLinkIdentifier string `json:"journalLinkIdentifier"`
	// AdditionalFills left out means the trade starts with its first fill alone.
	AdditionalFills []SpotTradeFillRequest `json:"additionalFills"`
}

func (recordRequest SpotTradeRecordRequest) ToWriteDto() tradejournal.SpotTradeRecordWriteDto {
	return tradejournal.SpotTradeRecordWriteDto{
		Symbol:                recordRequest.Symbol,
		FirstBuyFill:          recordRequest.FirstBuyFill.ToWriteDto(),
		Plan:                  recordRequest.Plan.ToWriteDto(),
		Leverage:              recordRequest.Leverage.ToNullDecimal(),
		Direction:             recordRequest.Direction,
		TradingStrategyID:     recordRequest.TradingStrategyID,
		SetupTagIDs:           recordRequest.SetupTagIDs,
		JournalLinkIdentifier: recordRequest.JournalLinkIdentifier,
		AdditionalFills:       SpotTradeFillBatchRequest{Fills: recordRequest.AdditionalFills}.ToWriteDtos(),
	}
}

// SpotTradeFillBatchRequest carries several fills that are stored together or not at all.
type SpotTradeFillBatchRequest struct {
	Fills []SpotTradeFillRequest `json:"fills"`
}

func (batchRequest SpotTradeFillBatchRequest) ToWriteDtos() []tradejournal.SpotTradeFillWriteDto {
	fillDtos := make([]tradejournal.SpotTradeFillWriteDto, 0, len(batchRequest.Fills))
	for _, fillRequest := range batchRequest.Fills {
		fillDtos = append(fillDtos, fillRequest.ToWriteDto())
	}

	return fillDtos
}

type SpotTradeFillRequest struct {
	Kind string `json:"kind"`
	// FilledAt left out means now.
	FilledAt *time.Time                          `json:"filledAt"`
	Price    submitteddecimal.SubmittedDecimalVo `json:"price"`
	Quantity submitteddecimal.SubmittedDecimalVo `json:"quantity"`
	// Fee left out or null is zero.
	Fee submitteddecimal.OptionalSubmittedDecimalVo `json:"fee"`
}

func (fillRequest SpotTradeFillRequest) ToWriteDto() tradejournal.SpotTradeFillWriteDto {
	return tradejournal.SpotTradeFillWriteDto{
		Kind:     fillRequest.Kind,
		FilledAt: fillRequest.FilledAt,
		Price:    fillRequest.Price.ToDecimal(),
		Quantity: fillRequest.Quantity.ToDecimal(),
		Fee:      fillRequest.Fee.ToNullDecimal(),
	}
}

type SpotTradePlanRequest struct {
	PlannedStopLossPrice   submitteddecimal.OptionalSubmittedDecimalVo `json:"plannedStopLossPrice"`
	PlannedTakeProfitPrice submitteddecimal.OptionalSubmittedDecimalVo `json:"plannedTakeProfitPrice"`
	EntryReason            string                                      `json:"entryReason"`
	Confidence             *int                                        `json:"confidence"`
}

func (planRequest SpotTradePlanRequest) ToWriteDto() tradejournal.SpotTradePlanWriteDto {
	return tradejournal.SpotTradePlanWriteDto{
		PlannedStopLossPrice:   planRequest.PlannedStopLossPrice.ToNullDecimal(),
		PlannedTakeProfitPrice: planRequest.PlannedTakeProfitPrice.ToNullDecimal(),
		EntryReason:            planRequest.EntryReason,
		Confidence:             planRequest.Confidence,
	}
}

type SpotTradeNoteRequest struct {
	Content string `json:"content"`
}

type SpotTradeReviewRequest struct {
	WentWell       string `json:"wentWell"`
	WentWrong      string `json:"wentWrong"`
	NextTime       string `json:"nextTime"`
	ExecutionScore int    `json:"executionScore"`
	MistakeTagIDs  []uint `json:"mistakeTagIds"`
}

func (reviewRequest SpotTradeReviewRequest) ToWriteDto() tradejournal.SpotTradeReviewWriteDto {
	return tradejournal.SpotTradeReviewWriteDto{
		WentWell:       reviewRequest.WentWell,
		WentWrong:      reviewRequest.WentWrong,
		NextTime:       reviewRequest.NextTime,
		ExecutionScore: reviewRequest.ExecutionScore,
		MistakeTagIDs:  reviewRequest.MistakeTagIDs,
	}
}

type SpotTradeSetupTagsRequest struct {
	SetupTagIDs []uint `json:"setupTagIds"`
}
