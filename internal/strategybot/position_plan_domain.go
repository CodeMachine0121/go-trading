package strategybot

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

// strategyBotHundredPercent is what a bot's shares and distances are percentages of.
var strategyBotHundredPercent = decimal.NewFromInt(100)

// smallestStrategyBotLeverage borrows nothing, which is also what a spot bot trades at.
var smallestStrategyBotLeverage = decimal.NewFromInt(1)

// PositionPlanDomain computes a bot's suggested stake and exits each round; its zero value is a bot with no plan, for which PlanFor simply suggests nothing.
type PositionPlanDomain struct {
	// A zero capital is what makes this the zero value, so no separate flag can contradict it.
	capital    decimal.Decimal
	sizing     position.PositionSizingDomain
	stopLoss   decimal.Decimal
	takeProfit decimal.Decimal
	// exitLevels is the replay's own model, so a suggestion and a replay can never place a stop differently.
	exitLevels position.BacktestExitLevelsDomain
	// leverage zero means a spot plan whose notional is the stake; allowed values were settled at save time.
	leverage decimal.Decimal
	// allocationPercentage is non-zero once the capital has been narrowed to one watched symbol's share of totalCapital.
	allocationPercentage decimal.Decimal
	totalCapital         decimal.Decimal
}

// NewPositionPlanDomain only enforces rules on stored figures, since it reruns every round on old settings; no capital yields the zero value rather than an error.
func NewPositionPlanDomain(
	settings PositionPlanSettingsDto,
) (PositionPlanDomain, error) {
	if !settings.Capital.IsPositive() {
		return PositionPlanDomain{}, nil
	}

	sizing, sizingError := position.NewPositionSizingDomain(settings.SizingMode, settings.SizingValue)
	if sizingError != nil {
		return PositionPlanDomain{}, sizingError
	}

	exitLevels, exitLevelsError := position.NewBacktestExitLevelsDomain(
		settings.StopLossPercentage, settings.TakeProfitPercentage)
	if exitLevelsError != nil {
		return PositionPlanDomain{}, exitLevelsError
	}

	return PositionPlanDomain{
		capital:    settings.Capital,
		sizing:     sizing,
		stopLoss:   settings.StopLossPercentage,
		takeProfit: settings.TakeProfitPercentage,
		exitLevels: exitLevels,
		leverage:   settings.Leverage,
	}, nil
}

// AllocatedTo narrows the capital to a watched symbol's share, so sizing, exits and leverage all work within that share; a share that is not positive leaves the plan whole.
func (positionPlanDomain PositionPlanDomain) AllocatedTo(allocationPercentage decimal.Decimal) PositionPlanDomain {
	if !allocationPercentage.IsPositive() {
		return positionPlanDomain
	}

	allocatedPlan := positionPlanDomain
	allocatedPlan.capital = positionPlanDomain.capital.Mul(allocationPercentage).Div(strategyBotHundredPercent)
	allocatedPlan.allocationPercentage = allocationPercentage
	allocatedPlan.totalCapital = positionPlanDomain.capital

	return allocatedPlan
}

// allocated marks a suggestion sized within a share smaller than the whole capital, so the reader is told which share it came from.
func (positionPlanDomain PositionPlanDomain) allocated(positionPlanDto PositionPlanDto) PositionPlanDto {
	if !positionPlanDomain.allocationPercentage.IsPositive() ||
		positionPlanDomain.allocationPercentage.GreaterThanOrEqual(strategyBotHundredPercent) {
		return positionPlanDto
	}

	positionPlanDto.PartiallyAllocated = true
	positionPlanDto.TotalCapital = positionPlanDomain.totalCapital
	positionPlanDto.AllocationPercentage = positionPlanDomain.allocationPercentage
	positionPlanDto.AllocatedCapital = positionPlanDomain.capital

	return positionPlanDto
}

// ToSettingsDto hands back nothing for a bot without a plan.
func (positionPlanDomain PositionPlanDomain) ToSettingsDto() PositionPlanSettingsDto {
	if !positionPlanDomain.capital.IsPositive() {
		return PositionPlanSettingsDto{}
	}

	return PositionPlanSettingsDto{
		Capital:              positionPlanDomain.capital,
		SizingMode:           string(positionPlanDomain.sizing.Mode()),
		SizingValue:          positionPlanDomain.sizing.Value(),
		StopLossPercentage:   positionPlanDomain.stopLoss,
		TakeProfitPercentage: positionPlanDomain.takeProfit,
		Leverage:             positionPlanDomain.leverage,
	}
}

