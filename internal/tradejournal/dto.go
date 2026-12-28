package tradejournal

import (
	"time"

	"github.com/shopspring/decimal"
)

// TradeExcursionDto is how far the market ran against and for a trade of either journal while it was held.
type TradeExcursionDto struct {
	Available          bool            `json:"available"`
	AdversePrice       decimal.Decimal `json:"adversePrice"`
	FavorablePrice     decimal.Decimal `json:"favorablePrice"`
	AdverseProfit      decimal.Decimal `json:"adverseProfit"`
	FavorableProfit    decimal.Decimal `json:"favorableProfit"`
	AdverseRMultiple   *float64        `json:"adverseRMultiple"`
	FavorableRMultiple *float64        `json:"favorableRMultiple"`
	// UnavailableReason is noMarketData, or notComputed where only a summary was asked for.
	UnavailableReason string `json:"unavailableReason"`
}

// TradeFloatingDto is what the part still held would make at the latest price.
type TradeFloatingDto struct {
	Available bool            `json:"available"`
	Amount    decimal.Decimal `json:"amount"`
	Price     decimal.Decimal `json:"price"`
	// UnavailableReason is notOpen or noLatestPrice.
	UnavailableReason string `json:"unavailableReason"`
}

// TradePlanDto is what the person of either journal meant to do with a trade.
type TradePlanDto struct {
	PlannedStopLossPrice   decimal.NullDecimal `json:"plannedStopLossPrice"`
	PlannedTakeProfitPrice decimal.NullDecimal `json:"plannedTakeProfitPrice"`
	EntryReason            string              `json:"entryReason"`
	Confidence             *int                `json:"confidence"`
	// Locked is true once the trade is closed.
	Locked bool `json:"locked"`
}

// TradeNoteDto is a remark added to a trade of either journal.
type TradeNoteDto struct {
	ID        uint      `json:"id"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"createdAt"`
}

// TradeSourceDto is the bot round's suggestion as it was, kept because the bot forgets old rounds.
type TradeSourceDto struct {
	StrategyBotID            uint                `json:"strategyBotId"`
	StrategyBotName          string              `json:"strategyBotName"`
	RunNumber                int                 `json:"runNumber"`
	ReferencePrice           decimal.NullDecimal `json:"referencePrice"`
	SuggestedStopLossPrice   decimal.NullDecimal `json:"suggestedStopLossPrice"`
	SuggestedTakeProfitPrice decimal.NullDecimal `json:"suggestedTakeProfitPrice"`
}

// TradeReviewDto is how the person looked back on a closed trade of either journal.
type TradeReviewDto struct {
	WentWell       string    `json:"wentWell"`
	WentWrong      string    `json:"wentWrong"`
	NextTime       string    `json:"nextTime"`
	ExecutionScore int       `json:"executionScore"`
	ReviewedAt     time.Time `json:"reviewedAt"`
}

// TradePlanWriteDto is a plan as the person wrote it.
type TradePlanWriteDto struct {
	PlannedStopLossPrice   decimal.NullDecimal
	PlannedTakeProfitPrice decimal.NullDecimal
	EntryReason            string
	Confidence             *int
}

// TradeReviewWriteDto is a review as the person wrote it; MistakeTagIDs replaces the mistake tags already on the trade.
type TradeReviewWriteDto struct {
	WentWell       string
	WentWrong      string
	NextTime       string
	ExecutionScore int
	MistakeTagIDs  []uint
}

// TradeDistributionBarDto is how many trades fell into one bar of a distribution.
type TradeDistributionBarDto struct {
	Label string `json:"label"`
	Count int    `json:"count"`
}

// TradeListQueryDto narrows either journal; a blank filter matches everything.
type TradeListQueryDto struct {
	Status string
	Symbol string
	// Market narrows the spot journal only.
	Market string
	// Period narrows by when the first entry was made; blank means no narrowing.
	Period string
	Limit  int
}
