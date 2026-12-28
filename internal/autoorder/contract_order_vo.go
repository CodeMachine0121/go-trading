package autoorder

import "github.com/shopspring/decimal"

// ContractOrderFailureVo is how the venue answered one contract trading call; the empty value means it did what was
// asked.
type ContractOrderFailureVo string

const (
	ContractOrderFailureNone ContractOrderFailureVo = ""
	// ContractOrderFailureKeyRejected may also mean the key lacks contract trading; the caller asks again to tell the
	// two apart.
	ContractOrderFailureKeyRejected           ContractOrderFailureVo = "keyRejected"
	ContractOrderFailureNoContractPermission  ContractOrderFailureVo = "noContractPermission"
	ContractOrderFailureInsufficientBalance   ContractOrderFailureVo = "insufficientBalance"
	ContractOrderFailureVenueRefused          ContractOrderFailureVo = "venueRefused"
	ContractOrderFailureAccountSettingRefused ContractOrderFailureVo = "accountSettingRefused"
	// ContractOrderFailureOtherRefusal is a refusal the venue gave in words this system does not recognise.
	ContractOrderFailureOtherRefusal ContractOrderFailureVo = "otherRefusal"
	// ContractOrderFailureNotFound answers a lookup for an order the venue has no record of.
	ContractOrderFailureNotFound ContractOrderFailureVo = "notFound"
	// ContractOrderFailureUncertain means the request may have reached the venue; whatever it asked for may have
	// happened.
	ContractOrderFailureUncertain ContractOrderFailureVo = "uncertain"
)

// ContractOrderCallVo is the venue's answer to one call; ExchangeMessage is the venue's own words, kept so an
// unrecognised refusal can be passed on unchanged.
type ContractOrderCallVo struct {
	Failure         ContractOrderFailureVo
	ExchangeMessage string
}

// ContractOrderSideVo is the venue's buy or sell side of one order.
type ContractOrderSideVo string

const (
	ContractOrderSideBuy  ContractOrderSideVo = "BUY"
	ContractOrderSideSell ContractOrderSideVo = "SELL"
)

// ContractOrderProgressVo is where an order stands at the venue: still working, fully filled, or ended without filling
// everything.
type ContractOrderProgressVo string

const (
	ContractOrderWorking ContractOrderProgressVo = "working"
	ContractOrderFilled  ContractOrderProgressVo = "filled"
	// ContractOrderEnded covers cancelled, expired and rejected; whatever it executed before ending stays executed.
	ContractOrderEnded ContractOrderProgressVo = "ended"
)

// ContractOrderStateVo is an order as the venue last reported it; AveragePrice means nothing while ExecutedQuantity is
// zero.
type ContractOrderStateVo struct {
	ExchangeOrderID  string
	Progress         ContractOrderProgressVo
	ExecutedQuantity decimal.Decimal
	AveragePrice     decimal.Decimal
}

// ContractOrderFillVo is how much of a market order was executed and at what average price.
type ContractOrderFillVo struct {
	ExecutedQuantity decimal.Decimal
	AveragePrice     decimal.Decimal
}

// ContractEntryStatusVo is how an auto order's entry order has gone; empty until one is placed.
type ContractEntryStatusVo string

const (
	ContractEntryWorking         ContractEntryStatusVo = "working"
	ContractEntryFilled          ContractEntryStatusVo = "filled"
	ContractEntryPartiallyFilled ContractEntryStatusVo = "partiallyFilled"
	ContractEntryUnfilled        ContractEntryStatusVo = "unfilled"
)

// ContractLimitOrderVo is one limit order resting until cancelled; ClientOrderID is fixed per step so a resend can be
// recognised as the same order.
type ContractLimitOrderVo struct {
	Symbol        string
	Side          ContractOrderSideVo
	Quantity      decimal.Decimal
	Price         decimal.Decimal
	ClientOrderID string
}

// ContractMarketOrderVo is one market order; ClientOrderID is fixed per step so a resend can be recognised as the same
// order.
type ContractMarketOrderVo struct {
	Symbol        string
	Side          ContractOrderSideVo
	Quantity      decimal.Decimal
	ReduceOnly    bool
	ClientOrderID string
}

// ContractProtectiveOrderKindVo is which side of an open position a protective order guards.
type ContractProtectiveOrderKindVo string

const (
	ContractProtectiveOrderStopLoss   ContractProtectiveOrderKindVo = "stopLoss"
	ContractProtectiveOrderTakeProfit ContractProtectiveOrderKindVo = "takeProfit"
)

// ContractProtectiveOrderVo closes Quantity at market once the mark price reaches TriggerPrice, and never opens the
// other way.
type ContractProtectiveOrderVo struct {
	Symbol        string
	Side          ContractOrderSideVo
	Kind          ContractProtectiveOrderKindVo
	TriggerPrice  decimal.Decimal
	Quantity      decimal.Decimal
	ClientOrderID string
}
