package tradejournal

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

// ContractTradeFillKindVo is whether a fill enlarges or reduces the position; it is stored, so its values never change.
type ContractTradeFillKindVo string

const (
	ContractTradeFillKindEntry ContractTradeFillKindVo = "entry"
	ContractTradeFillKindExit  ContractTradeFillKindVo = "exit"
)

// ContractTradeMarketFactsVo is what the market said while a trade was held; each part may be missing and is then
// reported as such, never as zero.
type ContractTradeMarketFactsVo struct {
	// FundingSettlements are the settlements inside the holding window, earliest first.
	FundingSettlements []FundingSettlementVo
	// FundingSettlementDue is true when at least one settlement time falls inside the holding window.
	FundingSettlementDue bool
	LatestPrice          decimal.Decimal
	HasLatestPrice       bool
	// ExtremesRequested is false where only a summary is wanted, so excursions are reported as not computed.
	ExtremesRequested bool
	PriceExtremes     kcandle.PriceExtremesVo
}

// ToPriceFacts leaves out the funding, which only contracts have.
func (c ContractTradeMarketFactsVo) ToPriceFacts() TradePriceFactsVo {
	return TradePriceFactsVo{
		LatestPrice:       c.LatestPrice,
		HasLatestPrice:    c.HasLatestPrice,
		ExtremesRequested: c.ExtremesRequested,
		PriceExtremes:     c.PriceExtremes,
	}
}

// FundingSettlementVo is one settlement the position was held through.
type FundingSettlementVo struct {
	SettlementTime time.Time
	FundingRate    decimal.Decimal
	// MarkPrice is null for the venue's earliest settlements.
	MarkPrice decimal.NullDecimal
}
