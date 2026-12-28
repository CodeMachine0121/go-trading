package autoorder

import (
	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/position"
)

// AutoOrderPositionVo is the part of a contract position a bot opened itself and has not closed; an empty Direction is
// flat.
type AutoOrderPositionVo struct {
	Direction position.TargetPositionVo
	Quantity  decimal.Decimal
	// StopLossClientID and TakeProfitClientID name the protective orders guarding it, empty when none was placed.
	StopLossClientID   string
	TakeProfitClientID string
}

// ContractExchangePositionVo is what the account holds on one contract at the venue, whoever opened it.
type ContractExchangePositionVo struct {
	LongQuantity  decimal.Decimal
	ShortQuantity decimal.Decimal
}
