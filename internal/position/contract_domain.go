package position

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

var oneWhole = decimal.NewFromInt(1)

// ContractBacktestPositionDomain is a replay's single isolated-margin contract position; funding moves its margin, so its liquidation price shifts over time unlike its stop.
type ContractBacktestPositionDomain struct {
	direction  PositionDirectionVo
	entryTime  time.Time
	entryPrice decimal.Decimal
	leverage   decimal.Decimal
	quantity   decimal.Decimal
	// openingMargin is what was withdrawn to open; margin is the current balance after funding.
	openingMargin    decimal.Decimal
	margin           decimal.Decimal
	fundingFeePaid   decimal.Decimal
	exitPrices       ExitPricesVo
	maintenanceTier  contractmarketdata.ContractMaintenanceMarginTierVo
	transactionCosts BacktestTransactionCostsDomain
	slippage         BacktestSlippageDomain
	entryCost        decimal.Decimal
}

// NewHeldContractPositionDomain is a position known only by what is held, its margin being the notional over the leverage; it answers where that would be liquidated.
func NewHeldContractPositionDomain(
	direction PositionDirectionVo, entryPrice decimal.Decimal, quantity decimal.Decimal, leverage decimal.Decimal,
	maintenanceTier contractmarketdata.ContractMaintenanceMarginTierVo,
) ContractBacktestPositionDomain {
	return ContractBacktestPositionDomain{
		direction:       direction,
		entryPrice:      entryPrice,
		quantity:        quantity,
		leverage:        leverage,
		margin:          entryPrice.Mul(quantity).Div(leverage),
		maintenanceTier: maintenanceTier,
	}
}

func (positionDomain ContractBacktestPositionDomain) Direction() PositionDirectionVo {
	return positionDomain.direction
}

func (positionDomain ContractBacktestPositionDomain) EntryTime() time.Time {
	return positionDomain.entryTime
}

func (positionDomain ContractBacktestPositionDomain) Quantity() decimal.Decimal {
	return positionDomain.quantity
}

func (positionDomain ContractBacktestPositionDomain) EntryPrice() decimal.Decimal {
	return positionDomain.entryPrice
}

// ExitPrices are already rounded to the venue's ticks.
func (positionDomain ContractBacktestPositionDomain) ExitPrices() ExitPricesVo {
	return positionDomain.exitPrices
}

func (positionDomain ContractBacktestPositionDomain) OpeningMargin() decimal.Decimal {
	return positionDomain.openingMargin
}

func (positionDomain ContractBacktestPositionDomain) EntryCost() decimal.Decimal {
	return positionDomain.entryCost
}

// FundingFeePaid is net funding paid; negative means the position was paid.
func (positionDomain ContractBacktestPositionDomain) FundingFeePaid() decimal.Decimal {
	return positionDomain.fundingFeePaid
}

// LiquidationPrice solves equity = maintenance margin (q × mark × r − c): long (qE − M − c) ÷ q(1 − r), short (qE + M + c) ÷ q(1 + r).
// A long whose result is not positive cannot be liquidated.
func (positionDomain ContractBacktestPositionDomain) LiquidationPrice() decimal.Decimal {
	quantityAtEntry := positionDomain.quantity.Mul(positionDomain.entryPrice)
	cushion := positionDomain.margin.Add(positionDomain.maintenanceTier.MaintenanceAmount)
	rate := positionDomain.maintenanceTier.MaintenanceMarginRate

	if positionDomain.direction == PositionDirectionShort {
		return quantityAtEntry.Add(cushion).Div(positionDomain.quantity.Mul(oneWhole.Add(rate)))
	}

	return quantityAtEntry.Sub(cushion).Div(positionDomain.quantity.Mul(oneWhole.Sub(rate)))
}

// SettleFunding charges quantity × mark × rate, paid by longs and received by shorts when the rate is positive, adjusting the margin.
func (positionDomain *ContractBacktestPositionDomain) SettleFunding(
	fundingRate decimal.Decimal, markPrice decimal.Decimal,
) {
	fundingFee := positionDomain.quantity.Mul(markPrice).Mul(fundingRate)
	if positionDomain.direction == PositionDirectionShort {
		fundingFee = fundingFee.Neg()
	}

	positionDomain.fundingFeePaid = positionDomain.fundingFeePaid.Add(fundingFee)
	positionDomain.margin = positionDomain.margin.Sub(fundingFee)
}

