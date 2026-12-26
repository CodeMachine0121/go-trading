package domains_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
)

func TestBacktestRunListsASweepWithoutTheHeadlineFigures(t *testing.T) {
	returnRate, drawdown, tradeCount := 0.1, 0.05, 4
	sweptRequest := sweptSpotScriptRequest()
	sweptRequest.ParameterSweep = &backtest.ParameterSweepDto{Axes: []backtest.ParameterSweepAxisDto{
		sweepScriptParameter("均線週期", "10", "30", "10"),
		sweepList("stopLossPercentage", "1", "2"),
	}}
	unreadableSweep := sweptSpotScriptRequest()
	unreadableSweep.ParameterSweep = &backtest.ParameterSweepDto{}

	sweep := domains.NewBacktestRunDomain(entities.BacktestRun{
		Kind: "spotScript", Status: "succeeded", Request: sweptRequest,
		TotalReturnRate: &returnRate, MaximumDrawdown: &drawdown, TradeCount: &tradeCount,
	}).ToDto()
	single := domains.NewBacktestRunDomain(entities.BacktestRun{
		Kind: "spotScript", Status: "succeeded", Request: sweptSpotScriptRequest(),
		TotalReturnRate: &returnRate, MaximumDrawdown: &drawdown, TradeCount: &tradeCount,
	}).ToDto()
	unreadable := domains.NewBacktestRunDomain(entities.BacktestRun{
		Kind: "spotScript", Status: "succeeded", Request: unreadableSweep, TotalReturnRate: &returnRate,
	}).ToDto()

	require.NotNil(t, sweep.ParameterSweep)
	assert.Equal(t, 6, sweep.ParameterSweep.CellCount)
	require.Len(t, sweep.ParameterSweep.Axes, 2)
	assert.Equal(t, "均線週期", sweep.ParameterSweep.Axes[0].Label)
	assert.Equal(t, "回測止損距離", sweep.ParameterSweep.Axes[1].Label)
	assert.Nil(t, sweep.TotalReturnRate)
	assert.Nil(t, sweep.MaximumDrawdown)
	assert.Nil(t, sweep.TradeCount)

	assert.Nil(t, single.ParameterSweep)
	assert.Equal(t, &returnRate, single.TotalReturnRate)
	assert.Equal(t, &drawdown, single.MaximumDrawdown)
	assert.Equal(t, &tradeCount, single.TradeCount)

	assert.Nil(t, unreadable.ParameterSweep)
	assert.Nil(t, unreadable.TotalReturnRate)
}
