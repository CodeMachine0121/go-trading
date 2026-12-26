package position

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var positionEntryTime = time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
var positionExitTime = time.Date(2026, 9, 2, 0, 0, 0, 0, time.UTC)

// positionTakenOn sizes so each case's named stake is exactly the stake it gets (a fixed amount, or all-in when the stake is zero).
func positionTakenOn(
	t *testing.T,
	entryPrice decimal.Decimal,
	stake decimal.Decimal,
	exitLevels BacktestExitLevelsDomain,
	transactionCosts BacktestTransactionCostsDomain,
) (BacktestPositionDomain, bool) {
	t.Helper()

	sizingMode, availableCash := "fixedAmount", stake.Mul(decimal.NewFromInt(100))
	if !stake.IsPositive() {
		sizingMode, availableCash = "allIn", stake
	}

	sizing, sizingError := NewPositionSizingDomain(sizingMode, stake)
	require.NoError(t, sizingError)

	return NewBacktestPositionTermsDomain(
		sizing, exitLevels, transactionCosts, BacktestSlippageDomain{}).
		OpenFor(positionEntryTime, entryPrice, availableCash)
}

func TestPositionOpensOnlyOnAPriceAndAStakeThatMeanSomething(t *testing.T) {
	testCases := []struct {
		name          string
		entryPrice    decimal.Decimal
		stake         decimal.Decimal
		expectsOpened bool
	}{
		{
			name:          "a positive price and stake open a position",
			entryPrice:    decimal.NewFromInt(100),
			stake:         decimal.NewFromInt(10000),
			expectsOpened: true,
		},
		{
			name:          "a price of zero opens nothing",
			entryPrice:    decimal.Zero,
			stake:         decimal.NewFromInt(10000),
			expectsOpened: false,
		},
		{
			name:          "a negative price opens nothing",
			entryPrice:    decimal.NewFromInt(-100),
			stake:         decimal.NewFromInt(10000),
			expectsOpened: false,
		},
		{
			name:          "a stake of zero opens nothing",
			entryPrice:    decimal.NewFromInt(100),
			stake:         decimal.Zero,
			expectsOpened: false,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, isOpened := positionTakenOn(
				t, testCase.entryPrice, testCase.stake,
				BacktestExitLevelsDomain{}, BacktestTransactionCostsDomain{})

			assert.Equal(t, testCase.expectsOpened, isOpened)
		})
	}
}

func TestBacktestPositionDomainValuation(t *testing.T) {
	testCases := []struct {
		name           string
		entryPrice     decimal.Decimal
		stake          decimal.Decimal
		price          decimal.Decimal
		expectedProfit decimal.Decimal
		expectedValue  decimal.Decimal
	}{
		{
			name:           "a long gains what the price gained",
			entryPrice:     decimal.NewFromInt(100),
			stake:          decimal.NewFromInt(10000),
			price:          decimal.NewFromInt(110),
			expectedProfit: decimal.NewFromInt(1000),
			expectedValue:  decimal.NewFromInt(11000),
		},
		{
			name:           "a long loses what the price lost",
			entryPrice:     decimal.NewFromInt(100),
			stake:          decimal.NewFromInt(10000),
			price:          decimal.NewFromInt(90),
			expectedProfit: decimal.NewFromInt(-1000),
			expectedValue:  decimal.NewFromInt(9000),
		},
		{
			name:           "an unmoved price returns exactly the stake",
			entryPrice:     decimal.NewFromInt(100),
			stake:          decimal.NewFromInt(10000),
			price:          decimal.NewFromInt(100),
			expectedProfit: decimal.Zero,
			expectedValue:  decimal.NewFromInt(10000),
		},
		{
			name:           "only the stake is at work, not the whole account",
			entryPrice:     decimal.NewFromInt(100),
			stake:          decimal.NewFromInt(3000),
			price:          decimal.NewFromInt(110),
			expectedProfit: decimal.NewFromInt(300),
			expectedValue:  decimal.NewFromInt(3300),
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			position, isOpened := positionTakenOn(
				t, testCase.entryPrice, testCase.stake,
				BacktestExitLevelsDomain{}, BacktestTransactionCostsDomain{})
			require.True(t, isOpened)

			assert.True(t, testCase.expectedProfit.Equal(position.ProfitAt(testCase.price)),
				"profit was %s", position.ProfitAt(testCase.price))
			assert.True(t, testCase.expectedValue.Equal(position.ValueAt(testCase.price)),
				"value was %s", position.ValueAt(testCase.price))
		})
	}
}

