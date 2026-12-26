// Package testsupport holds what the tests of several features set up the same way. Only tests may import it.
package testsupport

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// The markets below are the ones the tests of the features above market share. The tests of market itself keep their own:
// inside its package they cannot import a folder that imports market.

// TaipeiLocation is a fixed offset so tests don't depend on the machine's timezone database.
var TaipeiLocation = time.FixedZone("Asia/Taipei", 8*60*60)

// TaiwanStockRules: 09:00–13:30 Taipei, Monday–Friday, rostered, five symbols per channel.
func TaiwanStockRules() market.MarketRulesVo {
	return market.MarketRulesVo{
		TradingSession: market.TradingSessionVo{
			Location:   TaipeiLocation,
			DailyStart: 9 * time.Hour,
			DailyEnd:   13*time.Hour + 30*time.Minute,
			Weekdays: []time.Weekday{
				time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday,
			},
		},
		FollowsFixedRoster:         true,
		SimultaneousChannelCeiling: 1,
		SymbolsPerLiveChannel:      5,
	}
}

// MarketCatalog holds the round-the-clock market and the one that follows TaiwanStockRules.
func MarketCatalog() market.MarketCatalogDomain {
	return market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{
		market.MarketCrypto:      {},
		market.MarketTaiwanStock: TaiwanStockRules(),
	})
}

// CryptoOnlyMarketCatalog holds the round-the-clock market alone, which is also what a symbol nobody registered reads as.
func CryptoOnlyMarketCatalog() market.MarketCatalogDomain {
	return market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}})
}

// TaiwanStockMarket has daily sessions, weekends off and a fixed roster.
func TaiwanStockMarket() market.MarketDomain {
	return MarketCatalog().MarketOf(string(market.MarketTaiwanStock))
}

// CryptoMarket never closes.
func CryptoMarket() market.MarketDomain {
	return MarketCatalog().MarketOf(string(market.MarketCrypto))
}

// MustParseTime reads an RFC 3339 time and ends the test when it is none.
func MustParseTime(t *testing.T, value string) time.Time {
	t.Helper()

	parsedTime, parseError := time.Parse(time.RFC3339, value)
	require.NoError(t, parseError)

	return parsedTime
}
