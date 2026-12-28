package autoorder

import "github.com/shopspring/decimal"

// AutoOrderBotVo is what carrying out auto orders needs to know about the bot that asked for them, and about one symbol
// it watches.
type AutoOrderBotVo struct {
	ID               uint
	OwnerID          uint
	Name             string
	IsRunning        bool
	AutoOrderEnabled bool
	// TriggerIntervalMinutes is how long an entry order may wait for its fill.
	TriggerIntervalMinutes           int
	EntrySlippageTolerancePercentage decimal.Decimal
	Symbol                           string
	// Position is what auto orders opened on the symbol; a symbol the bot does not watch holds nothing.
	Position AutoOrderPositionVo
}
