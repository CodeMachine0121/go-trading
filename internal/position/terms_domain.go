package position

import (
	"fmt"
	"time"

	"github.com/shopspring/decimal"
)

// ExitLevelsDomain holds a replay's validated stop-loss and take-profit distances; its zero value simulates no exits.
type ExitLevelsDomain struct {
	// Zero disables each exit independently.
	stopLoss   decimal.Decimal
	takeProfit decimal.Decimal
}

// NewExitLevelsDomain reuses the bot position plan's validation so both forms give identical messages.
func NewExitLevelsDomain(
	stopLoss decimal.Decimal, takeProfit decimal.Decimal,
) (ExitLevelsDomain, error) {
	if stopLossError := validatedDistance(stopLoss, "停損距離"); stopLossError != nil {
		return ExitLevelsDomain{}, stopLossError
	}

	if takeProfitError := validatedDistance(takeProfit, "停利距離"); takeProfitError != nil {
		return ExitLevelsDomain{}, takeProfitError
	}

	return ExitLevelsDomain{stopLoss: stopLoss, takeProfit: takeProfit}, nil
}

// PricesFrom places a long position's stop below and target above the entry; whether a candle hits them is BacktestPositionDomain.ExitOn's job.
func (exitLevelsDomain ExitLevelsDomain) PricesFrom(
	entryPrice decimal.Decimal,
) ExitPricesVo {
	exitPricesVo := ExitPricesVo{
		HasStopLoss:   exitLevelsDomain.stopLoss.IsPositive(),
		HasTakeProfit: exitLevelsDomain.takeProfit.IsPositive(),
	}

	if exitPricesVo.HasStopLoss {
		exitPricesVo.StopLossPrice = entryPrice.Sub(
			portionOf(entryPrice, exitLevelsDomain.stopLoss))
	}

	if exitPricesVo.HasTakeProfit {
		exitPricesVo.TakeProfitPrice = entryPrice.Add(
			portionOf(entryPrice, exitLevelsDomain.takeProfit))
	}

	return exitPricesVo
}

// PricesFacing mirrors the levels for a short position, whose stop sits above the entry.
func (exitLevelsDomain ExitLevelsDomain) PricesFacing(
	direction PositionDirectionVo, entryPrice decimal.Decimal,
) ExitPricesVo {
	if direction != PositionDirectionShort {
		return exitLevelsDomain.PricesFrom(entryPrice)
	}

	exitPricesVo := ExitPricesVo{
		HasStopLoss:   exitLevelsDomain.stopLoss.IsPositive(),
		HasTakeProfit: exitLevelsDomain.takeProfit.IsPositive(),
	}

	if exitPricesVo.HasStopLoss {
		exitPricesVo.StopLossPrice = entryPrice.Add(
			portionOf(entryPrice, exitLevelsDomain.stopLoss))
	}

	if exitPricesVo.HasTakeProfit {
		exitPricesVo.TakeProfitPrice = entryPrice.Sub(
			portionOf(entryPrice, exitLevelsDomain.takeProfit))
	}

	return exitPricesVo
}

// LossAtStop is what a position of this notional loses at the stop; losses scale with the notional, not the margin.
func (exitLevelsDomain ExitLevelsDomain) LossAtStop(notional decimal.Decimal) decimal.Decimal {
	return portionOf(notional, exitLevelsDomain.stopLoss)
}

