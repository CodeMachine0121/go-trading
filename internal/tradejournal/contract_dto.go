package tradejournal

import (
	"slices"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/position"
)

// ContractTradeRecordDto is one contract trade with everything written about it.
type ContractTradeRecordDto struct {
	ID          uint                   `json:"id"`
	Symbol      string                 `json:"symbol"`
	Direction   string                 `json:"direction"`
	Leverage    decimal.Decimal        `json:"leverage"`
	Status      string                 `json:"status"`
	Plan        TradePlanDto           `json:"plan"`
	Fills       []ContractTradeFillDto `json:"fills"`
	Notes       []TradeNoteDto         `json:"notes"`
	SetupTags   []TradeTagDto          `json:"setupTags"`
	MistakeTags []TradeTagDto          `json:"mistakeTags"`
	// TradingStrategyID nil means the person judged this one themselves.
	TradingStrategyID      *uint                   `json:"tradingStrategyId"`
	TradingStrategyName    string                  `json:"tradingStrategyName"`
	TradingStrategyDeleted bool                    `json:"tradingStrategyDeleted"`
	Source                 *TradeSourceDto         `json:"source"`
	Review                 *TradeReviewDto         `json:"review"`
	OpenedAt               time.Time               `json:"openedAt"`
	ClosedAt               *time.Time              `json:"closedAt"`
	AverageEntryPrice      decimal.Decimal         `json:"averageEntryPrice"`
	AverageExitPrice       decimal.NullDecimal     `json:"averageExitPrice"`
	EnteredQuantity        decimal.Decimal         `json:"enteredQuantity"`
	Position               decimal.Decimal         `json:"position"`
	Outcome                ContractTradeOutcomeDto `json:"outcome"`
}

// ToTradeResultVo is only for a closed trade that already carries its outcome.
func (c ContractTradeRecordDto) ToTradeResultVo() TradeResultVo {
	return TradeResultVo{
		Symbol:                  c.Symbol,
		OpenedAt:                c.OpenedAt,
		ClosedAt:                *c.ClosedAt,
		NetProfit:               c.Outcome.NetProfit,
		RMultiple:               c.Outcome.RMultiple,
		EntrySlippagePercentage: c.Outcome.EntrySlippagePercentage,
		Direction:               position.PositionDirectionVo(c.Direction),
		FollowsTradingStrategy:  c.TradingStrategyID != nil,
	}
}

// ContractTradeFillDto is one entry or exit as recorded.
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

// ContractTradeRecordPageDto is the trades that match, with the count of all of them.
type ContractTradeRecordPageDto struct {
	Trades     []ContractTradeRecordDto `json:"trades"`
	TotalCount int64                    `json:"totalCount"`
}

// ContractTradeOutcomeDto pairs every figure with whether it could be worked out and why not, so a missing figure is
// never shown as zero.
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
	// ReturnOnMarginPercentage is net profit over margin; 24.13 is 24.13%. It leaves funding out whenever
	// NetProfitExcludesFunding does.
	ReturnOnMarginPercentage *float64 `json:"returnOnMarginPercentage"`
	// ReturnOnMarginUnavailableReason is notClosed while the trade is held.
	ReturnOnMarginUnavailableReason string `json:"returnOnMarginUnavailableReason"`
	// ImplausibleFeeFillIDs are fills whose fee is under 0.001% or over 0.5% of their value, in the order they
	// happened.
	ImplausibleFeeFillIDs []uint `json:"implausibleFeeFillIds"`
}

// ContractTradeFundingDto is what holding the position paid or received; it says so when that cannot be known.
type ContractTradeFundingDto struct {
	Available bool `json:"available"`
	// Amount is positive when received and negative when paid.
	Amount          decimal.Decimal `json:"amount"`
	SettlementCount int             `json:"settlementCount"`
	// UnavailableReason is noSettlementData.
	UnavailableReason string `json:"unavailableReason"`
}

// ContractTradeLiquidationDto is the price at which the venue would close the position; it says so when that cannot be
// known.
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

// ContractTradeStatisticsDto counts closed trades only; R figures leave out trades without a planned stop and say how
// many.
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
	RDistribution                  []TradeDistributionBarDto          `json:"rDistribution"`
	MistakeCosts                   []ContractTradeMistakeCostDto      `json:"mistakeCosts"`
	WithTradingStrategy            ContractTradeGroupStatisticsDto    `json:"withTradingStrategy"`
	SelfJudged                     ContractTradeGroupStatisticsDto    `json:"selfJudged"`
	AverageEntrySlippagePercentage *float64                           `json:"averageEntrySlippagePercentage"`
	EntrySlippageTradeCount        int                                `json:"entrySlippageTradeCount"`
	// FeeToGrossProfitRatio is a fraction and is null when no trade made a profit.
	FeeToGrossProfitRatio *float64 `json:"feeToGrossProfitRatio"`
}

// ContractTradeCumulativeRPointDto is the running total after one closed trade.
type ContractTradeCumulativeRPointDto struct {
	TradeID             uint      `json:"tradeId"`
	ClosedAt            time.Time `json:"closedAt"`
	RMultiple           float64   `json:"rMultiple"`
	CumulativeRMultiple float64   `json:"cumulativeRMultiple"`
}

// ContractTradeMistakeCostDto is what the trades tagged with one mistake came to.
type ContractTradeMistakeCostDto struct {
	TagID          uint    `json:"tagId"`
	Name           string  `json:"name"`
	TradeCount     int     `json:"tradeCount"`
	TotalRMultiple float64 `json:"totalRMultiple"`
}

// ContractTradeGroupStatisticsDto is one group of closed trades set beside another; a figure without a trade behind it
// is null.
type ContractTradeGroupStatisticsDto struct {
	TradeCount       int      `json:"tradeCount"`
	WinRate          *float64 `json:"winRate"`
	AverageRMultiple *float64 `json:"averageRMultiple"`
}

// ContractTradeRecordWriteDto is a new contract trade; it always starts with its first entry.
type ContractTradeRecordWriteDto struct {
	Symbol    string
	Direction string
	// Leverage of zero means blank, which is one.
	Leverage          decimal.Decimal
	FirstEntryFill    ContractTradeFillWriteDto
	Plan              TradePlanWriteDto
	TradingStrategyID *uint
	SetupTagIDs       []uint
	// JournalLinkIdentifier names the bot round the person started from, so its suggestion is copied in.
	JournalLinkIdentifier string
	// AdditionalFills follow the first fill in order and are stored with it or not at all; nil means none.
	AdditionalFills []ContractTradeFillWriteDto
}

// ContractTradeFillWriteDto is an entry or exit to record, not yet judged against the rest of the trade.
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

// ContractTradeOpeningDto is a trade about to be opened; its symbol is already confirmed, and its fills start with the
// first entry.
type ContractTradeOpeningDto struct {
	OwnerID   uint
	Symbol    string
	Trade     ContractTradeRecordWriteDto
	Fills     []ContractTradeFill
	SetupTags []TradeTag
}

// Fills are the first entry and whatever followed it, in the order written.
func (c ContractTradeRecordWriteDto) Fills() []ContractTradeFillWriteDto {
	return slices.Concat([]ContractTradeFillWriteDto{c.FirstEntryFill}, c.AdditionalFills)
}
