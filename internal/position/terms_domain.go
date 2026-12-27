package position

import (
	"fmt"
	"time"

	"github.com/shopspring/decimal"
)

// BacktestExitLevelsDomain holds a replay's validated stop-loss and take-profit distances; its zero value simulates no exits.
type BacktestExitLevelsDomain struct {
	// Zero disables each exit independently.
	stopLoss   decimal.Decimal
	takeProfit decimal.Decimal
}

// NewBacktestExitLevelsDomain reuses the bot position plan's validation so both forms give identical messages.
func NewBacktestExitLevelsDomain(
	stopLoss decimal.Decimal, takeProfit decimal.Decimal,
) (BacktestExitLevelsDomain, error) {
	if stopLossError := validatedDistance(stopLoss, "停損距離"); stopLossError != nil {
		return BacktestExitLevelsDomain{}, stopLossError
	}

	if takeProfitError := validatedDistance(takeProfit, "停利距離"); takeProfitError != nil {
		return BacktestExitLevelsDomain{}, takeProfitError
	}

	return BacktestExitLevelsDomain{stopLoss: stopLoss, takeProfit: takeProfit}, nil
}

// PricesFrom places a long position's stop below and target above the entry; whether a candle hits them is BacktestPositionDomain.ExitOn's job.
func (backtestExitLevelsDomain BacktestExitLevelsDomain) PricesFrom(
	entryPrice decimal.Decimal,
) ExitPricesVo {
	exitPricesVo := ExitPricesVo{
		HasStopLoss:   backtestExitLevelsDomain.stopLoss.IsPositive(),
		HasTakeProfit: backtestExitLevelsDomain.takeProfit.IsPositive(),
	}

	if exitPricesVo.HasStopLoss {
		exitPricesVo.StopLossPrice = entryPrice.Sub(
			portionOf(entryPrice, backtestExitLevelsDomain.stopLoss))
	}

	if exitPricesVo.HasTakeProfit {
		exitPricesVo.TakeProfitPrice = entryPrice.Add(
			portionOf(entryPrice, backtestExitLevelsDomain.takeProfit))
	}

	return exitPricesVo
}

// PricesFacing mirrors the levels for a short position, whose stop sits above the entry.
func (backtestExitLevelsDomain BacktestExitLevelsDomain) PricesFacing(
	direction PositionDirectionVo, entryPrice decimal.Decimal,
) ExitPricesVo {
	if direction != PositionDirectionShort {
		return backtestExitLevelsDomain.PricesFrom(entryPrice)
	}

	exitPricesVo := ExitPricesVo{
		HasStopLoss:   backtestExitLevelsDomain.stopLoss.IsPositive(),
		HasTakeProfit: backtestExitLevelsDomain.takeProfit.IsPositive(),
	}

	if exitPricesVo.HasStopLoss {
		exitPricesVo.StopLossPrice = entryPrice.Add(
			portionOf(entryPrice, backtestExitLevelsDomain.stopLoss))
	}

	if exitPricesVo.HasTakeProfit {
		exitPricesVo.TakeProfitPrice = entryPrice.Sub(
			portionOf(entryPrice, backtestExitLevelsDomain.takeProfit))
	}

	return exitPricesVo
}

// LossAtStop is what a position of this notional loses at the stop; losses scale with the notional, not the margin.
func (backtestExitLevelsDomain BacktestExitLevelsDomain) LossAtStop(notional decimal.Decimal) decimal.Decimal {
	return portionOf(notional, backtestExitLevelsDomain.stopLoss)
}

// GainAtTarget is what a position of this notional gains at the target.
func (backtestExitLevelsDomain BacktestExitLevelsDomain) GainAtTarget(notional decimal.Decimal) decimal.Decimal {
	return portionOf(notional, backtestExitLevelsDomain.takeProfit)
}

// validatedDistance is shared by both exits and by replays so the same input always gets the same refusal.
func validatedDistance(distance decimal.Decimal, name string) error {
	if distance.IsNegative() {
		return fmt.Errorf("%s不得為負", name)
	}

	if distance.GreaterThan(oneHundredPercent) {
		return fmt.Errorf("%s不得超過 100%%——那會讓價格變成負數", name)
	}

	return nil
}

