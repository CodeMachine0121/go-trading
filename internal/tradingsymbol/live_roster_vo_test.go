package tradingsymbol

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

func TestLiveFollowChannelVo_AChannelIsTheSameChannelWhateverOrderItsSymbolsArriveIn(t *testing.T) {
	first := NewLiveFollowChannelVo(market.MarketTaiwanStock, []string{"2454", "2330"})
	second := NewLiveFollowChannelVo(market.MarketTaiwanStock, []string{"2330", "2454"})

	assert.Equal(t, second.Key, first.Key)
	assert.Equal(t, []string{"2330", "2454"}, first.Symbols)
}

func TestLiveFollowChannelVo_AddingOrRemovingASymbolMakesItADifferentChannel(t *testing.T) {
	twoSymbols := NewLiveFollowChannelVo(market.MarketTaiwanStock, []string{"2330", "2454"})

	assert.NotEqual(t, twoSymbols.Key,
		NewLiveFollowChannelVo(market.MarketTaiwanStock, []string{"2330", "2454", "2603"}).Key)
	assert.NotEqual(t, twoSymbols.Key,
		NewLiveFollowChannelVo(market.MarketTaiwanStock, []string{"2330"}).Key)
}

func TestLiveFollowChannelVo_TheSameSymbolOnTwoMarketsIsTwoChannels(t *testing.T) {
	assert.NotEqual(t,
		NewLiveFollowChannelVo(market.MarketTaiwanStock, []string{"2330"}).Key,
		NewLiveFollowChannelVo(market.MarketCrypto, []string{"2330"}).Key)
}

func TestLiveFollowChannelVo_BuildingAChannelLeavesTheCallersListAlone(t *testing.T) {
	symbols := []string{"2454", "2330"}

	NewLiveFollowChannelVo(market.MarketTaiwanStock, symbols)

	assert.Equal(t, []string{"2454", "2330"}, symbols)
}