// PlanFor suggests nothing when there is no capital, no reference price, or a target that is not long or short; short targets swap both exits.
func (positionPlanDomain PositionPlanDomain) PlanFor(
	target position.TargetPositionVo, referencePrice decimal.Decimal, hasReference bool,
) (PositionPlanDto, bool) {
	if !positionPlanDomain.capital.IsPositive() || !hasReference {
		return PositionPlanDto{}, false
	}

	if target != position.TargetPositionLong && target != position.TargetPositionShort {
		return PositionPlanDto{}, false
	}

	// No transaction costs: live advice is about a trade nobody has placed.
	stake, affordable := positionPlanDomain.sizing.StakeFor(
		positionPlanDomain.capital, position.BacktestTransactionCostsDomain{})
	if !affordable {
		// Not an error: an unaffordable fixed amount is reported rather than printing a stake nobody can put down.
		return positionPlanDomain.allocated(PositionPlanDto{Stake: stake, Affordable: false}), true
	}

	// A spot plan borrows nothing, the same as 1x.
	leverage := decimal.Max(positionPlanDomain.leverage, smallestStrategyBotLeverage)
	notional := stake.Mul(leverage)
	direction := position.PositionDirectionLong
	if target == position.TargetPositionShort {
		direction = position.PositionDirectionShort
	}

	exitPrices := positionPlanDomain.exitLevels.PricesFacing(direction, referencePrice)

	positionPlanDto := PositionPlanDto{
		Stake:           stake,
		Affordable:      true,
		StopLossPrice:   exitPrices.StopLossPrice,
		HasStopLoss:     exitPrices.HasStopLoss,
		TakeProfitPrice: exitPrices.TakeProfitPrice,
		HasTakeProfit:   exitPrices.HasTakeProfit,
		Direction:       string(direction),
		Leverage:        leverage,
		Notional:        notional,
	}

	if positionPlanDto.HasStopLoss {
		// Losses scale with the notional, not the margin.
		positionPlanDto.LossAtStop = positionPlanDomain.exitLevels.LossAtStop(notional)
		// A simple whole-margin check that ignores maintenance margin, as the message states.
		positionPlanDto.LiquidatesBeforeStop = positionPlanDomain.leverage.IsPositive() &&
			positionPlanDomain.stopLoss.Mul(leverage).GreaterThanOrEqual(strategyBotHundredPercent)
	}

	if positionPlanDto.HasTakeProfit {
		positionPlanDto.GainAtTarget = positionPlanDomain.exitLevels.GainAtTarget(notional)
	}

	return positionPlanDomain.allocated(positionPlanDto), true
}

// NeedsVenue reports whether a suggestion needs the venue's rules at all, so a round with nothing affordable to place reads nothing from the venue.
func (positionPlanDomain PositionPlanDomain) NeedsVenue(target position.TargetPositionVo, hasReference bool) bool {
	if !positionPlanDomain.capital.IsPositive() || !hasReference ||
		(target != position.TargetPositionLong && target != position.TargetPositionShort) {
		return false
	}

	_, affordable := positionPlanDomain.sizing.StakeFor(
		positionPlanDomain.capital, position.BacktestTransactionCostsDomain{})

	return affordable
}

