package tradejournal

import (
	"time"

	"github.com/shopspring/decimal"
)

type SpotTradeRecordDto struct {
	ID          uint               `json:"id"`
	Symbol      string             `json:"symbol"`
	Market      string             `json:"market"`
	Currency    string             `json:"currency"`
	Status      string             `json:"status"`
	Plan        SpotTradePlanDto   `json:"plan"`
	Fills       []SpotTradeFillDto `json:"fills"`
	Notes       []SpotTradeNoteDto `json:"notes"`
	SetupTags   []TradeTagDto      `json:"setupTags"`
	MistakeTags []TradeTagDto      `json:"mistakeTags"`
	// TradingStrategyID nil means the person judged this one themselves.
	TradingStrategyID      *uint               `json:"tradingStrategyId"`
	TradingStrategyName    string              `json:"tradingStrategyName"`
	TradingStrategyDeleted bool                `json:"tradingStrategyDeleted"`
	Source                 *SpotTradeSourceDto `json:"source"`
	Review                 *SpotTradeReviewDto `json:"review"`
	OpenedAt               time.Time           `json:"openedAt"`
	ClosedAt               *time.Time          `json:"closedAt"`
	AverageBuyPrice        decimal.Decimal     `json:"averageBuyPrice"`
	AverageSellPrice       decimal.NullDecimal `json:"averageSellPrice"`
	BoughtQuantity         decimal.Decimal     `json:"boughtQuantity"`
	Holding                decimal.Decimal     `json:"holding"`
	Outcome                SpotTradeOutcomeDto `json:"outcome"`
}

type SpotTradePlanDto struct {
	PlannedStopLossPrice   decimal.NullDecimal `json:"plannedStopLossPrice"`
	PlannedTakeProfitPrice decimal.NullDecimal `json:"plannedTakeProfitPrice"`
	EntryReason            string              `json:"entryReason"`
	Confidence             *int                `json:"confidence"`
	// Locked is true once the trade is closed.
	Locked bool `json:"locked"`
}

type SpotTradeFillDto struct {
	ID       uint            `json:"id"`
	Kind     string          `json:"kind"`
	FilledAt time.Time       `json:"filledAt"`
	Price    decimal.Decimal `json:"price"`
	Quantity decimal.Decimal `json:"quantity"`
	Fee      decimal.Decimal `json:"fee"`
}

type SpotTradeNoteDto struct {
	ID        uint      `json:"id"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"createdAt"`
}

// SpotTradeSourceDto is the bot round's suggestion as it was, kept because the bot forgets old rounds.
type SpotTradeSourceDto struct {
	StrategyBotID            uint                `json:"strategyBotId"`
	StrategyBotName          string              `json:"strategyBotName"`
	RunNumber                int                 `json:"runNumber"`
	ReferencePrice           decimal.NullDecimal `json:"referencePrice"`
	SuggestedStopLossPrice   decimal.NullDecimal `json:"suggestedStopLossPrice"`
	SuggestedTakeProfitPrice decimal.NullDecimal `json:"suggestedTakeProfitPrice"`
}

type SpotTradeReviewDto struct {
	WentWell       string    `json:"wentWell"`
	WentWrong      string    `json:"wentWrong"`
	NextTime       string    `json:"nextTime"`
	ExecutionScore int       `json:"executionScore"`
	ReviewedAt     time.Time `json:"reviewedAt"`
}

type SpotTradeRecordPageDto struct {
	Trades     []SpotTradeRecordDto `json:"trades"`
	TotalCount int64                `json:"totalCount"`
}

// SpotTradeOutcomeDto pairs every figure with whether it could be worked out; spot has no funding and cannot be liquidated.
type SpotTradeOutcomeDto struct {
	GrossProfit decimal.Decimal `json:"grossProfit"`
	TotalFee    decimal.Decimal `json:"totalFee"`
	NetProfit   decimal.Decimal `json:"netProfit"`
	BuyCost     decimal.Decimal `json:"buyCost"`
	// ReturnRate is a fraction of the buy cost.
	ReturnRate  *float64            `json:"returnRate"`
	PlannedRisk decimal.NullDecimal `json:"plannedRisk"`
	RMultiple   *float64            `json:"rMultiple"`
	// RMultipleUnavailableReason is noStopLoss when no planned stop was given.
	RMultipleUnavailableReason string            `json:"rMultipleUnavailableReason"`
	Excursion                  TradeExcursionDto `json:"excursion"`
	ProfitCaptureRate          *float64          `json:"profitCaptureRate"`
	FloatingProfit             TradeFloatingDto  `json:"floatingProfit"`
	// EntrySlippagePercentage is positive when the buy was dearer than the bot's reference price.
	EntrySlippagePercentage *float64 `json:"entrySlippagePercentage"`
}

