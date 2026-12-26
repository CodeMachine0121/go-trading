package tradejournal

import (
	"time"

	"github.com/shopspring/decimal"
)

type ContractTradeRecordDto struct {
	ID          uint                   `json:"id"`
	Symbol      string                 `json:"symbol"`
	Direction   string                 `json:"direction"`
	Leverage    decimal.Decimal        `json:"leverage"`
	Status      string                 `json:"status"`
	Plan        ContractTradePlanDto   `json:"plan"`
	Fills       []ContractTradeFillDto `json:"fills"`
	Notes       []ContractTradeNoteDto `json:"notes"`
	SetupTags   []TradeTagDto          `json:"setupTags"`
	MistakeTags []TradeTagDto          `json:"mistakeTags"`
	// TradingStrategyID nil means the person judged this one themselves.
	TradingStrategyID      *uint                   `json:"tradingStrategyId"`
	TradingStrategyName    string                  `json:"tradingStrategyName"`
	TradingStrategyDeleted bool                    `json:"tradingStrategyDeleted"`
	Source                 *ContractTradeSourceDto `json:"source"`
	Review                 *ContractTradeReviewDto `json:"review"`
	OpenedAt               time.Time               `json:"openedAt"`
	ClosedAt               *time.Time              `json:"closedAt"`
	AverageEntryPrice      decimal.Decimal         `json:"averageEntryPrice"`
	AverageExitPrice       decimal.NullDecimal     `json:"averageExitPrice"`
	EnteredQuantity        decimal.Decimal         `json:"enteredQuantity"`
	Position               decimal.Decimal         `json:"position"`
	Outcome                ContractTradeOutcomeDto `json:"outcome"`
}

type ContractTradePlanDto struct {
	PlannedStopLossPrice   decimal.NullDecimal `json:"plannedStopLossPrice"`
	PlannedTakeProfitPrice decimal.NullDecimal `json:"plannedTakeProfitPrice"`
	EntryReason            string              `json:"entryReason"`
	Confidence             *int                `json:"confidence"`
	// Locked is true once the trade is closed.
	Locked bool `json:"locked"`
}

type ContractTradeFillDto struct {
	ID        uint            `json:"id"`
	Kind      string          `json:"kind"`
	FilledAt  time.Time       `json:"filledAt"`
	Price     decimal.Decimal `json:"price"`
	Quantity  decimal.Decimal `json:"quantity"`
	Liquidity string          `json:"liquidity"`
	Fee       decimal.Decimal `json:"fee"`
	// FeeRateMissing marks a zero fee that only means no rate was set.
	FeeRateMissing bool `json:"feeRateMissing"`
}

type ContractTradeNoteDto struct {
	ID        uint      `json:"id"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"createdAt"`
}

// ContractTradeSourceDto is the bot round's suggestion as it was, kept because the bot forgets old rounds.
type ContractTradeSourceDto struct {
	StrategyBotID            uint                `json:"strategyBotId"`
	StrategyBotName          string              `json:"strategyBotName"`
	RunNumber                int                 `json:"runNumber"`
	ReferencePrice           decimal.NullDecimal `json:"referencePrice"`
	SuggestedStopLossPrice   decimal.NullDecimal `json:"suggestedStopLossPrice"`
	SuggestedTakeProfitPrice decimal.NullDecimal `json:"suggestedTakeProfitPrice"`
}

type ContractTradeReviewDto struct {
	WentWell       string    `json:"wentWell"`
	WentWrong      string    `json:"wentWrong"`
	NextTime       string    `json:"nextTime"`
	ExecutionScore int       `json:"executionScore"`
	ReviewedAt     time.Time `json:"reviewedAt"`
}

type ContractTradeRecordPageDto struct {
	Trades     []ContractTradeRecordDto `json:"trades"`
	TotalCount int64                    `json:"totalCount"`
}

