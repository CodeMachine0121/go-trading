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

// ContractPositionDomain is a replay's single isolated-margin contract position; funding moves its margin, so its
// liquidation price shifts over time unlike its stop.
type ContractPositionDomain struct {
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
	transactionCosts TransactionCostsDomain
	slippage         SlippageDomain
	entryCost        decimal.Decimal
}

// NewHeldContractPositionDomain is a position known only by what is held, its margin being the notional over the
// leverage; it answers where that would be liquidated.
func NewHeldContractPositionDomain(
	direction PositionDirectionVo, entryPrice decimal.Decimal, quantity decimal.Decimal, leverage decimal.Decimal,
	maintenanceTier contractmarketdata.ContractMaintenanceMarginTierVo,
) ContractPositionDomain {
	return ContractPositionDomain{
		direction:       direction,
		entryPrice:      entryPrice,
		quantity:        quantity,
		leverage:        leverage,
		margin:          entryPrice.Mul(quantity).Div(leverage),
		maintenanceTier: maintenanceTier,
	}
}

func (c ContractPositionDomain) Direction() PositionDirectionVo {
	return c.direction
}

func (c ContractPositionDomain) EntryTime() time.Time {
	return c.entryTime
}

func (c ContractPositionDomain) Quantity() decimal.Decimal {
	return c.quantity
}

func (c ContractPositionDomain) EntryPrice() decimal.Decimal {
	return c.entryPrice
}

// ExitPrices are already rounded to the venue's ticks.
func (c ContractPositionDomain) ExitPrices() ExitPricesVo {
	return c.exitPrices
}

func (c ContractPositionDomain) OpeningMargin() decimal.Decimal {
	return c.openingMargin
}

func (c ContractPositionDomain) EntryCost() decimal.Decimal {
	return c.entryCost
}

// FundingFeePaid is net funding paid; negative means the position was paid.
func (c ContractPositionDomain) FundingFeePaid() decimal.Decimal {
	return c.fundingFeePaid
}

// LiquidationPrice solves equity = maintenance margin (q × mark × r − c): long (qE − M − c) ÷ q(1 − r), short (qE + M +
// c) ÷ q(1 + r). A long whose result is not positive cannot be liquidated.
func (c ContractPositionDomain) LiquidationPrice() decimal.Decimal {
	quantityAtEntry := c.quantity.Mul(c.entryPrice)
	cushion := c.margin.Add(c.maintenanceTier.MaintenanceAmount)
	rate := c.maintenanceTier.MaintenanceMarginRate

	if c.direction == PositionDirectionShort {
		return quantityAtEntry.Add(cushion).Div(c.quantity.Mul(oneWhole.Add(rate)))
	}

	return quantityAtEntry.Sub(cushion).Div(c.quantity.Mul(oneWhole.Sub(rate)))
}

// SettleFunding charges quantity × mark × rate, paid by longs and received by shorts when the rate is positive,
// adjusting the margin.
func (c *ContractPositionDomain) SettleFunding(
	fundingRate decimal.Decimal, markPrice decimal.Decimal,
) {
	fundingFee := c.quantity.Mul(markPrice).Mul(fundingRate)
	if c.direction == PositionDirectionShort {
		fundingFee = fundingFee.Neg()
	}

	c.fundingFeePaid = c.fundingFeePaid.Add(fundingFee)
	c.margin = c.margin.Sub(fundingFee)
}

func (c ContractPositionDomain) ProfitAt(price decimal.Decimal) decimal.Decimal {
	priceMove := price.Sub(c.entryPrice)
	if c.direction == PositionDirectionShort {
		priceMove = priceMove.Neg()
	}

	return c.quantity.Mul(priceMove)
}

// ValueAt never goes below zero, since an isolated position loses at most its margin.
func (c ContractPositionDomain) ValueAt(price decimal.Decimal) decimal.Decimal {
	return decimal.Max(decimal.Zero, c.margin.Add(c.ProfitAt(price)))
}