func (positionDomain ContractBacktestPositionDomain) ProfitAt(price decimal.Decimal) decimal.Decimal {
	priceMove := price.Sub(positionDomain.entryPrice)
	if positionDomain.direction == PositionDirectionShort {
		priceMove = priceMove.Neg()
	}

	return positionDomain.quantity.Mul(priceMove)
}

// ValueAt never goes below zero, since an isolated position loses at most its margin.
func (positionDomain ContractBacktestPositionDomain) ValueAt(price decimal.Decimal) decimal.Decimal {
	return decimal.Max(decimal.Zero, positionDomain.margin.Add(positionDomain.ProfitAt(price)))
}

// ExitOn settles the open first (a mark open past liquidation liquidates, a traded open past the stop fills there), then the nearer of stop and liquidation within the bar, then the take profit.
func (positionDomain ContractBacktestPositionDomain) ExitOn(
	bucket contractkcandle.KCandleContractDto, exitTime time.Time,
) (ContractClosedTradeVo, bool) {
	isShort := positionDomain.direction == PositionDirectionShort
	liquidationPrice := positionDomain.LiquidationPrice()
	hasStopLoss := positionDomain.exitPrices.HasStopLoss
	stopLossPrice := positionDomain.exitPrices.StopLossPrice

	liquidatedAtOpen := (!isShort && liquidationPrice.IsPositive() &&
		bucket.MarkOpen.LessThanOrEqual(liquidationPrice)) ||
		(isShort && bucket.MarkOpen.GreaterThanOrEqual(liquidationPrice))
	if liquidatedAtOpen {
		return positionDomain.ClosedAt(exitTime, liquidationPrice, TradeExitReasonLiquidation), true
	}

	stoppedAtOpen := hasStopLoss &&
		((!isShort && bucket.Open.LessThanOrEqual(stopLossPrice)) ||
			(isShort && bucket.Open.GreaterThanOrEqual(stopLossPrice)))
	if stoppedAtOpen {
		return positionDomain.ClosedAt(exitTime,
			positionDomain.exitFillFor(bucket.Open), TradeExitReasonStopLoss), true
	}

	stopReached := hasStopLoss &&
		((!isShort && bucket.Low.LessThanOrEqual(stopLossPrice)) ||
			(isShort && bucket.High.GreaterThanOrEqual(stopLossPrice)))
	liquidationReached := (!isShort && liquidationPrice.IsPositive() &&
		bucket.MarkLow.LessThanOrEqual(liquidationPrice)) ||
		(isShort && bucket.MarkHigh.GreaterThanOrEqual(liquidationPrice))
	stopIsNearer := hasStopLoss &&
		((!isShort && stopLossPrice.GreaterThanOrEqual(liquidationPrice)) ||
			(isShort && stopLossPrice.LessThanOrEqual(liquidationPrice)))

	if stopReached && (stopIsNearer || !liquidationReached) {
		return positionDomain.ClosedAt(exitTime,
			positionDomain.exitFillFor(stopLossPrice), TradeExitReasonStopLoss), true
	}

	if liquidationReached {
		return positionDomain.ClosedAt(exitTime, liquidationPrice, TradeExitReasonLiquidation), true
	}

	takeProfitReached := positionDomain.exitPrices.HasTakeProfit &&
		((!isShort && bucket.High.GreaterThanOrEqual(positionDomain.exitPrices.TakeProfitPrice)) ||
			(isShort && bucket.Low.LessThanOrEqual(positionDomain.exitPrices.TakeProfitPrice)))
	if takeProfitReached {
		return positionDomain.ClosedAt(exitTime,
			positionDomain.exitFillFor(positionDomain.exitPrices.TakeProfitPrice),
			TradeExitReasonTakeProfit), true
	}

	return ContractClosedTradeVo{}, false
}

// ClosedBySignalAt closes at the bar's close with slippage applied.
func (positionDomain ContractBacktestPositionDomain) ClosedBySignalAt(
	exitTime time.Time, closePrice decimal.Decimal,
) ContractClosedTradeVo {
	return positionDomain.ClosedAt(
		exitTime, positionDomain.exitFillFor(closePrice), TradeExitReasonSignal)
}

// exitFillFor applies slippage against the position for every trading exit (stop, take profit, signal).
func (positionDomain ContractBacktestPositionDomain) exitFillFor(price decimal.Decimal) decimal.Decimal {
	if positionDomain.direction == PositionDirectionShort {
		return positionDomain.slippage.BuyingAt(price)
	}

	return positionDomain.slippage.SellingAt(price)
}