// PlanOnContractVenue opens the suggestion with the contract replay's own opening model (no costs or slippage), so quantity, margin, ticks, refusals and liquidation match a replay.
// Without known trading rules it falls back to PlanFor and says so; the funding estimate is added either way.
func (positionPlanDomain PositionPlanDomain) PlanOnContractVenue(
	target position.TargetPositionVo,
	referencePrice decimal.Decimal,
	referenceTime time.Time,
	venue ContractStrategyBotVenueDomain,
) (PositionPlanDto, bool) {
	plainPlan, suggests := positionPlanDomain.PlanFor(target, referencePrice, true)
	if !suggests || !plainPlan.Affordable {
		return plainPlan, suggests
	}

	tradingRules, hasTradingRules := venue.TradingRules()
	if !hasTradingRules {
		plainPlan.ForContract = true
		plainPlan.LacksTradingSpecification = true

		return venue.WithFundingEstimate(plainPlan), true
	}

	leverage := decimal.Max(positionPlanDomain.leverage, smallestStrategyBotLeverage)
	direction := position.PositionDirectionVo(plainPlan.Direction)
	contractPosition, outcome := position.NewContractPositionTermsDomain(
		position.NewBacktestPositionTermsDomain(
			positionPlanDomain.sizing, positionPlanDomain.exitLevels,
			position.BacktestTransactionCostsDomain{}, position.BacktestSlippageDomain{}),
		leverage, tradingRules,
	).OpenFor(direction, referenceTime, referencePrice, positionPlanDomain.capital)

	// An unopenable price keeps the plain suggestion rather than deriving a liquidation from a position never opened.
	if outcome == position.ContractOpeningUnaffordable {
		plainPlan.ForContract = true

		return venue.WithFundingEstimate(plainPlan), true
	}

	if outcome == position.ContractOpeningBlockedByTradingRules {
		refusal, _ := tradingRules.RefusalFor(
			tradingRules.QuantityFor(plainPlan.Stake.Mul(leverage), referencePrice), referencePrice, leverage)

		return positionPlanDomain.allocated(PositionPlanDto{
			Stake:           plainPlan.Stake,
			Affordable:      true,
			Direction:       plainPlan.Direction,
			Leverage:        leverage,
			Notional:        plainPlan.Notional,
			ForContract:     true,
			VenueRefusal:    refusal.ToDto(),
			HasVenueRefusal: true,
		}), true
	}

	notional := contractPosition.Quantity().Mul(contractPosition.EntryPrice())
	exitPrices := contractPosition.ExitPrices()
	// Judged on the tick-rounded price so a liquidation price of zero is never printed.
	liquidationPrice := contractPosition.LiquidationPrice()
	roundedLiquidationPrice := tradingRules.RoundedToTick(liquidationPrice)
	cannotBeLiquidated := !liquidationPrice.IsPositive() || !roundedLiquidationPrice.IsPositive()

	positionPlanDto := PositionPlanDto{
		Stake:                       contractPosition.OpeningMargin(),
		Affordable:                  true,
		StopLossPrice:               exitPrices.StopLossPrice,
		HasStopLoss:                 exitPrices.HasStopLoss,
		TakeProfitPrice:             exitPrices.TakeProfitPrice,
		HasTakeProfit:               exitPrices.HasTakeProfit,
		Direction:                   plainPlan.Direction,
		Leverage:                    leverage,
		Notional:                    notional,
		ForContract:                 true,
		Quantity:                    contractPosition.Quantity(),
		HasQuantity:                 true,
		CannotBeLiquidated:          cannotBeLiquidated,
		HasLiquidationPrice:         !cannotBeLiquidated,
		LiquidationFromSmallestTier: !tradingRules.HasLadder(),
	}

	if !cannotBeLiquidated {
		positionPlanDto.LiquidationPrice = roundedLiquidationPrice
	}

	if positionPlanDto.HasStopLoss {
		positionPlanDto.LossAtStop = positionPlanDomain.exitLevels.LossAtStop(notional)
		// Same rule as the replay: compare against the unrounded price, with a stop exactly at it firing first.
		positionPlanDto.LiquidatesBeforeStop = !cannotBeLiquidated &&
			((direction == position.PositionDirectionLong &&
				positionPlanDto.StopLossPrice.LessThan(liquidationPrice)) ||
				(direction == position.PositionDirectionShort &&
					positionPlanDto.StopLossPrice.GreaterThan(liquidationPrice)))
	}

	if positionPlanDto.HasTakeProfit {
		positionPlanDto.GainAtTarget = positionPlanDomain.exitLevels.GainAtTarget(notional)
	}

	return venue.WithFundingEstimate(positionPlanDomain.allocated(positionPlanDto)), true
}

// StrategyBotPositionSuggestionDomain is the position one round suggests, worked out once so the message, the history and the auto order show the same figures.
type StrategyBotPositionSuggestionDomain struct {
	round        StrategyBotRoundDto
	positionPlan PositionPlanDomain
	isOnContract bool
	target       position.TargetPositionVo
}

// NewStrategyBotPositionSuggestionDomain fails on stored settings no one can read, for which a round suggests nothing.
func NewStrategyBotPositionSuggestionDomain(round StrategyBotRoundDto) (StrategyBotPositionSuggestionDomain, error) {
	wholePositionPlan, positionPlanError := NewPositionPlanDomain(round.PositionPlanSettings)
	if positionPlanError != nil {
		return StrategyBotPositionSuggestionDomain{}, positionPlanError
	}

	// The target holding depends on the account and, for contracts, the trading mode.
	market := NewStrategyBotMarketDomain(round.MarketDataKind, round.ContractTradingMode)

	return StrategyBotPositionSuggestionDomain{
		round:        round,
		positionPlan: wholePositionPlan.AllocatedTo(round.AllocationPercentage),
		isOnContract: market.IsContract(),
		target:       market.TargetFor(position.NewSignalDomain(position.SignalVo(round.Verdict))),
	}, nil
}

// NeedsVenue is a contract round with a position to suggest, the only one worked out by the venue's rules.
func (suggestionDomain StrategyBotPositionSuggestionDomain) NeedsVenue() bool {
	return suggestionDomain.isOnContract &&
		suggestionDomain.positionPlan.NeedsVenue(suggestionDomain.target, suggestionDomain.round.HasReference)
}

// ToRoundDto is the round with the position it suggests without asking the venue, if any.
func (suggestionDomain StrategyBotPositionSuggestionDomain) ToRoundDto() StrategyBotRoundDto {
	round := suggestionDomain.round
	round.PositionPlan, round.HasPositionPlan = suggestionDomain.positionPlan.PlanFor(
		suggestionDomain.target, round.ReferencePrice, round.HasReference)

	return round
}

