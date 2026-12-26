package strategyscript

import (
	"fmt"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// StrategyScriptMarketDataKindDomain is the kind of market data a stored strategy script reads, refusing in the script's own words.
type StrategyScriptMarketDataKindDomain struct {
	marketDataKind market.MarketDataKindDomain
}

func NewStrategyScriptMarketDataKindDomain(marketDataKind market.MarketDataKindDomain) StrategyScriptMarketDataKindDomain {
	return StrategyScriptMarketDataKindDomain{marketDataKind: marketDataKind}
}

// Retaining keeps the kind when a rewrite omits or restates it and refuses a switch.
func (kindDomain StrategyScriptMarketDataKindDomain) Retaining(requested string) (market.MarketDataKindDomain, error) {
	retained, refusal := kindDomain.marketDataKind.Retaining(requested, "這支策略腳本", "一支")
	if refusal != nil {
		return market.MarketDataKindDomain{}, fmt.Errorf("%w: %w", ErrStrategyScriptValidation, refusal)
	}

	return retained, nil
}

// RequireRunnableAs refuses a mismatched kind up front, rather than letting the script fail as if it were written wrong.
func (kindDomain StrategyScriptMarketDataKindDomain) RequireRunnableAs(expected market.MarketDataKindVo) error {
	if kindDomain.marketDataKind.Value() == expected {
		return nil
	}

	return fmt.Errorf("%w: 這支策略腳本吃的是%s，不能拿來做這一種指標計算",
		ErrStrategyScriptMarketDataKindMismatch, kindDomain.marketDataKind.Label())
}

// RequireReplayableAs is RequireRunnableAs worded for a replay.
func (kindDomain StrategyScriptMarketDataKindDomain) RequireReplayableAs(expected market.MarketDataKindVo) error {
	if kindDomain.marketDataKind.Value() == expected {
		return nil
	}

	return fmt.Errorf("%w: 這支策略腳本吃的是%s，不能拿來做這一種重演",
		ErrStrategyScriptMarketDataKindMismatch, kindDomain.marketDataKind.Label())
}
