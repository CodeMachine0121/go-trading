package tradejournal

import (
	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/position"
)

const (
	rMultipleUnavailableNoStopLoss  = "noStopLoss"
	outcomeUnavailableNotOpen       = "notOpen"
	outcomeUnavailableNoLatestPrice = "noLatestPrice"
)

// TradeOutcomeDomain works out the part of a trade's outcome that both journals read alike.
type TradeOutcomeDomain struct {
	ledger      TradeLedgerDomain
	direction   position.PositionDirectionVo
	isHeld      bool
	plannedRisk PlannedRiskDomain
	facts       TradePriceFactsVo
}

func NewTradeOutcomeDomain(
	ledger TradeLedgerDomain, direction position.PositionDirectionVo, isHeld bool,
	plannedStopLossPrice decimal.NullDecimal, facts TradePriceFactsVo,
) TradeOutcomeDomain {
	return TradeOutcomeDomain{
		ledger:      ledger,
		direction:   direction,
		isHeld:      isHeld,
		plannedRisk: NewPlannedRiskDomain(ledger.AverageEntryPrice(), ledger.EnteredQuantity(), plannedStopLossPrice),
		facts:       facts,
	}
}

func (t TradeOutcomeDomain) GrossProfit() decimal.Decimal {
	return t.ledger.GrossProfit(t.direction)
}

func (t TradeOutcomeDomain) PlannedRisk() decimal.NullDecimal {
	return t.plannedRisk.Value()
}

func (t TradeOutcomeDomain) RMultipleOf(netProfit decimal.Decimal) *float64 {
	return t.plannedRisk.RMultipleOf(netProfit)
}

// RMultipleUnavailableReason is blank when a planned stop was given.
func (t TradeOutcomeDomain) RMultipleUnavailableReason() string {
	if !t.plannedRisk.Value().Valid {
		return rMultipleUnavailableNoStopLoss
	}

	return ""
}

func (t TradeOutcomeDomain) FloatingProfit() TradeFloatingDto {
	if !t.isHeld {
		return TradeFloatingDto{UnavailableReason: outcomeUnavailableNotOpen}
	}
	if !t.facts.HasLatestPrice {
		return TradeFloatingDto{UnavailableReason: outcomeUnavailableNoLatestPrice}
	}

	return TradeFloatingDto{
		Available: true,
		Price:     t.facts.LatestPrice,
		Amount:    t.ledger.OpenProfitAt(t.direction, t.facts.LatestPrice),
	}
}

// EntrySlippagePercentage is positive when the entry was worse than the bot's reference price: paying more on a long,
// receiving less on a short. It is nil without a reference price.
func (t TradeOutcomeDomain) EntrySlippagePercentage(referencePrice decimal.NullDecimal) *float64 {
	if !referencePrice.Valid || !referencePrice.Decimal.IsPositive() {
		return nil
	}

	difference := t.ledger.AverageEntryPrice().Sub(referencePrice.Decimal)
	if t.direction == position.PositionDirectionShort {
		difference = difference.Neg()
	}
	slippagePercentage := difference.Div(referencePrice.Decimal).Mul(tradeJournalHundredPercent).InexactFloat64()

	return &slippagePercentage
}

func (t TradeOutcomeDomain) Excursion() TradeExcursionDto {
	return NewTradeExcursionDomain(t.ledger, t.direction, t.plannedRisk).
		ExcursionFor(t.facts.ExtremesRequested, t.facts.PriceExtremes)
}

// ProfitCaptureRate is the share of the best the market offered that the trade kept. Only a finished trade has one;
// while held, the realised part is not the trade's result.
func (t TradeOutcomeDomain) ProfitCaptureRate() *float64 {
	excursion := t.Excursion()
	if t.isHeld || !excursion.Available || !excursion.FavorableProfit.IsPositive() {
		return nil
	}

	profitCaptureRate := t.GrossProfit().Div(excursion.FavorableProfit).InexactFloat64()

	return &profitCaptureRate
}