// ClosedAt makes a liquidation lose exactly the opening margin plus entry charge, since the liquidation fee and funding already came out of the margin.
func (positionDomain ContractBacktestPositionDomain) ClosedAt(
	exitTime time.Time, exitPrice decimal.Decimal, exitReason TradeExitReasonVo,
) ContractClosedTradeVo {
	closedTrade := ContractClosedTradeVo{
		Direction:  positionDomain.direction,
		EntryTime:  positionDomain.entryTime,
		EntryPrice: positionDomain.entryPrice,
		ExitTime:   exitTime.UTC(),
		ExitPrice:  exitPrice,
		Leverage:   positionDomain.leverage,
		Quantity:   positionDomain.quantity,
		Margin:     positionDomain.openingMargin,
		EntryCost:  positionDomain.entryCost,
		ExitCost:   decimal.Zero,
		FundingFee: positionDomain.fundingFeePaid,
		ExitReason: exitReason,
	}

	if exitReason == TradeExitReasonLiquidation {
		closedTrade.Profit = positionDomain.openingMargin.Add(positionDomain.entryCost).Neg()

		return closedTrade
	}

	closedTrade.ExitCost = positionDomain.transactionCosts.ExitCostFor(
		positionDomain.quantity.Mul(exitPrice))
	// Profit is cash returned minus what was put down, capped at losing the margin when the traded price overshoots the mark.
	closedTrade.Profit = positionDomain.CashReturnedFor(closedTrade).
		Sub(positionDomain.openingMargin).Sub(positionDomain.entryCost)

	return closedTrade
}

// CashReturnedFor is zero after liquidation and never negative otherwise.
func (positionDomain ContractBacktestPositionDomain) CashReturnedFor(
	closedTrade ContractClosedTradeVo,
) decimal.Decimal {
	if closedTrade.ExitReason == TradeExitReasonLiquidation {
		return decimal.Zero
	}

	return decimal.Max(decimal.Zero, positionDomain.margin.
		Add(positionDomain.ProfitAt(closedTrade.ExitPrice)).Sub(closedTrade.ExitCost))
}

// ContractPositionTermsDomain is the spot position terms (slippage included) plus leverage and the venue's trading rules, answering in one call how a contract position opens.
type ContractPositionTermsDomain struct {
	sizing           PositionSizingDomain
	exitLevels       BacktestExitLevelsDomain
	transactionCosts BacktestTransactionCostsDomain
	leverage         decimal.Decimal
	slippage         BacktestSlippageDomain
	tradingRules     ContractTradingRulesDomain
}

// NewContractPositionTermsDomain builds on already-validated spot terms; leverage is at least one.
func NewContractPositionTermsDomain(
	positionTerms BacktestPositionTermsDomain,
	leverage decimal.Decimal,
	tradingRules ContractTradingRulesDomain,
) ContractPositionTermsDomain {
	return ContractPositionTermsDomain{
		sizing:           positionTerms.sizing,
		exitLevels:       positionTerms.exitLevels,
		transactionCosts: positionTerms.transactionCosts,
		leverage:         leverage,
		slippage:         positionTerms.slippage,
		tradingRules:     tradingRules,
	}
}

// NeverOpensAnything reports whether the percentage plus its entry charge on the notional would ask for more than all of the cash.
func (termsDomain ContractPositionTermsDomain) NeverOpensAnything() bool {
	return termsDomain.sizing.NeverStakesUnder(termsDomain.transactionCosts.ForMarginAt(termsDomain.leverage))
}

