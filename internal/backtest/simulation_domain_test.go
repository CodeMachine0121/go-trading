package backtest

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

// replayStart begins every replay; candles are one hour apart.
var replayStart = time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)

const (
	holdSignal = position.SignalHold
	buySignal  = position.SignalBuy
	sellSignal = position.SignalSell
)

func replayedCandleAt(candleIndex int, closePrice float64) kcandle.KCandleVo {
	return kcandle.KCandleVo{
		Symbol:              "BTCUSDT",
		OpenTimeUnixSeconds: replayStart.Add(time.Duration(candleIndex) * time.Hour).Unix(),
		Close:               closePrice,
	}
}

// replayOf pairs each candle with the signal at the same index, as the script runner guarantees.
func replayOf(
	t *testing.T,
	initialCapital int64,
	sizingMode string,
	sizingValue int64,
	closePrices []float64,
	signals ...position.SignalVo,
) BacktestSimulationDomain {
	t.Helper()

	positionSizing, err := position.NewPositionSizingDomain(
		sizingMode, decimal.NewFromInt(sizingValue))
	require.NoError(t, err)

	inputKCandles := make([]kcandle.KCandleVo, 0, len(closePrices))
	for candleIndex, closePrice := range closePrices {
		inputKCandles = append(inputKCandles, replayedCandleAt(candleIndex, closePrice))
	}

	return NewBacktestSimulationDomain(
		BacktestDomain{
			initialCapital: decimal.NewFromInt(initialCapital),
			positionTerms: position.NewPositionTermsDomain(positionSizing,
				position.ExitLevelsDomain{},
				position.TransactionCostsDomain{}, position.SlippageDomain{}),
		},
		inputKCandles, signalDomainsSaying(signals...), 0)
}

func TestBacktestSimulationDomain_HoldsOnePositionAtATime(t *testing.T) {
	t.Run("buying while flat opens a long at that candle's close", func(t *testing.T) {
		result := replayOf(t, 10000, "allIn", 0,
			[]float64{100, 110},
			buySignal, holdSignal).ToDto()

		assert.Equal(t, 1, result.Summary.PositionOpenCount)
		assert.Empty(t, result.ClosedTrades)
		// Bought 100 units at 100; at 110 the account is worth 11,000.
		assert.True(t, decimal.NewFromInt(11000).Equal(result.Summary.FinalEquity),
			"final equity was %s", result.Summary.FinalEquity)
	})

	t.Run("selling while flat does nothing at all", func(t *testing.T) {
		result := replayOf(t, 10000, "allIn", 0,
			[]float64{100, 90},
			sellSignal, holdSignal).ToDto()

		assert.Equal(t, 0, result.Summary.PositionOpenCount)
		assert.Empty(t, result.ClosedTrades)
		// Nothing to sell, so the account never left cash.
		assert.True(t, decimal.NewFromInt(10000).Equal(result.Summary.FinalEquity),
			"final equity was %s", result.Summary.FinalEquity)
	})

	t.Run("buying again while long changes nothing", func(t *testing.T) {
		result := replayOf(t, 10000, "allIn", 0,
			[]float64{100, 110, 120},
			buySignal, buySignal, holdSignal).ToDto()

		assert.Equal(t, 1, result.Summary.PositionOpenCount)
		assert.Empty(t, result.ClosedTrades)
		// Still the original 100 units: 100 x 120.
		assert.True(t, decimal.NewFromInt(12000).Equal(result.Summary.FinalEquity),
			"final equity was %s", result.Summary.FinalEquity)
	})

	t.Run("selling while long closes it back to cash at that candle's close", func(t *testing.T) {
		result := replayOf(t, 10000, "allIn", 0,
			[]float64{100, 100, 90},
			buySignal, sellSignal, holdSignal).ToDto()

		require.Len(t, result.ClosedTrades, 1)
		assert.Equal(t, string(position.PositionDirectionLong), result.ClosedTrades[0].Direction)
		assert.True(t, decimal.NewFromInt(100).Equal(result.ClosedTrades[0].ExitPrice))
		// The sale went to cash, so the fall to 90 didn't matter.
		assert.Equal(t, 1, result.Summary.PositionOpenCount)
		assert.True(t, decimal.NewFromInt(10000).Equal(result.Summary.FinalEquity),
			"final equity was %s", result.Summary.FinalEquity)
	})

	t.Run("holding does nothing at all", func(t *testing.T) {
		result := replayOf(t, 10000, "allIn", 0,
			[]float64{100, 110, 120},
			holdSignal, holdSignal, holdSignal).ToDto()

		assert.Equal(t, 0, result.Summary.PositionOpenCount)
		assert.Empty(t, result.ClosedTrades)
	})
}

func TestBacktestSimulationDomain_StakesWhatTheSizingModeSays(t *testing.T) {
	t.Run("a percentage leaves the rest of the account alone", func(t *testing.T) {
		result := replayOf(t, 10000, "percentage", 50,
			[]float64{100, 110},
			buySignal, holdSignal).ToDto()

		// 5,000 staked buys 50 units; at 110 they are worth 5,500, plus 5,000 untouched.
		assert.True(t, decimal.NewFromInt(10500).Equal(result.Summary.FinalEquity),
			"final equity was %s", result.Summary.FinalEquity)
	})

	t.Run("a fixed amount stakes the same figure", func(t *testing.T) {
		result := replayOf(t, 10000, "fixedAmount", 3000,
			[]float64{100, 110},
			buySignal, holdSignal).ToDto()

		// 3,000 staked buys 30 units, worth 3,300 at 110, plus 7,000 untouched.
		assert.True(t, decimal.NewFromInt(10300).Equal(result.Summary.FinalEquity),
			"final equity was %s", result.Summary.FinalEquity)
		assert.Equal(t, 1, result.Summary.PositionOpenCount)
	})

	t.Run("a fixed amount the account cannot cover skips the opening", func(t *testing.T) {
		result := replayOf(t, 2000, "fixedAmount", 3000,
			[]float64{100, 110},
			buySignal, buySignal).ToDto()

		assert.Equal(t, 0, result.Summary.PositionOpenCount)
		assert.Empty(t, result.ClosedTrades)
		assert.True(t, decimal.NewFromInt(2000).Equal(result.Summary.FinalEquity))
		// A skipped opening still leaves one curve point per candle.
		assert.Len(t, result.EquityCurve, 2)
	})

	t.Run("a fixed amount above the starting capital skips every opening", func(t *testing.T) {
		result := replayOf(t, 10000, "fixedAmount", 30000,
			[]float64{100, 110, 90},
			buySignal, sellSignal, buySignal).ToDto()

		assert.Equal(t, 0, result.Summary.PositionOpenCount)
		assert.True(t, decimal.NewFromInt(10000).Equal(result.Summary.FinalEquity))
	})
}

func TestBacktestSimulationDomain_EquityCurve(t *testing.T) {
	t.Run("the money does not move while the strategy script does not", func(t *testing.T) {
		result := replayOf(t, 10000, "allIn", 0,
			[]float64{100, 110, 120},
			holdSignal, holdSignal, holdSignal).ToDto()

		require.Len(t, result.EquityCurve, 3)
		for _, equityPoint := range result.EquityCurve {
			assert.True(t, decimal.NewFromInt(10000).Equal(equityPoint.Equity),
				"point was %s", equityPoint.Equity)
		}
	})

	t.Run("an open position is valued at each candle's close", func(t *testing.T) {
		result := replayOf(t, 10000, "allIn", 0,
			[]float64{100, 110},
			buySignal, holdSignal).ToDto()

		require.Len(t, result.EquityCurve, 2)
		assert.True(t, decimal.NewFromInt(10000).Equal(result.EquityCurve[0].Equity))
		assert.True(t, decimal.NewFromInt(11000).Equal(result.EquityCurve[1].Equity),
			"point was %s", result.EquityCurve[1].Equity)
	})

	t.Run("one candle makes one point, carrying that candle's start", func(t *testing.T) {
		result := replayOf(t, 10000, "allIn", 0,
			[]float64{100, 110, 120, 130, 140},
			holdSignal, holdSignal, holdSignal, holdSignal, holdSignal).ToDto()

		require.Len(t, result.EquityCurve, 5)
		assert.Equal(t, 5, result.UsedCandleCount)
		for candleIndex, equityPoint := range result.EquityCurve {
			assert.Equal(t,
				replayStart.Add(time.Duration(candleIndex)*time.Hour), equityPoint.OpenTime)
		}
	})
}

func TestBacktestSimulationDomain_ReportCard(t *testing.T) {
	t.Run("the total return is measured against what it started with", func(t *testing.T) {
		// 10,000 all in at 100 is 100 units; at 125 the account is worth 12,500.
		result := replayOf(t, 10000, "allIn", 0,
			[]float64{100, 125},
			buySignal, holdSignal).ToDto()

		assert.InDelta(t, 0.25, result.Summary.TotalReturnRate, 1e-9)
	})

	t.Run("the drawdown is the worst fall from a peak", func(t *testing.T) {
		// 100 units bought at 100: the curve runs 10,000 / 12,000 / 9,000 / 11,000.
		result := replayOf(t, 10000, "allIn", 0,
			[]float64{100, 120, 90, 110},
			buySignal, holdSignal, holdSignal, holdSignal).ToDto()

		assert.InDelta(t, 0.25, result.Summary.MaximumDrawdown, 1e-9)
	})

	t.Run("a curve that only falls is measured from the starting capital", func(t *testing.T) {
		// 100 units bought at 100, then the price only falls: 9,500 then 9,000.
		result := replayOf(t, 10000, "allIn", 0,
			[]float64{100, 95, 90},
			buySignal, holdSignal, holdSignal).ToDto()

		assert.InDelta(t, 0.10, result.Summary.MaximumDrawdown, 1e-9)
	})

	t.Run("a replay that never traded has no drawdown", func(t *testing.T) {
		result := replayOf(t, 10000, "allIn", 0,
			[]float64{100, 50},
			holdSignal, holdSignal).ToDto()

		assert.InDelta(t, 0.0, result.Summary.MaximumDrawdown, 1e-9)
	})

	t.Run("the win rate counts only the trades that made money", func(t *testing.T) {
		// Six alternating signals give three trades: 100→110, 100→120 and 130→120; only the last lost.
		result := replayOf(t, 10000, "percentage", 10,
			[]float64{100, 110, 100, 120, 130, 120},
			buySignal, sellSignal, buySignal, sellSignal, buySignal, sellSignal).ToDto()

		require.Len(t, result.ClosedTrades, 3)
		require.NotNil(t, result.Summary.WinRate)
		assert.InDelta(t, 2.0/3.0, *result.Summary.WinRate, 1e-9)
	})

	t.Run("a trade that broke even does not count as a win", func(t *testing.T) {
		// Bought back at 110 and sold at the same price: no gain, no loss.
		result := replayOf(t, 10000, "percentage", 10,
			[]float64{100, 110, 110, 110},
			buySignal, sellSignal, buySignal, sellSignal).ToDto()

		require.Len(t, result.ClosedTrades, 2)
		require.NotNil(t, result.Summary.WinRate)
		assert.InDelta(t, 0.5, *result.Summary.WinRate, 1e-9)
	})

	t.Run("nothing closed leaves the win rate unanswered rather than zero", func(t *testing.T) {
		result := replayOf(t, 10000, "allIn", 0,
			[]float64{100, 110},
			buySignal, buySignal).ToDto()

		assert.Nil(t, result.Summary.WinRate)
	})

	t.Run("a position still open counts as an opening but not as a trade", func(t *testing.T) {
		// Buy, sell, buy: the last position never closes.
		result := replayOf(t, 10000, "percentage", 10,
			[]float64{100, 110, 120, 120},
			buySignal, sellSignal, buySignal, holdSignal).ToDto()

		assert.Equal(t, 2, result.Summary.PositionOpenCount)
		assert.Len(t, result.ClosedTrades, 1)
	})

	t.Run("what is left includes the position still open", func(t *testing.T) {
		// 10,000 all in at 100 is 100 units, unclosed at 120.
		result := replayOf(t, 10000, "allIn", 0,
			[]float64{100, 120},
			buySignal, buySignal).ToDto()

		assert.True(t, decimal.NewFromInt(12000).Equal(result.Summary.FinalEquity),
			"final equity was %s", result.Summary.FinalEquity)
		assert.Empty(t, result.ClosedTrades)
	})

	t.Run("every closed trade reports both ends and what it made", func(t *testing.T) {
		result := replayOf(t, 10000, "allIn", 0,
			[]float64{100, 110, 110},
			buySignal, sellSignal, holdSignal).ToDto()

		require.Len(t, result.ClosedTrades, 1)
		closedTrade := result.ClosedTrades[0]
		assert.Equal(t, string(position.PositionDirectionLong), closedTrade.Direction)
		assert.Equal(t, replayStart, closedTrade.EntryTime)
		assert.True(t, decimal.NewFromInt(100).Equal(closedTrade.EntryPrice))
		assert.Equal(t, replayStart.Add(time.Hour), closedTrade.ExitTime)
		assert.True(t, decimal.NewFromInt(110).Equal(closedTrade.ExitPrice))
		assert.True(t, decimal.NewFromInt(1000).Equal(closedTrade.Profit),
			"profit was %s", closedTrade.Profit)
	})

	t.Run("the starting capital is reported back as it was given", func(t *testing.T) {
		result := replayOf(t, 10000, "allIn", 0,
			[]float64{100, 110},
			holdSignal, holdSignal).ToDto()

		assert.True(t, decimal.NewFromInt(10000).Equal(result.Summary.InitialCapital))
	})
}

