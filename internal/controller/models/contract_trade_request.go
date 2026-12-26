package models

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/tradejournal"
	"github.com/CodeMachine0121/go-trading/internal/utilities/submitteddecimal"
)

// ContractTradeRecordRequest names no owner, since the owner comes from the token.
type ContractTradeRecordRequest struct {
	Symbol    string `json:"symbol"`
	Direction string `json:"direction"`
	// Leverage left out means one.
	Leverage          submitteddecimal.SubmittedDecimalVo `json:"leverage"`
	FirstEntryFill    ContractTradeFillRequest            `json:"firstEntryFill"`
	Plan              ContractTradePlanRequest            `json:"plan"`
	TradingStrategyID *uint                               `json:"tradingStrategyId"`
	SetupTagIDs       []uint                              `json:"setupTagIds"`
	// JournalLinkIdentifier is the round a bot message's link named, when the trade started there.
	JournalLinkIdentifier string `json:"journalLinkIdentifier"`
	// AdditionalFills left out means the trade starts with its first fill alone.
	AdditionalFills []ContractTradeFillRequest `json:"additionalFills"`
}

func (recordRequest ContractTradeRecordRequest) ToWriteDto() tradejournal.ContractTradeRecordWriteDto {
	return tradejournal.ContractTradeRecordWriteDto{
		Symbol:                recordRequest.Symbol,
		Direction:             recordRequest.Direction,
		Leverage:              recordRequest.Leverage.ToDecimal(),
		FirstEntryFill:        recordRequest.FirstEntryFill.ToWriteDto(),
		Plan:                  recordRequest.Plan.ToWriteDto(),
		TradingStrategyID:     recordRequest.TradingStrategyID,
		SetupTagIDs:           recordRequest.SetupTagIDs,
		JournalLinkIdentifier: recordRequest.JournalLinkIdentifier,
		AdditionalFills:       ContractTradeFillBatchRequest{Fills: recordRequest.AdditionalFills}.ToWriteDtos(),
	}
}

// ContractTradeFillBatchRequest carries several fills that are stored together or not at all.
type ContractTradeFillBatchRequest struct {
	Fills []ContractTradeFillRequest `json:"fills"`
}

func (batchRequest ContractTradeFillBatchRequest) ToWriteDtos() []tradejournal.ContractTradeFillWriteDto {
	fillDtos := make([]tradejournal.ContractTradeFillWriteDto, 0, len(batchRequest.Fills))
	for _, fillRequest := range batchRequest.Fills {
		fillDtos = append(fillDtos, fillRequest.ToWriteDto())
	}

	return fillDtos
}

type ContractTradeFillRequest struct {
	Kind string `json:"kind"`
	// FilledAt left out means now.
	FilledAt  *time.Time                          `json:"filledAt"`
	Price     submitteddecimal.SubmittedDecimalVo `json:"price"`
	Quantity  submitteddecimal.SubmittedDecimalVo `json:"quantity"`
	Liquidity string                              `json:"liquidity"`
	// Fee left out or null is worked out from the person's fee rate.
	Fee submitteddecimal.OptionalSubmittedDecimalVo `json:"fee"`
}

func (fillRequest ContractTradeFillRequest) ToWriteDto() tradejournal.ContractTradeFillWriteDto {
	return tradejournal.ContractTradeFillWriteDto{
		Kind:      fillRequest.Kind,
		FilledAt:  fillRequest.FilledAt,
		Price:     fillRequest.Price.ToDecimal(),
		Quantity:  fillRequest.Quantity.ToDecimal(),
		Liquidity: fillRequest.Liquidity,
		Fee:       fillRequest.Fee.ToNullDecimal(),
	}
}

type ContractTradePlanRequest struct {
	PlannedStopLossPrice   submitteddecimal.OptionalSubmittedDecimalVo `json:"plannedStopLossPrice"`
	PlannedTakeProfitPrice submitteddecimal.OptionalSubmittedDecimalVo `json:"plannedTakeProfitPrice"`
	EntryReason            string                                      `json:"entryReason"`
	Confidence             *int                                        `json:"confidence"`
}

func (planRequest ContractTradePlanRequest) ToWriteDto() tradejournal.ContractTradePlanWriteDto {
	return tradejournal.ContractTradePlanWriteDto{
		PlannedStopLossPrice:   planRequest.PlannedStopLossPrice.ToNullDecimal(),
		PlannedTakeProfitPrice: planRequest.PlannedTakeProfitPrice.ToNullDecimal(),
		EntryReason:            planRequest.EntryReason,
		Confidence:             planRequest.Confidence,
	}
}

type ContractTradeNoteRequest struct {
	Content string `json:"content"`
}

type ContractTradeReviewRequest struct {
	WentWell       string `json:"wentWell"`
	WentWrong      string `json:"wentWrong"`
	NextTime       string `json:"nextTime"`
	ExecutionScore int    `json:"executionScore"`
	MistakeTagIDs  []uint `json:"mistakeTagIds"`
}

func (reviewRequest ContractTradeReviewRequest) ToWriteDto() tradejournal.ContractTradeReviewWriteDto {
	return tradejournal.ContractTradeReviewWriteDto{
		WentWell:       reviewRequest.WentWell,
		WentWrong:      reviewRequest.WentWrong,
		NextTime:       reviewRequest.NextTime,
		ExecutionScore: reviewRequest.ExecutionScore,
		MistakeTagIDs:  reviewRequest.MistakeTagIDs,
	}
}

type ContractTradeSetupTagsRequest struct {
	SetupTagIDs []uint `json:"setupTagIds"`
}