// ExitOn settles the open first (a mark open past liquidation liquidates, a traded open past the stop fills there),
// then the nearer of stop and liquidation within the bar, then the take profit.
func (c ContractPositionDomain) ExitOn(
	bucket contractkcandle.ContractKCandleDto, exitTime time.Time,
) (ContractClosedTradeVo, bool) {
	exitPrices := c.exitPrices
	liquidationPrice := c.LiquidationPrice()
	canBeLiquidated := liquidationPrice.IsPositive()
	worstPrice, worstMark, bestPrice := bucket.Low, bucket.MarkLow, bucket.High
	if c.direction == PositionDirectionShort {
		canBeLiquidated = true
		worstPrice, worstMark, bestPrice = bucket.High, bucket.MarkHigh, bucket.Low
	}

	liquidationReached := canBeLiquidated && c.isNoBetterThan(worstMark, liquidationPrice)
	stopReached := exitPrices.HasStopLoss && c.isNoBetterThan(worstPrice, exitPrices.StopLossPrice)
	stopIsNearer := c.isNoBetterThan(liquidationPrice, exitPrices.StopLossPrice)

	switch {
	case canBeLiquidated && c.isNoBetterThan(bucket.MarkOpen, liquidationPrice):
		return c.ClosedAt(exitTime, liquidationPrice, TradeExitReasonLiquidation), true
	case exitPrices.HasStopLoss && c.isNoBetterThan(bucket.Open, exitPrices.StopLossPrice):
		return c.ClosedAt(exitTime,
			c.exitFillFor(bucket.Open), TradeExitReasonStopLoss), true
	case stopReached && (stopIsNearer || !liquidationReached):
		return c.ClosedAt(exitTime,
			c.exitFillFor(exitPrices.StopLossPrice), TradeExitReasonStopLoss), true
	case liquidationReached:
		return c.ClosedAt(exitTime, liquidationPrice, TradeExitReasonLiquidation), true
	case exitPrices.HasTakeProfit && c.isNoBetterThan(exitPrices.TakeProfitPrice, bestPrice):
		return c.ClosedAt(exitTime,
			c.exitFillFor(exitPrices.TakeProfitPrice), TradeExitReasonTakeProfit), true
	default:
		return ContractClosedTradeVo{}, false
	}
}

// isNoBetterThan reports a price that is no better for this position than the level: at or below it for a long, at or
// above it for a short.
func (c ContractPositionDomain) isNoBetterThan(price decimal.Decimal, level decimal.Decimal) bool {
	if c.direction == PositionDirectionShort {
		return price.GreaterThanOrEqual(level)
	}

	return price.LessThanOrEqual(level)
}

// ClosedBySignalAt closes at the bar's close with slippage applied.
func (c ContractPositionDomain) ClosedBySignalAt(
	exitTime time.Time, closePrice decimal.Decimal,
) ContractClosedTradeVo {
	return c.ClosedAt(
		exitTime, c.exitFillFor(closePrice), TradeExitReasonSignal)
}

// exitFillFor applies slippage against the position for every trading exit (stop, take profit, signal).
func (c ContractPositionDomain) exitFillFor(price decimal.Decimal) decimal.Decimal {
	if c.direction == PositionDirectionShort {
		return c.slippage.BuyingAt(price)
	}

	return c.slippage.SellingAt(price)
}

// ClosedAt makes a liquidation lose exactly the opening margin plus entry charge, since the liquidation fee and funding
// already came out of the margin.
func (c ContractPositionDomain) ClosedAt(
	exitTime time.Time, exitPrice decimal.Decimal, exitReason TradeExitReasonVo,
) ContractClosedTradeVo {
	closedTrade := ContractClosedTradeVo{
		Direction:  c.direction,
		EntryTime:  c.entryTime,
		EntryPrice: c.entryPrice,
		ExitTime:   exitTime.UTC(),
		ExitPrice:  exitPrice,
		Leverage:   c.leverage,
		Quantity:   c.quantity,
		Margin:     c.openingMargin,
		EntryCost:  c.entryCost,
		ExitCost:   decimal.Zero,
		FundingFee: c.fundingFeePaid,
		ExitReason: exitReason,
	}

	if exitReason == TradeExitReasonLiquidation {
		closedTrade.Profit = c.openingMargin.Add(c.entryCost).Neg()

		return closedTrade
	}

	closedTrade.ExitCost = c.transactionCosts.ExitCostFor(
		c.quantity.Mul(exitPrice))
	// Profit is cash returned minus what was put down, capped at losing the margin when the traded price overshoots the
	// mark.
	closedTrade.Profit = c.CashReturnedFor(closedTrade).
		Sub(c.openingMargin).Sub(c.entryCost)

	return closedTrade
}

// CashReturnedFor is zero after liquidation and never negative otherwise.
func (c ContractPositionDomain) CashReturnedFor(
	closedTrade ContractClosedTradeVo,
) decimal.Decimal {
	if closedTrade.ExitReason == TradeExitReasonLiquidation {
		return decimal.Zero
	}

	return decimal.Max(decimal.Zero, c.margin.
		Add(c.ProfitAt(closedTrade.ExitPrice)).Sub(closedTrade.ExitCost))
}

