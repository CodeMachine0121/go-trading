package domains_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

func TestTradesOfEverySymbolAreMeasuredInTheOrderTheyClosed(t *testing.T) {
	trades := domains.NewPortfolioTradesDomain()
	assert.Nil(t, trades.WinRate())
	assert.Empty(t, trades.ToDtos())

	closing := func(exit string, profit string) position.ClosedTradeDto {
		return position.ClosedTradeDto{EntryTime: dcaMoment(t, "2025-01-01"), ExitTime: dcaMoment(t, exit),
			Profit: weightsOf(profit)[0], EntryCost: weightsOf("1")[0], ExitCost: weightsOf("2")[0]}
	}
	trades.Add("0050", []position.ClosedTradeDto{closing("2025-01-02", "-10"), closing("2025-01-05", "-10")})
	trades.Add("2330", []position.ClosedTradeDto{closing("2025-01-03", "0"), closing("2025-01-04", "38")})

	symbols := make([]string, 0)
	for _, closedTrade := range trades.ToDtos() {
		symbols = append(symbols, closedTrade.Symbol)
	}
	assert.Equal(t, []string{"0050", "2330", "2330", "0050"}, symbols)
	assert.InDelta(t, 0.25, *trades.WinRate(), 1e-12, "breaking even is no win")
	statistics := trades.StatisticsDto()
	assert.Equal(t, 1, statistics.MaximumConsecutiveLossCount)
	assert.InDelta(t, 1.9, *statistics.ProfitFactor, 1e-12)
	// Costs of 12 on 18 of net profit, so 30 before costs.
	assert.InDelta(t, 0.4, *statistics.CostToGrossProfitRatio, 1e-12)
	assert.Equal(t, int64(2.5*24*60*60), *statistics.AverageHoldingSeconds)
}

func TestMonthsOfEverySymbolAreJoinedOldestFirst(t *testing.T) {
	month := func(name string, first string, last string) backtest.ReplayMonthVo {
		return backtest.ReplayMonthVo{Month: name, FirstOpenTime: dcaMoment(t, first), LastOpenTime: dcaMoment(t, last)}
	}
	months := domains.NewPortfolioMonthsDomain()
	require.Empty(t, months.Months())

	months.Add([]backtest.ReplayMonthVo{month("2025-02", "2025-02-03", "2025-02-27")})
	months.Add([]backtest.ReplayMonthVo{month("2025-01", "2025-01-02", "2025-01-31"), month("2025-02", "2025-02-04", "2025-02-28")})

	assert.Equal(t, []backtest.ReplayMonthVo{
		month("2025-01", "2025-01-02", "2025-01-31"), month("2025-02", "2025-02-03", "2025-02-28")}, months.Months())
}
