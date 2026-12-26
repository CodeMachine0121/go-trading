package assistantqueries_test

import (
	"testing"

	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// unregisteredTradingSymbols answers every spot replay's market lookup with "not registered", which reads as the round-the-clock market every replay had before markets mattered to it.
func unregisteredTradingSymbols(t *testing.T) tradingsymbol.ITradingSymbolRepository {
	t.Helper()

	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(gomock.NewController(t))
	tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).
		Return(tradingsymbol.TradingSymbol{}, false, nil).AnyTimes()

	return tradingSymbolRepository
}

func fallbackMarketCatalog() market.MarketCatalogDomain {
	return market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}})
}
