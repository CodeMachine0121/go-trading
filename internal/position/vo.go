package position

import (
	"time"

	"github.com/shopspring/decimal"
)

// ClosedTradeVo is one finished round trip.
type ClosedTradeVo struct {
	Direction  PositionDirectionVo
	EntryTime  time.Time
	EntryPrice decimal.Decimal
	ExitTime   time.Time
	ExitPrice  decimal.Decimal
	Stake      decimal.Decimal
	// EntryCost and ExitCost are the trading charges at each end, zero when no rates were given.
	EntryCost decimal.Decimal
	ExitCost  decimal.Decimal
	// Profit is net of both charges so the win rate cannot count a trade that lost to fees as a win.
	Profit decimal.Decimal
	// ExitReason is always signal when no exit distances were given.
	ExitReason TradeExitReasonVo
}

// IsWin reports a strictly positive net profit; breaking even or losing to fees is not a win.
func (closedTradeVo ClosedTradeVo) IsWin() bool {
	return closedTradeVo.Profit.IsPositive()
}

func (closedTradeVo ClosedTradeVo) ToDto() ClosedTradeDto {
	return ClosedTradeDto{
		Direction:  string(closedTradeVo.Direction),
		EntryTime:  closedTradeVo.EntryTime.UTC(),
		EntryPrice: closedTradeVo.EntryPrice,
		ExitTime:   closedTradeVo.ExitTime.UTC(),
		ExitPrice:  closedTradeVo.ExitPrice,
		Stake:      closedTradeVo.Stake,
		EntryCost:  closedTradeVo.EntryCost,
		ExitCost:   closedTradeVo.ExitCost,
		Profit:     closedTradeVo.Profit,
		ExitReason: string(closedTradeVo.ExitReason),
	}
}

// ToOutcomeVo adds both charges back to the net profit for the trade statistics.
func (closedTradeVo ClosedTradeVo) ToOutcomeVo() TradeOutcomeVo {
	transactionCost := closedTradeVo.EntryCost.Add(closedTradeVo.ExitCost)

	return TradeOutcomeVo{
		NetProfit:       closedTradeVo.Profit,
		GrossProfit:     closedTradeVo.Profit.Add(transactionCost),
		TransactionCost: transactionCost,
		EntryTime:       closedTradeVo.EntryTime,
		ExitTime:        closedTradeVo.ExitTime,
	}
}

// ExitPricesVo is a position's exit prices, fixed at entry; each has its own presence flag because a 100% stop legitimately prices at zero.
type ExitPricesVo struct {
	// StopLossPrice sits below the entry because a spot position is only ever long.
	StopLossPrice   decimal.Decimal
	HasStopLoss     bool
	TakeProfitPrice decimal.Decimal
	HasTakeProfit   bool
}

// PositionDirectionVo is which way a position faces; spot replays only ever go long. See BacktestPositionDomain.
type PositionDirectionVo string

const (
	PositionDirectionLong PositionDirectionVo = "long"
	// PositionDirectionShort is only opened by contract replays.
	PositionDirectionShort PositionDirectionVo = "short"
)

// TradeExitReasonVo is how one finished round trip ended, recorded per trade.
type TradeExitReasonVo string

const (
	// TradeExitReasonSignal is the only reason in a replay given no exit distances.
	TradeExitReasonSignal     TradeExitReasonVo = "signal"
	TradeExitReasonStopLoss   TradeExitReasonVo = "stopLoss"
	TradeExitReasonTakeProfit TradeExitReasonVo = "takeProfit"
	// TradeExitReasonLiquidation is the mark price reaching the maintenance margin level; contract replays only.
	TradeExitReasonLiquidation TradeExitReasonVo = "liquidation"
)

// TradeOutcomeVo is the common shape spot and contract trades turn into so statistics are computed once.
type TradeOutcomeVo struct {
	NetProfit decimal.Decimal
	// GrossProfit is before trading charges.
	GrossProfit decimal.Decimal
	// TransactionCost is both trading charges; funding is not included.
	TransactionCost decimal.Decimal
	EntryTime       time.Time
	ExitTime        time.Time
}

// TradingDirectionVo is one direction a contract bot may face; a bot picks one or both.
type TradingDirectionVo string

const (
	TradingDirectionLong  TradingDirectionVo = "long"
	TradingDirectionShort TradingDirectionVo = "short"
)