// OpenFor opens a position facing direction at the bar's close with the available cash and reports the outcome.
func (termsDomain ContractPositionTermsDomain) OpenFor(
	direction PositionDirectionVo,
	entryTime time.Time,
	closePrice decimal.Decimal,
	availableCash decimal.Decimal,
) (ContractBacktestPositionDomain, ContractOpeningOutcomeVo) {
	entryPrice := termsDomain.slippage.BuyingAt(closePrice)
	if direction == PositionDirectionShort {
		entryPrice = termsDomain.slippage.SellingAt(closePrice)
	}

	margin, canStake := termsDomain.sizing.StakeFor(
		availableCash, termsDomain.transactionCosts.ForMarginAt(termsDomain.leverage))
	if !canStake || !entryPrice.IsPositive() {
		return ContractBacktestPositionDomain{}, ContractOpeningUnaffordable
	}

	quantity := termsDomain.tradingRules.QuantityFor(margin.Mul(termsDomain.leverage), entryPrice)
	if !termsDomain.tradingRules.Admits(quantity, entryPrice, termsDomain.leverage) {
		return ContractBacktestPositionDomain{}, ContractOpeningBlockedByTradingRules
	}

	// Margin is recomputed from the stepped-down quantity; the rounding remainder stays in the account.
	notional := quantity.Mul(entryPrice)
	actualMargin := notional.Div(termsDomain.leverage)

	exitPrices := termsDomain.exitLevels.PricesFacing(direction, entryPrice)
	exitPrices.StopLossPrice = termsDomain.tradingRules.RoundedToTick(exitPrices.StopLossPrice)
	exitPrices.TakeProfitPrice = termsDomain.tradingRules.RoundedToTick(exitPrices.TakeProfitPrice)

	return ContractBacktestPositionDomain{
		direction:        direction,
		entryTime:        entryTime.UTC(),
		entryPrice:       entryPrice,
		leverage:         termsDomain.leverage,
		quantity:         quantity,
		openingMargin:    actualMargin,
		margin:           actualMargin,
		fundingFeePaid:   decimal.Zero,
		exitPrices:       exitPrices,
		maintenanceTier:  termsDomain.tradingRules.TierFor(notional),
		transactionCosts: termsDomain.transactionCosts,
		slippage:         termsDomain.slippage,
		entryCost:        termsDomain.transactionCosts.EntryCostFor(notional),
	}, ContractOpeningOpened
}

func (termsDomain ContractPositionTermsDomain) Leverage() decimal.Decimal {
	return termsDomain.leverage
}

func (termsDomain ContractPositionTermsDomain) TransactionCosts() BacktestTransactionCostsDomain {
	return termsDomain.transactionCosts
}

func (termsDomain ContractPositionTermsDomain) Slippage() BacktestSlippageDomain {
	return termsDomain.slippage
}

// declarableContractTradingModes is in the order offered back when a declaration is not recognised.
var declarableContractTradingModes = []ContractTradingModeVo{
	ContractTradingModeLongShort,
	ContractTradingModeLongOnly,
	ContractTradingModeShortOnly,
}

// ContractTradingModeDomain decides what a signal asks a contract account to hold; spot is refused rather than read as long only.
type ContractTradingModeDomain struct {
	value ContractTradingModeVo
}

// NewContractTradingModeDomain defaults a blank declaration to long-short and matches case-insensitively.
func NewContractTradingModeDomain(declared string) (ContractTradingModeDomain, error) {
	normalizedDeclaration := strings.TrimSpace(declared)
	if normalizedDeclaration == "" {
		return ContractTradingModeDomain{value: ContractTradingModeLongShort}, nil
	}

	for _, declarableMode := range declarableContractTradingModes {
		if strings.EqualFold(string(declarableMode), normalizedDeclaration) {
			return ContractTradingModeDomain{value: declarableMode}, nil
		}
	}

	declarableSpellings := make([]string, 0, len(declarableContractTradingModes))
	for _, declarableMode := range declarableContractTradingModes {
		declarableSpellings = append(declarableSpellings, string(declarableMode))
	}

	return ContractTradingModeDomain{}, fmt.Errorf(
		"合約的交易模式只能是 %s 其中之一（多空反手、只做多、只做空）",
		strings.Join(declarableSpellings, "、"))
}

// NewContractTradingModeDomainFacing is the one translation from the directions something faces to a trading mode: long alone is long only, short alone is short only, both, or neither said, is long-short.
func NewContractTradingModeDomainFacing(facesLong bool, facesShort bool) ContractTradingModeDomain {
	switch {
	case facesLong && !facesShort:
		return ContractTradingModeDomain{value: ContractTradingModeLongOnly}
	case facesShort && !facesLong:
		return ContractTradingModeDomain{value: ContractTradingModeShortOnly}
	default:
		return ContractTradingModeDomain{value: ContractTradingModeLongShort}
	}
}

func (contractTradingModeDomain ContractTradingModeDomain) Value() ContractTradingModeVo {
	return contractTradingModeDomain.value
}

