package binancetradingkey

import (
	"github.com/CodeMachine0121/go-trading/internal/market"
)

// TradableMarketsDomain is which kinds of trading a stored trading key may do, and therefore which kinds of bot may switch auto order on.
type TradableMarketsDomain struct {
	spotTradingEnabled     bool
	contractTradingEnabled bool
}

func NewTradableMarketsDomain(spotTradingEnabled bool, contractTradingEnabled bool) TradableMarketsDomain {
	return TradableMarketsDomain{
		spotTradingEnabled:     spotTradingEnabled,
		contractTradingEnabled: contractTradingEnabled,
	}
}

// NewTradableMarketsDomainOf reads the markets back from their stored spellings, ignoring unknown ones so they never grant anything.
func NewTradableMarketsDomainOf(tradableMarkets []string) TradableMarketsDomain {
	tradableMarketsDomain := TradableMarketsDomain{}
	for _, tradableMarket := range tradableMarkets {
		switch market.TradableMarketVo(tradableMarket) {
		case market.TradableMarketSpot:
			tradableMarketsDomain.spotTradingEnabled = true
		case market.TradableMarketContract:
			tradableMarketsDomain.contractTradingEnabled = true
		}
	}

	return tradableMarketsDomain
}

func (tradableMarketsDomain TradableMarketsDomain) IsEmpty() bool {
	return !tradableMarketsDomain.spotTradingEnabled && !tradableMarketsDomain.contractTradingEnabled
}

func (tradableMarketsDomain TradableMarketsDomain) Covers(tradableMarket market.TradableMarketVo) bool {
	switch tradableMarket {
	case market.TradableMarketSpot:
		return tradableMarketsDomain.spotTradingEnabled
	case market.TradableMarketContract:
		return tradableMarketsDomain.contractTradingEnabled
	default:
		return false
	}
}

// RequireCovering refuses a bot kind these markets cannot trade; blank kinds are spot, as every bot stored before kinds existed is a spot bot.
func (tradableMarketsDomain TradableMarketsDomain) RequireCovering(botMarketDataKind string) error {
	if market.MarketDataKindVo(botMarketDataKind) == market.MarketDataKindContractKCandle {
		if !tradableMarketsDomain.contractTradingEnabled {
			return ErrBinanceTradingKeyWithoutContractTrading
		}

		return nil
	}

	if !tradableMarketsDomain.spotTradingEnabled {
		return ErrBinanceTradingKeyWithoutSpotTrading
	}

	return nil
}

// UncoveredBotMarketDataKinds names the stored bot kinds whose auto order must be switched off; blank is listed with spot because bots stored before kinds existed are spot bots.
func (tradableMarketsDomain TradableMarketsDomain) UncoveredBotMarketDataKinds() []string {
	uncoveredKinds := make([]string, 0, 3)
	if !tradableMarketsDomain.spotTradingEnabled {
		uncoveredKinds = append(uncoveredKinds, string(market.MarketDataKindKCandle), "")
	}
	if !tradableMarketsDomain.contractTradingEnabled {
		uncoveredKinds = append(uncoveredKinds, string(market.MarketDataKindContractKCandle))
	}

	return uncoveredKinds
}
