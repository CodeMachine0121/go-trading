package tradejournal

import (
	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/position"
)

const (
	outcomeUnavailableNoTradingSpecification = "noTradingSpecification"
	outcomeUnavailableNotComputed            = "notComputed"
)

// ContractTradeLiquidationDomain estimates at which price the venue would close what a contract trade still holds.
type ContractTradeLiquidationDomain struct {
	ledger          TradeLedgerDomain
	direction       position.PositionDirectionVo
	leverage        decimal.Decimal
	tradingRules    position.ContractTradingRulesDomain
	rulesRequested  bool
	hasTradingRules bool
}

// NewContractTradeLiquidationDomain has no trading rules yet, so until WithTradingRules it answers not computed.
func NewContractTradeLiquidationDomain(
	ledger TradeLedgerDomain, direction position.PositionDirectionVo, leverage decimal.Decimal,
) ContractTradeLiquidationDomain {
	return ContractTradeLiquidationDomain{ledger: ledger, direction: direction, leverage: leverage}
}

// WithTradingRules has hasTradingRules false when the symbol has no specification yet.
func (liquidationDomain ContractTradeLiquidationDomain) WithTradingRules(
	tradingRules position.ContractTradingRulesDomain, hasTradingRules bool,
) ContractTradeLiquidationDomain {
	liquidationDomain.tradingRules = tradingRules
	liquidationDomain.rulesRequested = true
	liquidationDomain.hasTradingRules = hasTradingRules

	return liquidationDomain
}

// Estimate uses the replay's isolated-margin formula on what is still held, so the journal and the replay never disagree.
func (liquidationDomain ContractTradeLiquidationDomain) Estimate(isHeld bool) ContractTradeLiquidationDto {
	switch {
	case !isHeld:
		return ContractTradeLiquidationDto{UnavailableReason: outcomeUnavailableNotOpen}
	case !liquidationDomain.rulesRequested:
		return ContractTradeLiquidationDto{UnavailableReason: outcomeUnavailableNotComputed}
	case !liquidationDomain.hasTradingRules:
		return ContractTradeLiquidationDto{UnavailableReason: outcomeUnavailableNoTradingSpecification}
	}

	averageEntryPrice := liquidationDomain.ledger.AverageEntryPrice()
	openQuantity := liquidationDomain.ledger.Position()
	liquidationPrice := position.NewHeldContractPositionDomain(
		liquidationDomain.direction, averageEntryPrice, openQuantity, liquidationDomain.leverage,
		liquidationDomain.tradingRules.TierFor(averageEntryPrice.Mul(openQuantity))).LiquidationPrice()
	if !liquidationPrice.IsPositive() {
		return ContractTradeLiquidationDto{Available: true, CannotBeLiquidated: true}
	}

	return ContractTradeLiquidationDto{
		Available: true,
		Price:     liquidationDomain.tradingRules.RoundedToTick(liquidationPrice),
	}
}
