package position

import (
	"time"

	"github.com/shopspring/decimal"
)

// ContractClosedTradeVo is one finished contract round trip; Profit is net of both charges and funding.
type ContractClosedTradeVo struct {
	Direction  PositionDirectionVo
	EntryTime  time.Time
	EntryPrice decimal.Decimal
	ExitTime   time.Time
	ExitPrice  decimal.Decimal
	Leverage   decimal.Decimal
	Quantity   decimal.Decimal
	Margin     decimal.Decimal
	EntryCost  decimal.Decimal
	ExitCost   decimal.Decimal
	FundingFee decimal.Decimal
	Profit     decimal.Decimal
	ExitReason TradeExitReasonVo
}

func (c ContractClosedTradeVo) IsWin() bool {
	return c.Profit.IsPositive()
}

func (c ContractClosedTradeVo) ToDto() ContractClosedTradeDto {
	return ContractClosedTradeDto{
		Direction:  string(c.Direction),
		EntryTime:  c.EntryTime.UTC(),
		EntryPrice: c.EntryPrice,
		ExitTime:   c.ExitTime.UTC(),
		ExitPrice:  c.ExitPrice,
		Leverage:   c.Leverage,
		Quantity:   c.Quantity,
		Margin:     c.Margin,
		EntryCost:  c.EntryCost,
		ExitCost:   c.ExitCost,
		FundingFee: c.FundingFee,
		Profit:     c.Profit,
		ExitReason: string(c.ExitReason),
	}
}

// ToOutcomeVo adds back both charges and the funding, since funding is reported separately from trading charges.
func (c ContractClosedTradeVo) ToOutcomeVo() TradeOutcomeVo {
	transactionCost := c.EntryCost.Add(c.ExitCost)

	return TradeOutcomeVo{
		NetProfit: c.Profit,
		GrossProfit: c.Profit.Add(transactionCost).
			Add(c.FundingFee),
		TransactionCost: transactionCost,
		EntryTime:       c.EntryTime,
		ExitTime:        c.ExitTime,
	}
}

// ContractOpeningOutcomeVo is what became of an attempt to open a position in a replay.
type ContractOpeningOutcomeVo string

const (
	ContractOpeningOpened ContractOpeningOutcomeVo = "opened"
	// ContractOpeningUnaffordable is an opening the cash could not cover (margin plus entry charge); the replay stays
	// flat.
	ContractOpeningUnaffordable ContractOpeningOutcomeVo = "unaffordable"
	// ContractOpeningBlockedByTradingRules is an opening the venue would refuse; it is counted so a never-trading
	// replay is not mistaken for a cautious one.
	ContractOpeningBlockedByTradingRules ContractOpeningOutcomeVo = "blockedByTradingRules"
)

// ContractOrderRefusalReasonVo is which rule of the venue an order breaks.
type ContractOrderRefusalReasonVo string

const (
	// ContractOrderRefusalBelowMinimumQuantity applies after the quantity is stepped down.
	ContractOrderRefusalBelowMinimumQuantity ContractOrderRefusalReasonVo = "belowMinimumQuantity"
	ContractOrderRefusalBelowMinimumNotional ContractOrderRefusalReasonVo = "belowMinimumNotional"
	ContractOrderRefusalAboveTierLeverage    ContractOrderRefusalReasonVo = "aboveTierLeverage"
)

// ContractOrderRefusalVo is why the venue would refuse an order, with the figures involved; see
// ContractTradingRulesDomain.RefusalFor.
type ContractOrderRefusalVo struct {
	Reason              ContractOrderRefusalReasonVo
	Quantity            decimal.Decimal
	MinimumQuantity     decimal.Decimal
	Notional            decimal.Decimal
	MinimumNotional     decimal.Decimal
	TierMaximumLeverage int
}

func (c ContractOrderRefusalVo) ToDto() ContractOrderRefusalDto {
	return ContractOrderRefusalDto{
		Reason:              string(c.Reason),
		Quantity:            c.Quantity,
		MinimumQuantity:     c.MinimumQuantity,
		Notional:            c.Notional,
		MinimumNotional:     c.MinimumNotional,
		TierMaximumLeverage: c.TierMaximumLeverage,
	}
}

// ContractTradingModeVo is what buy and sell mean on a contract account; see ContractTradingModeDomain.
type ContractTradingModeVo string

const (
	// ContractTradingModeLongShort opens either way and reverses on the same bar.
	ContractTradingModeLongShort ContractTradingModeVo = "longShort"
	// ContractTradingModeLongOnly holds only longs: a sell closes one.
	ContractTradingModeLongOnly ContractTradingModeVo = "longOnly"
	// ContractTradingModeShortOnly holds only shorts: a buy closes one.
	ContractTradingModeShortOnly ContractTradingModeVo = "shortOnly"
)

// TradingDirections are the directions this mode faces, long first; blank reads as long-short, the mode nothing said
// means.
func (c ContractTradingModeVo) TradingDirections() []TradingDirectionVo {
	switch c {
	case ContractTradingModeLongOnly:
		return []TradingDirectionVo{TradingDirectionLong}
	case ContractTradingModeShortOnly:
		return []TradingDirectionVo{TradingDirectionShort}
	default:
		return []TradingDirectionVo{TradingDirectionLong, TradingDirectionShort}
	}
}
