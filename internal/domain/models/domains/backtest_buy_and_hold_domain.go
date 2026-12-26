package domains

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

// BacktestBuyAndHoldDomain is the summary's benchmark: it stakes everything long at the first fill the replay offers, holds to the end, and values each bar at its close.
// It ignores sizing, trading mode, leverage, funding and liquidation; only the entry cost and the replay's slippage apply, and the pending exit cost is not deducted.
type BacktestBuyAndHoldDomain struct {
	initialCapital   decimal.Decimal
	transactionCosts position.BacktestTransactionCostsDomain
	slippage         position.BacktestSlippageDomain
	isHolding        bool
	// remainingCash is the whole capital until the buy, then only what the truncated stake left over.
	remainingCash decimal.Decimal
	stake         decimal.Decimal
	entryPrice    decimal.Decimal
	equityCurve   *BacktestEquityCurveDomain
}

// NewBacktestBuyAndHoldDomain takes the entry cost and slippage of the replay's own position terms; a contract's entry cost is not scaled by leverage.
func NewBacktestBuyAndHoldDomain(
	initialCapital decimal.Decimal,
	transactionCosts position.BacktestTransactionCostsDomain,
	slippage position.BacktestSlippageDomain,
) *BacktestBuyAndHoldDomain {
	return &BacktestBuyAndHoldDomain{
		initialCapital:   initialCapital,
		transactionCosts: transactionCosts,
		slippage:         slippage,
		remainingCash:    initialCapital,
		equityCurve:      NewBacktestEquityCurveDomain(initialCapital),
	}
}

// FillAt is called beside every strategy fill; only the first one with a positive price buys, so the benchmark can never see a price before the strategy does.
func (backtestBuyAndHoldDomain *BacktestBuyAndHoldDomain) FillAt(fillPrice decimal.Decimal) {
	if backtestBuyAndHoldDomain.isHolding {
		return
	}

	entryPrice := backtestBuyAndHoldDomain.slippage.BuyingAt(fillPrice)
	if !entryPrice.IsPositive() {
		return
	}

	stake := backtestBuyAndHoldDomain.transactionCosts.MaximumStakeFrom(
		backtestBuyAndHoldDomain.initialCapital)
	backtestBuyAndHoldDomain.entryPrice = entryPrice
	backtestBuyAndHoldDomain.stake = stake
	backtestBuyAndHoldDomain.remainingCash = backtestBuyAndHoldDomain.initialCapital.
		Sub(stake).
		Sub(backtestBuyAndHoldDomain.transactionCosts.EntryCostFor(stake))
	backtestBuyAndHoldDomain.isHolding = true
}

// Record values the stake as stake × close ÷ entry price rather than through a unit count, so 100 → 120 is exactly +20%; for one-times-leveraged contracts this is the same value.
func (backtestBuyAndHoldDomain *BacktestBuyAndHoldDomain) Record(
	candleTime time.Time, closePrice decimal.Decimal,
) {
	equity := backtestBuyAndHoldDomain.remainingCash
	if backtestBuyAndHoldDomain.isHolding {
		equity = equity.Add(backtestBuyAndHoldDomain.stake.Mul(closePrice).
			Div(backtestBuyAndHoldDomain.entryPrice))
	}

	backtestBuyAndHoldDomain.equityCurve.Record(candleTime, equity)
}

// ToDto subtracts final equities in decimal before converting, so a tie is exactly zero rather than a float residue.
func (backtestBuyAndHoldDomain *BacktestBuyAndHoldDomain) ToDto(
	strategyFinalEquity decimal.Decimal,
) backtest.BacktestBuyAndHoldBenchmarkDto {
	totalReturnRate := backtestBuyAndHoldDomain.equityCurve.TotalReturnRate()
	maximumDrawdown := backtestBuyAndHoldDomain.equityCurve.MaximumDrawdown()
	excessReturn := 0.0
	if backtestBuyAndHoldDomain.initialCapital.IsPositive() {
		excessReturn, _ = strategyFinalEquity.
			Sub(backtestBuyAndHoldDomain.equityCurve.FinalEquity()).
			Div(backtestBuyAndHoldDomain.initialCapital).Float64()
	}

	return backtest.BacktestBuyAndHoldBenchmarkDto{
		BuyAndHoldTotalReturnRate: &totalReturnRate,
		BuyAndHoldMaximumDrawdown: &maximumDrawdown,
		ExcessReturn:              &excessReturn,
	}
}
