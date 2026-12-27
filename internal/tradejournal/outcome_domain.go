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

func (outcomeDomain TradeOutcomeDomain) GrossProfit() decimal.Decimal {
	return outcomeDomain.ledger.GrossProfit(outcomeDomain.direction)
}

func (outcomeDomain TradeOutcomeDomain) PlannedRisk() decimal.NullDecimal {
	return outcomeDomain.plannedRisk.Value()
}

func (outcomeDomain TradeOutcomeDomain) RMultipleOf(netProfit decimal.Decimal) *float64 {
	return outcomeDomain.plannedRisk.RMultipleOf(netProfit)
}

// RMultipleUnavailableReason is blank when a planned stop was given.
func (outcomeDomain TradeOutcomeDomain) RMultipleUnavailableReason() string {
	if !outcomeDomain.plannedRisk.Value().Valid {
		return rMultipleUnavailableNoStopLoss
	}

	return ""
}

func (outcomeDomain TradeOutcomeDomain) FloatingProfit() TradeFloatingDto {
	if !outcomeDomain.isHeld {
		return TradeFloatingDto{UnavailableReason: outcomeUnavailableNotOpen}
	}
	if !outcomeDomain.facts.HasLatestPrice {
		return TradeFloatingDto{UnavailableReason: outcomeUnavailableNoLatestPrice}
	}

	return TradeFloatingDto{
		Available: true,
		Price:     outcomeDomain.facts.LatestPrice,
		Amount:    outcomeDomain.ledger.OpenProfitAt(outcomeDomain.direction, outcomeDomain.facts.LatestPrice),
	}
}

// EntrySlippagePercentage is positive when the entry was worse than the bot's reference price: paying more on a long,
// receiving less on a short. It is nil without a reference price.
func (outcomeDomain TradeOutcomeDomain) EntrySlippagePercentage(referencePrice decimal.NullDecimal) *float64 {
	if !referencePrice.Valid || !referencePrice.Decimal.IsPositive() {
		return nil
	}

	difference := outcomeDomain.ledger.AverageEntryPrice().Sub(referencePrice.Decimal)
	if outcomeDomain.direction == position.PositionDirectionShort {
		difference = difference.Neg()
	}
	slippagePercentage := difference.Div(referencePrice.Decimal).Mul(tradeJournalHundredPercent).InexactFloat64()

	return &slippagePercentage
}

func (outcomeDomain TradeOutcomeDomain) Excursion() TradeExcursionDto {
	return NewTradeExcursionDomain(outcomeDomain.ledger, outcomeDomain.direction, outcomeDomain.plannedRisk).
		ExcursionFor(outcomeDomain.facts.ExtremesRequested, outcomeDomain.facts.PriceExtremes)
}

// ProfitCaptureRate is the share of the best the market offered that the trade kept. Only a finished trade has one; while
// held, the realised part is not the trade's result.
func (outcomeDomain TradeOutcomeDomain) ProfitCaptureRate() *float64 {
	excursion := outcomeDomain.Excursion()
	if outcomeDomain.isHeld || !excursion.Available || !excursion.FavorableProfit.IsPositive() {
		return nil
	}

	profitCaptureRate := outcomeDomain.GrossProfit().Div(excursion.FavorableProfit).InexactFloat64()

	return &profitCaptureRate
}