func TestBacktestSimulationDomain_SitsInCashAfterSelling(t *testing.T) {
	result := replayOf(t, 10000, "allIn", 0,
		[]float64{100, 120, 90}, buySignal, sellSignal, holdSignal).ToDto()

	// Bought at 100, sold at 120; the drop to 90 happened after.
	assert.True(t, decimal.NewFromInt(12000).Equal(result.Summary.FinalEquity),
		"final equity was %s", result.Summary.FinalEquity)
	assert.Equal(t, 1, result.Summary.PositionOpenCount)
	require.Len(t, result.ClosedTrades, 1)
	assert.Equal(t, string(position.PositionDirectionLong), result.ClosedTrades[0].Direction)
	assert.True(t, decimal.NewFromInt(2000).Equal(result.ClosedTrades[0].Profit))
	// The last point is flat because the account holds cash.
	require.Len(t, result.EquityCurve, 3)
	assert.True(t, decimal.NewFromInt(12000).Equal(result.EquityCurve[1].Equity))
	assert.True(t, decimal.NewFromInt(12000).Equal(result.EquityCurve[2].Equity))
}

func TestBacktestSimulationDomain_OverAWholeStretch(t *testing.T) {
	t.Run("a stretch that never buys finishes with nothing having happened", func(t *testing.T) {
		result := replayOf(t, 10000, "allIn", 0,
			[]float64{100, 90, 80},
			sellSignal, sellSignal, holdSignal).ToDto()

		// Only sells and no position to sell: a legitimate zero-trade outcome.
		assert.Equal(t, 0, result.Summary.PositionOpenCount)
		assert.Empty(t, result.ClosedTrades)
		require.Len(t, result.EquityCurve, 3)
		for _, equityPoint := range result.EquityCurve {
			assert.True(t, decimal.NewFromInt(10000).Equal(equityPoint.Equity),
				"a point on the curve was %s", equityPoint.Equity)
		}
	})

	t.Run("a fixed stake it cannot cover after a sale skips that opening", func(t *testing.T) {
		// Stakes 8,000 a time: after the sale returns only 4,000 the next buy can't be placed.
		result := replayOf(t, 10000, "fixedAmount", 8000,
			[]float64{100, 50, 60},
			buySignal, sellSignal, buySignal).ToDto()

		assert.Equal(t, 1, result.Summary.PositionOpenCount)
		require.Len(t, result.ClosedTrades, 1)
		// 2,000 never staked, plus the 4,000 the sale returned.
		assert.True(t, decimal.NewFromInt(6000).Equal(result.Summary.FinalEquity),
			"final equity was %s", result.Summary.FinalEquity)
	})

	t.Run("a long still open at the end counts but is not a round trip", func(t *testing.T) {
		result := replayOf(t, 10000, "allIn", 0,
			[]float64{100, 120, 150},
			buySignal, holdSignal, holdSignal).ToDto()

		// Bought 100 units at 100 and never sold: worth 15,000 at the last close.
		assert.True(t, decimal.NewFromInt(15000).Equal(result.Summary.FinalEquity),
			"final equity was %s", result.Summary.FinalEquity)
		assert.Equal(t, 1, result.Summary.PositionOpenCount)
		assert.Empty(t, result.ClosedTrades)
	})
}

var (
	accountEntryTime = time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	accountExitTime  = time.Date(2026, 9, 2, 0, 0, 0, 0, time.UTC)
)

func accountStakingEverything(t *testing.T, initialCapital int64) *BacktestAccountDomain {
	t.Helper()

	positionSizing, err := position.NewPositionSizingDomain("allIn", decimal.Zero)
	require.NoError(t, err)

	return NewBacktestAccountDomain(
		decimal.NewFromInt(initialCapital),
		position.NewPositionTermsDomain(positionSizing,
			position.ExitLevelsDomain{},
			position.TransactionCostsDomain{}, position.SlippageDomain{}))
}

func signalOf(signal position.SignalVo) position.SignalDomain {
	return position.NewSignalDomain(signal)
}

func TestBacktestAccountDomain_Apply(t *testing.T) {
	t.Run("an untouched account is worth exactly what it started with", func(t *testing.T) {
		account := accountStakingEverything(t, 10000)

		assert.True(t, decimal.NewFromInt(10000).Equal(account.EquityAt(decimal.NewFromInt(999))))
		assert.Equal(t, 0, account.PositionOpenCount())
		assert.Empty(t, account.ClosedTradeDtos())
	})

	t.Run("a hold opinion moves nothing", func(t *testing.T) {
		account := accountStakingEverything(t, 10000)

		account.Apply(signalOf(position.SignalHold), accountEntryTime, decimal.NewFromInt(100))

		assert.Equal(t, 0, account.PositionOpenCount())
		assert.True(t, decimal.NewFromInt(10000).Equal(account.EquityAt(decimal.NewFromInt(200))))
	})

	t.Run("a repeated opinion is heard once", func(t *testing.T) {
		account := accountStakingEverything(t, 10000)

		account.Apply(signalOf(position.SignalBuy), accountEntryTime, decimal.NewFromInt(100))
		account.Apply(signalOf(position.SignalBuy), accountExitTime, decimal.NewFromInt(200))

		assert.Equal(t, 1, account.PositionOpenCount())
		assert.Empty(t, account.ClosedTradeDtos())
		// Still the 100 units bought at 100.
		assert.True(t, decimal.NewFromInt(20000).Equal(account.EquityAt(decimal.NewFromInt(200))))
	})

	t.Run("an opening the account cannot afford leaves it flat", func(t *testing.T) {
		positionSizing, err := position.NewPositionSizingDomain(
			"fixedAmount", decimal.NewFromInt(3000))
		require.NoError(t, err)
		account := NewBacktestAccountDomain(
			decimal.NewFromInt(2000),
			position.NewPositionTermsDomain(positionSizing,
				position.ExitLevelsDomain{},
				position.TransactionCostsDomain{}, position.SlippageDomain{}))

		account.Apply(signalOf(position.SignalBuy), accountEntryTime, decimal.NewFromInt(100))

		assert.Equal(t, 0, account.PositionOpenCount())
		assert.True(t, decimal.NewFromInt(2000).Equal(account.EquityAt(decimal.NewFromInt(999))))
	})

	t.Run("a market priced at nothing opens nothing", func(t *testing.T) {
		account := accountStakingEverything(t, 10000)

		account.Apply(signalOf(position.SignalBuy), accountEntryTime, decimal.Zero)

		assert.Equal(t, 0, account.PositionOpenCount())
		assert.True(t, decimal.NewFromInt(10000).Equal(account.EquityAt(decimal.NewFromInt(100))))
	})
}

func TestBacktestAccountDomain_WinRate(t *testing.T) {
	t.Run("nothing closed leaves the rate unanswered", func(t *testing.T) {
		account := accountStakingEverything(t, 10000)
		account.Apply(signalOf(position.SignalBuy), accountEntryTime, decimal.NewFromInt(100))

		_, isApplicable := account.WinRate()

		assert.False(t, isApplicable)
	})

	t.Run("the rate counts only the round trips that made money", func(t *testing.T) {
		account := accountStakingEverything(t, 10000)
		account.Apply(signalOf(position.SignalBuy), accountEntryTime, decimal.NewFromInt(100))
		account.Apply(signalOf(position.SignalSell), accountExitTime, decimal.NewFromInt(110))
		account.Apply(signalOf(position.SignalBuy), accountExitTime, decimal.NewFromInt(110))
		account.Apply(signalOf(position.SignalSell), accountExitTime, decimal.NewFromInt(100))

		winRate, isApplicable := account.WinRate()

		require.True(t, isApplicable)
		assert.Len(t, account.ClosedTradeDtos(), 2)
		assert.InDelta(t, 0.5, winRate, 1e-9)
	})
}

// A replay only goes long: a sell moves to cash, and a sell while already in cash does nothing.
func TestBacktestAccountDomain_TradingSpot(t *testing.T) {
	t.Run("buying while flat opens a long", func(t *testing.T) {
		account := accountStakingEverything(t, 10000)

		account.Apply(signalOf(position.SignalBuy), accountEntryTime, decimal.NewFromInt(100))

		assert.Equal(t, 1, account.PositionOpenCount())
		assert.Empty(t, account.ClosedTradeDtos())
		assert.True(t, decimal.NewFromInt(10000).Equal(account.EquityAt(decimal.NewFromInt(100))))
	})

	t.Run("buying again is heard once", func(t *testing.T) {
		account := accountStakingEverything(t, 10000)

		account.Apply(signalOf(position.SignalBuy), accountEntryTime, decimal.NewFromInt(100))
		account.Apply(signalOf(position.SignalBuy), accountExitTime, decimal.NewFromInt(200))

		assert.Equal(t, 1, account.PositionOpenCount())
		assert.Empty(t, account.ClosedTradeDtos())
		// Still the 100 units bought at 100.
		assert.True(t, decimal.NewFromInt(20000).Equal(account.EquityAt(decimal.NewFromInt(200))))
	})

	t.Run("selling a long closes it back to cash", func(t *testing.T) {
		account := accountStakingEverything(t, 10000)

		account.Apply(signalOf(position.SignalBuy), accountEntryTime, decimal.NewFromInt(100))
		account.Apply(signalOf(position.SignalSell), accountExitTime, decimal.NewFromInt(110))

		require.Len(t, account.ClosedTradeDtos(), 1)
		closedTrade := account.ClosedTradeDtos()[0]
		assert.Equal(t, string(position.PositionDirectionLong), closedTrade.Direction)
		assert.True(t, decimal.NewFromInt(100).Equal(closedTrade.EntryPrice))
		assert.True(t, decimal.NewFromInt(110).Equal(closedTrade.ExitPrice))
		assert.True(t, decimal.NewFromInt(1000).Equal(closedTrade.Profit))
		// The sell opened nothing in its place.
		assert.Equal(t, 1, account.PositionOpenCount())
	})

	t.Run("what a closed spot account holds does not move with the price", func(t *testing.T) {
		account := accountStakingEverything(t, 10000)

		account.Apply(signalOf(position.SignalBuy), accountEntryTime, decimal.NewFromInt(100))
		account.Apply(signalOf(position.SignalSell), accountExitTime, decimal.NewFromInt(110))

		// Sitting in cash is immune to further price moves.
		assert.True(t, decimal.NewFromInt(11000).Equal(account.EquityAt(decimal.NewFromInt(90))))
		assert.True(t, decimal.NewFromInt(11000).Equal(account.EquityAt(decimal.NewFromInt(500))))
	})

	t.Run("selling with nothing to sell does nothing at all", func(t *testing.T) {
		account := accountStakingEverything(t, 10000)

		account.Apply(signalOf(position.SignalSell), accountEntryTime, decimal.NewFromInt(100))

		assert.Equal(t, 0, account.PositionOpenCount())
		assert.Empty(t, account.ClosedTradeDtos())
		assert.True(t, decimal.NewFromInt(10000).Equal(account.EquityAt(decimal.NewFromInt(900))))
	})

	t.Run("selling twice closes once", func(t *testing.T) {
		account := accountStakingEverything(t, 10000)

		account.Apply(signalOf(position.SignalBuy), accountEntryTime, decimal.NewFromInt(100))
		account.Apply(signalOf(position.SignalSell), accountExitTime, decimal.NewFromInt(110))
		account.Apply(signalOf(position.SignalSell), accountExitTime, decimal.NewFromInt(90))

		assert.Len(t, account.ClosedTradeDtos(), 1)
		assert.Equal(t, 1, account.PositionOpenCount())
		assert.True(t, decimal.NewFromInt(11000).Equal(account.EquityAt(decimal.NewFromInt(90))))
	})

	t.Run("buying back after a sale opens a second long", func(t *testing.T) {
		account := accountStakingEverything(t, 10000)

		account.Apply(signalOf(position.SignalBuy), accountEntryTime, decimal.NewFromInt(100))
		account.Apply(signalOf(position.SignalSell), accountExitTime, decimal.NewFromInt(120))
		account.Apply(signalOf(position.SignalBuy), accountExitTime, decimal.NewFromInt(90))

		assert.Equal(t, 2, account.PositionOpenCount())
		require.Len(t, account.ClosedTradeDtos(), 1)
		assert.True(t, decimal.NewFromInt(2000).Equal(account.ClosedTradeDtos()[0].Profit))
		for _, closedTrade := range account.ClosedTradeDtos() {
			assert.Equal(t, string(position.PositionDirectionLong), closedTrade.Direction)
		}
	})

	t.Run("an opening it cannot afford still leaves it flat", func(t *testing.T) {
		positionSizing, err := position.NewPositionSizingDomain(
			"fixedAmount", decimal.NewFromInt(3000))
		require.NoError(t, err)
		account := NewBacktestAccountDomain(
			decimal.NewFromInt(2000),
			position.NewPositionTermsDomain(positionSizing,
				position.ExitLevelsDomain{},
				position.TransactionCostsDomain{}, position.SlippageDomain{}))

		account.Apply(signalOf(position.SignalBuy), accountEntryTime, decimal.NewFromInt(100))

		assert.Equal(t, 0, account.PositionOpenCount())
		assert.True(t, decimal.NewFromInt(2000).Equal(account.EquityAt(decimal.NewFromInt(999))))
	})

	t.Run("holding leaves an open long alone", func(t *testing.T) {
		account := accountStakingEverything(t, 10000)

		account.Apply(signalOf(position.SignalBuy), accountEntryTime, decimal.NewFromInt(100))
		account.Apply(signalOf(position.SignalHold), accountExitTime, decimal.NewFromInt(110))

		assert.Empty(t, account.ClosedTradeDtos())
		assert.Equal(t, 1, account.PositionOpenCount())
		assert.True(t, decimal.NewFromInt(11000).Equal(account.EquityAt(decimal.NewFromInt(110))))
	})
}

