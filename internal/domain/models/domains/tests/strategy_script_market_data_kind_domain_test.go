package domains_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/market"
)

func TestStrategyScriptMarketDataKindDomainRefusesToRunWhereTheOtherKindOfMarketIsHandedOver(t *testing.T) {
	testCases := []struct {
		name          string
		declared      string
		expected      market.MarketDataKindVo
		expectedWords string
	}{
		{name: "a spot script named for a contract calculation", declared: "kCandle",
			expected: market.MarketDataKindContractKCandle, expectedWords: "這支策略腳本吃的是 K 線"},
		{name: "a contract script named for a spot calculation", declared: "contractKCandle",
			expected: market.MarketDataKindKCandle, expectedWords: "這支策略腳本吃的是合約行情"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			marketDataKind, declarationError := market.NewMarketDataKindDomain(testCase.declared)
			require.NoError(t, declarationError)

			mismatchError := domains.NewStrategyScriptMarketDataKindDomain(marketDataKind).RequireRunnableAs(testCase.expected)

			require.ErrorIs(t, mismatchError, domains.ErrStrategyScriptMarketDataKindMismatch)
			assert.Contains(t, mismatchError.Error(), testCase.expectedWords)
		})
	}
}

func TestStrategyScriptMarketDataKindDomainRunsWhereItsOwnKindOfMarketIsHandedOver(t *testing.T) {
	marketDataKind, declarationError := market.NewMarketDataKindDomain("")
	require.NoError(t, declarationError)

	assert.NoError(t, domains.NewStrategyScriptMarketDataKindDomain(marketDataKind).RequireRunnableAs(market.MarketDataKindKCandle))
}