// ContractTradeOutcomeDto pairs every figure with whether it could be worked out and why not, so a missing figure is never shown as zero.
type ContractTradeOutcomeDto struct {
	GrossProfit decimal.Decimal `json:"grossProfit"`
	TotalFee    decimal.Decimal `json:"totalFee"`
	// FeeRateMissing means at least one fee is zero only because no rate was set.
	FeeRateMissing bool                    `json:"feeRateMissing"`
	Funding        ContractTradeFundingDto `json:"funding"`
	NetProfit      decimal.Decimal         `json:"netProfit"`
	// NetProfitExcludesFunding is true when funding could not be worked out.
	NetProfitExcludesFunding bool                `json:"netProfitExcludesFunding"`
	PlannedRisk              decimal.NullDecimal `json:"plannedRisk"`
	RMultiple                *float64            `json:"rMultiple"`
	// RMultipleUnavailableReason is noStopLoss when no planned stop was given.
	RMultipleUnavailableReason string                      `json:"rMultipleUnavailableReason"`
	Excursion                  TradeExcursionDto           `json:"excursion"`
	ProfitCaptureRate          *float64                    `json:"profitCaptureRate"`
	FloatingProfit             TradeFloatingDto            `json:"floatingProfit"`
	LiquidationPrice           ContractTradeLiquidationDto `json:"liquidationPrice"`
	// EntrySlippagePercentage is positive when the fill was worse than the bot's reference price.
	EntrySlippagePercentage *float64 `json:"entrySlippagePercentage"`
	// EntryNotional is the average entry price times everything entered.
	EntryNotional decimal.Decimal `json:"entryNotional"`
	EntryMargin   decimal.Decimal `json:"entryMargin"`
	// EntryMargin is the entered value over leverage, so a trade that scaled out and back in counts both entries.
	// ReturnOnMarginPercentage is net profit over margin; 24.13 is 24.13%. It leaves funding out whenever NetProfitExcludesFunding does.
	ReturnOnMarginPercentage *float64 `json:"returnOnMarginPercentage"`
	// ReturnOnMarginUnavailableReason is notClosed while the trade is held.
	ReturnOnMarginUnavailableReason string `json:"returnOnMarginUnavailableReason"`
	// ImplausibleFeeFillIDs are fills whose fee is under 0.001% or over 0.5% of their value, in the order they happened.
	ImplausibleFeeFillIDs []uint `json:"implausibleFeeFillIds"`
}

type ContractTradeFundingDto struct {
	Available bool `json:"available"`
	// Amount is positive when received and negative when paid.
	Amount          decimal.Decimal `json:"amount"`
	SettlementCount int             `json:"settlementCount"`
	// UnavailableReason is noSettlementData.
	UnavailableReason string `json:"unavailableReason"`
}

type ContractTradeLiquidationDto struct {
	Available          bool            `json:"available"`
	Price              decimal.Decimal `json:"price"`
	CannotBeLiquidated bool            `json:"cannotBeLiquidated"`
	// UnavailableReason is notOpen, noTradingSpecification or notComputed.
	UnavailableReason string `json:"unavailableReason"`
}

// ContractTradePrefillDto is what a bot round's journal link fills in; nothing is recorded until the person saves.
type ContractTradePrefillDto struct {
	// Mode is newTrade, or addEntryFill when the person already holds this symbol in this direction.
	Mode string `json:"mode"`
	// TargetTradeID names the open trade an addEntryFill goes to.
	TargetTradeID          *uint               `json:"targetTradeId"`
	StrategyBotID          uint                `json:"strategyBotId"`
	StrategyBotName        string              `json:"strategyBotName"`
	RunNumber              int                 `json:"runNumber"`
	RanAt                  time.Time           `json:"ranAt"`
	Symbol                 string              `json:"symbol"`
	Direction              string              `json:"direction"`
	Leverage               decimal.NullDecimal `json:"leverage"`
	PlannedStopLossPrice   decimal.NullDecimal `json:"plannedStopLossPrice"`
	PlannedTakeProfitPrice decimal.NullDecimal `json:"plannedTakeProfitPrice"`
	TradingStrategyID      *uint               `json:"tradingStrategyId"`
	// EntryPrice is the round's reference price, which is not a fill; the person must replace it with their own.
	EntryPrice                  decimal.NullDecimal `json:"entryPrice"`
	Quantity                    decimal.NullDecimal `json:"quantity"`
	EntryPriceNeedsConfirmation bool                `json:"entryPriceNeedsConfirmation"`
	// MissingReferenceReason is roundPredatesReferencePrices for rounds run before reference prices were kept.
	MissingReferenceReason string `json:"missingReferenceReason"`
}