// bar carries a real high and low because exit levels are judged against them; an open left at zero falls back to the
// close.
type bar struct {
	open  float64
	high  float64
	low   float64
	close float64
}

// replayWithExitsOf stakes everything from 10,000, so a first close of 100 buys exactly 100 units and prices read as
// percentages.
func replayWithExitsOf(
	t *testing.T,
	stopLossPercentage int64,
	takeProfitPercentage int64,
	bars []bar,
	signals ...position.SignalVo,
) BacktestResultDto {
	t.Helper()

	positionSizing, err := position.NewPositionSizingDomain("allIn", decimal.Zero)
	require.NoError(t, err)

	exitLevels, err := position.NewExitLevelsDomain(
		decimal.NewFromInt(stopLossPercentage), decimal.NewFromInt(takeProfitPercentage))
	require.NoError(t, err)

	inputKCandles := make([]kcandle.KCandleVo, 0, len(bars))
	for candleIndex, candleBar := range bars {
		open := candleBar.open
		if open == 0 {
			open = candleBar.close
		}
		inputKCandles = append(inputKCandles, kcandle.KCandleVo{
			Symbol:              "BTCUSDT",
			OpenTimeUnixSeconds: replayStart.Add(time.Duration(candleIndex) * time.Hour).Unix(),
			Open:                open,
			High:                candleBar.high,
			Low:                 candleBar.low,
			Close:               candleBar.close,
		})
	}

	return NewBacktestSimulationDomain(
		BacktestDomain{
			initialCapital: decimal.NewFromInt(10000),
			positionTerms: position.NewPositionTermsDomain(positionSizing, exitLevels,
				position.TransactionCostsDomain{}, position.SlippageDomain{}),
		},
		inputKCandles, signalDomainsSaying(signals...), 0).ToDto()
}

// aDippingBar dips to 97 and closes at 101: a 2% stop under 100 triggers inside it, which a close-only reading would
// miss.
func aDippingBar() bar {
	return bar{high: 103, low: 97, close: 101}
}

func TestBacktestSimulationDomain_ClosesALongAtItsStop(t *testing.T) {
	result := replayWithExitsOf(t, 2, 0,
		[]bar{{high: 100, low: 100, close: 100}, aDippingBar()},
		buySignal, holdSignal)

	require.Len(t, result.ClosedTrades, 1)
	closedTrade := result.ClosedTrades[0]
	assert.Equal(t, "98", closedTrade.ExitPrice.String())
	assert.Equal(t, "-200", closedTrade.Profit.String())
	assert.Equal(t, string(position.TradeExitReasonStopLoss), closedTrade.ExitReason)
	assert.Equal(t, "9800", result.Summary.FinalEquity.String())
	assert.Equal(t, 1, result.Summary.StopLossExitCount)
	assert.Equal(t, 0, result.Summary.TakeProfitExitCount)
}

func TestBacktestSimulationDomain_ReportsTwelvePercentLessWithAStopThanWithout(t *testing.T) {
	bars := []bar{
		{high: 100, low: 100, close: 100},
		aDippingBar(),
		{high: 110, low: 105, close: 110},
	}

	withoutAStop := replayWithExitsOf(t, 0, 0, bars, buySignal, holdSignal, holdSignal)
	// Held to the end: 100 units at 110.
	assert.Equal(t, "11000", withoutAStop.Summary.FinalEquity.String())
	assert.Empty(t, withoutAStop.ClosedTrades)

	withAStop := replayWithExitsOf(t, 2, 0, bars, buySignal, holdSignal, holdSignal)
	// Stopped out at 98 before the rally.
	assert.Equal(t, "9800", withAStop.Summary.FinalEquity.String())
}

func TestBacktestSimulationDomain_TreatsTouchingTheLevelAsReachingIt(t *testing.T) {
	testCases := []struct {
		name                string
		secondBar           bar
		expectedFinalEquity string
		expectedExitCount   int
	}{
		{
			name:                "a low of exactly the stop closes the position",
			secondBar:           bar{high: 103, low: 98, close: 101},
			expectedFinalEquity: "9800",
			expectedExitCount:   1,
		},
		{
			name:                "a low one above it does not",
			secondBar:           bar{high: 103, low: 99, close: 101},
			expectedFinalEquity: "10100",
			expectedExitCount:   0,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			result := replayWithExitsOf(t, 2, 0,
				[]bar{{high: 100, low: 100, close: 100}, testCase.secondBar},
				buySignal, holdSignal)

			assert.Equal(t, testCase.expectedFinalEquity, result.Summary.FinalEquity.String())
			assert.Equal(t, testCase.expectedExitCount, result.Summary.StopLossExitCount)
		})
	}
}

func TestBacktestSimulationDomain_ClosesALongAtItsTarget(t *testing.T) {
	result := replayWithExitsOf(t, 0, 5,
		[]bar{{high: 100, low: 100, close: 100}, {high: 106, low: 99, close: 104}},
		buySignal, holdSignal)

	require.Len(t, result.ClosedTrades, 1)
	assert.Equal(t, "105", result.ClosedTrades[0].ExitPrice.String())
	assert.Equal(t, string(position.TradeExitReasonTakeProfit), result.ClosedTrades[0].ExitReason)
	assert.Equal(t, "10500", result.Summary.FinalEquity.String())
	assert.Equal(t, 1, result.Summary.TakeProfitExitCount)
}

// A candle's high and low don't say which came first, so the stop wins as the reading that never flatters the strategy.
func TestBacktestSimulationDomain_CountsACandleReachingBothLevelsAsAStop(t *testing.T) {
	result := replayWithExitsOf(t, 2, 5,
		[]bar{{high: 100, low: 100, close: 100}, {high: 106, low: 97, close: 104}},
		buySignal, holdSignal)

	require.Len(t, result.ClosedTrades, 1)
	assert.Equal(t, "98", result.ClosedTrades[0].ExitPrice.String())
	assert.Equal(t, string(position.TradeExitReasonStopLoss), result.ClosedTrades[0].ExitReason)
	assert.Equal(t, "9800", result.Summary.FinalEquity.String())
}

func TestBacktestSimulationDomain_HonoursTheLevelsOnItsOneSide(t *testing.T) {
	result := replayWithExitsOf(t, 2, 0,
		[]bar{{high: 100, low: 100, close: 100}, aDippingBar()},
		buySignal, holdSignal)

	require.Len(t, result.ClosedTrades, 1)
	assert.Equal(t, "long", result.ClosedTrades[0].Direction)
	assert.Equal(t, "98", result.ClosedTrades[0].ExitPrice.String())
	assert.Equal(t, "9800", result.Summary.FinalEquity.String())
}

// The walk checks levels before applying the signal, so the entry candle's own low can't stop out the new position.
func TestBacktestSimulationDomain_NeverStopsOutOnTheEntryCandle(t *testing.T) {
	result := replayWithExitsOf(t, 2, 0,
		[]bar{{high: 104, low: 96, close: 100}, {high: 110, low: 105, close: 110}},
		buySignal, holdSignal)

	assert.Empty(t, result.ClosedTrades)
	assert.Equal(t, 0, result.Summary.StopLossExitCount)
	assert.Equal(t, "11000", result.Summary.FinalEquity.String())
}

// The close comes after an intrabar stop, so that bar's signal still applies.
func TestBacktestSimulationDomain_StillAppliesTheSignalOnTheCandleThatStoppedItOut(t *testing.T) {
	result := replayWithExitsOf(t, 2, 0,
		[]bar{
			{high: 100, low: 100, close: 100},
			// Stopped out at 98, then bought again at this bar's close of 101.
			{high: 103, low: 97, close: 101},
			{high: 112, low: 110, close: 111},
		},
		buySignal, buySignal, holdSignal)

	require.Len(t, result.ClosedTrades, 1)
	assert.Equal(t, string(position.TradeExitReasonStopLoss), result.ClosedTrades[0].ExitReason)
	assert.Equal(t, 2, result.Summary.PositionOpenCount)
	// 9,800 buys 9800/101 units at 101, worth 10,770.30 at 111; rounded because the exact figure recurs.
	assert.Equal(t, "10770.3", result.Summary.FinalEquity.Round(2).String())
}

// A reopened position's stop is measured from its own entry (101), not the previous one (100).
func TestBacktestSimulationDomain_MeasuresAReopenedPositionsStopFromItsOwnEntry(t *testing.T) {
	result := replayWithExitsOf(t, 2, 0,
		[]bar{
			{high: 100, low: 100, close: 100},
			{high: 103, low: 97, close: 101},
			// 98.98 is 2% under 101: this low clears the first stop of 98 but not the reopened one.
			{high: 102, low: 98.5, close: 100},
		},
		buySignal, buySignal, holdSignal)

	require.Len(t, result.ClosedTrades, 2)
	assert.Equal(t, "98", result.ClosedTrades[0].ExitPrice.String())
	assert.Equal(t, "98.98", result.ClosedTrades[1].ExitPrice.String())
	assert.Equal(t, 2, result.Summary.StopLossExitCount)
}

func TestBacktestSimulationDomain_CallsEverySignalledExitWhatItIs(t *testing.T) {
	result := replayWithExitsOf(t, 0, 0,
		[]bar{
			{high: 100, low: 100, close: 100},
			{high: 110, low: 100, close: 110},
		},
		buySignal, sellSignal)

	require.Len(t, result.ClosedTrades, 1)
	assert.Equal(t, string(position.TradeExitReasonSignal), result.ClosedTrades[0].ExitReason)
	assert.Equal(t, 0, result.Summary.StopLossExitCount)
	assert.Equal(t, 0, result.Summary.TakeProfitExitCount)
}

// A position exits only by signal, stop or target; nothing borrows, so there is no margin-call exit.
func TestBacktestSimulationDomain_EndsEveryTradeOneOfThreeWays(t *testing.T) {
	result := replayWithExitsOf(t, 2, 5,
		[]bar{
			{high: 100, low: 100, close: 100},
			aDippingBar(),
			{high: 100, low: 100, close: 100},
			{high: 106, low: 99, close: 100},
			{high: 100, low: 100, close: 100},
			{high: 101, low: 99, close: 100},
		},
		buySignal, holdSignal, buySignal, holdSignal, buySignal, sellSignal)

	require.Len(t, result.ClosedTrades, 3)
	exitReasons := make([]string, 0, len(result.ClosedTrades))
	for _, closedTrade := range result.ClosedTrades {
		assert.Contains(t, []string{
			string(position.TradeExitReasonSignal),
			string(position.TradeExitReasonStopLoss),
			string(position.TradeExitReasonTakeProfit),
		}, closedTrade.ExitReason)
		exitReasons = append(exitReasons, closedTrade.ExitReason)
	}

	// All three exits actually occurred in this walk.
	assert.ElementsMatch(t, []string{
		string(position.TradeExitReasonStopLoss),
		string(position.TradeExitReasonTakeProfit),
		string(position.TradeExitReasonSignal),
	}, exitReasons)
}