func TestBacktestPositionDomainClosedAt(t *testing.T) {
	t.Run("a closed position reports both ends and what it made", func(t *testing.T) {
		position, isOpened := positionTakenOn(
			t, decimal.NewFromInt(100), decimal.NewFromInt(10000),
			BacktestExitLevelsDomain{}, BacktestTransactionCostsDomain{})
		require.True(t, isOpened)

		closedTrade := position.ClosedAt(positionExitTime, decimal.NewFromInt(112), TradeExitReasonSignal)

		assert.Equal(t, PositionDirectionLong, closedTrade.Direction)
		assert.Equal(t, positionEntryTime, closedTrade.EntryTime)
		assert.True(t, decimal.NewFromInt(100).Equal(closedTrade.EntryPrice))
		assert.Equal(t, positionExitTime, closedTrade.ExitTime)
		assert.True(t, decimal.NewFromInt(112).Equal(closedTrade.ExitPrice))
		assert.True(t, decimal.NewFromInt(10000).Equal(closedTrade.Stake))
		assert.True(t, decimal.NewFromInt(1200).Equal(closedTrade.Profit),
			"profit was %s", closedTrade.Profit)
	})

	t.Run("breaking even is not a win", func(t *testing.T) {
		position, isOpened := positionTakenOn(
			t, decimal.NewFromInt(100), decimal.NewFromInt(10000),
			BacktestExitLevelsDomain{}, BacktestTransactionCostsDomain{})
		require.True(t, isOpened)

		closedTrade := position.ClosedAt(positionExitTime, decimal.NewFromInt(100), TradeExitReasonSignal)

		assert.False(t, closedTrade.IsWin())
	})

	t.Run("a profitable trade is a win", func(t *testing.T) {
		position, isOpened := positionTakenOn(
			t, decimal.NewFromInt(100), decimal.NewFromInt(10000),
			BacktestExitLevelsDomain{}, BacktestTransactionCostsDomain{})
		require.True(t, isOpened)

		closedTrade := position.ClosedAt(positionExitTime, decimal.NewFromInt(110), TradeExitReasonSignal)

		assert.True(t, closedTrade.IsWin())
	})
}

// Empty, "spot" and unleveraged declarations all describe the replay this system performs.
func TestSpotOnlyReplayDomainAcceptsWhatAlreadyMeansSpot(t *testing.T) {
	testCases := []struct {
		name                string
		declaredTradingMode string
		declaredLeverage    string
	}{
		{
			name:                "nothing declared at all",
			declaredTradingMode: "",
			declaredLeverage:    "0",
		},
		{
			name:                "saying spot out loud asks for what it gets anyway",
			declaredTradingMode: "spot",
			declaredLeverage:    "0",
		},
		{
			name:                "spelling is read without regard to case",
			declaredTradingMode: "SPOT",
			declaredLeverage:    "0",
		},
		{
			name:                "the spelling is read without its surrounding space",
			declaredTradingMode: "  spot  ",
			declaredLeverage:    "0",
		},
		{
			name:                "one times is a position paid for in full",
			declaredTradingMode: "",
			declaredLeverage:    "1",
		},
		{
			name:                "one written as a decimal is the same one",
			declaredTradingMode: "",
			declaredLeverage:    "1.0",
		},
		{
			name:                "spot and one times together say the same thing twice",
			declaredTradingMode: "spot",
			declaredLeverage:    "1",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			declaredLeverage, parseError := decimal.NewFromString(testCase.declaredLeverage)
			require.NoError(t, parseError)

			_, refusal := NewSpotOnlyReplayDomain(
				testCase.declaredTradingMode, declaredLeverage, decimal.Zero)

			assert.NoError(t, refusal)
		})
	}
}