// portionOf is that percentage of an amount; which side of the price it lands on is the caller's concern.
func portionOf(amount decimal.Decimal, percentage decimal.Decimal) decimal.Decimal {
	return amount.Mul(percentage).Div(oneHundredPercent)
}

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
// It is the only way to open a position.
func (backtestPositionTermsDomain BacktestPositionTermsDomain) OpenFor(
	entryTime time.Time,
	fillPrice decimal.Decimal,
	availableCash decimal.Decimal,
) (BacktestPositionDomain, bool) {
	stake, canStake := backtestPositionTermsDomain.sizing.StakeFor(
		availableCash, backtestPositionTermsDomain.transactionCosts)
	entryPrice := backtestPositionTermsDomain.slippage.BuyingAt(fillPrice)
	if !canStake || !entryPrice.IsPositive() || !stake.IsPositive() {
		return BacktestPositionDomain{}, false
	}

	return BacktestPositionDomain{
		entryTime:        entryTime.UTC(),
		entryPrice:       entryPrice,
		stake:            stake,
		unitCount:        stake.Div(entryPrice),
		exitPrices:       backtestPositionTermsDomain.exitLevels.PricesFrom(entryPrice),
		transactionCosts: backtestPositionTermsDomain.transactionCosts,
		slippage:         backtestPositionTermsDomain.slippage,
		entryCost:        backtestPositionTermsDomain.transactionCosts.EntryCostFor(stake),
	}, true
}

// PurchaseFor buys with exactly this much money, the entry cost taken out of it rather than added on top, so spending all of the cash never overdraws it.
// It returns false when the money buys nothing or the price is zero.
func (backtestPositionTermsDomain BacktestPositionTermsDomain) PurchaseFor(
	amount decimal.Decimal, fillPrice decimal.Decimal,
) (PurchaseVo, bool) {
	price := backtestPositionTermsDomain.slippage.BuyingAt(fillPrice)
	stake := backtestPositionTermsDomain.transactionCosts.MaximumStakeFrom(amount)
	if !price.IsPositive() || !stake.IsPositive() {
		return PurchaseVo{}, false
	}

	units := stake.Div(price)

	return PurchaseVo{Price: price, Units: units, TransactionCost: amount.Sub(stake)}, units.IsPositive()
}

func (backtestPositionTermsDomain BacktestPositionTermsDomain) TransactionCosts() BacktestTransactionCostsDomain {
	return backtestPositionTermsDomain.transactionCosts
}

func (backtestPositionTermsDomain BacktestPositionTermsDomain) Slippage() BacktestSlippageDomain {
	return backtestPositionTermsDomain.slippage
}

// BacktestSlippageDomain moves every replay fill against the trader by a percentage; the zero value means no slippage.
type BacktestSlippageDomain struct {
	percentage decimal.Decimal
}

func NewBacktestSlippageDomain(percentage decimal.Decimal) (BacktestSlippageDomain, error) {
	if percentage.IsNegative() {
		return BacktestSlippageDomain{}, fmt.Errorf("滑點不得為負——負的滑點等於每一筆都成交得比市價好")
	}

	if percentage.GreaterThan(oneHundredPercent) {
		return BacktestSlippageDomain{}, fmt.Errorf("滑點不得超過 100%%——那會讓賣出的成交價變成負數")
	}

	return BacktestSlippageDomain{percentage: percentage}, nil
}

func (backtestSlippageDomain BacktestSlippageDomain) BuyingAt(price decimal.Decimal) decimal.Decimal {
	return price.Add(portionOf(price, backtestSlippageDomain.percentage))
}

func (backtestSlippageDomain BacktestSlippageDomain) SellingAt(price decimal.Decimal) decimal.Decimal {
	return price.Sub(portionOf(price, backtestSlippageDomain.percentage))
}

// maximumStakeScale truncates (never rounds) the non-terminating affordable-stake division, so a stake's own cost always fits in the cash.
const maximumStakeScale = 16

