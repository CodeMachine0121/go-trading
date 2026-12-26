package tradejournal

import (
	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/position"
)

// TradeResultVo is what tallying wins needs from a closed trade of either journal.
type TradeResultVo struct {
	NetProfit               decimal.Decimal
	RMultiple               *float64
	ReturnRate              *float64
	EntrySlippagePercentage *float64
	Direction               position.PositionDirectionVo
	FollowsTradingStrategy  bool
}