// ContractPositionTermsDomain is the spot position terms (slippage included) plus leverage and the venue's trading
// rules, answering in one call how a contract position opens.
type ContractPositionTermsDomain struct {
	sizing           PositionSizingDomain
	exitLevels       ExitLevelsDomain
	transactionCosts TransactionCostsDomain
	leverage         decimal.Decimal
	slippage         SlippageDomain
	tradingRules     ContractTradingRulesDomain
}

// NewContractPositionTermsDomain builds on already-validated spot terms; leverage is at least one.
func NewContractPositionTermsDomain(
	positionTerms PositionTermsDomain,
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

// NeverOpensAnything reports whether the percentage plus its entry charge on the notional would ask for more than all
// of the cash.
func (c ContractPositionTermsDomain) NeverOpensAnything() bool {
	return c.sizing.NeverStakesUnder(c.transactionCosts.ForMarginAt(c.leverage))
}

// OpenFor opens a position facing direction at the bar's close with the available cash and reports the outcome.
func (c ContractPositionTermsDomain) OpenFor(
	direction PositionDirectionVo,
	entryTime time.Time,
	closePrice decimal.Decimal,
	availableCash decimal.Decimal,
) (ContractPositionDomain, ContractOpeningOutcomeVo) {
	entryPrice := c.slippage.BuyingAt(closePrice)
	if direction == PositionDirectionShort {
		entryPrice = c.slippage.SellingAt(closePrice)
	}

	margin, canStake := c.sizing.StakeFor(
		availableCash, c.transactionCosts.ForMarginAt(c.leverage))
	if !canStake || !entryPrice.IsPositive() {
		return ContractPositionDomain{}, ContractOpeningUnaffordable
	}

	quantity := c.tradingRules.QuantityFor(margin.Mul(c.leverage), entryPrice)
	if !c.tradingRules.Admits(quantity, entryPrice, c.leverage) {
		return ContractPositionDomain{}, ContractOpeningBlockedByTradingRules
	}

	// Margin is recomputed from the stepped-down quantity; the rounding remainder stays in the account.
	notional := quantity.Mul(entryPrice)
	actualMargin := notional.Div(c.leverage)

	exitPrices := c.exitLevels.PricesFacing(direction, entryPrice)
	exitPrices.StopLossPrice = c.tradingRules.RoundedToTick(exitPrices.StopLossPrice)
	exitPrices.TakeProfitPrice = c.tradingRules.RoundedToTick(exitPrices.TakeProfitPrice)

	return ContractPositionDomain{
		direction:        direction,
		entryTime:        entryTime.UTC(),
		entryPrice:       entryPrice,
		leverage:         c.leverage,
		quantity:         quantity,
		openingMargin:    actualMargin,
		margin:           actualMargin,
		fundingFeePaid:   decimal.Zero,
		exitPrices:       exitPrices,
		maintenanceTier:  c.tradingRules.TierFor(notional),
		transactionCosts: c.transactionCosts,
		slippage:         c.slippage,
		entryCost:        c.transactionCosts.EntryCostFor(notional),
	}, ContractOpeningOpened
}

func (c ContractPositionTermsDomain) Leverage() decimal.Decimal {
	return c.leverage
}

func (c ContractPositionTermsDomain) TransactionCosts() TransactionCostsDomain {
	return c.transactionCosts
}

func (c ContractPositionTermsDomain) Slippage() SlippageDomain {
	return c.slippage
}

// declarableContractTradingModes is in the order offered back when a declaration is not recognised.
var declarableContractTradingModes = []ContractTradingModeVo{
	ContractTradingModeLongShort,
	ContractTradingModeLongOnly,
	ContractTradingModeShortOnly,
}

// ContractTradingModeDomain decides what a signal asks a contract account to hold; spot is refused rather than read as
// long only.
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

// NewContractTradingModeDomainFacing is the one translation from the directions something faces to a trading mode: long
// alone is long only, short alone is short only, both, or neither said, is long-short.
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

func (c ContractTradingModeDomain) Value() ContractTradingModeVo {
	return c.value
}

// TargetFor maps a signal to a target position, going flat when the mode cannot face the signal's direction.
func (c ContractTradingModeDomain) TargetFor(
	signal SignalDomain,
) TargetPositionVo {
	switch signal.Value() {
	case SignalBuy:
		if c.value == ContractTradingModeShortOnly {
			return TargetPositionFlat
		}

		return TargetPositionLong
	case SignalSell:
		if c.value == ContractTradingModeLongOnly {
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

// ErrContractTradingRulesMissing marks a contract whose specification has not been read yet, so nothing can say when
// its position would be liquidated.
var ErrContractTradingRulesMissing = errors.New(
	"這個合約標的還沒有交易規格，說不出它的倉位什麼時候撐不住——" +
		"請先把它加入合約追蹤名單，等規格刷新之後再重演")

// ContractTradingRulesDomain is the venue's trading specification and maintenance margin ladder for one symbol, so a
// replay refuses and liquidates exactly where the venue would.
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

// NewContractTradingRulesDomain refuses an unknown symbol or one without a specification, since without its maintenance
// margin rate liquidation cannot be judged.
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
func (c ContractTradingRulesDomain) MaximumLeverage() (int, bool) {
	if !c.hasLadder {
		return 0, false
	}

	maximumLeverage := 0
	for _, tier := range c.tiers {
		maximumLeverage = max(maximumLeverage, tier.MaximumLeverage)
	}

	return maximumLeverage, true
}

// QuantityFor steps the quantity down to what the venue accepts, since rounding down never spends margin that was not
// asked for; price must be positive.
func (c ContractTradingRulesDomain) QuantityFor(
	notional decimal.Decimal, price decimal.Decimal,
) decimal.Decimal {
	if !c.quantityStep.IsPositive() {
		return notional.DivRound(price, unsteppedQuantityScale+2).Truncate(unsteppedQuantityScale)
	}

	stepCount := notional.DivRound(
		price.Mul(c.quantityStep), unsteppedQuantityScale).Floor()

	return stepCount.Mul(c.quantityStep)
}

func (c ContractTradingRulesDomain) Admits(
	quantity decimal.Decimal, price decimal.Decimal, leverage decimal.Decimal,
) bool {
	_, isRefused := c.RefusalFor(quantity, price, leverage)

	return !isRefused
}

// RefusalFor checks minimum quantity, then minimum notional, then the tier's leverage limit, naming the first rule
// broken.
func (c ContractTradingRulesDomain) RefusalFor(
	quantity decimal.Decimal, price decimal.Decimal, leverage decimal.Decimal,
) (ContractOrderRefusalVo, bool) {
	notional := quantity.Mul(price)
	refusal := ContractOrderRefusalVo{
		Quantity:        quantity,
		MinimumQuantity: c.minimumQuantity,
		Notional:        notional,
		MinimumNotional: c.minimumNotional,
	}

	if !quantity.IsPositive() || quantity.LessThan(c.minimumQuantity) {
		refusal.Reason = ContractOrderRefusalBelowMinimumQuantity

		return refusal, true
	}

	if notional.LessThan(c.minimumNotional) {
		refusal.Reason = ContractOrderRefusalBelowMinimumNotional

		return refusal, true
	}

	if !c.hasLadder {
		return ContractOrderRefusalVo{}, false
	}

	tierMaximumLeverage := c.TierFor(notional).MaximumLeverage
	if leverage.GreaterThan(decimal.NewFromInt(int64(tierMaximumLeverage))) {
		refusal.Reason = ContractOrderRefusalAboveTierLeverage
		refusal.TierMaximumLeverage = tierMaximumLeverage

		return refusal, true
	}

	return ContractOrderRefusalVo{}, false
}

// HasLadder reports whether the full ladder is held rather than the specification's single stand-in tier.
func (c ContractTradingRulesDomain) HasLadder() bool {
	return c.hasLadder
}

// TierFor is the first tier whose cap the notional does not exceed, or the last tier when it exceeds every cap.
func (c ContractTradingRulesDomain) TierFor(
	notional decimal.Decimal,
) contractmarketdata.ContractMaintenanceMarginTierVo {
	for _, tier := range c.tiers {
		if notional.LessThanOrEqual(tier.NotionalCap) {
			return tier
		}
	}

	return c.tiers[len(c.tiers)-1]
}

// RoundedToTick rounds to the nearest quotable price, leaving it unchanged when no tick is specified.
func (c ContractTradingRulesDomain) RoundedToTick(price decimal.Decimal) decimal.Decimal {
	if !c.tickSize.IsPositive() {
		return price
	}

	return price.Div(c.tickSize).Round(0).Mul(c.tickSize)
}

func (c ContractTradingRulesDomain) MaintenanceMarginBasisDto() MaintenanceMarginBasisDto {
	if !c.hasLadder {
		return MaintenanceMarginBasisDto{Kind: maintenanceMarginBasisSmallestTier}
	}

	confirmedAt := c.ladderConfirmedAt

	return MaintenanceMarginBasisDto{Kind: maintenanceMarginBasisTiers, ConfirmedAt: &confirmedAt}
}