// Every spot case buys 100 units at 100 from 10,000.
func TestBacktestSimulationDomain_SpotStopGappedThroughAtTheOpenFillsAtTheOpen(t *testing.T) {
	testCases := []struct {
		name               string
		stopLoss           int64
		takeProfit         int64
		secondBar          bar
		wantExitReason     string
		wantExitPrice      string
		wantProfit         string
		wantFinalEquity    string
		wantStopLossExits  int
		wantNoClosedTrades bool
	}{
		{
			name:     "an open below the stop fills at the open",
			stopLoss: 5, secondBar: bar{open: 90, high: 91, low: 88, close: 89},
			wantExitReason: "stopLoss", wantExitPrice: "90", wantProfit: "-1000", wantFinalEquity: "9000", wantStopLossExits: 1,
		},
		{
			name:     "an open exactly at the stop fills at the stop",
			stopLoss: 5, secondBar: bar{open: 95, high: 96, low: 93, close: 94},
			wantExitReason: "stopLoss", wantExitPrice: "95", wantProfit: "-500", wantFinalEquity: "9500", wantStopLossExits: 1,
		},
		{
			name:     "a stop reached only within the bar still fills at the stop",
			stopLoss: 5, secondBar: bar{open: 96, high: 97, low: 94, close: 96},
			wantExitReason: "stopLoss", wantExitPrice: "95", wantProfit: "-500", wantFinalEquity: "9500", wantStopLossExits: 1,
		},
		{
			name:     "a gapped stop on a bar also reaching the take profit is still the stop at the open",
			stopLoss: 5, takeProfit: 5, secondBar: bar{open: 90, high: 106, low: 88, close: 100},
			wantExitReason: "stopLoss", wantExitPrice: "90", wantProfit: "-1000", wantFinalEquity: "9000", wantStopLossExits: 1,
		},
		{
			name:       "a take profit gapped through at the open still fills at the take profit",
			takeProfit: 5, secondBar: bar{open: 110, high: 112, low: 109, close: 111},
			wantExitReason: "takeProfit", wantExitPrice: "105", wantProfit: "500", wantFinalEquity: "10500",
		},
		{
			name:      "without a stop a gap down is simply held",
			secondBar: bar{open: 90, high: 91, low: 88, close: 89},
			// 100 units held at 89.
			wantFinalEquity: "8900", wantNoClosedTrades: true,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			result := replayWithExitsOf(t, testCase.stopLoss, testCase.takeProfit,
				[]bar{{high: 100, low: 100, close: 100}, testCase.secondBar},
				buySignal, holdSignal)

			assert.Equal(t, testCase.wantFinalEquity, result.Summary.FinalEquity.String())
			assert.Equal(t, testCase.wantStopLossExits, result.Summary.StopLossExitCount)
			if testCase.wantNoClosedTrades {
				assert.Empty(t, result.ClosedTrades)

				return
			}
			require.Len(t, result.ClosedTrades, 1)
			assert.Equal(t, testCase.wantExitReason, result.ClosedTrades[0].ExitReason)
			assert.Equal(t, testCase.wantExitPrice, result.ClosedTrades[0].ExitPrice.String())
			assert.Equal(t, testCase.wantProfit, result.ClosedTrades[0].Profit.String())
		})
	}
}

func TestBacktestDomain_SpotStopGappedThroughWhenFillingAtTheNextOpen(t *testing.T) {
	testCases := []struct {
		name          string
		bars          []shortTermBar
		wantExitPrice string
		wantProfit    string
	}{
		{
			name:          "the bar opening the position cannot gap through its own stop",
			bars:          []shortTermBar{{close: 99, signal: position.SignalBuy}, {open: 100, low: 97, close: 99}},
			wantExitPrice: "98",
			wantProfit:    "-200",
		},
		{
			name:          "a later bar opening below the stop fills at its open",
			bars:          []shortTermBar{{close: 99, signal: position.SignalBuy}, {open: 100, close: 100}, {open: 95, low: 94, close: 96}},
			wantExitPrice: "95",
			wantProfit:    "-500",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			requestDto := nextOpenRequest()
			requestDto.StopLossPercentage = decimal.NewFromInt(2)

			resultDto := replaySpotBars(t, requestDto, testCase.bars)

			require.Len(t, resultDto.ClosedTrades, 1)
			assert.Equal(t, "stopLoss", resultDto.ClosedTrades[0].ExitReason)
			assertDecimalEqual(t, "100", resultDto.ClosedTrades[0].EntryPrice)
			assertDecimalEqual(t, testCase.wantExitPrice, resultDto.ClosedTrades[0].ExitPrice)
			assertDecimalEqual(t, testCase.wantProfit, resultDto.ClosedTrades[0].Profit)
		})
	}
}

// Every one-times case puts 10,000 into 100 units at 100.
func TestContractBacktestDomain_ContractStopGappedThroughAtTheOpenFillsAtTheOpen(t *testing.T) {
	testCases := []struct {
		name          string
		tradingMode   string
		fillTiming    string
		slippage      string
		bars          []contractReplayBar
		wantExitPrice string
		wantProfit    string
	}{
		{
			name:          "a long opening below its stop fills at the open",
			tradingMode:   "longOnly",
			bars:          []contractReplayBar{{close: 100, signal: position.SignalBuy}, {open: 90, high: 91, low: 88, close: 89}},
			wantExitPrice: "90",
			wantProfit:    "-1000",
		},
		{
			name:          "a short opening above its stop fills at the open",
			tradingMode:   "shortOnly",
			bars:          []contractReplayBar{{close: 100, signal: position.SignalSell}, {open: 110, high: 112, low: 109, close: 111}},
			wantExitPrice: "110",
			wantProfit:    "-1000",
		},
		{
			name:          "a short reaching its stop only within the bar fills at the stop",
			tradingMode:   "shortOnly",
			bars:          []contractReplayBar{{close: 100, signal: position.SignalSell}, {open: 104, high: 106, low: 103, close: 104}},
			wantExitPrice: "105",
			wantProfit:    "-500",
		},
		{
			name:          "a gapped fill at the next open is the open too",
			tradingMode:   "longOnly",
			fillTiming:    "nextOpen",
			bars:          []contractReplayBar{{close: 99, signal: position.SignalBuy}, {open: 100, close: 100}, {open: 90, low: 88, close: 89}},
			wantExitPrice: "90",
			wantProfit:    "-1000",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			requestDto := contractReplayRequest()
			requestDto.TradingMode = testCase.tradingMode
			requestDto.FillTiming = testCase.fillTiming
			requestDto.StopLossPercentage = decimal.NewFromInt(5)

			resultDto := replayContract(t, requestDto, contractReplayRules(t, contractReplaySpecification()), testCase.bars)

			require.Len(t, resultDto.ClosedTrades, 1)
			assert.Equal(t, "stopLoss", resultDto.ClosedTrades[0].ExitReason)
			assertDecimalEqual(t, testCase.wantExitPrice, resultDto.ClosedTrades[0].ExitPrice)
			assertDecimalEqual(t, testCase.wantProfit, resultDto.ClosedTrades[0].Profit)
		})
	}

	t.Run("a gapped stop still pays the slippage on the open", func(t *testing.T) {
		requestDto := contractReplayRequest()
		requestDto.TradingMode = "longOnly"
		requestDto.StopLossPercentage = decimal.NewFromInt(5)
		requestDto.SlippagePercentage = decimal.RequireFromString("0.1")

		resultDto := replayContract(t, requestDto, contractReplayRules(t, contractReplaySpecification()),
			[]contractReplayBar{{close: 100, signal: position.SignalBuy}, {open: 90, high: 91, low: 88, close: 89}})

		require.Len(t, resultDto.ClosedTrades, 1)
		// 90 less 0.1%.
		assertDecimalEqual(t, "89.91", resultDto.ClosedTrades[0].ExitPrice)
	})

	t.Run("a stop the entry slippage already put above the open is triggered at that open", func(t *testing.T) {
		requestDto := contractReplayRequest()
		requestDto.TradingMode = "longOnly"
		requestDto.FillTiming = "nextOpen"
		requestDto.StopLossPercentage = decimal.RequireFromString("0.5")
		requestDto.SlippagePercentage = decimal.NewFromInt(1)

		// Bought at 101 on an open of 100, so the stop near 100.5 sits above that open; selling there pays 1% too.
		resultDto := replayContract(t, requestDto, contractReplayRules(t, contractReplaySpecification()),
			[]contractReplayBar{{close: 99, signal: position.SignalBuy}, {open: 100, high: 102, low: 99, close: 101}})

		require.Len(t, resultDto.ClosedTrades, 1)
		assert.Equal(t, "stopLoss", resultDto.ClosedTrades[0].ExitReason)
		assertDecimalEqual(t, "101", resultDto.ClosedTrades[0].EntryPrice)
		assertDecimalEqual(t, "99", resultDto.ClosedTrades[0].ExitPrice)
	})
}

// Ten times long: 10,000 of margin on 1,000 units at 100 puts the liquidation price near 90.45.
func TestContractBacktestDomain_ContractOpenGappingPastTheStopAndTheLiquidationPrice(t *testing.T) {
	tenTimesWithStop := func(stopLoss int64) ContractBacktestRequestDto {
		requestDto := contractReplayRequest()
		requestDto.Leverage = decimal.NewFromInt(10)
		requestDto.TradingMode = "longOnly"
		requestDto.StopLossPercentage = decimal.NewFromInt(stopLoss)

		return requestDto
	}

	testCases := []struct {
		name            string
		stopLoss        int64
		secondBar       contractReplayBar
		wantExitReason  string
		wantExitPrice   string
		wantProfit      string
		wantFinalEquity string
	}{
		{
			name:           "an open past the stop but short of liquidation stops at the open",
			stopLoss:       5,
			secondBar:      contractReplayBar{open: 93, high: 94, low: 92, close: 93, markLow: 92},
			wantExitReason: "stopLoss", wantExitPrice: "93", wantProfit: "-7000", wantFinalEquity: "3000",
		},
		{
			name:           "a mark open past liquidation liquidates even though the stop is nearer",
			stopLoss:       5,
			secondBar:      contractReplayBar{open: 88, close: 88},
			wantExitReason: "liquidation", wantProfit: "-10000", wantFinalEquity: "0",
		},
		{
			name:           "a traded open past liquidation with the mark short of it stops at the open and loses only the margin",
			stopLoss:       5,
			secondBar:      contractReplayBar{open: 89, markOpen: 91, high: 92, low: 89, close: 92, markLow: 90},
			wantExitReason: "stopLoss", wantExitPrice: "89", wantProfit: "-10000", wantFinalEquity: "0",
		},
		{
			name:           "an open past neither leaves the nearer liquidation price to be reached within the bar",
			stopLoss:       15,
			secondBar:      contractReplayBar{open: 92, low: 90, close: 92, markLow: 90},
			wantExitReason: "liquidation", wantProfit: "-10000", wantFinalEquity: "0",
		},
		{
			name:           "a mark open past both a farther stop and liquidation liquidates",
			stopLoss:       15,
			secondBar:      contractReplayBar{open: 84, close: 84},
			wantExitReason: "liquidation", wantProfit: "-10000", wantFinalEquity: "0",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			resultDto := replayContract(t, tenTimesWithStop(testCase.stopLoss),
				contractReplayRules(t, contractReplaySpecification()),
				[]contractReplayBar{{close: 100, signal: position.SignalBuy}, testCase.secondBar})

			require.Len(t, resultDto.ClosedTrades, 1)
			assert.Equal(t, testCase.wantExitReason, resultDto.ClosedTrades[0].ExitReason)
			if testCase.wantExitPrice != "" {
				assertDecimalEqual(t, testCase.wantExitPrice, resultDto.ClosedTrades[0].ExitPrice)
			}
			assertDecimalEqual(t, testCase.wantProfit, resultDto.ClosedTrades[0].Profit)
			assertDecimalEqual(t, testCase.wantFinalEquity, resultDto.Summary.FinalEquity)
		})
	}

	t.Run("a short whose mark opens past its liquidation price liquidates even though the stop is nearer", func(t *testing.T) {
		requestDto := tenTimesWithStop(5)
		requestDto.TradingMode = "shortOnly"

		// (100,000 + 10,000) ÷ (1,000 × 1.005) puts the short's liquidation price near 109.45.
		resultDto := replayContract(t, requestDto, contractReplayRules(t, contractReplaySpecification()),
			[]contractReplayBar{{close: 100, signal: position.SignalSell}, {open: 112, close: 112}})

		require.Len(t, resultDto.ClosedTrades, 1)
		assert.Equal(t, "liquidation", resultDto.ClosedTrades[0].ExitReason)
		assertDecimalEqual(t, "-10000", resultDto.ClosedTrades[0].Profit)
	})
}

// slippedSpotRequest stakes everything from 10100 at one percent of slippage, so a first close of 100 buys 100 units at
// 101.
func slippedSpotRequest(slippagePercentage string) BacktestRequestDto {
	requestDto := backtestRequest()
	requestDto.EndTime = submittedBacktestStart.Add(24 * time.Hour)
	requestDto.InitialCapital = decimal.NewFromInt(10100)
	requestDto.SlippagePercentage = decimal.RequireFromString(slippagePercentage)

	return requestDto
}

func spotReplayRefusal(t *testing.T, requestDto BacktestRequestDto) (string, string) {
	t.Helper()

	_, err := NewBacktestDomain(requestDto, backtestMaxCandleCount, submittedBacktestNow)
	require.ErrorIs(t, err, ErrBacktestValidation)

	fieldName, _ := BacktestFieldName(err)

	return fieldName, err.Error()
}

