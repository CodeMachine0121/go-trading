package tradejournal

import (
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/position"
)

// SpotTradeRecordDto is one spot trade with everything written about it.
type SpotTradeRecordDto struct {
	ID          uint               `json:"id"`
	Symbol      string             `json:"symbol"`
	Market      string             `json:"market"`
	Currency    string             `json:"currency"`
	Status      string             `json:"status"`
	Plan        TradePlanDto       `json:"plan"`
	Fills       []SpotTradeFillDto `json:"fills"`
	Notes       []TradeNoteDto     `json:"notes"`
	SetupTags   []TradeTagDto      `json:"setupTags"`
	MistakeTags []TradeTagDto      `json:"mistakeTags"`
	// TradingStrategyID nil means the person judged this one themselves.
	TradingStrategyID      *uint               `json:"tradingStrategyId"`
	TradingStrategyName    string              `json:"tradingStrategyName"`
	TradingStrategyDeleted bool                `json:"tradingStrategyDeleted"`
	Source                 *TradeSourceDto     `json:"source"`
	Review                 *TradeReviewDto     `json:"review"`
	OpenedAt               time.Time           `json:"openedAt"`
	ClosedAt               *time.Time          `json:"closedAt"`
	AverageBuyPrice        decimal.Decimal     `json:"averageBuyPrice"`
	AverageSellPrice       decimal.NullDecimal `json:"averageSellPrice"`
	BoughtQuantity         decimal.Decimal     `json:"boughtQuantity"`
	Holding                decimal.Decimal     `json:"holding"`
	Outcome                SpotTradeOutcomeDto `json:"outcome"`
}

// ToTradeResultVo is only for a closed trade that already carries its outcome.
func (s SpotTradeRecordDto) ToTradeResultVo() TradeResultVo {
	return TradeResultVo{
		Symbol:                  s.Symbol,
		OpenedAt:                s.OpenedAt,
		ClosedAt:                *s.ClosedAt,
		NetProfit:               s.Outcome.NetProfit,
		RMultiple:               s.Outcome.RMultiple,
		ReturnRate:              s.Outcome.ReturnRate,
		EntrySlippagePercentage: s.Outcome.EntrySlippagePercentage,
		Direction:               position.PositionDirectionLong,
		FollowsTradingStrategy:  s.TradingStrategyID != nil,
	}
}

// SpotTradeFillDto is one buy or sell as recorded.
type SpotTradeFillDto struct {
	ID       uint            `json:"id"`
	Kind     string          `json:"kind"`
	FilledAt time.Time       `json:"filledAt"`
	Price    decimal.Decimal `json:"price"`
	Quantity decimal.Decimal `json:"quantity"`
	Fee      decimal.Decimal `json:"fee"`
}

// SpotTradeRecordPageDto is the trades that match, with the count of all of them.
type SpotTradeRecordPageDto struct {
	Trades     []SpotTradeRecordDto `json:"trades"`
	TotalCount int64                `json:"totalCount"`
}

// SpotTradeOutcomeDto pairs every figure with whether it could be worked out; spot has no funding and cannot be
// liquidated.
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
	ReturnDistribution             []TradeDistributionBarDto           `json:"returnDistribution"`
	MistakeCosts                   []SpotTradeMistakeCostDto           `json:"mistakeCosts"`
	WithTradingStrategy            SpotTradeGroupStatisticsDto         `json:"withTradingStrategy"`
	SelfJudged                     SpotTradeGroupStatisticsDto         `json:"selfJudged"`
	AverageEntrySlippagePercentage *float64                            `json:"averageEntrySlippagePercentage"`
	EntrySlippageTradeCount        int                                 `json:"entrySlippageTradeCount"`
}

// SpotTradeCumulativeProfitPointDto is the running total after one closed trade, in the currency of its market.
type SpotTradeCumulativeProfitPointDto struct {
	TradeID             uint            `json:"tradeId"`
	ClosedAt            time.Time       `json:"closedAt"`
	NetProfit           decimal.Decimal `json:"netProfit"`
	CumulativeNetProfit decimal.Decimal `json:"cumulativeNetProfit"`
}

// SpotTradeMistakeCostDto is what the trades tagged with one mistake came to.
type SpotTradeMistakeCostDto struct {
	TagID             uint            `json:"tagId"`
	Name              string          `json:"name"`
	TradeCount        int             `json:"tradeCount"`
	TotalNetProfit    decimal.Decimal `json:"totalNetProfit"`
	AverageReturnRate *float64        `json:"averageReturnRate"`
}

// SpotTradeGroupStatisticsDto is one group of closed trades set beside another; a figure without a trade behind it is
// null.
type SpotTradeGroupStatisticsDto struct {
	TradeCount        int      `json:"tradeCount"`
	WinRate           *float64 `json:"winRate"`
	AverageReturnRate *float64 `json:"averageReturnRate"`
}

// SpotTradeRecordWriteDto is a new spot trade; it always starts with its first buy.
type SpotTradeRecordWriteDto struct {
	Symbol       string
	FirstBuyFill SpotTradeFillWriteDto
	Plan         TradePlanWriteDto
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

// SpotTradeFillWriteDto is a buy or sell to record, not yet judged against the rest of the trade.
type SpotTradeFillWriteDto struct {
	Kind string
	// FilledAt nil means now, as the trading service sees it.
	FilledAt *time.Time
	Price    decimal.Decimal
	Quantity decimal.Decimal
	// Fee left null is zero; spot has no fee rates.
	Fee decimal.NullDecimal
}

// ToEntity is a buy or sell as it is kept: a blank time is now and a blank fee is zero, since spot keeps no fee rates.
func (s SpotTradeFillWriteDto) ToEntity(now time.Time) SpotTradeFill {
	filledAt := now
	if s.FilledAt != nil {
		filledAt = *s.FilledAt
	}

	return SpotTradeFill{
		Kind:     strings.TrimSpace(s.Kind),
		FilledAt: filledAt.UTC(),
		Price:    s.Price,
		Quantity: s.Quantity,
		Fee:      s.Fee.Decimal,
	}
}

// SpotTradeOpeningDto is a trade about to be opened; its symbol and market are already confirmed, and its fills start
// with the first buy.
type SpotTradeOpeningDto struct {
	OwnerID   uint
	Symbol    string
	Market    string
	Trade     SpotTradeRecordWriteDto
	Fills     []SpotTradeFill
	SetupTags []TradeTag
}

// Fills are the first buy and whatever followed it, in the order written.
func (s SpotTradeRecordWriteDto) Fills(now time.Time) []SpotTradeFill {
	fills := make([]SpotTradeFill, 0, 1+len(s.AdditionalFills))
	fills = append(fills, s.FirstBuyFill.ToEntity(now))
	for _, fillDto := range s.AdditionalFills {
		fills = append(fills, fillDto.ToEntity(now))
	}

	return fills
}
