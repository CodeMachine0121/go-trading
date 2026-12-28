package tradejournal

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

// TradeFillLiquidityVo decides which of the person's fee rates prices a fill.
type TradeFillLiquidityVo string

const (
	TradeFillLiquidityMaker TradeFillLiquidityVo = "maker"
	TradeFillLiquidityTaker TradeFillLiquidityVo = "taker"
)

// TradeStatusVo has no planned state: a trade of either journal exists only once its first entry does.
type TradeStatusVo string

const (
	TradeStatusOpen     TradeStatusVo = "open"
	TradeStatusClosed   TradeStatusVo = "closed"
	TradeStatusReviewed TradeStatusVo = "reviewed"
)

// TradeLedgerFillVo is one fill as any journal's ledger reads it; Kind is always entry or exit, whatever the journal
// calls it.
type TradeLedgerFillVo struct {
	ID       uint
	Kind     ContractTradeFillKindVo
	FilledAt time.Time
	Price    decimal.Decimal
	Quantity decimal.Decimal
	Fee      decimal.Decimal
}

// TradeLedgerWordingVo is how a journal names its own entries and exits, so a ledger refusal reads in that journal's
// words.
type TradeLedgerWordingVo struct {
	Entry   string
	Exit    string
	Holding string
	Price   string
	// OverExitAdvice follows the refusal of an exit larger than what is held, such as how to reverse.
	OverExitAdvice  string
	ValidationError error
}

// TradeRulesWordingVo is how a journal words the rules both share, and the sentinels its refusals carry.
type TradeRulesWordingVo struct {
	// NoMoreFills is what a closed trade can no longer do.
	NoMoreFills string
	// SubmittedFills counts the fills of one submission.
	SubmittedFills string
	// RecordedFills names the fills already on the trade.
	RecordedFills   string
	ValidationError error
	LockedError     error
	Ledger          TradeLedgerWordingVo
}

// TradePriceFactsVo is what the market's prices said while a trade of either journal was held; each part may be missing
// and is then reported as such, never as zero.
type TradePriceFactsVo struct {
	LatestPrice    decimal.Decimal
	HasLatestPrice bool
	// ExtremesRequested is false where only a summary is wanted, so excursions are reported as not computed.
	ExtremesRequested bool
	PriceExtremes     kcandle.PriceExtremesVo
}

// TradeListFilterVo leaves Status, Symbol and Market blank and OpenedSince nil to mean no narrowing.
type TradeListFilterVo struct {
	Status      string
	Symbol      string
	Market      string
	OpenedSince *time.Time
	Limit       int
}

// TradeResultVo is what summing up closed trades needs from one trade of either journal.
type TradeResultVo struct {
	Symbol                  string
	OpenedAt                time.Time
	ClosedAt                time.Time
	NetProfit               decimal.Decimal
	RMultiple               *float64
	ReturnRate              *float64
	EntrySlippagePercentage *float64
	Direction               position.PositionDirectionVo
	FollowsTradingStrategy  bool
}

// IsWin is the one place a closed trade of either journal counts as a win: net profit above zero, as a replay's summary
// counts it.
func (t TradeResultVo) IsWin() bool {
	return t.NetProfit.IsPositive()
}

// TradeDistributionBarVo takes the figures above its lower bound, up to and including its upper one; the first and last
// bars of a distribution are open-ended.
type TradeDistributionBarVo struct {
	Label string
	Above float64
	UpTo  float64
}