func TestBacktestDomain_SpotReplaySlipsEverySignalFillAgainstTheTrader(t *testing.T) {
	testCases := []struct {
		name               string
		slippage           string
		exitClose          float64
		expectedEntryPrice string
		expectedExitPrice  string
		expectedProfit     string
		expectedFinal      string
		expectedWinRate    float64
	}{
		{
			name:     "one percent buys dearer and sells cheaper",
			slippage: "1", exitClose: 110,
			expectedEntryPrice: "101", expectedExitPrice: "108.9",
			expectedProfit: "790", expectedFinal: "10890", expectedWinRate: 1,
		},
		{
			name:     "left blank the same bars fill at their own prices",
			slippage: "0", exitClose: 110,
			expectedEntryPrice: "100", expectedExitPrice: "110",
			expectedProfit: "1010", expectedFinal: "11110", expectedWinRate: 1,
		},
		{
			name:     "a round trip that goes nowhere turns into a loss",
			slippage: "1", exitClose: 100,
			expectedEntryPrice: "101", expectedExitPrice: "99",
			expectedProfit: "-200", expectedFinal: "9900", expectedWinRate: 0,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			resultDto := replaySpotBars(t, slippedSpotRequest(testCase.slippage), []shortTermBar{
				{close: 100, signal: position.SignalBuy}, {close: 105}, {close: testCase.exitClose, signal: position.SignalSell}})

			require.Len(t, resultDto.ClosedTrades, 1)
			closedTrade := resultDto.ClosedTrades[0]
			assertDecimalEqual(t, testCase.expectedEntryPrice, closedTrade.EntryPrice)
			assertDecimalEqual(t, testCase.expectedExitPrice, closedTrade.ExitPrice)
			assertDecimalEqual(t, testCase.expectedProfit, closedTrade.Profit)
			assert.Equal(t, string(position.TradeExitReasonSignal), closedTrade.ExitReason)
			assertDecimalEqual(t, testCase.expectedFinal, resultDto.Summary.FinalEquity)
			require.NotNil(t, resultDto.Summary.WinRate)
			assert.InDelta(t, testCase.expectedWinRate, *resultDto.Summary.WinRate, 1e-9)
		})
	}
}

func TestBacktestDomain_SpotReplaySlipsTheNextOpenWhenFillingThere(t *testing.T) {
	requestDto := slippedSpotRequest("1")
	requestDto.FillTiming = "nextOpen"

	resultDto := replaySpotBars(t, requestDto, []shortTermBar{
		{close: 90, signal: position.SignalBuy}, {open: 100, close: 102, signal: position.SignalSell}, {open: 110, close: 111}})

	require.Len(t, resultDto.ClosedTrades, 1)
	assertDecimalEqual(t, "101", resultDto.ClosedTrades[0].EntryPrice)
	assertDecimalEqual(t, "108.9", resultDto.ClosedTrades[0].ExitPrice)
}

func TestBacktestDomain_SpotReplayMeasuresExitLevelsFromTheSlippedEntry(t *testing.T) {
	testCases := []struct {
		name                 string
		stopLossPercentage   int64
		takeProfitPercentage int64
		exitBar              shortTermBar
		expectedExitReason   string
		expectedExitPrice    string
		expectedProfit       string
	}{
		{
			name:               "the stop sits at 90.9, so a low of 90.91 leaves it alone",
			stopLossPercentage: 10,
			exitBar:            shortTermBar{open: 95, high: 95, low: 90.91, close: 95, signal: position.SignalSell},
			expectedExitReason: string(position.TradeExitReasonSignal),
			expectedExitPrice:  "94.05",
			expectedProfit:     "-695",
		},
		{
			name:               "a stop touched inside the bar fills a percent under 90.9",
			stopLossPercentage: 10,
			exitBar:            shortTermBar{open: 95, high: 95, low: 85, close: 90},
			expectedExitReason: string(position.TradeExitReasonStopLoss),
			expectedExitPrice:  "89.991",
			expectedProfit:     "-1100.9",
		},
		{
			name:               "a stop gapped through takes the open first, then slips it",
			stopLossPercentage: 10,
			exitBar:            shortTermBar{open: 80, high: 80, low: 75, close: 78},
			expectedExitReason: string(position.TradeExitReasonStopLoss),
			expectedExitPrice:  "79.2",
			expectedProfit:     "-2180",
		},
		{
			name:                 "the take profit sits at 111.1, so a high of 111.09 leaves it alone",
			takeProfitPercentage: 10,
			exitBar:              shortTermBar{open: 105, high: 111.09, low: 105, close: 110, signal: position.SignalSell},
			expectedExitReason:   string(position.TradeExitReasonSignal),
			expectedExitPrice:    "108.9",
			expectedProfit:       "790",
		},
		{
			name:                 "a take profit fills a percent under 111.1",
			takeProfitPercentage: 10,
			exitBar:              shortTermBar{open: 105, high: 115, low: 105, close: 112},
			expectedExitReason:   string(position.TradeExitReasonTakeProfit),
			expectedExitPrice:    "109.989",
			expectedProfit:       "898.9",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			requestDto := slippedSpotRequest("1")
			requestDto.StopLossPercentage = decimal.NewFromInt(testCase.stopLossPercentage)
			requestDto.TakeProfitPercentage = decimal.NewFromInt(testCase.takeProfitPercentage)

			resultDto := replaySpotBars(t, requestDto, []shortTermBar{
				{close: 100, signal: position.SignalBuy}, testCase.exitBar})

			require.Len(t, resultDto.ClosedTrades, 1)
			closedTrade := resultDto.ClosedTrades[0]
			assert.Equal(t, testCase.expectedExitReason, closedTrade.ExitReason)
			assertDecimalEqual(t, "101", closedTrade.EntryPrice)
			assertDecimalEqual(t, testCase.expectedExitPrice, closedTrade.ExitPrice)
			assertDecimalEqual(t, testCase.expectedProfit, closedTrade.Profit)
		})
	}
}

func TestBacktestDomain_SpotReplayChargesCostsAndSlippageEachOnItsOwnTerms(t *testing.T) {
	requestDto := slippedSpotRequest("1")
	requestDto.InitialCapital = decimal.NewFromInt(10201)
	requestDto.EntryCostPercentage = decimal.NewFromInt(1)
	requestDto.ExitCostPercentage = decimal.NewFromInt(1)

	resultDto := replaySpotBars(t, requestDto, []shortTermBar{
		{close: 100, signal: position.SignalBuy}, {close: 105}, {close: 110, signal: position.SignalSell}})

	require.Len(t, resultDto.ClosedTrades, 1)
	closedTrade := resultDto.ClosedTrades[0]
	assertDecimalEqual(t, "10100", closedTrade.Stake)
	assertDecimalEqual(t, "101", closedTrade.EntryCost)
	assertDecimalEqual(t, "101", closedTrade.EntryPrice)
	assertDecimalEqual(t, "108.9", closedTrade.ExitPrice)
	assertDecimalEqual(t, "108.9", closedTrade.ExitCost)
	assertDecimalEqual(t, "580.1", closedTrade.Profit)
	assertDecimalEqual(t, "10781.1", resultDto.Summary.FinalEquity)
	assertDecimalEqual(t, "209.9", resultDto.Summary.TotalTransactionCost)
	require.NotEmpty(t, resultDto.EquityCurve)
	assertDecimalEqual(t, "10000", resultDto.EquityCurve[0].Equity)
}

func TestBacktestDomain_SpotReplayValuesAtPricesNotYetSlipped(t *testing.T) {
	resultDto := replaySpotBars(t, slippedSpotRequest("1"), []shortTermBar{
		{close: 100, signal: position.SignalBuy}, {close: 110}})

	assert.Empty(t, resultDto.ClosedTrades)
	require.NotEmpty(t, resultDto.EquityCurve)
	assertDecimalEqual(t, "10000", resultDto.EquityCurve[0].Equity)
	assertDecimalEqual(t, "11000", resultDto.Summary.FinalEquity)
}

func TestBacktestDomain_SpotReplayDeclaresSlippageAsContractReplaysDo(t *testing.T) {
	t.Run("a negative slippage is refused on the slippage field", func(t *testing.T) {
		fieldName, message := spotReplayRefusal(t, slippedSpotRequest("-1"))

		assert.Equal(t, BacktestSlippageField, fieldName)
		assert.Contains(t, message, "滑點不得為負")
	})

	t.Run("a slippage above a hundred is refused on the slippage field", func(t *testing.T) {
		fieldName, message := spotReplayRefusal(t, slippedSpotRequest("101"))

		assert.Equal(t, BacktestSlippageField, fieldName)
		assert.Contains(t, message, "滑點不得超過 100%")
	})

	t.Run("exactly a hundred still replays, buying at twice the close", func(t *testing.T) {
		resultDto := replaySpotBars(t, slippedSpotRequest("100"), []shortTermBar{
			{close: 100, signal: position.SignalBuy}, {close: 100}})

		assert.Equal(t, 1, resultDto.Summary.PositionOpenCount)
		require.NotEmpty(t, resultDto.EquityCurve)
		// 50.5 units bought at 200 are worth 5050 at the close of 100.
		assertDecimalEqual(t, "5050", resultDto.EquityCurve[0].Equity)
	})

	t.Run("exactly a hundred sells at zero and loses the whole stake", func(t *testing.T) {
		resultDto := replaySpotBars(t, slippedSpotRequest("100"), []shortTermBar{
			{close: 100, signal: position.SignalBuy}, {close: 100, signal: position.SignalSell}})

		require.Len(t, resultDto.ClosedTrades, 1)
		assertDecimalEqual(t, "200", resultDto.ClosedTrades[0].EntryPrice)
		assertDecimalEqual(t, "0", resultDto.ClosedTrades[0].ExitPrice)
		assertDecimalEqual(t, "-10100", resultDto.ClosedTrades[0].Profit)
		assertDecimalEqual(t, "0", resultDto.Summary.FinalEquity)
	})

	t.Run("a contract replay refuses the same slippage in the same words", func(t *testing.T) {
		requestDto := contractReplayRequest()
		requestDto.SlippagePercentage = decimal.NewFromInt(101)

		fieldName, message := contractReplayRefusal(t, requestDto, contractReplayRules(t, contractReplaySpecification()))
		spotFieldName, spotMessage := spotReplayRefusal(t, slippedSpotRequest("101"))

		assert.Equal(t, spotFieldName, fieldName)
		assert.Equal(t, spotMessage, message)
	})
}

func TestTradingStrategyBacktestDomain_SpotReplayOfATradingStrategyCarriesItsSlippage(t *testing.T) {
	bars := []shortTermBar{{close: 100, signal: position.SignalBuy}, {close: 105}, {close: 110, signal: position.SignalSell}}
	candles, signals := shortTermCandles(bars)

	tradingStrategyRequest := tradingStrategyBacktestRequest()
	tradingStrategyRequest.EndTime = submittedBacktestStart.Add(24 * time.Hour)
	tradingStrategyRequest.TradingStrategyMarketDataKind = string(market.MarketDataKindKCandle)
	tradingStrategyRequest.SignalSources[0].MarketDataKind = string(market.MarketDataKindKCandle)
	tradingStrategyRequest.InitialCapital = decimal.NewFromInt(10100)
	tradingStrategyRequest.SlippagePercentage = decimal.NewFromInt(1)

	tradingStrategyBacktest, err := NewTradingStrategyBacktestDomain(
		tradingStrategyRequest, backtestMaxCandleCount, submittedBacktestNow)
	require.NoError(t, err)

	tradingStrategyResult := tradingStrategyBacktest.ReadyToReplay(
		candles, [][]position.SignalDomain{signals}, market.MarketDomain{}).ToDto()
	scriptResult := replaySpotBars(t, slippedSpotRequest("1"), bars)

	require.Len(t, tradingStrategyResult.ClosedTrades, 1)
	assertDecimalEqual(t, "101", tradingStrategyResult.ClosedTrades[0].EntryPrice)
	assertDecimalEqual(t, "108.9", tradingStrategyResult.ClosedTrades[0].ExitPrice)
	assert.Equal(t, scriptResult.ClosedTrades, tradingStrategyResult.ClosedTrades)
	assertDecimalEqual(t, scriptResult.Summary.FinalEquity.String(), tradingStrategyResult.Summary.FinalEquity)
	assert.Equal(t, scriptResult.EquityCurve, tradingStrategyResult.EquityCurve)
	assert.Equal(t, scriptResult.Summary.MaximumDrawdown, tradingStrategyResult.Summary.MaximumDrawdown)
}

func TestBacktestFieldName_SpotReplayOfATradingStrategyRefusesItsSlippageOnTheSameField(t *testing.T) {
	tradingStrategyRequest := tradingStrategyBacktestRequest()
	tradingStrategyRequest.TradingStrategyMarketDataKind = string(market.MarketDataKindKCandle)
	tradingStrategyRequest.SignalSources[0].MarketDataKind = string(market.MarketDataKindKCandle)
	tradingStrategyRequest.SlippagePercentage = decimal.NewFromInt(-1)

	_, err := NewTradingStrategyBacktestDomain(
		tradingStrategyRequest, backtestMaxCandleCount, submittedBacktestNow)

	require.ErrorIs(t, err, ErrBacktestValidation)
	fieldName, _ := BacktestFieldName(err)
	assert.Equal(t, BacktestSlippageField, fieldName)
}

