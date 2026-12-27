package position

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
)

// heldContractPosition enters at 100 with ten times leverage and no maintenance margin, so a long is liquidated at 90 and a short at 110.
// Every trading exit slips by one percent.
func heldContractPosition(t *testing.T, direction PositionDirectionVo, exitPrices ExitPricesVo) ContractBacktestPositionDomain {
	t.Helper()

	slippage, slippageError := NewBacktestSlippageDomain(decimal.NewFromInt(1))
	require.NoError(t, slippageError)

	heldPosition := NewHeldContractPositionDomain(
		direction, decimal.NewFromInt(100), decimal.NewFromInt(1), decimal.NewFromInt(10),
		contractmarketdata.ContractMaintenanceMarginTierVo{})
	heldPosition.exitPrices = exitPrices
	heldPosition.slippage = slippage

	return heldPosition
}

func TestContractPositionExitOnTakesTheFirstExitTheBarReaches(t *testing.T) {
	exitTime := time.Date(2026, 9, 8, 1, 0, 0, 0, time.UTC)

	// bar is open, high and low as traded, then the same three of the mark price.
	type bar struct{ open, high, low, markOpen, markHigh, markLow string }
	quiet := bar{open: "100", high: "101", low: "99", markOpen: "100", markHigh: "101", markLow: "99"}

	testCases := []struct {
		name           string
		direction      PositionDirectionVo
		stopLoss       string
		takeProfit     string
		bar            bar
		expectedReason TradeExitReasonVo
		expectedPrice  string
	}{
		{name: "long: nothing is reached", direction: PositionDirectionLong, stopLoss: "95", takeProfit: "105", bar: quiet},
		{name: "long: no exits set and nothing reached", direction: PositionDirectionLong, bar: quiet},
		{name: "long: the mark opens at the liquidation price", direction: PositionDirectionLong, stopLoss: "95",
			bar:            bar{open: "94", high: "94", low: "90", markOpen: "90", markHigh: "91", markLow: "89"},
			expectedReason: TradeExitReasonLiquidation, expectedPrice: "90"},
		{name: "long: the open is already past the stop and fills there", direction: PositionDirectionLong, stopLoss: "95",
			bar:            bar{open: "94", high: "96", low: "80", markOpen: "94", markHigh: "96", markLow: "80"},
			expectedReason: TradeExitReasonStopLoss, expectedPrice: "93.06"},
		{name: "long: the bar touches the stop exactly", direction: PositionDirectionLong, stopLoss: "95",
			bar:            bar{open: "100", high: "101", low: "95", markOpen: "100", markHigh: "101", markLow: "95"},
			expectedReason: TradeExitReasonStopLoss, expectedPrice: "94.05"},
		{name: "long: the stop comes before the liquidation in one bar", direction: PositionDirectionLong, stopLoss: "95",
			bar:            bar{open: "100", high: "101", low: "85", markOpen: "100", markHigh: "101", markLow: "85"},
			expectedReason: TradeExitReasonStopLoss, expectedPrice: "94.05"},
		{name: "long: the liquidation comes before a further stop", direction: PositionDirectionLong, stopLoss: "85",
			bar:            bar{open: "100", high: "101", low: "84", markOpen: "100", markHigh: "101", markLow: "84"},
			expectedReason: TradeExitReasonLiquidation, expectedPrice: "90"},
		{name: "long: a further stop is reached while the mark stays clear", direction: PositionDirectionLong, stopLoss: "85",
			bar:            bar{open: "100", high: "101", low: "84", markOpen: "100", markHigh: "101", markLow: "95"},
			expectedReason: TradeExitReasonStopLoss, expectedPrice: "84.15"},
		{name: "long: only the mark falls to the liquidation price", direction: PositionDirectionLong,
			bar:            bar{open: "100", high: "120", low: "99", markOpen: "100", markHigh: "101", markLow: "90"},
			expectedReason: TradeExitReasonLiquidation, expectedPrice: "90"},
		{name: "long: the stop wins over the take profit", direction: PositionDirectionLong, stopLoss: "95", takeProfit: "105",
			bar:            bar{open: "100", high: "106", low: "94", markOpen: "100", markHigh: "106", markLow: "94"},
			expectedReason: TradeExitReasonStopLoss, expectedPrice: "94.05"},
		{name: "long: the bar touches the take profit exactly", direction: PositionDirectionLong, stopLoss: "95", takeProfit: "105",
			bar:            bar{open: "100", high: "105", low: "99", markOpen: "100", markHigh: "105", markLow: "99"},
			expectedReason: TradeExitReasonTakeProfit, expectedPrice: "103.95"},
		{name: "short: nothing is reached", direction: PositionDirectionShort, stopLoss: "105", takeProfit: "95", bar: quiet},
		{name: "short: the mark opens at the liquidation price", direction: PositionDirectionShort, stopLoss: "105",
			bar:            bar{open: "106", high: "110", low: "106", markOpen: "110", markHigh: "111", markLow: "109"},
			expectedReason: TradeExitReasonLiquidation, expectedPrice: "110"},
		{name: "short: the open is already past the stop and fills there", direction: PositionDirectionShort, stopLoss: "105",
			bar:            bar{open: "106", high: "120", low: "104", markOpen: "106", markHigh: "120", markLow: "104"},
			expectedReason: TradeExitReasonStopLoss, expectedPrice: "107.06"},
		{name: "short: the bar touches the stop exactly", direction: PositionDirectionShort, stopLoss: "105",
			bar:            bar{open: "100", high: "105", low: "99", markOpen: "100", markHigh: "105", markLow: "99"},
			expectedReason: TradeExitReasonStopLoss, expectedPrice: "106.05"},
		{name: "short: the stop comes before the liquidation in one bar", direction: PositionDirectionShort, stopLoss: "105",
			bar:            bar{open: "100", high: "115", low: "99", markOpen: "100", markHigh: "115", markLow: "99"},
			expectedReason: TradeExitReasonStopLoss, expectedPrice: "106.05"},
		{name: "short: the liquidation comes before a further stop", direction: PositionDirectionShort, stopLoss: "115",
			bar:            bar{open: "100", high: "116", low: "99", markOpen: "100", markHigh: "116", markLow: "99"},
			expectedReason: TradeExitReasonLiquidation, expectedPrice: "110"},
		{name: "short: a further stop is reached while the mark stays clear", direction: PositionDirectionShort, stopLoss: "115",
			bar:            bar{open: "100", high: "116", low: "99", markOpen: "100", markHigh: "105", markLow: "99"},
			expectedReason: TradeExitReasonStopLoss, expectedPrice: "116.15"},
		{name: "short: only the mark rises to the liquidation price", direction: PositionDirectionShort,
			bar:            bar{open: "100", high: "101", low: "80", markOpen: "100", markHigh: "110", markLow: "99"},
			expectedReason: TradeExitReasonLiquidation, expectedPrice: "110"},
		{name: "short: the bar touches the take profit exactly", direction: PositionDirectionShort, stopLoss: "105", takeProfit: "95",
			bar:            bar{open: "100", high: "101", low: "95", markOpen: "100", markHigh: "101", markLow: "95"},
			expectedReason: TradeExitReasonTakeProfit, expectedPrice: "95.95"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			exitPrices := ExitPricesVo{HasStopLoss: testCase.stopLoss != "", HasTakeProfit: testCase.takeProfit != ""}
			if exitPrices.HasStopLoss {
				exitPrices.StopLossPrice = decimal.RequireFromString(testCase.stopLoss)
			}
			if exitPrices.HasTakeProfit {
				exitPrices.TakeProfitPrice = decimal.RequireFromString(testCase.takeProfit)
			}

			closedTrade, isClosed := heldContractPosition(t, testCase.direction, exitPrices).ExitOn(
				contractkcandle.KCandleContractDto{
					Open:     decimal.RequireFromString(testCase.bar.open),
					High:     decimal.RequireFromString(testCase.bar.high),
					Low:      decimal.RequireFromString(testCase.bar.low),
					MarkOpen: decimal.RequireFromString(testCase.bar.markOpen),
					MarkHigh: decimal.RequireFromString(testCase.bar.markHigh),
					MarkLow:  decimal.RequireFromString(testCase.bar.markLow),
				}, exitTime)

			require.Equal(t, testCase.expectedReason != "", isClosed)
			if !isClosed {
				return
			}
			assert.Equal(t, testCase.expectedReason, closedTrade.ExitReason)
			assert.Equal(t, testCase.expectedPrice, closedTrade.ExitPrice.String())
			assert.Equal(t, exitTime, closedTrade.ExitTime)
		})
	}
}

// A long opened without borrowing has a liquidation price of zero, which no price may count as reaching.
func TestAContractLongWithoutLeverageIsNeverLiquidated(t *testing.T) {
	unborrowed := NewHeldContractPositionDomain(
		PositionDirectionLong, decimal.NewFromInt(100), decimal.NewFromInt(1), decimal.NewFromInt(1),
		contractmarketdata.ContractMaintenanceMarginTierVo{})
	require.True(t, unborrowed.LiquidationPrice().IsZero())

	_, isClosed := unborrowed.ExitOn(contractkcandle.KCandleContractDto{}, time.Now())

	assert.False(t, isClosed)
}
