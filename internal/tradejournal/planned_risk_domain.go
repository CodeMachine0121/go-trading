package tradejournal

import (
	"github.com/shopspring/decimal"
)

// PlannedRiskDomain is what the trade stood to lose at its planned stop, the unit every R multiple is measured in.
type PlannedRiskDomain struct {
	risk decimal.NullDecimal
}

// NewPlannedRiskDomain has no risk without a planned stop.
func NewPlannedRiskDomain(
	averageEntryPrice decimal.Decimal, enteredQuantity decimal.Decimal, plannedStopLossPrice decimal.NullDecimal,
) PlannedRiskDomain {
	if !plannedStopLossPrice.Valid {
		return PlannedRiskDomain{}
	}

	distance := averageEntryPrice.Sub(plannedStopLossPrice.Decimal).Abs()

	return PlannedRiskDomain{risk: decimal.NullDecimal{Decimal: distance.Mul(enteredQuantity), Valid: true}}
}

func (p PlannedRiskDomain) Value() decimal.NullDecimal {
	return p.risk
}

// RMultipleOf is nil without a positive risk, since there is then no unit to measure in.
func (p PlannedRiskDomain) RMultipleOf(profit decimal.Decimal) *float64 {
	if !p.risk.Valid || !p.risk.Decimal.IsPositive() {
		return nil
	}

	rMultiple := profit.Div(p.risk.Decimal).InexactFloat64()

	return &rMultiple
}