// TargetFor maps a signal to a target position, going flat when the mode cannot face the signal's direction.
func (contractTradingModeDomain ContractTradingModeDomain) TargetFor(
	signal SignalDomain,
) TargetPositionVo {
	switch signal.Value() {
	case SignalBuy:
		if contractTradingModeDomain.value == ContractTradingModeShortOnly {
			return TargetPositionFlat
		}

		return TargetPositionLong
	case SignalSell:
		if contractTradingModeDomain.value == ContractTradingModeLongOnly {
			return TargetPositionFlat
		}

		return TargetPositionShort
	}

	return TargetPositionUnchanged
}

const (
	maintenanceMarginBasisTiers        = "tiers"
	maintenanceMarginBasisSmallestTier = "smallestTier"
	// unsteppedQuantityScale is the precision kept when a specification names no quantity step.
	unsteppedQuantityScale = 16
)

// ErrContractTradingRulesMissing marks a contract whose specification has not been read yet, so nothing can say when its position would be liquidated.
var ErrContractTradingRulesMissing = errors.New(
	"這個合約標的還沒有交易規格，說不出它的倉位什麼時候撐不住——" +
		"請先把它加入合約追蹤名單，等規格刷新之後再重演")

// ContractTradingRulesDomain is the venue's trading specification and maintenance margin ladder for one symbol, so a replay refuses and liquidates exactly where the venue would.
type ContractTradingRulesDomain struct {
	tickSize        decimal.Decimal
	quantityStep    decimal.Decimal
	minimumQuantity decimal.Decimal
	minimumNotional decimal.Decimal
	// tiers is sorted smallest first; without a ladder it holds one stand-in tier from the specification.
	tiers             []contractmarketdata.ContractMaintenanceMarginTierVo
	hasLadder         bool
	ladderConfirmedAt time.Time
}

// NewContractTradingRulesDomain refuses an unknown symbol or one without a specification, since without its maintenance margin rate liquidation cannot be judged.
func NewContractTradingRulesDomain(
	contractTradingSymbol tradingsymbol.ContractTradingSymbol,
	isRegistered bool,
	maintenanceMarginTiers []contractmarketdata.ContractMaintenanceMarginTier,
) (ContractTradingRulesDomain, error) {
	if !isRegistered || contractTradingSymbol.SpecificationUpdatedAt == nil ||
		!contractTradingSymbol.MaintenanceMarginRate.Valid {
		return ContractTradingRulesDomain{}, ErrContractTradingRulesMissing
	}

	tradingRulesDomain := ContractTradingRulesDomain{
		tickSize:        contractTradingSymbol.TickSize.Decimal,
		quantityStep:    contractTradingSymbol.QuantityStep.Decimal,
		minimumQuantity: contractTradingSymbol.MinimumQuantity.Decimal,
		minimumNotional: contractTradingSymbol.MinimumNotional.Decimal,
	}

	if len(maintenanceMarginTiers) == 0 {
		tradingRulesDomain.tiers = []contractmarketdata.ContractMaintenanceMarginTierVo{{
			Tier:                  1,
			MaintenanceMarginRate: contractTradingSymbol.MaintenanceMarginRate.Decimal,
		}}

		return tradingRulesDomain, nil
	}

	tiers := make([]contractmarketdata.ContractMaintenanceMarginTierVo, 0, len(maintenanceMarginTiers))
	for _, maintenanceMarginTier := range maintenanceMarginTiers {
		tiers = append(tiers, contractmarketdata.ContractMaintenanceMarginTierVo{
			Tier:                  maintenanceMarginTier.Tier,
			NotionalFloor:         maintenanceMarginTier.NotionalFloor,
			NotionalCap:           maintenanceMarginTier.NotionalCap,
			MaintenanceMarginRate: maintenanceMarginTier.MaintenanceMarginRate,
			MaintenanceAmount:     maintenanceMarginTier.MaintenanceAmount,
			MaximumLeverage:       maintenanceMarginTier.MaximumLeverage,
		})
		tradingRulesDomain.ladderConfirmedAt = maintenanceMarginTier.ConfirmedAt.UTC()
	}
	slices.SortFunc(tiers, func(earlier, later contractmarketdata.ContractMaintenanceMarginTierVo) int {
		return cmp.Compare(earlier.Tier, later.Tier)
	})

	tradingRulesDomain.tiers = tiers
	tradingRulesDomain.hasLadder = true

	return tradingRulesDomain, nil
}

// MaximumLeverage is the smallest tier's limit; false means there is no ladder and so no known limit.
func (tradingRulesDomain ContractTradingRulesDomain) MaximumLeverage() (int, bool) {
	if !tradingRulesDomain.hasLadder {
		return 0, false
	}

	maximumLeverage := 0
	for _, tier := range tradingRulesDomain.tiers {
		maximumLeverage = max(maximumLeverage, tier.MaximumLeverage)
	}

	return maximumLeverage, true
}

