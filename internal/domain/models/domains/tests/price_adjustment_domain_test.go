package domains_test

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
)

func priceLimitedMarket() market.MarketDomain {
	rules := testsupport.TaiwanStockRules()
	rules.DailyPriceLimitRate = decimal.RequireFromString("0.1")

	return market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketTaiwanStock: rules}).
		MarketOf(string(market.MarketTaiwanStock))
}

// pricedBar is a stored candle flat at one price, with 100 units traded, 40 of them bought by takers for 4000.
type pricedBar struct {
	at    string
	price string
}

// barMoment reads a day, or a minute of a day.
func barMoment(t *testing.T, written string) time.Time {
	t.Helper()

	layout := time.DateOnly
	if len(written) > len(time.DateOnly) {
		layout = "2006-01-02T15:04"
	}
	moment, parseError := time.Parse(layout, written)
	require.NoError(t, parseError)

	return moment
}

func storedBars(t *testing.T, bars []pricedBar) []entities.KCandle {
	t.Helper()

	kCandles := make([]entities.KCandle, 0, len(bars))
	for _, bar := range bars {
		price := decimal.RequireFromString(bar.price)
		kCandles = append(kCandles, entities.KCandle{
			Symbol: "0050", OpenTime: barMoment(t, bar.at), Open: price, High: price, Low: price, Close: price,
			Volume:              decimal.NewFromInt(100),
			QuoteVolume:         decimal.NewNullDecimal(decimal.NewFromInt(10000)),
			TakerBuyBaseVolume:  decimal.NewNullDecimal(decimal.NewFromInt(40)),
			TakerBuyQuoteVolume: decimal.NewNullDecimal(decimal.NewFromInt(4000)),
		})
	}

	return kCandles
}

func TestSplitsAreRestored(t *testing.T) {
	testCases := []struct {
		name     string
		bars     []pricedBar
		expected []string
		// expectedVolume is the first candle's.
		expectedVolume string
	}{
		{"1 for 4", []pricedBar{{"2025-06-10", "188"}, {"2025-06-18", "47"}, {"2025-06-19", "48"}},
			[]string{"47", "47", "48"}, "400"},
		{"1 for 3 divides evenly", []pricedBar{{"2025-06-17", "300"}, {"2025-06-18", "100"}}, []string{"100", "100"}, "300"},
		{"5 into 1", []pricedBar{{"2025-06-17", "10"}, {"2025-06-18", "50"}}, []string{"50", "50"}, "20"},
		{"two splits multiply", []pricedBar{{"2025-06-16", "800"}, {"2025-06-17", "400"}, {"2025-06-18", "100"}},
			[]string{"100", "100", "100"}, "800"},
		{"two reverse splits multiply", []pricedBar{{"2025-06-16", "10"}, {"2025-06-17", "20"}, {"2025-06-18", "60"}},
			[]string{"60", "60", "60"}, "16.6666666666666667"},
		{"a split and its reverse cancel out", []pricedBar{{"2025-06-16", "50"}, {"2025-06-17", "100"}, {"2025-06-18", "50"}},
			[]string{"50", "50", "50"}, "100"},
		{"a tenth below the ratio is still a split", []pricedBar{{"2025-06-17", "180"}, {"2025-06-18", "100"}},
			[]string{"90", "100"}, "200"},
		{"a tenth above the ratio is still a split", []pricedBar{{"2025-06-17", "220"}, {"2025-06-18", "100"}},
			[]string{"110", "100"}, "200"},
		{"fifteen days apart", []pricedBar{{"2025-06-03", "200"}, {"2025-06-18", "100"}}, []string{"100", "100"}, "200"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			stored := storedBars(t, testCase.bars)

			adjusted := domains.NewPriceAdjustmentDomain(priceLimitedMarket()).Adjusted(stored)

			require.Len(t, adjusted, len(testCase.expected))
			for candleIndex, expected := range testCase.expected {
				assertDecimalEqual(t, expected, adjusted[candleIndex].Open)
				assertDecimalEqual(t, expected, adjusted[candleIndex].High)
				assertDecimalEqual(t, expected, adjusted[candleIndex].Low)
				assertDecimalEqual(t, expected, adjusted[candleIndex].Close)
			}
			assertDecimalEqual(t, testCase.expectedVolume, adjusted[0].Volume)
			// Takers bought 40 of every 100 units before the split, and still did after it.
			assert.Equal(t, decimal.RequireFromString(testCase.expectedVolume).Mul(decimal.RequireFromString("0.4")).StringFixed(8),
				adjusted[0].TakerBuyBaseVolume.Decimal.StringFixed(8))
			assertDecimalEqual(t, "10000", adjusted[0].QuoteVolume.Decimal)
			assertDecimalEqual(t, "4000", adjusted[0].TakerBuyQuoteVolume.Decimal)
			assert.Equal(t, storedBars(t, testCase.bars), stored, "what was read must stay as it was stored")
		})
	}
}

func TestPricesThatNeverSplitAreLeftAlone(t *testing.T) {
	testCases := []struct {
		name   string
		market market.MarketDomain
		bars   []pricedBar
	}{
		{"nothing read", priceLimitedMarket(), nil},
		{"a crypto pair that halves overnight", testsupport.CryptoMarket(), []pricedBar{{"2025-06-17", "200"}, {"2025-06-18", "100"}}},
		{"a limit-down day", priceLimitedMarket(), []pricedBar{{"2025-06-17", "100"}, {"2025-06-18", "90"}}},
		{"a jump far from any whole ratio", priceLimitedMarket(), []pricedBar{{"2025-06-17", "150"}, {"2025-06-18", "100"}}},
		{"just under a tenth below the ratio", priceLimitedMarket(), []pricedBar{{"2025-06-17", "179.9"}, {"2025-06-18", "100"}}},
		{"just over a tenth above the ratio", priceLimitedMarket(), []pricedBar{{"2025-06-17", "220.1"}, {"2025-06-18", "100"}}},
		{"sixteen days apart", priceLimitedMarket(), []pricedBar{{"2025-06-02", "200"}, {"2025-06-18", "100"}}},
		{"a fall within one day", priceLimitedMarket(), []pricedBar{{"2025-06-18T01:00", "200"}, {"2025-06-18T02:00", "100"}}},
		{"a price of zero", priceLimitedMarket(), []pricedBar{{"2025-06-17", "0"}, {"2025-06-18", "100"}}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			adjusted := domains.NewPriceAdjustmentDomain(testCase.market).Adjusted(storedBars(t, testCase.bars))

			assert.Equal(t, storedBars(t, testCase.bars), adjusted)
		})
	}
}

func TestASplitIsReadBetweenTheLastCloseAndTheFirstOpen(t *testing.T) {
	stored := storedBars(t, []pricedBar{{"2025-06-17", "150"}, {"2025-06-18", "60"}})
	stored[0].Close = decimal.NewFromInt(188)
	stored[1].Open = decimal.NewFromInt(47)

	adjusted := domains.NewPriceAdjustmentDomain(priceLimitedMarket()).Adjusted(stored)

	assertDecimalEqual(t, "37.5", adjusted[0].Open)
	assertDecimalEqual(t, "47", adjusted[0].Close)
	assertDecimalEqual(t, "47", adjusted[1].Open)
}
