package tradingstrategy

import (
	"fmt"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// TradingStrategyMarketDataKindDomain is the kind of market data a stored trading strategy's signal sources all read, refusing in the trading strategy's own words.
type TradingStrategyMarketDataKindDomain struct {
	marketDataKind market.MarketDataKindDomain
}

func NewTradingStrategyMarketDataKindDomain(marketDataKind market.MarketDataKindDomain) TradingStrategyMarketDataKindDomain {
	return TradingStrategyMarketDataKindDomain{marketDataKind: marketDataKind}
}

// Retaining keeps the kind when a rewrite omits or restates it and refuses a switch.
func (kindDomain TradingStrategyMarketDataKindDomain) Retaining(requested string) (market.MarketDataKindDomain, error) {
	retained, refusal := kindDomain.marketDataKind.Retaining(requested, "這份交易策略", "一份")
	if refusal != nil {
		return market.MarketDataKindDomain{}, fmt.Errorf("%w: %w", ErrTradingStrategyValidation, refusal)
	}

	return retained, nil
}