// costedReplaySpec names a replay's inputs; most cases start from 10100 all-in at 1% rates, making the ceiling exactly
// 10000 so a first close of 100 buys 100 units.
type costedReplaySpec struct {
	initialCapital      string
	sizingMode          string
	sizingValue         string
	entryCostPercentage string
	exitCostPercentage  string
	closePrices         []float64
	signals             []position.SignalVo
}

func (c costedReplaySpec) run(t *testing.T) BacktestResultDto {
	t.Helper()

	positionSizing, err := position.NewPositionSizingDomain(
		c.sizingMode,
		decimal.RequireFromString(c.sizingValue))
	require.NoError(t, err)

	transactionCosts, err := position.NewTransactionCostsDomain(
		decimal.RequireFromString(c.entryCostPercentage),
		decimal.RequireFromString(c.exitCostPercentage))
	require.NoError(t, err)

	inputKCandles := make([]kcandle.KCandleVo, 0, len(c.closePrices))
	for candleIndex, closePrice := range c.closePrices {
		inputKCandles = append(inputKCandles, replayedCandleAt(candleIndex, closePrice))
	}

	return NewBacktestSimulationDomain(
		BacktestDomain{
			initialCapital: decimal.RequireFromString(c.initialCapital),
			positionTerms: position.NewPositionTermsDomain(positionSizing,
				position.ExitLevelsDomain{}, transactionCosts, position.SlippageDomain{}),
		},
		inputKCandles, signalDomainsSaying(c.signals...), 0).ToDto()
}

// aStakedSpotReplay stakes everything from 10100.
func aStakedSpotReplay(
	entryCostPercentage string, exitCostPercentage string,
	closePrices []float64, signals ...position.SignalVo,
) costedReplaySpec {
	return costedReplaySpec{
		initialCapital:      "10100",
		sizingMode:          "allIn",
		sizingValue:         "0",
		entryCostPercentage: entryCostPercentage,
		exitCostPercentage:  exitCostPercentage,
		closePrices:         closePrices,
		signals:             signals,
	}
}

func TestBacktestSimulationDomain_ChargesBothEndsOfARoundTrip(t *testing.T) {
	closePrices := []float64{100, 105, 110}
	signals := []position.SignalVo{buySignal, holdSignal, sellSignal}

	t.Run("paying one percent at each end", func(t *testing.T) {
		result := aStakedSpotReplay("1", "1", closePrices, signals...).run(t)

		require.Len(t, result.ClosedTrades, 1)
		closedTrade := result.ClosedTrades[0]
		assert.Equal(t, "100", closedTrade.EntryCost.String())
		assert.Equal(t, "110", closedTrade.ExitCost.String())
		assert.Equal(t, "790", closedTrade.Profit.String())
		assert.Equal(t, "10890", result.Summary.FinalEquity.String())
		assert.Equal(t, "210", result.Summary.TotalTransactionCost.String())
	})

	t.Run("naming no rates leaves every figure as it was", func(t *testing.T) {
		result := aStakedSpotReplay("0", "0", closePrices, signals...).run(t)

		require.Len(t, result.ClosedTrades, 1)
		closedTrade := result.ClosedTrades[0]
		assert.Equal(t, "0", closedTrade.EntryCost.String())
		assert.Equal(t, "0", closedTrade.ExitCost.String())
		assert.Equal(t, "1010", closedTrade.Profit.String())
		assert.Equal(t, "11110", result.Summary.FinalEquity.String())
		assert.Equal(t, "0", result.Summary.TotalTransactionCost.String())
	})
}

func TestBacktestSimulationDomain_LosesExactlyTheTwoChargesOnAFlatRoundTrip(t *testing.T) {
	result := aStakedSpotReplay("1", "1",
		[]float64{100, 100, 100}, buySignal, holdSignal, sellSignal).run(t)

	require.Len(t, result.ClosedTrades, 1)
	assert.Equal(t, "-200", result.ClosedTrades[0].Profit.String())
	assert.Equal(t, "9900", result.Summary.FinalEquity.String())

	require.NotNil(t, result.Summary.WinRate)
	assert.InDelta(t, 0.0, *result.Summary.WinRate, 1e-9)
}

// Staking everything splits the cash between the stake and its entry charge, leaving nothing owed.
func TestBacktestSimulationDomain_SplitsTheCashBetweenTheStakeAndItsCharge(t *testing.T) {
	testCases := []struct {
		name                string
		sizingMode          string
		sizingValue         string
		entryCostPercentage string
		expectedFirstEquity string
	}{
		{
			name:                "staking everything leaves exactly the charge behind",
			sizingMode:          "allIn",
			sizingValue:         "0",
			entryCostPercentage: "1",
			expectedFirstEquity: "10000",
		},
		{
			name:                "staking half still stakes half, and the charge comes on top",
			sizingMode:          "percentage",
			sizingValue:         "50",
			entryCostPercentage: "1",
			expectedFirstEquity: "10049.5",
		},
		{
			name:                "a charge of a hundred percent puts half in the position",
			sizingMode:          "allIn",
			sizingValue:         "0",
			entryCostPercentage: "100",
			expectedFirstEquity: "5050",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			result := costedReplaySpec{
				initialCapital:      "10100",
				sizingMode:          testCase.sizingMode,
				sizingValue:         testCase.sizingValue,
				entryCostPercentage: testCase.entryCostPercentage,
				exitCostPercentage:  "0",
				closePrices:         []float64{100, 100},
				signals:             []position.SignalVo{buySignal, holdSignal},
			}.run(t)

			assert.Equal(t, 1, result.Summary.PositionOpenCount)
			require.NotEmpty(t, result.EquityCurve)
			assert.Equal(t, testCase.expectedFirstEquity,
				result.EquityCurve[0].Equity.String())
		})
	}
}

// An opening that can't also pay its charge is skipped and the replay stays flat.
func TestBacktestSimulationDomain_SkipsAnOpeningThatCannotPayItsOwnCharge(t *testing.T) {
	testCases := []struct {
		name                      string
		sizingMode                string
		sizingValue               string
		entryCostPercentage       string
		expectedPositionOpenCount int
	}{
		{
			name:                      "a fixed amount equal to the cash no longer fits",
			sizingMode:                "fixedAmount",
			sizingValue:               "10000",
			entryCostPercentage:       "1",
			expectedPositionOpenCount: 0,
		},
		{
			name:                      "the same amount fits when trading is free",
			sizingMode:                "fixedAmount",
			sizingValue:               "10000",
			entryCostPercentage:       "0",
			expectedPositionOpenCount: 1,
		},
		{
			// A replay declared this way is refused up front; this states the account's general rule.
			name:                      "staking a hundred percent is a figure, and it no longer fits",
			sizingMode:                "percentage",
			sizingValue:               "100",
			entryCostPercentage:       "1",
			expectedPositionOpenCount: 0,
		},
		{
			name:                      "staking everything adapts instead, because it names no figure",
			sizingMode:                "allIn",
			sizingValue:               "0",
			entryCostPercentage:       "1",
			expectedPositionOpenCount: 1,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			result := costedReplaySpec{
				initialCapital:      "10000",
				sizingMode:          testCase.sizingMode,
				sizingValue:         testCase.sizingValue,
				entryCostPercentage: testCase.entryCostPercentage,
				exitCostPercentage:  "0",
				closePrices:         []float64{100, 100},
				signals:             []position.SignalVo{buySignal, holdSignal},
			}.run(t)

			assert.Equal(t, testCase.expectedPositionOpenCount,
				result.Summary.PositionOpenCount)
		})
	}
}

// Win rate counts only round trips whose gain beat their own charges.
func TestBacktestSimulationDomain_WinRateCountsOnlyRoundTripsThatBeatTheirOwnCharges(t *testing.T) {
	scalpingBars := []float64{100, 101, 100, 101, 100, 105}
	scalpingSignals := []position.SignalVo{
		buySignal, sellSignal, buySignal, sellSignal, buySignal, sellSignal}

	scalping := costedReplaySpec{
		initialCapital: "100000",
		sizingMode:     "fixedAmount",
		sizingValue:    "10000",
		closePrices:    scalpingBars,
		signals:        scalpingSignals,
	}

	t.Run("paying one percent at each end", func(t *testing.T) {
		costed := scalping
		costed.entryCostPercentage = "1"
		costed.exitCostPercentage = "1"

		result := costed.run(t)

		require.Len(t, result.ClosedTrades, 3)
		assert.Equal(t, "-101", result.ClosedTrades[0].Profit.String())
		assert.Equal(t, "-101", result.ClosedTrades[1].Profit.String())
		assert.Equal(t, "295", result.ClosedTrades[2].Profit.String())

		require.NotNil(t, result.Summary.WinRate)
		assert.InDelta(t, 1.0/3.0, *result.Summary.WinRate, 1e-9)
		assert.Equal(t, "607", result.Summary.TotalTransactionCost.String())
		assert.Equal(t, "100093", result.Summary.FinalEquity.String())
	})

	t.Run("the same three round trips with trading free", func(t *testing.T) {
		free := scalping
		free.entryCostPercentage = "0"
		free.exitCostPercentage = "0"

		result := free.run(t)

		require.NotNil(t, result.Summary.WinRate)
		assert.InDelta(t, 1.0, *result.Summary.WinRate, 1e-9,
			"every one of them gained, and gross that is all a win rate can see")
		assert.Equal(t, "100700", result.Summary.FinalEquity.String())
	})
}

// An open position isn't pre-charged its exit, so final equity is one exit charge too kind.
func TestBacktestSimulationDomain_NeverPreChargesAPositionStillOpen(t *testing.T) {
	result := aStakedSpotReplay("1", "1",
		[]float64{100, 110}, buySignal, holdSignal).run(t)

	assert.Empty(t, result.ClosedTrades)
	assert.Equal(t, "11000", result.Summary.FinalEquity.String())
	assert.Equal(t, "100", result.Summary.TotalTransactionCost.String())
}

// The entry charge hits the curve on the candle that paid it, deepening the drawdown.
func TestBacktestSimulationDomain_DrawsTheEntryChargeOnTheCurveAtOnce(t *testing.T) {
	closePrices := []float64{100, 110}
	signals := []position.SignalVo{buySignal, holdSignal}

	costed := aStakedSpotReplay("1", "1", closePrices, signals...).run(t)
	free := aStakedSpotReplay("0", "0", closePrices, signals...).run(t)

	require.NotEmpty(t, costed.EquityCurve)
	assert.Equal(t, "10000", costed.EquityCurve[0].Equity.String())
	assert.Equal(t, "10100", free.EquityCurve[0].Equity.String())
	assert.Greater(t, costed.Summary.MaximumDrawdown, free.Summary.MaximumDrawdown)
}

// Taiwan's real, asymmetric, non-round rates on a position that pays both ends.
func TestBacktestSimulationDomain_ChargesTaiwanRatesAsymmetrically(t *testing.T) {
	result := costedReplaySpec{
		initialCapital:      "1000000",
		sizingMode:          "fixedAmount",
		sizingValue:         "100000",
		entryCostPercentage: "0.0855",
		exitCostPercentage:  "0.3855",
		closePrices:         []float64{100, 100},
		signals:             []position.SignalVo{buySignal, sellSignal},
	}.run(t)

	require.Len(t, result.ClosedTrades, 1)
	closedTrade := result.ClosedTrades[0]
	assert.Equal(t, "85.5", closedTrade.EntryCost.String())
	assert.Equal(t, "385.5", closedTrade.ExitCost.String())
	assert.Equal(t, "-471", closedTrade.Profit.String(),
		"a Taiwan round trip that goes nowhere costs 0.471% of the stake")
	assert.Equal(t, "471", result.Summary.TotalTransactionCost.String())
}

// Naming only the entry rate charges it at both ends.
func TestBacktestSimulationDomain_ChargesTheEntryRateOnTheWayOutWhenNoneWasNamed(t *testing.T) {
	named := aStakedSpotReplay("1", "1",
		[]float64{100, 105, 110}, buySignal, holdSignal, sellSignal).run(t)
	inherited := aStakedSpotReplay("1", "0",
		[]float64{100, 105, 110}, buySignal, holdSignal, sellSignal).run(t)

	require.Len(t, inherited.ClosedTrades, 1)
	assert.Equal(t, named.ClosedTrades[0].ExitCost.String(),
		inherited.ClosedTrades[0].ExitCost.String())
	assert.Equal(t, named.Summary.FinalEquity.String(),
		inherited.Summary.FinalEquity.String())
}

// No rates means no charges, preserving the pre-cost behaviour.
func TestBacktestSimulationDomain_ChargesNothingWhenNoRatesAreNamed(t *testing.T) {
	transactionCosts, err := position.NewTransactionCostsDomain(
		decimal.Zero, decimal.Zero)
	require.NoError(t, err)

	assert.Equal(t, "10100",
		transactionCosts.MaximumStakeFrom(decimal.NewFromInt(10100)).String())
	assert.True(t, transactionCosts.EntryCostFor(decimal.NewFromInt(10100)).IsZero())
	assert.True(t, transactionCosts.ExitCostFor(decimal.NewFromInt(10100)).IsZero())
}

