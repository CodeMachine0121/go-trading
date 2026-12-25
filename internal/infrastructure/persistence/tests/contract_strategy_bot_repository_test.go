package persistence_test

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/infrastructure/persistence"
	"github.com/CodeMachine0121/go-trading/internal/market"
)

func TestStrategyBotRepositoryKeepsAContractBotsKindAndLeverage(t *testing.T) {
	database := newStrategyBotTestDatabase(t)
	repository := persistence.NewStrategyBotRepository(database)

	contractBot := aBotRow("合約突破")
	contractBot.MarketDataKind = string(market.MarketDataKindContractKCandle)
	contractBot.PositionPlanLeverage = decimal.NewFromInt(5)

	savedBot, saveError := repository.Save(t.Context(), contractBot)
	require.NoError(t, saveError)
	assert.Equal(t, string(market.MarketDataKindContractKCandle), savedBot.MarketDataKind)
	assert.Equal(t, "5", savedBot.PositionPlanLeverage.String())

	// A rewrite may change the leverage but never the market data kind.
	rewrite := savedBot
	rewrite.MarketDataKind = string(market.MarketDataKindKCandle)
	rewrite.PositionPlanLeverage = decimal.NewFromInt(3)

	rewrittenBot, rewriteError := repository.Save(t.Context(), rewrite)
	require.NoError(t, rewriteError)
	assert.Equal(t, string(market.MarketDataKindContractKCandle), rewrittenBot.MarketDataKind)
	assert.Equal(t, "3", rewrittenBot.PositionPlanLeverage.String())
}

// A bot saved without a market data kind defaults to K candles, as bots stored before the choice existed.
func TestStrategyBotRepositoryStoresABotThatSaidNothingAsASpotBot(t *testing.T) {
	database := newStrategyBotTestDatabase(t)
	repository := persistence.NewStrategyBotRepository(database)

	savedBot, saveError := repository.Save(t.Context(), aBotRow("早盤突破"))

	require.NoError(t, saveError)
	assert.Equal(t, string(market.MarketDataKindKCandle), savedBot.ToDto().MarketDataKind)
	assert.True(t, savedBot.PositionPlanLeverage.IsZero())
}
