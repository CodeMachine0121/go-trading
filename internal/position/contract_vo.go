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

func (contractClosedTradeVo ContractClosedTradeVo) IsWin() bool {
	return contractClosedTradeVo.Profit.IsPositive()
}

func (contractClosedTradeVo ContractClosedTradeVo) ToDto() ContractClosedTradeDto {
	return ContractClosedTradeDto{
		Direction:  string(contractClosedTradeVo.Direction),
		EntryTime:  contractClosedTradeVo.EntryTime.UTC(),
		EntryPrice: contractClosedTradeVo.EntryPrice,
		ExitTime:   contractClosedTradeVo.ExitTime.UTC(),
		ExitPrice:  contractClosedTradeVo.ExitPrice,
		Leverage:   contractClosedTradeVo.Leverage,
		Quantity:   contractClosedTradeVo.Quantity,
		Margin:     contractClosedTradeVo.Margin,
		EntryCost:  contractClosedTradeVo.EntryCost,
		ExitCost:   contractClosedTradeVo.ExitCost,
		FundingFee: contractClosedTradeVo.FundingFee,
		Profit:     contractClosedTradeVo.Profit,
		ExitReason: string(contractClosedTradeVo.ExitReason),
	}
}

// ToOutcomeVo adds back both charges and the funding, since funding is reported separately from trading charges.
func (contractClosedTradeVo ContractClosedTradeVo) ToOutcomeVo() TradeOutcomeVo {
	transactionCost := contractClosedTradeVo.EntryCost.Add(contractClosedTradeVo.ExitCost)

	return TradeOutcomeVo{
		NetProfit: contractClosedTradeVo.Profit,
		GrossProfit: contractClosedTradeVo.Profit.Add(transactionCost).
			Add(contractClosedTradeVo.FundingFee),
		TransactionCost: transactionCost,
		EntryTime:       contractClosedTradeVo.EntryTime,
		ExitTime:        contractClosedTradeVo.ExitTime,
	}
}

type ContractOpeningOutcomeVo string

const (
	ContractOpeningOpened ContractOpeningOutcomeVo = "opened"
	// ContractOpeningUnaffordable is an opening the cash could not cover (margin plus entry charge); the replay stays flat.
	ContractOpeningUnaffordable ContractOpeningOutcomeVo = "unaffordable"
	// ContractOpeningBlockedByTradingRules is an opening the venue would refuse; it is counted so a never-trading replay is not mistaken for a cautious one.
	ContractOpeningBlockedByTradingRules ContractOpeningOutcomeVo = "blockedByTradingRules"
)

type ContractOrderRefusalReasonVo string

const (
	// ContractOrderRefusalBelowMinimumQuantity applies after the quantity is stepped down.
	ContractOrderRefusalBelowMinimumQuantity ContractOrderRefusalReasonVo = "belowMinimumQuantity"
	ContractOrderRefusalBelowMinimumNotional ContractOrderRefusalReasonVo = "belowMinimumNotional"
	ContractOrderRefusalAboveTierLeverage    ContractOrderRefusalReasonVo = "aboveTierLeverage"
)

// ContractOrderRefusalVo is why the venue would refuse an order, with the figures involved; see ContractTradingRulesDomain.RefusalFor.
type ContractOrderRefusalVo struct {
	Reason              ContractOrderRefusalReasonVo
	Quantity            decimal.Decimal
	MinimumQuantity     decimal.Decimal
	Notional            decimal.Decimal
	MinimumNotional     decimal.Decimal
	TierMaximumLeverage int
}

func (contractOrderRefusalVo ContractOrderRefusalVo) ToDto() ContractOrderRefusalDto {
	return ContractOrderRefusalDto{
		Reason:              string(contractOrderRefusalVo.Reason),
		Quantity:            contractOrderRefusalVo.Quantity,
		MinimumQuantity:     contractOrderRefusalVo.MinimumQuantity,
		Notional:            contractOrderRefusalVo.Notional,
		MinimumNotional:     contractOrderRefusalVo.MinimumNotional,
		TierMaximumLeverage: contractOrderRefusalVo.TierMaximumLeverage,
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

// TradingDirections are the directions this mode faces, long first; blank reads as long-short, the mode nothing said means.
func (contractTradingModeVo ContractTradingModeVo) TradingDirections() []TradingDirectionVo {
	switch contractTradingModeVo {
	case ContractTradingModeLongOnly:
		return []TradingDirectionVo{TradingDirectionLong}
	case ContractTradingModeShortOnly:
		return []TradingDirectionVo{TradingDirectionShort}
	default:
		return []TradingDirectionVo{TradingDirectionLong, TradingDirectionShort}
	}
}