// shortTermBar is an hourly spot bar, flat at its close unless open, high or low are given.
type shortTermBar struct {
	open   float64
	high   float64
	low    float64
	close  float64
	signal position.SignalVo
}

func shortTermCandles(bars []shortTermBar) ([]kcandle.KCandleVo, []position.SignalDomain) {
	candles := make([]kcandle.KCandleVo, 0, len(bars))
	signals := make([]position.SignalDomain, 0, len(bars))
	for barIndex, bar := range bars {
		open, high, low := bar.open, bar.high, bar.low
		if open == 0 {
			open = bar.close
		}
		if high == 0 {
			high = max(open, bar.close)
		}
		if low == 0 {
			low = min(open, bar.close)
		}
		signal := bar.signal
		if signal == "" {
			signal = position.SignalHold
		}

		candles = append(candles, kcandle.KCandleVo{
			Symbol:              "BTCUSDT",
			OpenTimeUnixSeconds: submittedBacktestStart.Add(time.Duration(barIndex) * time.Hour).Unix(),
			Open:                open,
			High:                high,
			Low:                 low,
			Close:               bar.close,
		})
		signals = append(signals, position.NewSignalDomain(signal))
	}

	return candles, signals
}

func replaySpotBars(
	t *testing.T, requestDto BacktestRequestDto, bars []shortTermBar,
) BacktestResultDto {
	t.Helper()

	backtestDomain, err := NewBacktestDomain(requestDto, backtestMaxCandleCount, submittedBacktestNow)
	require.NoError(t, err)
	candles, signals := shortTermCandles(bars)

	return backtestDomain.ReplayOver(candles, signals, nil, market.MarketDomain{})
}

func nextOpenRequest() BacktestRequestDto {
	requestDto := backtestRequest()
	requestDto.FillTiming = "nextOpen"
	requestDto.EndTime = submittedBacktestStart.Add(24 * time.Hour)

	return requestDto
}

func TestBacktestDomain_SpotReplayFillTiming(t *testing.T) {
	t.Run("filling at the close is what it always was", func(t *testing.T) {
		requestDto := backtestRequest()
		requestDto.EndTime = submittedBacktestStart.Add(24 * time.Hour)

		resultDto := replaySpotBars(t, requestDto, []shortTermBar{
			{close: 100, signal: position.SignalBuy}, {open: 101, close: 102, signal: position.SignalSell}})

		require.Len(t, resultDto.ClosedTrades, 1)
		assertDecimalEqual(t, "100", resultDto.ClosedTrades[0].EntryPrice)
		assert.Equal(t, "close", resultDto.FillTiming)
	})

	t.Run("filling at the next open waits for the next bar", func(t *testing.T) {
		resultDto := replaySpotBars(t, nextOpenRequest(), []shortTermBar{
			{close: 100, signal: position.SignalBuy}, {open: 101, close: 102, signal: position.SignalSell}, {open: 103, close: 108}})

		require.Len(t, resultDto.ClosedTrades, 1)
		assertDecimalEqual(t, "101", resultDto.ClosedTrades[0].EntryPrice)
		assert.Equal(t, submittedBacktestStart.Add(time.Hour), resultDto.ClosedTrades[0].EntryTime)
		assertDecimalEqual(t, "103", resultDto.ClosedTrades[0].ExitPrice)
		assert.Equal(t, "nextOpen", resultDto.FillTiming)
	})

	t.Run("the last bar's signal is never filled", func(t *testing.T) {
		resultDto := replaySpotBars(t, nextOpenRequest(), []shortTermBar{
			{close: 100}, {close: 100, signal: position.SignalBuy}})

		assert.Equal(t, 0, resultDto.Summary.PositionOpenCount)
	})

	t.Run("the bar filled at its open can stop the position it just opened", func(t *testing.T) {
		requestDto := nextOpenRequest()
		requestDto.StopLossPercentage = decimal.NewFromInt(2)

		resultDto := replaySpotBars(t, requestDto, []shortTermBar{
			{close: 99, signal: position.SignalBuy}, {open: 100, low: 97, close: 99}})

		require.Len(t, resultDto.ClosedTrades, 1)
		assert.Equal(t, "stopLoss", resultDto.ClosedTrades[0].ExitReason)
		assertDecimalEqual(t, "98", resultDto.ClosedTrades[0].ExitPrice)
	})

	t.Run("an unknown fill timing is refused naming the field", func(t *testing.T) {
		requestDto := backtestRequest()
		requestDto.FillTiming = "intraday"

		_, err := NewBacktestDomain(requestDto, backtestMaxCandleCount, submittedBacktestNow)

		require.ErrorIs(t, err, ErrBacktestValidation)
		fieldName, _ := BacktestFieldName(err)
		assert.Equal(t, "fillTiming", fieldName)
		assert.Contains(t, err.Error(), "close")
		assert.Contains(t, err.Error(), "nextOpen")
	})
}

func TestContractBacktestDomain_ContractReplayFillTiming(t *testing.T) {
	nextOpenContractRequest := func() ContractBacktestRequestDto {
		requestDto := contractReplayRequest()
		requestDto.AggregationInterval = "1h"
		requestDto.Leverage = decimal.NewFromInt(5)
		requestDto.TradingMode = "longOnly"
		requestDto.FillTiming = "nextOpen"

		return requestDto
	}

	t.Run("a settlement at the fill bar's open is not paid by the position it opens", func(t *testing.T) {
		resultDto := replayContract(t, nextOpenContractRequest(), contractReplayRules(t, contractReplaySpecification()),
			[]contractReplayBar{{close: 100, signal: position.SignalBuy}, {close: 100}},
			contractSettlementAt(contractReplayStart.Add(time.Hour), "0.0001", "100"))

		assert.Equal(t, 1, resultDto.Summary.PositionOpenCount)
		assertDecimalEqual(t, "0", resultDto.Summary.TotalFundingFee)
	})

	t.Run("a later settlement in the fill bar is paid", func(t *testing.T) {
		requestDto := nextOpenContractRequest()
		requestDto.AggregationInterval = "1d"
		requestDto.EndTime = contractReplayStart.Add(5 * 24 * time.Hour)
		secondDay := contractReplayStart.Add(24 * time.Hour)

		// Opened at the second day's open with 500 units: the midnight settlement precedes the fill, the 08:00 one
		// follows it.
		resultDto := replayContract(t, requestDto, contractReplayRules(t, contractReplaySpecification()),
			[]contractReplayBar{{close: 100, signal: position.SignalBuy}, {close: 100}},
			contractSettlementAt(secondDay, "0.0001", "100"),
			contractSettlementAt(secondDay.Add(8*time.Hour), "0.0001", "100"))

		assertDecimalEqual(t, "5", resultDto.Summary.TotalFundingFee)
	})

	t.Run("a position carried into the bar pays the settlement at its open", func(t *testing.T) {
		resultDto := replayContract(t, nextOpenContractRequest(), contractReplayRules(t, contractReplaySpecification()),
			[]contractReplayBar{{close: 100, signal: position.SignalBuy}, {close: 100}, {close: 100}},
			contractSettlementAt(contractReplayStart.Add(2*time.Hour), "0.0001", "100"))

		assertDecimalEqual(t, "5", resultDto.Summary.TotalFundingFee)
	})

	t.Run("slippage still applies to the open it fills at", func(t *testing.T) {
		requestDto := nextOpenContractRequest()
		requestDto.SlippagePercentage = decimal.RequireFromString("0.1")

		resultDto := replayContract(t, requestDto, contractReplayRules(t, contractReplaySpecification()),
			[]contractReplayBar{{close: 99, signal: position.SignalBuy}, {open: 100, close: 104, signal: position.SignalSell}, {close: 104}})

		require.Len(t, resultDto.ClosedTrades, 1)
		// Filled at the second bar's open of 100, not its close of 104.
		assertDecimalEqual(t, "100.1", resultDto.ClosedTrades[0].EntryPrice)
		assert.Equal(t, "nextOpen", resultDto.FillTiming)
	})
}

func outcomeOf(netProfit string) position.TradeOutcomeVo {
	return position.TradeOutcomeVo{
		NetProfit:   decimal.RequireFromString(netProfit),
		GrossProfit: decimal.RequireFromString(netProfit),
		EntryTime:   submittedBacktestStart,
		ExitTime:    submittedBacktestStart.Add(time.Hour),
	}
}

func TestBacktestTradeStatisticsDomain_ToDto(t *testing.T) {
	t.Run("winners over losers, profit per trade and the longest losing run", func(t *testing.T) {
		statisticsDto := NewBacktestTradeStatisticsDomain([]position.TradeOutcomeVo{
			outcomeOf("300"), outcomeOf("-100"), outcomeOf("200"), outcomeOf("-100"),
		}).ToDto()

		require.NotNil(t, statisticsDto.ProfitFactor)
		assert.InDelta(t, 2.5, *statisticsDto.ProfitFactor, 1e-9)
		require.True(t, statisticsDto.Expectancy.Valid)
		assertDecimalEqual(t, "75", statisticsDto.Expectancy.Decimal)
		assert.Equal(t, 1, statisticsDto.MaximumConsecutiveLossCount)
	})

	t.Run("nothing lost leaves the profit factor inapplicable", func(t *testing.T) {
		statisticsDto := NewBacktestTradeStatisticsDomain([]position.TradeOutcomeVo{
			outcomeOf("100"), outcomeOf("50"),
		}).ToDto()

		assert.Nil(t, statisticsDto.ProfitFactor)
		assertDecimalEqual(t, "75", statisticsDto.Expectancy.Decimal)
	})

	t.Run("no finished trade leaves every figure inapplicable", func(t *testing.T) {
		statisticsDto := NewBacktestTradeStatisticsDomain(nil).ToDto()

		assert.Nil(t, statisticsDto.ProfitFactor)
		assert.False(t, statisticsDto.Expectancy.Valid)
		assert.Nil(t, statisticsDto.AverageHoldingSeconds)
		assert.Nil(t, statisticsDto.CostToGrossProfitRatio)
		assert.Equal(t, 0, statisticsDto.MaximumConsecutiveLossCount)
	})

	t.Run("breaking even ends a losing run", func(t *testing.T) {
		statisticsDto := NewBacktestTradeStatisticsDomain([]position.TradeOutcomeVo{
			outcomeOf("-10"), outcomeOf("-20"), outcomeOf("0"), outcomeOf("-5"),
		}).ToDto()

		assert.Equal(t, 2, statisticsDto.MaximumConsecutiveLossCount)
	})

	t.Run("the charges over what the trades made before them", func(t *testing.T) {
		costly := position.TradeOutcomeVo{
			NetProfit: decimal.NewFromInt(75), GrossProfit: decimal.NewFromInt(100),
			TransactionCost: decimal.NewFromInt(25), EntryTime: submittedBacktestStart, ExitTime: submittedBacktestStart.Add(time.Hour),
		}

		statisticsDto := NewBacktestTradeStatisticsDomain([]position.TradeOutcomeVo{costly, costly}).ToDto()

		require.NotNil(t, statisticsDto.CostToGrossProfitRatio)
		assert.InDelta(t, 0.25, *statisticsDto.CostToGrossProfitRatio, 1e-9)
	})

	t.Run("nothing made before the charges leaves the cost share inapplicable", func(t *testing.T) {
		statisticsDto := NewBacktestTradeStatisticsDomain([]position.TradeOutcomeVo{{
			NetProfit: decimal.NewFromInt(-50), GrossProfit: decimal.NewFromInt(-40),
			TransactionCost: decimal.NewFromInt(10), EntryTime: submittedBacktestStart, ExitTime: submittedBacktestStart,
		}}).ToDto()

		assert.Nil(t, statisticsDto.CostToGrossProfitRatio)
	})

	t.Run("the average holding time", func(t *testing.T) {
		oneHour := outcomeOf("10")
		threeHours := outcomeOf("10")
		threeHours.ExitTime = submittedBacktestStart.Add(3 * time.Hour)

		statisticsDto := NewBacktestTradeStatisticsDomain([]position.TradeOutcomeVo{oneHour, threeHours}).ToDto()

		require.NotNil(t, statisticsDto.AverageHoldingSeconds)
		assert.Equal(t, int64(2*60*60), *statisticsDto.AverageHoldingSeconds)
	})

	t.Run("a spot trade's charges are what it paid before its net profit", func(t *testing.T) {
		outcome := position.ClosedTradeVo{
			Profit: decimal.NewFromInt(80), EntryCost: decimal.NewFromInt(10), ExitCost: decimal.NewFromInt(10),
		}.ToOutcomeVo()

		assertDecimalEqual(t, "100", outcome.GrossProfit)
		assertDecimalEqual(t, "20", outcome.TransactionCost)
	})

	t.Run("a contract trade's funding is put back but is not a charge", func(t *testing.T) {
		outcome := position.ContractClosedTradeVo{
			Profit: decimal.NewFromInt(75), EntryCost: decimal.NewFromInt(10), ExitCost: decimal.NewFromInt(10),
			FundingFee: decimal.NewFromInt(5),
		}.ToOutcomeVo()

		assertDecimalEqual(t, "100", outcome.GrossProfit)
		assertDecimalEqual(t, "20", outcome.TransactionCost)
	})

	t.Run("the report card counts only finished trades", func(t *testing.T) {
		requestDto := backtestRequest()
		requestDto.EndTime = submittedBacktestStart.Add(24 * time.Hour)

		// One round trip of +100, then a position still open at the end.
		resultDto := replaySpotBars(t, requestDto, []shortTermBar{
			{close: 100, signal: position.SignalBuy}, {close: 101, signal: position.SignalSell},
			{close: 101, signal: position.SignalBuy}, {close: 50}})

		require.Len(t, resultDto.ClosedTrades, 1)
		assertDecimalEqual(t, "100", resultDto.Summary.Expectancy.Decimal)
		assert.Equal(t, 0, resultDto.Summary.MaximumConsecutiveLossCount)
	})

	t.Run("the contract report card carries the same figures", func(t *testing.T) {
		requestDto := contractReplayRequest()
		requestDto.TradingMode = "longOnly"

		resultDto := replayContract(t, requestDto, contractReplayRules(t, contractReplaySpecification()),
			[]contractReplayBar{{close: 100, signal: position.SignalBuy}, {close: 110, signal: position.SignalSell}})

		require.True(t, resultDto.Summary.Expectancy.Valid)
		assertDecimalEqual(t, "1000", resultDto.Summary.Expectancy.Decimal)
		assert.Nil(t, resultDto.Summary.ProfitFactor)
	})
}