// QuantityFor steps the quantity down to what the venue accepts, since rounding down never spends margin that was not asked for; price must be positive.
func (tradingRulesDomain ContractTradingRulesDomain) QuantityFor(
	notional decimal.Decimal, price decimal.Decimal,
) decimal.Decimal {
	if !tradingRulesDomain.quantityStep.IsPositive() {
		return notional.DivRound(price, unsteppedQuantityScale+2).Truncate(unsteppedQuantityScale)
	}

	stepCount := notional.DivRound(
		price.Mul(tradingRulesDomain.quantityStep), unsteppedQuantityScale).Floor()

	return stepCount.Mul(tradingRulesDomain.quantityStep)
}

func (tradingRulesDomain ContractTradingRulesDomain) Admits(
	quantity decimal.Decimal, price decimal.Decimal, leverage decimal.Decimal,
) bool {
	_, isRefused := tradingRulesDomain.RefusalFor(quantity, price, leverage)

	return !isRefused
}

// RefusalFor checks minimum quantity, then minimum notional, then the tier's leverage limit, naming the first rule broken.
func (tradingRulesDomain ContractTradingRulesDomain) RefusalFor(
	quantity decimal.Decimal, price decimal.Decimal, leverage decimal.Decimal,
) (ContractOrderRefusalVo, bool) {
	notional := quantity.Mul(price)
	refusal := ContractOrderRefusalVo{
		Quantity:        quantity,
		MinimumQuantity: tradingRulesDomain.minimumQuantity,
		Notional:        notional,
		MinimumNotional: tradingRulesDomain.minimumNotional,
	}

	if !quantity.IsPositive() || quantity.LessThan(tradingRulesDomain.minimumQuantity) {
		refusal.Reason = ContractOrderRefusalBelowMinimumQuantity

		return refusal, true
	}

	if notional.LessThan(tradingRulesDomain.minimumNotional) {
		refusal.Reason = ContractOrderRefusalBelowMinimumNotional

		return refusal, true
	}

	if !tradingRulesDomain.hasLadder {
		return ContractOrderRefusalVo{}, false
	}

	tierMaximumLeverage := tradingRulesDomain.TierFor(notional).MaximumLeverage
	if leverage.GreaterThan(decimal.NewFromInt(int64(tierMaximumLeverage))) {
		refusal.Reason = ContractOrderRefusalAboveTierLeverage
		refusal.TierMaximumLeverage = tierMaximumLeverage

		return refusal, true
	}

	return ContractOrderRefusalVo{}, false
}

// HasLadder reports whether the full ladder is held rather than the specification's single stand-in tier.
func (tradingRulesDomain ContractTradingRulesDomain) HasLadder() bool {
	return tradingRulesDomain.hasLadder
}

// TierFor is the first tier whose cap the notional does not exceed, or the last tier when it exceeds every cap.
func (tradingRulesDomain ContractTradingRulesDomain) TierFor(
	notional decimal.Decimal,
) contractmarketdata.ContractMaintenanceMarginTierVo {
	for _, tier := range tradingRulesDomain.tiers {
		if notional.LessThanOrEqual(tier.NotionalCap) {
			return tier
		}
	}

	return tradingRulesDomain.tiers[len(tradingRulesDomain.tiers)-1]
}

// RoundedToTick rounds to the nearest quotable price, leaving it unchanged when no tick is specified.
func (tradingRulesDomain ContractTradingRulesDomain) RoundedToTick(price decimal.Decimal) decimal.Decimal {
	if !tradingRulesDomain.tickSize.IsPositive() {
		return price
	}

	return price.Div(tradingRulesDomain.tickSize).Round(0).Mul(tradingRulesDomain.tickSize)
}

func (tradingRulesDomain ContractTradingRulesDomain) MaintenanceMarginBasisDto() MaintenanceMarginBasisDto {
	if !tradingRulesDomain.hasLadder {
		return MaintenanceMarginBasisDto{Kind: maintenanceMarginBasisSmallestTier}
	}

	confirmedAt := tradingRulesDomain.ladderConfirmedAt

	return MaintenanceMarginBasisDto{Kind: maintenanceMarginBasisTiers, ConfirmedAt: &confirmedAt}
}
