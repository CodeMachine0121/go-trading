package position

import (
	"time"

	"github.com/shopspring/decimal"
)

// ContractClosedTradeDto is one contract position a replay opened and closed, with what it cost and brought in.
type ContractClosedTradeDto struct {
	Direction  string          `json:"direction"`
	EntryTime  time.Time       `json:"entryTime"`
	EntryPrice decimal.Decimal `json:"entryPrice"`
	ExitTime   time.Time       `json:"exitTime"`
	ExitPrice  decimal.Decimal `json:"exitPrice"`
	Leverage   decimal.Decimal `json:"leverage"`
	Quantity   decimal.Decimal `json:"quantity"`
	// Margin is the collateral taken to open the position; notional is Quantity × EntryPrice.
	Margin    decimal.Decimal `json:"margin"`
	EntryCost decimal.Decimal `json:"entryCost"`
	ExitCost  decimal.Decimal `json:"exitCost"`
	// FundingFee is net paid; negative means it was paid funding.
	FundingFee decimal.Decimal `json:"fundingFee"`
	// Profit is net of both charges and funding.
	Profit     decimal.Decimal `json:"profit"`
	ExitReason string          `json:"exitReason"`
}

// ContractOrderRefusalDto Reason is belowMinimumQuantity, belowMinimumNotional or
// aboveTierLeverage.
type ContractOrderRefusalDto struct {
	Reason              string
	Quantity            decimal.Decimal
	MinimumQuantity     decimal.Decimal
	Notional            decimal.Decimal
	MinimumNotional     decimal.Decimal
	TierMaximumLeverage int
}

// MaintenanceMarginBasisDto says how far a replay's liquidation prices can be trusted.
type MaintenanceMarginBasisDto struct {
	// Kind is "tiers" for the full ladder, or "smallestTier" when none existed, which places
	// large positions' liquidation price too far away.
	Kind string `json:"kind"`
	// ConfirmedAt shows when the ladder was confirmed, since ladders have no history and old
	// replays use today's; nil for smallestTier.
	ConfirmedAt *time.Time `json:"confirmedAt"`
}
