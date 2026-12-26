package binancetradingkey

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

func TestTradableMarketsDomainCovers(t *testing.T) {
	testCases := []struct {
		name             string
		tradableMarkets  TradableMarketsDomain
		expectedSpot     bool
		expectedContract bool
		expectedEmpty    bool
	}{
		{name: "spot only", tradableMarkets: NewTradableMarketsDomain(true, false), expectedSpot: true},
		{name: "contract only", tradableMarkets: NewTradableMarketsDomain(false, true), expectedContract: true},
		{name: "both", tradableMarkets: NewTradableMarketsDomain(true, true), expectedSpot: true, expectedContract: true},
		{name: "neither", tradableMarkets: NewTradableMarketsDomain(false, false), expectedEmpty: true},
		{name: "read back from stored spellings", tradableMarkets: NewTradableMarketsDomainOf([]string{"contract", "spot"}), expectedSpot: true, expectedContract: true},
		{name: "an unknown spelling grants nothing", tradableMarkets: NewTradableMarketsDomainOf([]string{"margin"}), expectedEmpty: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			assert.Equal(t, testCase.expectedSpot, testCase.tradableMarkets.Covers(market.TradableMarketSpot))
			assert.Equal(t, testCase.expectedContract, testCase.tradableMarkets.Covers(market.TradableMarketContract))
			assert.Equal(t, testCase.expectedEmpty, testCase.tradableMarkets.IsEmpty())
			assert.False(t, testCase.tradableMarkets.Covers(market.TradableMarketVo("margin")))
		})
	}
}

func TestTradableMarketsDomainNamesTheBotKindsToSwitchOff(t *testing.T) {
	testCases := []struct {
		name            string
		tradableMarkets TradableMarketsDomain
		expectedKinds   []string
	}{
		{name: "both covered switches nothing off", tradableMarkets: NewTradableMarketsDomain(true, true), expectedKinds: []string{}},
		{name: "spot only switches contract bots off", tradableMarkets: NewTradableMarketsDomain(true, false), expectedKinds: []string{"contractKCandle"}},
		// Bots stored before kinds existed have a blank kind and are spot bots.
		{name: "contract only switches spot bots off, old blank ones included", tradableMarkets: NewTradableMarketsDomain(false, true), expectedKinds: []string{"kCandle", ""}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			assert.ElementsMatch(t, testCase.expectedKinds, testCase.tradableMarkets.UncoveredBotMarketDataKinds())
		})
	}
}

func TestTradableMarketsDomainRefusesAMarketWithoutNamingTheBot(t *testing.T) {
	noMarkets := NewTradableMarketsDomain(false, false)

	assert.Equal(t, ErrBinanceTradingKeyWithoutSpotTrading, noMarkets.RequireCovering("kCandle"))
	assert.Equal(t, ErrBinanceTradingKeyWithoutContractTrading, noMarkets.RequireCovering("contractKCandle"))
}
