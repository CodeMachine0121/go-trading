package domains_test

import (
	"math"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
)

type cashFlow struct {
	date      string
	deposited string
	equity    string
}

func cashFlowLedgerOf(t *testing.T, cashFlows []cashFlow) *domains.CashFlowLedgerDomain {
	t.Helper()

	ledger := domains.NewCashFlowLedgerDomain()
	for _, flow := range cashFlows {
		ledger.Record(dcaMoment(t, flow.date), decimal.RequireFromString(flow.deposited), decimal.RequireFromString(flow.equity))
	}

	return ledger
}

func dcaMoment(t *testing.T, written string) time.Time {
	t.Helper()

	layout := time.DateOnly
	if len(written) > len(time.DateOnly) {
		layout = "2006-01-02T15:04"
	}
	moment, parseError := time.Parse(layout, written)
	require.NoError(t, parseError)

	return moment
}

func TestTimeWeightedReturnIgnoresDeposits(t *testing.T) {
	testCases := []struct {
		name      string
		cashFlows []cashFlow
		expected  float64
	}{
		{"nothing recorded", nil, 0},
		{"a deposit alone earns nothing", []cashFlow{
			{"2025-01-02", "10000", "10000"}, {"2025-02-03", "10000", "20000"}}, 0},
		{"a tenth gained, then a tenth lost over a deposit", []cashFlow{
			{"2025-01-02", "10000", "10000"}, {"2025-01-31", "0", "11000"},
			{"2025-02-03", "10000", "21000"}, {"2025-02-28", "0", "18900"}}, -0.01},
		{"an account with nothing in it does not move", []cashFlow{
			{"2025-01-02", "0", "0"}, {"2025-01-03", "100", "110"}}, 0.1},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			assert.InDelta(t, testCase.expected, cashFlowLedgerOf(t, testCase.cashFlows).TimeWeightedReturn(), 1e-12)
		})
	}
}

func TestMoneyWeightedReturn(t *testing.T) {
	testCases := []struct {
		name      string
		cashFlows []cashFlow
		// expected is nil when no rate can be given.
		expected *float64
	}{
		{"a tenth gained in exactly 365 days", []cashFlow{
			{"2025-01-01", "10000", "10000"}, {"2026-01-01", "0", "11000"}}, new(0.10)},
		{"days are counted by date, not by the hour", []cashFlow{
			{"2025-01-01T05:00", "10000", "10000"}, {"2026-01-01T01:00", "0", "11000"}}, new(0.10)},
		{"half lost in exactly 365 days", []cashFlow{
			{"2025-01-01", "10000", "10000"}, {"2026-01-01", "0", "5000"}}, new(-0.5)},
		{"nearly everything lost", []cashFlow{
			{"2025-01-01", "10000", "10000"}, {"2026-01-01", "0", "1"}}, new(-0.9999)},
		{"nothing gained", []cashFlow{
			{"2025-01-01", "10000", "10000"}, {"2025-07-01", "10000", "20000"}}, new(0.0)},
		{"nothing recorded", nil, nil},
		{"the only deposit on the last day, without a gain", []cashFlow{
			{"2025-01-01", "0", "0"}, {"2025-01-02", "10000", "10000"}}, nil},
		{"the only deposit on the last day, with a gain", []cashFlow{
			{"2025-01-02T01:00", "10000", "10000"}, {"2025-01-02T05:00", "0", "12000"}}, nil},
		{"everything lost", []cashFlow{
			{"2025-01-01", "10000", "10000"}, {"2026-01-01", "0", "0"}}, nil},
		{"less left than was paid in on the last day", []cashFlow{
			{"2025-01-01", "10000", "10000"}, {"2026-01-01", "10000", "9000"}}, nil},
		{"tenfold in one day is too large a yearly rate", []cashFlow{
			{"2025-01-01", "10000", "10000"}, {"2025-01-02", "0", "100000"}}, nil},
		{"years without a deposit before the only one, on the last day", []cashFlow{
			{"2024-01-01", "0", "0"}, {"2026-01-01", "10000", "12000"}}, nil},
		{"years without a deposit before too large a yearly rate", []cashFlow{
			{"2024-01-01", "0", "0"}, {"2025-12-31", "10000", "10000"}, {"2026-01-01", "0", "100000"}}, nil},
		{"years without a deposit do not change the rate", []cashFlow{
			{"2020-01-01", "0", "0"}, {"2025-01-01", "10000", "10000"}, {"2025-07-01", "0", "10500"},
			{"2026-01-01", "0", "11000"}}, new(0.10)},
		{"a tenth a year over three years", []cashFlow{
			{"2023-01-02", "10000", "10000"}, {"2024-01-02", "0", "11000"}, {"2026-01-01", "0", "13310"}}, new(0.10)},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			moneyWeightedReturn := cashFlowLedgerOf(t, testCase.cashFlows).MoneyWeightedReturn()

			if testCase.expected == nil {
				assert.Nil(t, moneyWeightedReturn)
				return
			}
			require.NotNil(t, moneyWeightedReturn)
			assert.InDelta(t, *testCase.expected, *moneyWeightedReturn, 1e-9)
		})
	}
}