// SpotTradePrefillDto is what a spot bot round's journal link fills in; nothing is recorded until the person saves.
type SpotTradePrefillDto struct {
	// Mode is newTrade, addBuyFill, addSellFill, or noOpenHolding for an exit with nothing held.
	Mode string `json:"mode"`
	// TargetTradeID names the open trade a buy or sell is added to.
	TargetTradeID   *uint     `json:"targetTradeId"`
	StrategyBotID   uint      `json:"strategyBotId"`
	StrategyBotName string    `json:"strategyBotName"`
	RunNumber       int       `json:"runNumber"`
	RanAt           time.Time `json:"ranAt"`
	// Signal is buy or sell.
	Signal string `json:"signal"`
	Symbol string `json:"symbol"`
	Market string `json:"market"`
	// Price is the round's reference price, which is not a fill; the person must replace it with their own.
	Price                  decimal.NullDecimal `json:"price"`
	Quantity               decimal.NullDecimal `json:"quantity"`
	PlannedStopLossPrice   decimal.NullDecimal `json:"plannedStopLossPrice"`
	PlannedTakeProfitPrice decimal.NullDecimal `json:"plannedTakeProfitPrice"`
	TradingStrategyID      *uint               `json:"tradingStrategyId"`
	PriceNeedsConfirmation bool                `json:"priceNeedsConfirmation"`
	// MissingReferenceReason is roundPredatesReferencePrices for rounds run before reference prices were kept.
	MissingReferenceReason string `json:"missingReferenceReason"`
}

// SpotTradeStatisticsDto is always one group per market, Taiwan stock first, since their money cannot be added up.
type SpotTradeStatisticsDto struct {
	Period  string                         `json:"period"`
	Markets []SpotTradeMarketStatisticsDto `json:"markets"`
}

// SpotTradeMarketStatisticsDto rates are fractions and are null when there is nothing to rate.
type SpotTradeMarketStatisticsDto struct {
	Market            string          `json:"market"`
	Currency          string          `json:"currency"`
	ClosedTradeCount  int             `json:"closedTradeCount"`
	WinCount          int             `json:"winCount"`
	WinRate           *float64        `json:"winRate"`
	NetProfit         decimal.Decimal `json:"netProfit"`
	AverageReturnRate *float64        `json:"averageReturnRate"`
	// ProfitFactor is null when nothing lost.
	ProfitFactor *float64 `json:"profitFactor"`
	// AverageRMultiple counts only trades with a planned stop, RTradeCount of them.
	AverageRMultiple               *float64                            `json:"averageRMultiple"`
	RTradeCount                    int                                 `json:"rTradeCount"`
	CumulativeProfit               []SpotTradeCumulativeProfitPointDto `json:"cumulativeProfit"`
	ReturnDistribution             []SpotTradeReturnBucketDto          `json:"returnDistribution"`
	MistakeCosts                   []SpotTradeMistakeCostDto           `json:"mistakeCosts"`
	WithTradingStrategy            SpotTradeGroupStatisticsDto         `json:"withTradingStrategy"`
	SelfJudged                     SpotTradeGroupStatisticsDto         `json:"selfJudged"`
	AverageEntrySlippagePercentage *float64                            `json:"averageEntrySlippagePercentage"`
	EntrySlippageTradeCount        int                                 `json:"entrySlippageTradeCount"`
}

type SpotTradeCumulativeProfitPointDto struct {
	TradeID             uint            `json:"tradeId"`
	ClosedAt            time.Time       `json:"closedAt"`
	NetProfit           decimal.Decimal `json:"netProfit"`
	CumulativeNetProfit decimal.Decimal `json:"cumulativeNetProfit"`
}

type SpotTradeReturnBucketDto struct {
	Label string `json:"label"`
	Count int    `json:"count"`
}

type SpotTradeMistakeCostDto struct {
	TagID             uint            `json:"tagId"`
	Name              string          `json:"name"`
	TradeCount        int             `json:"tradeCount"`
	TotalNetProfit    decimal.Decimal `json:"totalNetProfit"`
	AverageReturnRate *float64        `json:"averageReturnRate"`
}

type SpotTradeGroupStatisticsDto struct {
	TradeCount        int      `json:"tradeCount"`
	WinRate           *float64 `json:"winRate"`
	AverageReturnRate *float64 `json:"averageReturnRate"`
}

type SpotTradeRecordWriteDto struct {
	Symbol       string
	FirstBuyFill SpotTradeFillWriteDto
	Plan         SpotTradePlanWriteDto
	// Leverage and Direction are carried only so a spot trade that names either can be refused.
	Leverage          decimal.NullDecimal
	Direction         string
	TradingStrategyID *uint
	SetupTagIDs       []uint
	// JournalLinkIdentifier names the bot round the person started from, so its suggestion is copied in.
	JournalLinkIdentifier string
	// AdditionalFills follow the first fill in order and are stored with it or not at all; nil means none.
	AdditionalFills []SpotTradeFillWriteDto
}

type SpotTradeFillWriteDto struct {
	Kind string
	// FilledAt nil means now, as the trading service sees it.
	FilledAt *time.Time
	Price    decimal.Decimal
	Quantity decimal.Decimal
	// Fee left null is zero; spot has no fee rates.
	Fee decimal.NullDecimal
}

type SpotTradePlanWriteDto struct {
	PlannedStopLossPrice   decimal.NullDecimal
	PlannedTakeProfitPrice decimal.NullDecimal
	EntryReason            string
	Confidence             *int
}

type SpotTradeReviewWriteDto struct {
	WentWell       string
	WentWrong      string
	NextTime       string
	ExecutionScore int
	MistakeTagIDs  []uint
}

type SpotTradeListQueryDto struct {
	Status string
	Symbol string
	Market string
	// Period narrows by first buy time; blank means no narrowing.
	Period string
	Limit  int
}
