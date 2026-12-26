package assistantqueries_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/application/assistantqueries"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

type tradingSymbolListAssistantQueryUnderTest struct {
	assistantQuery          *assistantqueries.TradingSymbolListAssistantQuery
	tradingSymbolRepository *tradingsymbol.MockTradingSymbolRepository
}

// newTradingSymbolListAssistantQueryUnderTest mocks only storage, so the assistant gets what a person's own request would.
func newTradingSymbolListAssistantQueryUnderTest(t *testing.T) tradingSymbolListAssistantQueryUnderTest {
	controller := gomock.NewController(t)
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(controller)

	return tradingSymbolListAssistantQueryUnderTest{
		assistantQuery: assistantqueries.NewTradingSymbolListAssistantQuery(
			tradingsymbol.NewTradingSymbolApplication(
				tradingsymbol.NewTradingSymbolService(
					tradingSymbolRepository, tradingsymbol.NewMockKCandleSymbolLister(controller),
					tradingsymbol.NewMockSymbolLookupProxy(controller), tradingSymbolNow,
					tradingSymbolMarketCatalog()))),
		tradingSymbolRepository: tradingSymbolRepository,
	}
}

func TestTradingSymbolListAssistantQueryHandsOverEveryMarketTheSystemKnows(t *testing.T) {
	fixture := newTradingSymbolListAssistantQueryUnderTest(t)
	fixture.tradingSymbolRepository.EXPECT().FindAll(gomock.Any()).
		Return([]tradingsymbol.TradingSymbol{{Symbol: "BTCUSDT"}, {Symbol: "ETHUSDT"}}, nil)

	outcome, runError := fixture.assistantQuery.Run(t.Context(), assistantOrigin, "{}")

	require.NoError(t, runError)
	assert.JSONEq(t, `{"symbols":["BTCUSDT","ETHUSDT"]}`, outcome)
}

func TestTradingSymbolListAssistantQueryAnswersKnowingNoneAsAnEmptyList(t *testing.T) {
	// An empty system is an answer to relay, not a refusal.
	fixture := newTradingSymbolListAssistantQueryUnderTest(t)
	fixture.tradingSymbolRepository.EXPECT().FindAll(gomock.Any()).
		Return([]tradingsymbol.TradingSymbol{}, nil)

	outcome, runError := fixture.assistantQuery.Run(t.Context(), assistantOrigin, "{}")

	require.NoError(t, runError)
	assert.JSONEq(t, `{"symbols":[]}`, outcome)
}

func TestTradingSymbolListAssistantQueryReportsAFailureToRead(t *testing.T) {
	fixture := newTradingSymbolListAssistantQueryUnderTest(t)
	fixture.tradingSymbolRepository.EXPECT().FindAll(gomock.Any()).
		Return(nil, errors.New("storage unavailable"))

	_, runError := fixture.assistantQuery.Run(t.Context(), assistantOrigin, "{}")

	require.Error(t, runError)
}

// tradingSymbolNow is a fixed moment, so registration times are stated rather than read from the wall clock.
func tradingSymbolNow() time.Time {
	return time.Date(2026, 9, 7, 1, 0, 0, 0, time.UTC)
}

func tradingSymbolMarketCatalog() market.MarketCatalogDomain {
	return market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{
		market.MarketCrypto: {},
	})
}
