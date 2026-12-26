package tradejournal

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/position"
)

// TradeFillLiquidityVo decides which of the person's fee rates prices a fill.
type TradeFillLiquidityVo string

const (
	TradeFillLiquidityMaker TradeFillLiquidityVo = "maker"
	TradeFillLiquidityTaker TradeFillLiquidityVo = "taker"
)

// TradeLedgerFillVo is one fill as any journal's ledger reads it; Kind is always entry or exit, whatever the journal calls it.
type TradeLedgerFillVo struct {
	ID       uint
	Kind     ContractTradeFillKindVo
	FilledAt time.Time
	Price    decimal.Decimal
	Quantity decimal.Decimal
	Fee      decimal.Decimal
}

// TradeLedgerWordingVo is how a journal names its own entries and exits, so a ledger refusal reads in that journal's words.
type TradeLedgerWordingVo struct {
	Entry   string
	Exit    string
	Holding string
	Price   string
	// OverExitAdvice follows the refusal of an exit larger than what is held, such as how to reverse.
	OverExitAdvice  string
	ValidationError error
}

// TradeListFilterVo leaves Status, Symbol and Market blank and OpenedSince nil to mean no narrowing.
type TradeListFilterVo struct {
	Status      string
	Symbol      string
	Market      string
	OpenedSince *time.Time
	Limit       int
}

// TradeResultVo is what tallying wins needs from a closed trade of either journal.
type TradeResultVo struct {
	NetProfit               decimal.Decimal
	RMultiple               *float64
	ReturnRate              *float64
	EntrySlippagePercentage *float64
	Direction               position.PositionDirectionVo
	FollowsTradingStrategy  bool
}
