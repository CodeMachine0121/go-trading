package strategybot

import (
	"fmt"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

// StrategyBotMarketDataKindDomain is the kind of market data a strategy bot reads every round, refusing in the bot's own words.
type StrategyBotMarketDataKindDomain struct {
	marketDataKind market.MarketDataKindDomain
}

func NewStrategyBotMarketDataKindDomain(marketDataKind market.MarketDataKindDomain) StrategyBotMarketDataKindDomain {
	return StrategyBotMarketDataKindDomain{marketDataKind: marketDataKind}
}

// Retaining keeps the kind when a rewrite omits or restates it and refuses a switch.
func (kindDomain StrategyBotMarketDataKindDomain) Retaining(requested string) (market.MarketDataKindDomain, error) {
	retained, refusal := kindDomain.marketDataKind.Retaining(requested, "這台機器人", "一台")
	if refusal != nil {
		return market.MarketDataKindDomain{}, fmt.Errorf("%w: %w", ErrStrategyBotValidation, refusal)
	}

	return retained, nil
}

// RequireFollowing refuses a trading strategy whose kind differs from the bot's, which would otherwise silently feed the wrong market shape every round.
func (kindDomain StrategyBotMarketDataKindDomain) RequireFollowing(tradingStrategyKind market.MarketDataKindDomain) error {
	if tradingStrategyKind.Value() == kindDomain.marketDataKind.Value() {
		return nil
	}

	return fmt.Errorf("%w: 這台機器人吃的是%s，那份交易策略吃的是%s——機器人只能引用行情種類相同的交易策略",
		ErrStrategyBotValidation, kindDomain.marketDataKind.Label(), tradingStrategyKind.Label())
}

// Leverage applies spot-replay rules to a spot bot and contract-replay rules (blank is 1x, below 1x refused) to a contract bot; the symbol ceiling is checked by ContractStrategyBotMarketDomain.
// It runs at save time rather than in the per-round position plan so bots saved before this rule are not silently stopped.
func (kindDomain StrategyBotMarketDataKindDomain) Leverage(
	declaredLeverage decimal.Decimal,
) (decimal.Decimal, error) {
	if !kindDomain.marketDataKind.IsContract() {
		if _, borrowingRefusal := position.NewSpotOnlyReplayDomain(
			"", declaredLeverage, decimal.Zero); borrowingRefusal != nil {
			return decimal.Zero, fmt.Errorf("%w: %w", ErrStrategyBotValidation, borrowingRefusal)
		}

		return decimal.Zero, nil
	}

	if declaredLeverage.IsZero() {
		return smallestStrategyBotLeverage, nil
	}

	if declaredLeverage.LessThan(smallestStrategyBotLeverage) {
		return decimal.Zero, fmt.Errorf(
			"%w: %w", ErrStrategyBotValidation, position.ErrLeverageMultiplierBelowOne)
	}

	return declaredLeverage, nil
}
