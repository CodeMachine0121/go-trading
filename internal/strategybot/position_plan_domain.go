package strategybot

import (
	"time"

	"github.com/shopspring/decimal"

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
	exitLevels position.ExitLevelsDomain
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

	exitLevels, exitLevelsError := position.NewExitLevelsDomain(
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
func (p PositionPlanDomain) AllocatedTo(allocationPercentage decimal.Decimal) PositionPlanDomain {
	if !allocationPercentage.IsPositive() {
		return p
	}

	allocatedPlan := p
	allocatedPlan.capital = p.capital.Mul(allocationPercentage).Div(strategyBotHundredPercent)
	allocatedPlan.allocationPercentage = allocationPercentage
	allocatedPlan.totalCapital = p.capital

	return allocatedPlan
}

// allocated marks a suggestion sized within a share smaller than the whole capital, so the reader is told which share it came from.
func (p PositionPlanDomain) allocated(positionPlanDto PositionPlanDto) PositionPlanDto {
	if !p.allocationPercentage.IsPositive() ||
		p.allocationPercentage.GreaterThanOrEqual(strategyBotHundredPercent) {
		return positionPlanDto
	}

	positionPlanDto.PartiallyAllocated = true
	positionPlanDto.TotalCapital = p.totalCapital
	positionPlanDto.AllocationPercentage = p.allocationPercentage
	positionPlanDto.AllocatedCapital = p.capital

	return positionPlanDto
}

// ToSettingsDto hands back nothing for a bot without a plan.
func (p PositionPlanDomain) ToSettingsDto() PositionPlanSettingsDto {
	if !p.capital.IsPositive() {
		return PositionPlanSettingsDto{}
	}

	return PositionPlanSettingsDto{
		Capital:              p.capital,
		SizingMode:           string(p.sizing.Mode()),
		SizingValue:          p.sizing.Value(),
		StopLossPercentage:   p.stopLoss,
		TakeProfitPercentage: p.takeProfit,
		Leverage:             p.leverage,
	}
}

// PlanFor suggests nothing when there is no capital, no reference price, or a target that is not long or short; short targets swap both exits.
func (p PositionPlanDomain) PlanFor(
	target position.TargetPositionVo, referencePrice decimal.Decimal, hasReference bool,
) (PositionPlanDto, bool) {
	if !p.capital.IsPositive() || !hasReference {
		return PositionPlanDto{}, false
	}

	if target != position.TargetPositionLong && target != position.TargetPositionShort {
		return PositionPlanDto{}, false
	}

	// No transaction costs: live advice is about a trade nobody has placed.
	stake, affordable := p.sizing.StakeFor(
		p.capital, position.TransactionCostsDomain{})
	if !affordable {
		// Not an error: an unaffordable fixed amount is reported rather than printing a stake nobody can put down.
		return p.allocated(PositionPlanDto{Stake: stake, Affordable: false}), true
	}

	// A spot plan borrows nothing, the same as 1x.
	leverage := decimal.Max(p.leverage, smallestStrategyBotLeverage)
	notional := stake.Mul(leverage)
	direction := position.PositionDirectionLong
	if target == position.TargetPositionShort {
		direction = position.PositionDirectionShort
	}

	exitPrices := p.exitLevels.PricesFacing(direction, referencePrice)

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
		positionPlanDto.LossAtStop = p.exitLevels.LossAtStop(notional)
		// A simple whole-margin check that ignores maintenance margin, as the message states.
		positionPlanDto.LiquidatesBeforeStop = p.leverage.IsPositive() &&
			p.stopLoss.Mul(leverage).GreaterThanOrEqual(strategyBotHundredPercent)
	}

	if positionPlanDto.HasTakeProfit {
		positionPlanDto.GainAtTarget = p.exitLevels.GainAtTarget(notional)
	}

	return p.allocated(positionPlanDto), true
}

// NeedsVenue reports whether a suggestion needs the venue's rules at all, so a round with nothing affordable to place reads nothing from the venue.
func (p PositionPlanDomain) NeedsVenue(target position.TargetPositionVo, hasReference bool) bool {
	if !p.capital.IsPositive() || !hasReference ||
		(target != position.TargetPositionLong && target != position.TargetPositionShort) {
		return false
	}

	_, affordable := p.sizing.StakeFor(
		p.capital, position.TransactionCostsDomain{})

	return affordable
}

// PlanOnContractVenue opens the suggestion with the contract replay's own opening model (no costs or slippage), so quantity, margin, ticks, refusals and liquidation match a replay.
// Without known trading rules it falls back to PlanFor and says so; the funding estimate is added either way.
func (p PositionPlanDomain) PlanOnContractVenue(
	target position.TargetPositionVo,
	referencePrice decimal.Decimal,
	referenceTime time.Time,
	venue ContractStrategyBotVenueDomain,
) (PositionPlanDto, bool) {
	plainPlan, suggests := p.PlanFor(target, referencePrice, true)
	if !suggests || !plainPlan.Affordable {
		return plainPlan, suggests
	}

	tradingRules, hasTradingRules := venue.TradingRules()
	if !hasTradingRules {
		plainPlan.ForContract = true
		plainPlan.LacksTradingSpecification = true

		return venue.WithFundingEstimate(plainPlan), true
	}

	leverage := decimal.Max(p.leverage, smallestStrategyBotLeverage)
	direction := position.PositionDirectionVo(plainPlan.Direction)
	contractPosition, outcome := position.NewContractPositionTermsDomain(
		position.NewPositionTermsDomain(
			p.sizing, p.exitLevels,
			position.TransactionCostsDomain{}, position.SlippageDomain{}),
		leverage, tradingRules,
	).OpenFor(direction, referenceTime, referencePrice, p.capital)

	// An unopenable price keeps the plain suggestion rather than deriving a liquidation from a position never opened.
	if outcome == position.ContractOpeningUnaffordable {
		plainPlan.ForContract = true

		return venue.WithFundingEstimate(plainPlan), true
	}

	if outcome == position.ContractOpeningBlockedByTradingRules {
		refusal, _ := tradingRules.RefusalFor(
			tradingRules.QuantityFor(plainPlan.Stake.Mul(leverage), referencePrice), referencePrice, leverage)

		return p.allocated(PositionPlanDto{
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

	return venue.WithFundingEstimate(p.allocated(NewContractPlannedOpeningDomain(
		contractPosition, direction, tradingRules, p.exitLevels).ToPositionPlanDto(leverage))), true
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
func (s StrategyBotPositionSuggestionDomain) NeedsVenue() bool {
	return s.isOnContract &&
		s.positionPlan.NeedsVenue(s.target, s.round.HasReference)
}

// ToRoundDto is the round with the position it suggests without asking the venue, if any.
func (s StrategyBotPositionSuggestionDomain) ToRoundDto() StrategyBotRoundDto {
	round := s.round
	round.PositionPlan, round.HasPositionPlan = s.positionPlan.PlanFor(
		s.target, round.ReferencePrice, round.HasReference)

	return round
}

// ToRoundDtoOn is the round with the position it suggests by the venue's rules.
func (s StrategyBotPositionSuggestionDomain) ToRoundDtoOn(venue ContractStrategyBotVenueDomain) StrategyBotRoundDto {
	round := s.round
	round.PositionPlan, round.HasPositionPlan = s.positionPlan.PlanOnContractVenue(
		s.target, round.ReferencePrice, round.ReferenceTime, venue)

	return round
}