func TestMoneyWeightedReturnBalancesTwelveMonthlyDeposits(t *testing.T) {
	cashFlows := make([]cashFlow, 0, 13)
	lastDay := time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)
	for month := time.January; month <= time.December; month++ {
		firstDay := time.Date(2025, month, 1, 0, 0, 0, 0, time.UTC)
		cashFlows = append(cashFlows, cashFlow{firstDay.Format(time.DateOnly), "10000", "10000"})
	}
	cashFlows = append(cashFlows, cashFlow{lastDay.Format(time.DateOnly), "0", "132000"})
	ledger := cashFlowLedgerOf(t, cashFlows)

	moneyWeightedReturn := ledger.MoneyWeightedReturn()

	assertDecimalEqual(t, "120000", ledger.TotalDepositedCapital())
	require.NotNil(t, moneyWeightedReturn)
	assert.Positive(t, *moneyWeightedReturn)
	grown := 0.0
	for month := time.January; month <= time.December; month++ {
		daysHeld := lastDay.Sub(time.Date(2025, month, 1, 0, 0, 0, 0, time.UTC)).Hours() / 24
		grown += 10000 * math.Pow(1+*moneyWeightedReturn, daysHeld/365)
	}
	assert.InDelta(t, 132000, grown, 1e-5)
}

func TestMonthlyStatOfTheLedger(t *testing.T) {
	ledger := cashFlowLedgerOf(t, []cashFlow{
		{"2025-01-02", "10000", "10000"}, {"2025-01-31", "0", "11000"},
		{"2025-02-03", "10000", "21000"}, {"2025-02-28", "0", "18900"}, {"2025-03-03", "10000", "30000"}})

	february := ledger.MonthlyStatDto(backtest.ReplayMonthVo{
		Month: "2025-02", FirstOpenTime: dcaMoment(t, "2025-02-03"), LastOpenTime: dcaMoment(t, "2025-02-28")})

	assert.Equal(t, "2025-02", february.Month)
	assertDecimalEqual(t, "10000", february.Deposited)
	assertDecimalEqual(t, "18900", february.MonthEndEquity)
	assert.InDelta(t, -0.1, february.MonthlyReturnRate, 1e-12)
}

func TestAMonthOpeningOnAWorthlessAccountHasNoReturn(t *testing.T) {
	ledger := cashFlowLedgerOf(t, []cashFlow{{"2025-01-02", "10000", "0"}, {"2025-02-03", "10000", "10000"}})

	february := ledger.MonthlyStatDto(backtest.ReplayMonthVo{
		Month: "2025-02", FirstOpenTime: dcaMoment(t, "2025-02-03"), LastOpenTime: dcaMoment(t, "2025-02-03")})

	assert.Zero(t, february.MonthlyReturnRate)
}
