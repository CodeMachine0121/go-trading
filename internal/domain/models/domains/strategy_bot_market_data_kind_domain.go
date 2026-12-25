package domains

import "fmt"

// StrategyBotMarketDataKindDomain is the kind of market data a strategy bot reads every round, refusing in the bot's own words.
type StrategyBotMarketDataKindDomain struct {
	marketDataKind MarketDataKindDomain
}

func NewStrategyBotMarketDataKindDomain(marketDataKind MarketDataKindDomain) StrategyBotMarketDataKindDomain {
	return StrategyBotMarketDataKindDomain{marketDataKind: marketDataKind}
}

// Retaining keeps the kind when a rewrite omits or restates it and refuses a switch.
func (kindDomain StrategyBotMarketDataKindDomain) Retaining(requested string) (MarketDataKindDomain, error) {
	retained, refusal := kindDomain.marketDataKind.Retaining(requested, "這台機器人", "一台")
	if refusal != nil {
		return MarketDataKindDomain{}, fmt.Errorf("%w: %w", ErrStrategyBotValidation, refusal)
	}

	return retained, nil
}

// RequireFollowing refuses a trading strategy whose kind differs from the bot's, which would otherwise silently feed the wrong market shape every round.
func (kindDomain StrategyBotMarketDataKindDomain) RequireFollowing(tradingStrategyKind MarketDataKindDomain) error {
	if tradingStrategyKind.Value() == kindDomain.marketDataKind.Value() {
		return nil
	}

	return fmt.Errorf("%w: 這台機器人吃的是%s，那份交易策略吃的是%s——機器人只能引用行情種類相同的交易策略",
		ErrStrategyBotValidation, kindDomain.marketDataKind.Label(), tradingStrategyKind.Label())
}