// ToRoundDtoOn is the round with the position it suggests by the venue's rules.
func (suggestionDomain StrategyBotPositionSuggestionDomain) ToRoundDtoOn(venue ContractStrategyBotVenueDomain) StrategyBotRoundDto {
	round := suggestionDomain.round
	round.PositionPlan, round.HasPositionPlan = suggestionDomain.positionPlan.PlanOnContractVenue(
		suggestionDomain.target, round.ReferencePrice, round.ReferenceTime, venue)

	return round
}

// strategyBotAllocationDecimalPlaces keeps shares readable and makes the equal split's rounding predictable.
const strategyBotAllocationDecimalPlaces = 2

// StrategyBotCapitalAllocationDomain is how a bot's total capital is shared among its watched symbols: fixed shares, never borrowed, summing to at most 100%.
type StrategyBotCapitalAllocationDomain struct {
	percentages map[string]decimal.Decimal
}

// NewStrategyBotCapitalAllocationDomain checks the owner's shares when any are given; given none, it keeps the retained shares if they still cover exactly these symbols validly, and otherwise splits equally, so it never refuses an owner who gave nothing.
// The symbols must already be normalized.
func NewStrategyBotCapitalAllocationDomain(
	symbols []string, requested []StrategyBotCapitalAllocationDto, retained []StrategyBotCapitalAllocationDto,
) (StrategyBotCapitalAllocationDomain, error) {
	ownerGave := len(requested) > 0
	given := requested
	if !ownerGave {
		given = retained
	}

	percentages := map[string]decimal.Decimal{}
	refusal := error(nil)
	for _, allocation := range given {
		tradingSymbol, symbolError := market.NewTradingSymbolDomain(strings.TrimSpace(allocation.Symbol))
		_, alreadyGiven := percentages[tradingSymbol.Value()]
		switch {
		case symbolError != nil:
			refusal = fmt.Errorf("%w: 資金分配裡的交易標的有誤：%w", ErrStrategyBotValidation, symbolError)
		case !slices.Contains(symbols, tradingSymbol.Value()):
			refusal = fmt.Errorf("%w: %s 不是這台機器人的監聽標的", ErrStrategyBotValidation, tradingSymbol.Value())
		case alreadyGiven:
			refusal = fmt.Errorf("%w: %s 的分配比例給了兩次", ErrStrategyBotValidation, tradingSymbol.Value())
		}
		if refusal != nil {
			break
		}
		percentages[tradingSymbol.Value()] = allocation.AllocationPercentage
	}

	for _, symbol := range symbols {
		if _, hasPercentage := percentages[symbol]; refusal == nil && !hasPercentage {
			refusal = fmt.Errorf("%w: %s 沒有分配比例——要嘛每個監聽標的都給，要嘛都不給",
				ErrStrategyBotValidation, symbol)
		}
	}

	total := decimal.Zero
	for _, symbol := range symbols {
		percentage := percentages[symbol]
		switch {
		case refusal != nil:
		case !percentage.IsPositive() || percentage.GreaterThan(strategyBotHundredPercent):
			refusal = fmt.Errorf("%w: %s 的分配比例必須大於 0、不超過 100（單位：%%）", ErrStrategyBotValidation, symbol)
		case !percentage.Equal(percentage.Truncate(strategyBotAllocationDecimalPlaces)):
			refusal = fmt.Errorf("%w: %s 的分配比例最多到小數點後兩位", ErrStrategyBotValidation, symbol)
		}
		total = total.Add(percentage)
	}

	if refusal == nil && total.GreaterThan(strategyBotHundredPercent) {
		refusal = fmt.Errorf("%w: 分配比例加起來是 %s%%，不得超過 100%%", ErrStrategyBotValidation, total.String())
	}

	if refusal == nil {
		return StrategyBotCapitalAllocationDomain{percentages: percentages}, nil
	}

	if ownerGave {
		return StrategyBotCapitalAllocationDomain{}, refusal
	}

	// Truncated, with the remainder left unallocated, so an equal split never sums past 100%.
	equalShare := decimal.Zero
	if len(symbols) > 0 {
		equalShare = strategyBotHundredPercent.Div(decimal.NewFromInt(int64(len(symbols)))).
			Truncate(strategyBotAllocationDecimalPlaces)
	}
	equalPercentages := map[string]decimal.Decimal{}
	for _, symbol := range symbols {
		equalPercentages[symbol] = equalShare
	}

	return StrategyBotCapitalAllocationDomain{percentages: equalPercentages}, nil
}

// PercentageOf is the symbol's share in percent; zero for a symbol the bot does not watch.
func (capitalAllocationDomain StrategyBotCapitalAllocationDomain) PercentageOf(symbol string) decimal.Decimal {
	return capitalAllocationDomain.percentages[symbol]
}
