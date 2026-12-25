package assistantqueries_test

import (
	"testing"

	"go.uber.org/mock/gomock"

	domaininterface "github.com/CodeMachine0121/go-trading/internal/domain/interface"
	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
)

// unregisteredTradingSymbols answers every spot replay's market lookup with "not registered", which reads as the round-the-clock market every replay had before markets mattered to it.
func unregisteredTradingSymbols(t *testing.T) domaininterface.ITradingSymbolRepository {
	t.Helper()

	tradingSymbolRepository := mocks.NewMockITradingSymbolRepository(gomock.NewController(t))
	tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).
		Return(entities.TradingSymbol{}, false, nil).AnyTimes()

	return tradingSymbolRepository
}

func fallbackMarketCatalog() domains.MarketCatalogDomain {
	return domains.NewMarketCatalogDomain(map[vo.MarketVo]vo.MarketRulesVo{vo.MarketCrypto: {}})
}
