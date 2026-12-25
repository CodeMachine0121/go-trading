package domains_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// taipeiLocation is a fixed offset so tests don't depend on the machine's timezone database.
var taipeiLocation = time.FixedZone("Asia/Taipei", 8*60*60)

// taiwanStockRules: 09:00–13:30 Taipei, Monday–Friday, rostered, five symbols per channel.
func taiwanStockRules() market.MarketRulesVo {
	return market.MarketRulesVo{
		TradingSession: market.TradingSessionVo{
			Location:   taipeiLocation,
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

func marketCatalog() market.MarketCatalogDomain {
	return market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{
		market.MarketCrypto:      {},
		market.MarketTaiwanStock: taiwanStockRules(),
	})
}

func taiwanStockMarket() market.MarketDomain {
	return marketCatalog().MarketOf(string(market.MarketTaiwanStock))
}

func cryptoMarket() market.MarketDomain {
	return marketCatalog().MarketOf(string(market.MarketCrypto))
}

func mustParseTime(t *testing.T, value string) time.Time {
	t.Helper()

	parsedTime, parseError := time.Parse(time.RFC3339, value)
	require.NoError(t, parseError)

	return parsedTime
}