// ContractTradeStatisticsDto counts closed trades only; R figures leave out trades without a planned stop and say how many.
type ContractTradeStatisticsDto struct {
	Period           string `json:"period"`
	ClosedTradeCount int    `json:"closedTradeCount"`
	WinCount         int    `json:"winCount"`
	// WinRate is a fraction and is null when nothing closed, which is not the same as losing everything.
	WinRate          *float64        `json:"winRate"`
	NetProfit        decimal.Decimal `json:"netProfit"`
	AverageRMultiple *float64        `json:"averageRMultiple"`
	// ProfitFactor is null when nothing lost.
	ProfitFactor                   *float64                           `json:"profitFactor"`
	RExcludedCount                 int                                `json:"rExcludedCount"`
	CumulativeR                    []ContractTradeCumulativeRPointDto `json:"cumulativeR"`
	RDistribution                  []ContractTradeRBucketDto          `json:"rDistribution"`
	MistakeCosts                   []ContractTradeMistakeCostDto      `json:"mistakeCosts"`
	WithTradingStrategy            ContractTradeGroupStatisticsDto    `json:"withTradingStrategy"`
	SelfJudged                     ContractTradeGroupStatisticsDto    `json:"selfJudged"`
	AverageEntrySlippagePercentage *float64                           `json:"averageEntrySlippagePercentage"`
	EntrySlippageTradeCount        int                                `json:"entrySlippageTradeCount"`
	// FeeToGrossProfitRatio is a fraction and is null when no trade made a profit.
	FeeToGrossProfitRatio *float64 `json:"feeToGrossProfitRatio"`
}

type ContractTradeCumulativeRPointDto struct {
	TradeID             uint      `json:"tradeId"`
	ClosedAt            time.Time `json:"closedAt"`
	RMultiple           float64   `json:"rMultiple"`
	CumulativeRMultiple float64   `json:"cumulativeRMultiple"`
}

type ContractTradeRBucketDto struct {
	Label string `json:"label"`
	Count int    `json:"count"`
}

type ContractTradeMistakeCostDto struct {
	TagID          uint    `json:"tagId"`
	Name           string  `json:"name"`
	TradeCount     int     `json:"tradeCount"`
	TotalRMultiple float64 `json:"totalRMultiple"`
}

type ContractTradeGroupStatisticsDto struct {
	TradeCount       int      `json:"tradeCount"`
	WinRate          *float64 `json:"winRate"`
	AverageRMultiple *float64 `json:"averageRMultiple"`
}

type ContractTradeRecordWriteDto struct {
	Symbol    string
	Direction string
	// Leverage of zero means blank, which is one.
	Leverage          decimal.Decimal
	FirstEntryFill    ContractTradeFillWriteDto
	Plan              ContractTradePlanWriteDto
	TradingStrategyID *uint
	SetupTagIDs       []uint
	// JournalLinkIdentifier names the bot round the person started from, so its suggestion is copied in.
	JournalLinkIdentifier string
	// AdditionalFills follow the first fill in order and are stored with it or not at all; nil means none.
	AdditionalFills []ContractTradeFillWriteDto
}

type ContractTradeFillWriteDto struct {
	Kind string
	// FilledAt nil means now, as the trading service sees it.
	FilledAt  *time.Time
	Price     decimal.Decimal
	Quantity  decimal.Decimal
	Liquidity string
	// Fee left null is worked out from the person's fee rate.
	Fee decimal.NullDecimal
}

type ContractTradePlanWriteDto struct {
	PlannedStopLossPrice   decimal.NullDecimal
	PlannedTakeProfitPrice decimal.NullDecimal
	EntryReason            string
	Confidence             *int
}

type ContractTradeReviewWriteDto struct {
	WentWell       string
	WentWrong      string
	NextTime       string
	ExecutionScore int
	MistakeTagIDs  []uint
}

type ContractTradeListQueryDto struct {
	Status string
	Symbol string
	// Period narrows by first entry time; blank means no narrowing.
	Period string
	Limit  int
}