func splitRequest(validationStartHour int) BacktestRequestDto {
	requestDto := backtestRequest()
	requestDto.EndTime = submittedBacktestStart.Add(24 * time.Hour)
	requestDto.ValidationStartTime = submittedBacktestStart.Add(time.Duration(validationStartHour) * time.Hour)

	return requestDto
}

func TestBacktestDomain_SpotReplayValidationSplit(t *testing.T) {
	sixBars := []shortTermBar{
		{close: 100, signal: position.SignalBuy}, {close: 110}, {close: 120},
		{close: 120, signal: position.SignalBuy}, {close: 130, signal: position.SignalSell}, {close: 130},
	}

	t.Run("a split replay hands back the whole and both parts", func(t *testing.T) {
		resultDto := replaySpotBars(t, splitRequest(3), sixBars)

		require.NotNil(t, resultDto.InSample)
		require.NotNil(t, resultDto.Validation)
		assert.Equal(t, 6, resultDto.UsedCandleCount)
		assert.Equal(t, 3, resultDto.InSample.UsedCandleCount)
		assert.Equal(t, 3, resultDto.Validation.UsedCandleCount)
		assert.Equal(t, submittedBacktestStart.Add(3*time.Hour), resultDto.Validation.StartTime)
		require.NotNil(t, resultDto.ValidationStartTime)
		assert.Equal(t, submittedBacktestStart.Add(3*time.Hour), *resultDto.ValidationStartTime)
	})

	t.Run("the validation part starts flat from the initial capital", func(t *testing.T) {
		resultDto := replaySpotBars(t, splitRequest(3), sixBars)

		// The in-sample long at 100 never reaches validation, where the only trade is 120 → 130.
		require.NotNil(t, resultDto.Validation)
		require.Len(t, resultDto.Validation.ClosedTrades, 1)
		assertDecimalEqual(t, "120", resultDto.Validation.ClosedTrades[0].EntryPrice)
		assertDecimalEqual(t, "10000", resultDto.Validation.Summary.InitialCapital)
		assert.Empty(t, resultDto.InSample.ClosedTrades)
		assert.Equal(t, 1, resultDto.InSample.Summary.PositionOpenCount)
	})

	t.Run("each part counts its own conflicted bars", func(t *testing.T) {
		backtestDomain, err := NewBacktestDomain(splitRequest(3), backtestMaxCandleCount, submittedBacktestNow)
		require.NoError(t, err)
		candles, signals := shortTermCandles(sixBars)

		resultDto := backtestDomain.ReplayOver(candles, signals, []bool{true, false, false, true, true, false}, market.MarketDomain{})

		assert.Equal(t, 3, resultDto.Summary.ConflictedCandleCount)
		assert.Equal(t, 1, resultDto.InSample.Summary.ConflictedCandleCount)
		assert.Equal(t, 2, resultDto.Validation.Summary.ConflictedCandleCount)
	})

	t.Run("no validation start is no split", func(t *testing.T) {
		requestDto := backtestRequest()
		requestDto.EndTime = submittedBacktestStart.Add(24 * time.Hour)

		resultDto := replaySpotBars(t, requestDto, sixBars)

		assert.Nil(t, resultDto.InSample)
		assert.Nil(t, resultDto.Validation)
		assert.Nil(t, resultDto.ValidationStartTime)
	})

	refusals := []struct {
		name            string
		validationStart time.Time
	}{
		{name: "a validation start at the stretch's start", validationStart: submittedBacktestStart},
		{name: "a validation start after the stretch's end", validationStart: submittedBacktestStart.Add(48 * time.Hour)},
	}
	for _, refusal := range refusals {
		t.Run(refusal.name+" is refused", func(t *testing.T) {
			requestDto := splitRequest(0)
			requestDto.ValidationStartTime = refusal.validationStart

			_, err := NewBacktestDomain(requestDto, backtestMaxCandleCount, submittedBacktestNow)

			require.ErrorIs(t, err, ErrBacktestValidation)
			fieldName, _ := BacktestFieldName(err)
			assert.Equal(t, "validationStartTime", fieldName)
			assert.Contains(t, err.Error(), "驗證起點必須落在這次期間之內")
		})
	}

	t.Run("a validation part with no bar is refused before anything runs", func(t *testing.T) {
		backtestDomain, err := NewBacktestDomain(splitRequest(10), backtestMaxCandleCount, submittedBacktestNow)
		require.NoError(t, err)

		_, err = backtestDomain.SelectInputCandles(storedBacktestCandlesForHours(0, 1, 2))

		require.ErrorIs(t, err, ErrBacktestValidation)
		assert.Contains(t, err.Error(), "驗證段湊不出任何一格")
	})
}

func storedBacktestCandlesForHours(hours ...int) []kcandle.KCandle {
	kCandles := make([]kcandle.KCandle, 0, len(hours))
	for _, hour := range hours {
		kCandles = append(kCandles, storedBacktestCandleAt(hour, 100))
	}

	return kCandles
}

func TestContractBacktestDomain_ContractReplayValidationSplit(t *testing.T) {
	requestDto := contractReplayRequest()
	requestDto.TradingMode = "longOnly"
	requestDto.ValidationStartTime = contractReplayStart.Add(2 * time.Minute)

	resultDto := replayContract(t, requestDto, contractReplayRules(t, contractReplaySpecification()),
		[]contractReplayBar{
			{close: 100, signal: position.SignalBuy}, {close: 110},
			{close: 110, signal: position.SignalBuy}, {close: 120, signal: position.SignalSell},
		})

	require.NotNil(t, resultDto.InSample)
	require.NotNil(t, resultDto.Validation)
	assert.Equal(t, 2, resultDto.InSample.UsedCandleCount)
	assert.Equal(t, 2, resultDto.Validation.UsedCandleCount)
	require.Len(t, resultDto.Validation.ClosedTrades, 1)
	assertDecimalEqual(t, "110", resultDto.Validation.ClosedTrades[0].EntryPrice)
	assert.Equal(t, "longOnly", resultDto.Validation.TradingMode)
}

func TestContractBacktestDomain_ValidationSplitEdges(t *testing.T) {
	t.Run("an in-sample part with no bar is refused", func(t *testing.T) {
		backtestDomain, err := NewBacktestDomain(splitRequest(2), backtestMaxCandleCount, submittedBacktestNow)
		require.NoError(t, err)

		// The stored candles only begin after the validation start.
		_, err = backtestDomain.SelectInputCandles(storedBacktestCandlesForHours(5, 6, 7))

		require.ErrorIs(t, err, ErrBacktestValidation)
		assert.Contains(t, err.Error(), "調參段湊不出任何一格")
	})

	t.Run("candles that cannot be split are replayed whole", func(t *testing.T) {
		backtestDomain, err := NewBacktestDomain(splitRequest(10), backtestMaxCandleCount, submittedBacktestNow)
		require.NoError(t, err)
		candles, signals := shortTermCandles([]shortTermBar{{close: 100}, {close: 100}})

		resultDto := backtestDomain.ReplayOver(candles, signals, nil, market.MarketDomain{})

		assert.Nil(t, resultDto.Validation)
		assert.Equal(t, 2, resultDto.UsedCandleCount)
	})

	t.Run("an unsplit replay has no validation start", func(t *testing.T) {
		segments, err := NewBacktestSegmentsDomain(time.Time{}, submittedBacktestStart, submittedBacktestStart.Add(time.Hour))
		require.NoError(t, err)

		assert.False(t, segments.IsSplit())
		assert.Nil(t, segments.ValidationStartTime())
	})

	t.Run("contract bars with none after the validation start are refused", func(t *testing.T) {
		requestDto := contractReplayRequest()
		requestDto.ValidationStartTime = contractReplayStart.Add(10 * time.Minute)
		contractBacktestDomain, err := NewContractBacktestDomain(requestDto,
			contractReplayRules(t, contractReplaySpecification()), 100000, contractReplayStart.Add(30*24*time.Hour))
		require.NoError(t, err)

		_, err = contractBacktestDomain.SelectInput(contractReplayCandles("1m", []contractReplayBar{{close: 100}, {close: 100}}))

		require.ErrorIs(t, err, ErrBacktestValidation)
		assert.Contains(t, err.Error(), "驗證段湊不出任何一格")
	})

	t.Run("contract bars that cannot be split are replayed whole", func(t *testing.T) {
		requestDto := contractReplayRequest()
		unsplitDomain, err := NewContractBacktestDomain(requestDto,
			contractReplayRules(t, contractReplaySpecification()), 100000, contractReplayStart.Add(30*24*time.Hour))
		require.NoError(t, err)
		alignment, err := unsplitDomain.SelectInput(contractReplayCandles("1m", []contractReplayBar{{close: 100}, {close: 100}}))
		require.NoError(t, err)
		requestDto.ValidationStartTime = contractReplayStart.Add(10 * time.Minute)
		splitDomain, err := NewContractBacktestDomain(requestDto,
			contractReplayRules(t, contractReplaySpecification()), 100000, contractReplayStart.Add(30*24*time.Hour))
		require.NoError(t, err)

		resultDto := splitDomain.ReplayOver(alignment,
			[]position.SignalDomain{position.NewSignalDomain(position.SignalHold), position.NewSignalDomain(position.SignalHold)}, nil, nil)

		assert.Nil(t, resultDto.Validation)
		assert.Equal(t, 2, resultDto.UsedCandleCount)
	})
}

func TestBacktestDomain_ReplayCeilingIsTheReplaysOwn(t *testing.T) {
	requestDto := backtestRequest()
	requestDto.AggregationInterval = "1m"
	requestDto.EndTime = submittedBacktestStart.Add(1999 * time.Minute)

	t.Run("a replay within its own ceiling is accepted beyond a single query's", func(t *testing.T) {
		_, err := NewBacktestDomain(requestDto, 50000, submittedBacktestNow)

		assert.NoError(t, err)
	})

	t.Run("a replay beyond its ceiling is refused saying both numbers", func(t *testing.T) {
		_, err := NewBacktestDomain(requestDto, 1000, submittedBacktestNow)

		require.ErrorIs(t, err, ErrBacktestValidation)
		assert.Contains(t, err.Error(), "2000 根")
		assert.Contains(t, err.Error(), "最多 1000 根")
	})
}

func TestContractBacktestDomain_ContractNextOpenFillBarReachesItsOwnExitLevels(t *testing.T) {
	requestDto := contractReplayRequest()
	requestDto.TradingMode = "longOnly"
	requestDto.FillTiming = "nextOpen"
	requestDto.StopLossPercentage = decimal.NewFromInt(2)

	// Filled at the second bar's open of 100; its low of 97 hits the 98 stop and the curve records the bar's close.
	resultDto := replayContract(t, requestDto, contractReplayRules(t, contractReplaySpecification()),
		[]contractReplayBar{{close: 99, signal: position.SignalBuy}, {open: 100, low: 97, close: 99}})

	require.Len(t, resultDto.ClosedTrades, 1)
	assert.Equal(t, "stopLoss", resultDto.ClosedTrades[0].ExitReason)
	assertDecimalEqual(t, "98", resultDto.ClosedTrades[0].ExitPrice)
	assertDecimalEqual(t, "9800", resultDto.EquityCurve[1].Equity)
}
