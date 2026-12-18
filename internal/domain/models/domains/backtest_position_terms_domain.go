package domains

import (
	"time"

	"github.com/shopspring/decimal"
)

// BacktestPositionTermsDomain bundles sizing, transaction costs and exit levels to answer one question: open a position here with this much cash.
// Its zero value stakes everything, pays nothing and simulates no exits; new terms (e.g. minimum fees) belong here and in OpenFor.
type BacktestPositionTermsDomain struct {
	sizing           PositionSizingDomain
	exitLevels       BacktestExitLevelsDomain
	transactionCosts BacktestTransactionCostsDomain
	slippage         BacktestSlippageDomain
}

// NewBacktestPositionTermsDomain validates nothing; each part validated itself when built.
func NewBacktestPositionTermsDomain(
	sizing PositionSizingDomain,
	exitLevels BacktestExitLevelsDomain,
	transactionCosts BacktestTransactionCostsDomain,
	slippage BacktestSlippageDomain,
) BacktestPositionTermsDomain {
	return BacktestPositionTermsDomain{
		sizing:           sizing,
		exitLevels:       exitLevels,
		transactionCosts: transactionCosts,
		slippage:         slippage,
	}
}

// NeverOpensAnything reports terms that could never open a position, so validation can refuse them upfront.
func (backtestPositionTermsDomain BacktestPositionTermsDomain) NeverOpensAnything() bool {
	return backtestPositionTermsDomain.sizing.NeverStakesUnder(
		backtestPositionTermsDomain.transactionCosts)
}

// OpenFor buys at the fill price moved by slippage, so units and exit levels are measured from what was actually paid.
// It returns false when the cash cannot cover a stake or the price is zero; the replay just carries on.
func (backtestPositionTermsDomain BacktestPositionTermsDomain) OpenFor(
	entryTime time.Time,
	fillPrice decimal.Decimal,
	availableCash decimal.Decimal,
) (BacktestPositionDomain, bool) {
	stake, canStake := backtestPositionTermsDomain.sizing.StakeFor(
		availableCash, backtestPositionTermsDomain.transactionCosts)
	if !canStake {
		return BacktestPositionDomain{}, false
	}

	return newBacktestPositionDomain(
		entryTime, backtestPositionTermsDomain.slippage.BuyingAt(fillPrice), stake,
		backtestPositionTermsDomain.exitLevels,
		backtestPositionTermsDomain.transactionCosts,
		backtestPositionTermsDomain.slippage)
}

// BuyAndHold builds the summary's benchmark under these terms' entry cost and slippage; sizing and exit levels do not apply to it.
func (backtestPositionTermsDomain BacktestPositionTermsDomain) BuyAndHold(
	initialCapital decimal.Decimal,
) *BacktestBuyAndHoldDomain {
	return newBacktestBuyAndHoldDomain(
		initialCapital,
		backtestPositionTermsDomain.transactionCosts,
		backtestPositionTermsDomain.slippage)
}