// BacktestTransactionCostsDomain holds entry and exit cost rates as percentages of the money changing hands; the zero value pays nothing.
// It only does arithmetic; who pays and when is settled in BacktestAccountDomain.
type BacktestTransactionCostsDomain struct {
	// Zero means no charge; the constructor already defaulted a missing exit rate to the entry rate.
	entryCostPercentage decimal.Decimal
	exitCostPercentage  decimal.Decimal
}

// NewBacktestTransactionCostsDomain defaults a missing exit rate to the entry rate (crypto charges both ways equally; Taiwan adds an exit tax).
// Both rates are validated as declared, before the fallback.
func NewBacktestTransactionCostsDomain(
	entryCostPercentage decimal.Decimal, exitCostPercentage decimal.Decimal,
) (BacktestTransactionCostsDomain, error) {
	if entryError := validatedCostPercentage(
		entryCostPercentage, "進場成本率"); entryError != nil {
		return BacktestTransactionCostsDomain{}, entryError
	}

	if exitError := validatedCostPercentage(
		exitCostPercentage, "出場成本率"); exitError != nil {
		return BacktestTransactionCostsDomain{}, exitError
	}

	if !exitCostPercentage.IsPositive() {
		exitCostPercentage = entryCostPercentage
	}

	return BacktestTransactionCostsDomain{
		entryCostPercentage: entryCostPercentage,
		exitCostPercentage:  exitCostPercentage,
	}, nil
}

// validatedCostPercentage's wording intentionally differs from the exit distances', since an over-100% rate means something different.
func validatedCostPercentage(costPercentage decimal.Decimal, name string) error {
	if costPercentage.IsNegative() {
		return fmt.Errorf("%s不得為負——負的成本等於交易就送錢", name)
	}

	if costPercentage.GreaterThan(oneHundredPercent) {
		return fmt.Errorf("%s不得超過 100%%——成本不會超過成交金額本身", name)
	}

	return nil
}

// MaximumStakeFrom is the largest stake whose entry cost still fits in the cash, shared by every sizing mode.
// With no entry cost it returns the cash untouched rather than dividing by one, which would still truncate.
func (backtestTransactionCostsDomain BacktestTransactionCostsDomain) MaximumStakeFrom(
	availableCash decimal.Decimal,
) decimal.Decimal {
	if !backtestTransactionCostsDomain.entryCostPercentage.IsPositive() {
		return availableCash
	}

	// cash × 100 ÷ (100 + rate) stays in the caller's units and rounds once, unlike cash ÷ (1 + rate/100).
	return availableCash.Mul(oneHundredPercent).
		DivRound(oneHundredPercent.Add(
			backtestTransactionCostsDomain.entryCostPercentage), maximumStakeScale+2).
		Truncate(maximumStakeScale)
}

func (backtestTransactionCostsDomain BacktestTransactionCostsDomain) EntryCostFor(
	stake decimal.Decimal,
) decimal.Decimal {
	return stake.Mul(backtestTransactionCostsDomain.entryCostPercentage).
		Div(oneHundredPercent)
}

// ExitCostFor charges on units × exit price (not position value, which differs for shorts), and takes the magnitude so a negative price can never turn a cost into income.
func (backtestTransactionCostsDomain BacktestTransactionCostsDomain) ExitCostFor(
	moneyChangingHands decimal.Decimal,
) decimal.Decimal {
	return moneyChangingHands.Mul(backtestTransactionCostsDomain.exitCostPercentage).
		Div(oneHundredPercent).Abs()
}

// ForMarginAt scales the entry rate by leverage, because the entry charge is on the notional, letting PositionSizingDomain size contract margin with the spot arithmetic.
func (backtestTransactionCostsDomain BacktestTransactionCostsDomain) ForMarginAt(
	leverage decimal.Decimal,
) BacktestTransactionCostsDomain {
	return BacktestTransactionCostsDomain{
		entryCostPercentage: backtestTransactionCostsDomain.entryCostPercentage.Mul(leverage),
		exitCostPercentage:  backtestTransactionCostsDomain.exitCostPercentage,
	}
}