// GainAtTarget is what a position of this notional gains at the target.
func (exitLevelsDomain ExitLevelsDomain) GainAtTarget(notional decimal.Decimal) decimal.Decimal {
	return portionOf(notional, exitLevelsDomain.takeProfit)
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

// PositionTermsDomain bundles sizing, transaction costs and exit levels to answer one question: open a position here with this much cash.
// Its zero value stakes everything, pays nothing and simulates no exits; new terms (e.g. minimum fees) belong here and in OpenFor.
type PositionTermsDomain struct {
	sizing           PositionSizingDomain
	exitLevels       ExitLevelsDomain
	transactionCosts TransactionCostsDomain
	slippage         SlippageDomain
}

// NewPositionTermsDomain validates nothing; each part validated itself when built.
func NewPositionTermsDomain(
	sizing PositionSizingDomain,
	exitLevels ExitLevelsDomain,
	transactionCosts TransactionCostsDomain,
	slippage SlippageDomain,
) PositionTermsDomain {
	return PositionTermsDomain{
		sizing:           sizing,
		exitLevels:       exitLevels,
		transactionCosts: transactionCosts,
		slippage:         slippage,
	}
}

// NeverOpensAnything reports terms that could never open a position, so validation can refuse them upfront.
func (positionTermsDomain PositionTermsDomain) NeverOpensAnything() bool {
	return positionTermsDomain.sizing.NeverStakesUnder(
		positionTermsDomain.transactionCosts)
}

// OpenFor buys at the fill price moved by slippage, so units and exit levels are measured from what was actually paid.
// It returns false when the cash cannot cover a stake or the price is zero; the replay just carries on.
// It is the only way to open a position.
func (positionTermsDomain PositionTermsDomain) OpenFor(
	entryTime time.Time,
	fillPrice decimal.Decimal,
	availableCash decimal.Decimal,
) (BacktestPositionDomain, bool) {
	stake, canStake := positionTermsDomain.sizing.StakeFor(
		availableCash, positionTermsDomain.transactionCosts)
	entryPrice := positionTermsDomain.slippage.BuyingAt(fillPrice)
	if !canStake || !entryPrice.IsPositive() || !stake.IsPositive() {
		return BacktestPositionDomain{}, false
	}

	return BacktestPositionDomain{
		entryTime:        entryTime.UTC(),
		entryPrice:       entryPrice,
		stake:            stake,
		unitCount:        stake.Div(entryPrice),
		exitPrices:       positionTermsDomain.exitLevels.PricesFrom(entryPrice),
		transactionCosts: positionTermsDomain.transactionCosts,
		slippage:         positionTermsDomain.slippage,
		entryCost:        positionTermsDomain.transactionCosts.EntryCostFor(stake),
	}, true
}

// PurchaseFor buys with exactly this much money, the entry cost taken out of it rather than added on top, so spending all of the cash never overdraws it.
// It returns false when the money buys nothing or the price is zero.
func (positionTermsDomain PositionTermsDomain) PurchaseFor(
	amount decimal.Decimal, fillPrice decimal.Decimal,
) (PurchaseVo, bool) {
	price := positionTermsDomain.slippage.BuyingAt(fillPrice)
	stake := positionTermsDomain.transactionCosts.MaximumStakeFrom(amount)
	if !price.IsPositive() || !stake.IsPositive() {
		return PurchaseVo{}, false
	}

	units := stake.Div(price)

	return PurchaseVo{Price: price, Units: units, TransactionCost: amount.Sub(stake)}, units.IsPositive()
}

func (positionTermsDomain PositionTermsDomain) TransactionCosts() TransactionCostsDomain {
	return positionTermsDomain.transactionCosts
}

func (positionTermsDomain PositionTermsDomain) Slippage() SlippageDomain {
	return positionTermsDomain.slippage
}

// SlippageDomain moves every replay fill against the trader by a percentage; the zero value means no slippage.
type SlippageDomain struct {
	percentage decimal.Decimal
}

func NewSlippageDomain(percentage decimal.Decimal) (SlippageDomain, error) {
	if percentage.IsNegative() {
		return SlippageDomain{}, fmt.Errorf("滑點不得為負——負的滑點等於每一筆都成交得比市價好")
	}

	if percentage.GreaterThan(oneHundredPercent) {
		return SlippageDomain{}, fmt.Errorf("滑點不得超過 100%%——那會讓賣出的成交價變成負數")
	}

	return SlippageDomain{percentage: percentage}, nil
}

func (slippageDomain SlippageDomain) BuyingAt(price decimal.Decimal) decimal.Decimal {
	return price.Add(portionOf(price, slippageDomain.percentage))
}

func (slippageDomain SlippageDomain) SellingAt(price decimal.Decimal) decimal.Decimal {
	return price.Sub(portionOf(price, slippageDomain.percentage))
}

// maximumStakeScale truncates (never rounds) the non-terminating affordable-stake division, so a stake's own cost always fits in the cash.
const maximumStakeScale = 16

// TransactionCostsDomain holds entry and exit cost rates as percentages of the money changing hands; the zero value pays nothing.
// It only does arithmetic; who pays and when is settled in BacktestAccountDomain.
type TransactionCostsDomain struct {
	// Zero means no charge; the constructor already defaulted a missing exit rate to the entry rate.
	entryCostPercentage decimal.Decimal
	exitCostPercentage  decimal.Decimal
}

// NewTransactionCostsDomain defaults a missing exit rate to the entry rate (crypto charges both ways equally; Taiwan adds an exit tax).
// Both rates are validated as declared, before the fallback.
func NewTransactionCostsDomain(
	entryCostPercentage decimal.Decimal, exitCostPercentage decimal.Decimal,
) (TransactionCostsDomain, error) {
	if entryError := validatedCostPercentage(
		entryCostPercentage, "進場成本率"); entryError != nil {
		return TransactionCostsDomain{}, entryError
	}

	if exitError := validatedCostPercentage(
		exitCostPercentage, "出場成本率"); exitError != nil {
		return TransactionCostsDomain{}, exitError
	}

	if !exitCostPercentage.IsPositive() {
		exitCostPercentage = entryCostPercentage
	}

	return TransactionCostsDomain{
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
func (transactionCostsDomain TransactionCostsDomain) MaximumStakeFrom(
	availableCash decimal.Decimal,
) decimal.Decimal {
	if !transactionCostsDomain.entryCostPercentage.IsPositive() {
		return availableCash
	}

	// cash × 100 ÷ (100 + rate) stays in the caller's units and rounds once, unlike cash ÷ (1 + rate/100).
	return availableCash.Mul(oneHundredPercent).
		DivRound(oneHundredPercent.Add(
			transactionCostsDomain.entryCostPercentage), maximumStakeScale+2).
		Truncate(maximumStakeScale)
}

func (transactionCostsDomain TransactionCostsDomain) EntryCostFor(
	stake decimal.Decimal,
) decimal.Decimal {
	return stake.Mul(transactionCostsDomain.entryCostPercentage).
		Div(oneHundredPercent)
}

// ExitCostFor charges on units × exit price (not position value, which differs for shorts), and takes the magnitude so a negative price can never turn a cost into income.
func (transactionCostsDomain TransactionCostsDomain) ExitCostFor(
	moneyChangingHands decimal.Decimal,
) decimal.Decimal {
	return moneyChangingHands.Mul(transactionCostsDomain.exitCostPercentage).
		Div(oneHundredPercent).Abs()
}

// ForMarginAt scales the entry rate by leverage, because the entry charge is on the notional, letting PositionSizingDomain size contract margin with the spot arithmetic.
func (transactionCostsDomain TransactionCostsDomain) ForMarginAt(
	leverage decimal.Decimal,
) TransactionCostsDomain {
	return TransactionCostsDomain{
		entryCostPercentage: transactionCostsDomain.entryCostPercentage.Mul(leverage),
		exitCostPercentage:  transactionCostsDomain.exitCostPercentage,
	}
}