// Every non-spot trading mode is refused with one sentence since the fix is the same.
func TestSpotOnlyReplayDomainRefusesEveryOtherSetOfRules(t *testing.T) {
	testCases := []struct {
		name                string
		declaredTradingMode string
	}{
		{
			name:                "the one that used to be the default",
			declaredTradingMode: "longShort",
		},
		{
			name:                "only long, but borrowing",
			declaredTradingMode: "leveragedLong",
		},
		{
			name:                "only short",
			declaredTradingMode: "shortOnly",
		},
		{
			name:                "a spelling nothing recognises",
			declaredTradingMode: "banana",
		},
	}

	firstRefusalSentence := ""
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, refusal := NewSpotOnlyReplayDomain(
				testCase.declaredTradingMode, decimal.Zero, decimal.Zero)

			require.Error(t, refusal)
			assert.Contains(t, refusal.Error(), "只重演現貨")

			if firstRefusalSentence == "" {
				firstRefusalSentence = refusal.Error()
			}
			assert.Equal(t, firstRefusalSentence, refusal.Error())
		})
	}
}

// Leverage above one is refused as borrowing; below one keeps its older wording.
func TestSpotOnlyReplayDomainRefusesBorrowing(t *testing.T) {
	testCases := []struct {
		name             string
		declaredLeverage string
		expectedSentence string
	}{
		{
			name:             "twenty times asks for money nobody here lends",
			declaredLeverage: "20",
			expectedSentence: "沒有人借錢給你",
		},
		{
			name:             "just over one is still somebody else's money",
			declaredLeverage: "1.0001",
			expectedSentence: "沒有人借錢給你",
		},
		{
			name:             "half a position is not a loan, and is refused as itself",
			declaredLeverage: "0.5",
			expectedSentence: "不得小於 1 倍",
		},
		{
			name:             "the same mistake wearing a minus sign",
			declaredLeverage: "-1",
			expectedSentence: "不得小於 1 倍",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			declaredLeverage, parseError := decimal.NewFromString(testCase.declaredLeverage)
			require.NoError(t, parseError)

			_, refusal := NewSpotOnlyReplayDomain("", declaredLeverage, decimal.Zero)

			require.Error(t, refusal)
			assert.Contains(t, refusal.Error(), testCase.expectedSentence)
		})
	}
}

// A maintenance margin rate is refused rather than ignored, since it only means something to a borrowing account.
func TestSpotOnlyReplayDomainRefusesAMaintenanceMarginRate(t *testing.T) {
	testCases := []struct {
		name                          string
		declaredMaintenanceMarginRate string
		expectsRefusal                bool
	}{
		{
			name:                          "a rate describes an account that can be closed out",
			declaredMaintenanceMarginRate: "0.5",
			expectsRefusal:                true,
		},
		{
			// Any nonzero rate counts; treating a small one as unset would be a guess.
			name:                          "a rate below a whole percent is still a rate",
			declaredMaintenanceMarginRate: "0.005",
			expectsRefusal:                true,
		},
		{
			name:                          "nothing at all is what every caller sends",
			declaredMaintenanceMarginRate: "0",
			expectsRefusal:                false,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			declaredRate, parseError := decimal.NewFromString(
				testCase.declaredMaintenanceMarginRate)
			require.NoError(t, parseError)

			_, refusal := NewSpotOnlyReplayDomain("", decimal.Zero, declaredRate)

			if !testCase.expectsRefusal {
				assert.NoError(t, refusal)
				return
			}

			require.Error(t, refusal)
			assert.ErrorIs(t, refusal, ErrSpotOnlyMaintenanceMarginRate)
			assert.Contains(t, refusal.Error(), "沒有維持保證金率")
		})
	}
}

// All three wrong at once is still refused; which one is named doesn't matter.
func TestSpotOnlyReplayDomainRefusesWhenAllThreeAreWrong(t *testing.T) {
	_, refusal := NewSpotOnlyReplayDomain(
		"longShort", decimal.NewFromInt(20), decimal.RequireFromString("0.5"))

	assert.Error(t, refusal)
}
