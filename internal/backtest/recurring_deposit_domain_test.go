package backtest

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
)

func TestBacktestFieldName_DcaSettingsThatDoNotFitAreRefusedByName(t *testing.T) {
	testCases := []struct {
		name            string
		request         func(*BacktestRequestDto)
		expectedField   string
		expectedMessage string
	}{
		{"no recurring deposit", func(requestDto *BacktestRequestDto) { requestDto.Execution.RecurringDeposit = nil },
			"recurringDeposit", "入金"},
		{"a deposit of zero", func(requestDto *BacktestRequestDto) {
			requestDto.Execution.RecurringDeposit.Amount = decimal.Zero
		}, "recurringDeposit.amount", "大於零"},
		{"an unknown deposit interval", func(requestDto *BacktestRequestDto) {
			requestDto.Execution.RecurringDeposit.Interval = "daily"
		}, "recurringDeposit.interval", "monthly"},
		{"an unknown deposit day", func(requestDto *BacktestRequestDto) {
			requestDto.Execution.RecurringDeposit.DepositDay = "lastTradingDay"
		}, "recurringDeposit.depositDay", "firstTradingDay"},
		{"a negative forced-purchase day count", func(requestDto *BacktestRequestDto) {
			requestDto.Execution.RecurringDeposit.ForceDeployDaysBeforeEnd = -1
		}, "recurringDeposit.forceDeployDaysBeforeEnd", "不得為負"},
		{"no order sizing", func(requestDto *BacktestRequestDto) { requestDto.Execution.OrderSizing = nil },
			"orderSizing", "買入信號"},
		{"an unknown order sizing", func(requestDto *BacktestRequestDto) {
			requestDto.Execution.OrderSizing.Mode = "everything"
		}, "orderSizing.mode", "halfRemainingBudget"},
		{"a fixed order of zero", func(requestDto *BacktestRequestDto) {
			requestDto.Execution.OrderSizing.Value = decimal.Zero
		}, "orderSizing.value", "大於零"},
		{"an initial capital", func(requestDto *BacktestRequestDto) {
			requestDto.InitialCapital = decimal.NewFromInt(1)
		}, "initialCapital", "初始資金"},
		{"a single-position sizing mode", func(requestDto *BacktestRequestDto) {
			requestDto.PositionSizingMode = "allIn"
		}, "positionSizingValue", "orderSizing"},
		{"a single-position sizing figure", func(requestDto *BacktestRequestDto) {
			requestDto.PositionSizingValue = decimal.NewFromInt(1)
		}, "positionSizingValue", "orderSizing"},
		{"a stop loss", func(requestDto *BacktestRequestDto) {
			requestDto.StopLossPercentage = decimal.NewFromInt(1)
		}, "exitLevels", "停損"},
		{"a take profit", func(requestDto *BacktestRequestDto) {
			requestDto.TakeProfitPercentage = decimal.NewFromInt(1)
		}, "exitLevels", "停利"},
		{"a validation start", func(requestDto *BacktestRequestDto) {
			requestDto.ValidationStartTime = requestDto.StartTime.AddDate(0, 0, 7)
		}, "validationStartTime", "驗證"},
		{"an unknown execution mode", func(requestDto *BacktestRequestDto) {
			requestDto.Execution.ExecutionMode = "martingale"
		}, "executionMode", "dcaAccumulation"},
		{"a recurring deposit on a single position", func(requestDto *BacktestRequestDto) {
			requestDto.Execution.ExecutionMode = ""
		}, "recurringDeposit", "定期定額累積"},
		{"an order sizing on a single position", func(requestDto *BacktestRequestDto) {
			requestDto.Execution = BacktestExecutionDto{
				ExecutionMode: "singlePosition", OrderSizing: &OrderSizingDto{Mode: "halfRemainingBudget"}}
		}, "orderSizing", "定期定額累積"},
		{"scaling in on a single position", func(requestDto *BacktestRequestDto) {
			requestDto.Execution = BacktestExecutionDto{AllowScaleIn: new(true)}
		}, "allowScaleIn", "定期定額累積"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			requestDto := dcaRequest(t, "2025-01-02", "2025-01-31")
			testCase.request(&requestDto)

			_, err := NewBacktestDomain(
				requestDto, 10000, time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC))

			require.ErrorIs(t, err, ErrBacktestValidation)
			field, namesField := BacktestFieldName(err)
			require.True(t, namesField)
			assert.Equal(t, testCase.expectedField, field)
			assert.Contains(t, err.Error(), testCase.expectedMessage)
		})
	}
}

func TestBacktestDomain_SinglePositionAcceptsScaleInBeingOff(t *testing.T) {
	requestDto := backtestRequest()
	requestDto.Execution = BacktestExecutionDto{ExecutionMode: "SinglePosition", AllowScaleIn: new(false)}

	_, err := NewBacktestDomain(requestDto, backtestMaxCandleCount, submittedBacktestNow)

	assert.NoError(t, err)
}

func TestBacktestRunRequestDto_WithoutAnExecutionModeIsStoredAsBefore(t *testing.T) {
	for name, request := range map[string]any{
		"spot script":               BacktestRequestDto{},
		"spot trading strategy":     TradingStrategyBacktestRequestDto{},
		"contract script":           ContractBacktestRequestDto{},
		"contract trading strategy": ContractTradingStrategyBacktestRequestDto{},
	} {
		t.Run(name, func(t *testing.T) {
			stored, err := json.Marshal(request)

			require.NoError(t, err)
			assert.NotContains(t, string(stored), "Execution")
		})
	}
}

func TestBacktestRunRequestDto_ADcaRequestReadsBackAsItWasStored(t *testing.T) {
	requestDto := dcaRequest(t, "2025-01-02", "2025-01-31")
	stored, err := json.Marshal(BacktestRunRequestDto{SpotScript: &requestDto})
	require.NoError(t, err)

	readBack := BacktestRunRequestDto{}
	require.NoError(t, json.Unmarshal(stored, &readBack))

	assert.Equal(t, "dcaAccumulation", readBack.SpotScript.Execution.ExecutionMode)
	assertDecimalEqual(t, "10000", readBack.SpotScript.Execution.RecurringDeposit.Amount)
	assertDecimalEqual(t, "5000", readBack.SpotScript.Execution.OrderSizing.Value)
}

func TestBacktestRunResultDto_StoredBeforeAccumulationStillReads(t *testing.T) {
	resultDto := BacktestResultDto{}
	require.NoError(t, json.Unmarshal([]byte(`{"symbol":"BTCUSDT","summary":{"initialCapital":"10000"},"closedTrades":[]}`), &resultDto))

	assert.Equal(t, "BTCUSDT", resultDto.Symbol)
	assert.Nil(t, resultDto.DcaReportDto)
}

func TestBacktestFieldName_ContractReplaysRefuseEverySpotOnlyExecutionSetting(t *testing.T) {
	testCases := []struct {
		name          string
		execution     BacktestExecutionDto
		portfolio     *BacktestPortfolioDto
		expectedField string
	}{
		{"an execution mode", BacktestExecutionDto{ExecutionMode: "dcaAccumulation"}, nil, "executionMode"},
		{"scaling in", BacktestExecutionDto{AllowScaleIn: new(true)}, nil, "allowScaleIn"},
		{"a recurring deposit", BacktestExecutionDto{RecurringDeposit: &RecurringDepositDto{}}, nil, "recurringDeposit"},
		{"an order sizing", BacktestExecutionDto{OrderSizing: &OrderSizingDto{}}, nil, "orderSizing"},
		{"a portfolio", BacktestExecutionDto{}, &BacktestPortfolioDto{}, "portfolio.symbols"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, refusal := NewContractReplayExecutionDomain(testCase.execution, testCase.portfolio)

			require.ErrorIs(t, refusal, ErrBacktestValidation)
			field, _ := BacktestFieldName(refusal)
			assert.Equal(t, testCase.expectedField, field)
			assert.Contains(t, refusal.Error(), "只有現貨回測支援")
		})
	}
}

type cashFlow struct {
	date      string
	deposited string
	equity    string
}

func cashFlowLedgerOf(t *testing.T, cashFlows []cashFlow) *CashFlowLedgerDomain {
	t.Helper()

	ledger := NewCashFlowLedgerDomain()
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
	moment, err := time.Parse(layout, written)
	require.NoError(t, err)

	return moment
}

func TestCashFlowLedgerDomain_TimeWeightedReturnIgnoresDeposits(t *testing.T) {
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

func TestCashFlowLedgerDomain_MoneyWeightedReturn(t *testing.T) {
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

func TestCashFlowLedgerDomain_MoneyWeightedReturnBalancesTwelveMonthlyDeposits(t *testing.T) {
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

func TestCashFlowLedgerDomain_MonthlyStatOfTheLedger(t *testing.T) {
	ledger := cashFlowLedgerOf(t, []cashFlow{
		{"2025-01-02", "10000", "10000"}, {"2025-01-31", "0", "11000"},
		{"2025-02-03", "10000", "21000"}, {"2025-02-28", "0", "18900"}, {"2025-03-03", "10000", "30000"}})

	february := ledger.MonthlyStatDto(ReplayMonthVo{
		Month: "2025-02", FirstOpenTime: dcaMoment(t, "2025-02-03"), LastOpenTime: dcaMoment(t, "2025-02-28")})

	assert.Equal(t, "2025-02", february.Month)
	assertDecimalEqual(t, "10000", february.Deposited)
	assertDecimalEqual(t, "18900", february.MonthEndEquity)
	assert.InDelta(t, -0.1, february.MonthlyReturnRate, 1e-12)
}

func TestCashFlowLedgerDomain_AMonthOpeningOnAWorthlessAccountHasNoReturn(t *testing.T) {
	ledger := cashFlowLedgerOf(t, []cashFlow{{"2025-01-02", "10000", "0"}, {"2025-02-03", "10000", "10000"}})

	february := ledger.MonthlyStatDto(ReplayMonthVo{
		Month: "2025-02", FirstOpenTime: dcaMoment(t, "2025-02-03"), LastOpenTime: dcaMoment(t, "2025-02-03")})

	assert.Zero(t, february.MonthlyReturnRate)
}

// dcaBar is one Taiwan stock candle; a zero open is the close and a blank signal holds.
type dcaBar struct {
	at     string
	open   float64
	close  float64
	signal position.SignalVo
}

// weekdayBars is a daily candle at 100 for every weekday, both ends included, with the given bars standing in for their
// own dates.
func weekdayBars(t *testing.T, from string, to string, standIns ...dcaBar) []dcaBar {
	t.Helper()

	bars := make([]dcaBar, 0)
	for day := dcaMoment(t, from); !day.After(dcaMoment(t, to)); day = day.AddDate(0, 0, 1) {
		if day.Weekday() == time.Saturday || day.Weekday() == time.Sunday {
			continue
		}
		bar := dcaBar{at: day.Format(time.DateOnly), close: 100}
		for _, standIn := range standIns {
			if standIn.at == bar.at {
				bar = standIn
			}
		}
		bars = append(bars, bar)
	}

	return bars
}

// dcaRequest deposits 10000 a month and spends 5000 per buy signal at the next open.
func dcaRequest(t *testing.T, from string, to string) BacktestRequestDto {
	t.Helper()

	return BacktestRequestDto{
		Symbol: "2330", AggregationInterval: "1d", Script: "the script",
		StartTime: dcaMoment(t, from), EndTime: dcaMoment(t, to),
		Execution: BacktestExecutionDto{
			ExecutionMode:    "dcaAccumulation",
			RecurringDeposit: &RecurringDepositDto{Amount: decimal.NewFromInt(10000)},
			OrderSizing:      &OrderSizingDto{Mode: "fixedAmount", Value: decimal.NewFromInt(5000)},
		},
	}
}

func replayDca(
	t *testing.T, requestDto BacktestRequestDto, market market.MarketDomain, bars []dcaBar,
) BacktestResultDto {
	t.Helper()

	backtestDomain, err := NewBacktestDomain(
		requestDto, 10000, time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	candles := make([]kcandle.KCandleVo, 0, len(bars))
	signals := make([]position.SignalDomain, 0, len(bars))
	for _, bar := range bars {
		if bar.open == 0 {
			bar.open = bar.close
		}
		if bar.signal == "" {
			bar.signal = position.SignalHold
		}
		candles = append(candles, kcandle.KCandleVo{
			Symbol: "2330", OpenTimeUnixSeconds: dcaMoment(t, bar.at).Unix(),
			Open: bar.open, High: max(bar.open, bar.close), Low: min(bar.open, bar.close), Close: bar.close,
		})
		signals = append(signals, position.NewSignalDomain(bar.signal))
	}

	return backtestDomain.ReplayOver(candles, signals, nil, market)
}

// expectedOrder is written as money, so a wrong figure reads as one.
type expectedOrder struct {
	at              string
	reason          string
	amount          string
	price           string
	remainingBudget string
	cashBalance     string
}

func assertOrders(t *testing.T, expected []expectedOrder, orders []DcaOrderDto) {
	t.Helper()

	actual := make([]expectedOrder, 0, len(orders))
	for _, order := range orders {
		assert.Equal(t, "2330", order.Symbol)
		layout := time.DateOnly
		if order.Time.Hour() != 0 {
			layout = "2006-01-02T15:04"
		}
		actual = append(actual, expectedOrder{order.Time.Format(layout), order.Reason, order.Amount.String(),
			order.Price.String(), order.RemainingBudget.String(), order.CashBalance.String()})
	}
	assert.Equal(t, expected, actual)
}

func TestBacktestDomain_DcaDepositsLandOnThePeriodsFirstReplayedDay(t *testing.T) {
	type expectedDeposit struct {
		at, amount, remainingBudget, cashBalance, totalDeposited string
	}
	testCases := []struct {
		name     string
		request  func(*BacktestRequestDto)
		from     string
		to       string
		bars     []dcaBar
		expected []expectedDeposit
	}{
		{
			name: "monthly, from the middle of January", from: "2025-01-15", to: "2025-03-31",
			request: func(*BacktestRequestDto) {},
			expected: []expectedDeposit{
				{"2025-01-15", "10000", "10000", "10000", "10000"},
				{"2025-02-03", "10000", "10000", "20000", "20000"},
				{"2025-03-03", "10000", "10000", "30000", "30000"}},
		},
		{
			name: "what is left of last month's budget stays as cash only", from: "2025-01-15", to: "2025-02-28",
			request: func(requestDto *BacktestRequestDto) {
				requestDto.Execution.OrderSizing.Value = decimal.NewFromInt(7000)
			},
			bars: []dcaBar{{at: "2025-01-16", close: 100, signal: position.SignalBuy}},
			expected: []expectedDeposit{
				{"2025-01-15", "10000", "10000", "10000", "10000"},
				{"2025-02-03", "10000", "10000", "13000", "20000"}},
		},
		{
			name: "weekly, Monday to Sunday", from: "2025-01-15", to: "2025-01-31",
			request: func(requestDto *BacktestRequestDto) {
				requestDto.Execution.RecurringDeposit.Amount = decimal.NewFromInt(2500)
				requestDto.Execution.RecurringDeposit.Interval = "weekly"
				requestDto.Execution.RecurringDeposit.DepositDay = "firstTradingDay"
			},
			expected: []expectedDeposit{
				{"2025-01-15", "2500", "2500", "2500", "2500"},
				{"2025-01-20", "2500", "2500", "5000", "5000"},
				{"2025-01-27", "2500", "2500", "7500", "7500"}},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			requestDto := dcaRequest(t, testCase.from, testCase.to)
			testCase.request(&requestDto)

			resultDto := replayDca(t, requestDto, testsupport.TaiwanStockMarket(),
				weekdayBars(t, testCase.from, testCase.to, testCase.bars...))

			actual := make([]expectedDeposit, 0)
			for _, deposit := range resultDto.Deposits {
				assert.Equal(t, "2330", deposit.Symbol)
				actual = append(actual, expectedDeposit{deposit.Time.Format(time.DateOnly), deposit.Amount.String(),
					deposit.RemainingBudget.String(), deposit.CashBalance.String(), deposit.TotalDepositedCapital.String()})
			}
			assert.Equal(t, testCase.expected, actual)
		})
	}
}

func TestBacktestDomain_DcaWeeksEndOnSunday(t *testing.T) {
	requestDto := dcaRequest(t, "2025-01-03", "2025-01-13")
	requestDto.Execution.RecurringDeposit.Interval = "weekly"
	bars := make([]dcaBar, 0)
	for day := dcaMoment(t, "2025-01-03"); !day.After(dcaMoment(t, "2025-01-13")); day = day.AddDate(0, 0, 1) {
		bars = append(bars, dcaBar{at: day.Format(time.DateOnly), close: 100})
	}

	resultDto := replayDca(t, requestDto, testsupport.CryptoMarket(), bars)

	depositDates := make([]string, 0)
	for _, deposit := range resultDto.Deposits {
		depositDates = append(depositDates, deposit.Time.Format(time.DateOnly))
	}
	assert.Equal(t, []string{"2025-01-03", "2025-01-06", "2025-01-13"}, depositDates)
}

func TestBacktestDomain_DcaDepositsFollowTheMarketsOwnDate(t *testing.T) {
	requestDto := dcaRequest(t, "2025-01-30", "2025-02-28")
	requestDto.AggregationInterval = "1h"
	// 17:00 on 31 January in UTC is already 1 February in Taipei.
	bars := []dcaBar{{at: "2025-01-30T01:00", close: 100}, {at: "2025-01-31T17:00", close: 100}, {at: "2025-02-03T01:00", close: 100}}

	resultDto := replayDca(t, requestDto, testsupport.TaiwanStockMarket(), bars)

	require.Len(t, resultDto.Deposits, 2)
	assert.Equal(t, dcaMoment(t, "2025-01-31T17:00"), resultDto.Deposits[1].Time)
}

func TestBacktestDomain_DcaPurchases(t *testing.T) {
	const byForce = "forceDeployAtPeriodEnd"
	forcedFor := func(dayCount int) func(*BacktestRequestDto) {
		return func(requestDto *BacktestRequestDto) {
			requestDto.Execution.RecurringDeposit.ForceDeployDaysBeforeEnd = dayCount
		}
	}
	atTheClose := func(settings ...func(*BacktestRequestDto)) func(*BacktestRequestDto) {
		return func(requestDto *BacktestRequestDto) {
			requestDto.FillTiming = "close"
			for _, setting := range settings {
				setting(requestDto)
			}
		}
	}
	halvingTheBudget := func(requestDto *BacktestRequestDto) {
		requestDto.Execution.OrderSizing = &OrderSizingDto{Mode: "halfRemainingBudget"}
	}
	withoutScaleIn := func(requestDto *BacktestRequestDto) {
		requestDto.Execution.AllowScaleIn = new(false)
	}
	buyingOn := func(date string) dcaBar { return dcaBar{at: date, close: 100, signal: position.SignalBuy} }

	testCases := []struct {
		name     string
		request  func(*BacktestRequestDto)
		to       string
		bars     []dcaBar
		expected []expectedOrder
	}{
		{
			name: "a second signal scales in at the next open", to: "2025-01-31",
			request: func(*BacktestRequestDto) {},
			bars: []dcaBar{buyingOn("2025-01-02"), buyingOn("2025-01-06"),
				{at: "2025-01-07", open: 80, close: 90}},
			expected: []expectedOrder{
				{"2025-01-03", "signal", "5000", "100", "5000", "5000"},
				{"2025-01-07", "signal", "5000", "80", "0", "0"}},
		},
		{
			name: "half of the remaining budget each time", to: "2025-01-31", request: halvingTheBudget,
			bars: []dcaBar{buyingOn("2025-01-02"), buyingOn("2025-01-06")},
			expected: []expectedOrder{
				{"2025-01-03", "signal", "5000", "100", "5000", "5000"},
				{"2025-01-07", "signal", "2500", "100", "2500", "2500"}},
		},
		{
			name: "a tranche larger than the budget spends what is left, and an empty budget buys nothing", to: "2025-01-31",
			request: func(requestDto *BacktestRequestDto) {
				requestDto.Execution.OrderSizing.Value = decimal.NewFromInt(7000)
			},
			bars: []dcaBar{buyingOn("2025-01-02"), buyingOn("2025-01-06"), buyingOn("2025-01-08")},
			expected: []expectedOrder{
				{"2025-01-03", "signal", "7000", "100", "3000", "3000"},
				{"2025-01-07", "signal", "3000", "100", "0", "0"}},
		},
		{
			name: "scale-in off buys only while nothing is held", to: "2025-01-31", request: withoutScaleIn,
			bars:     []dcaBar{buyingOn("2025-01-02"), buyingOn("2025-01-06")},
			expected: []expectedOrder{{"2025-01-03", "signal", "5000", "100", "5000", "5000"}},
		},
		{
			name: "a sell signal does nothing", to: "2025-01-31", request: func(*BacktestRequestDto) {},
			bars:     []dcaBar{buyingOn("2025-01-02"), {at: "2025-01-06", close: 100, signal: position.SignalSell}},
			expected: []expectedOrder{{"2025-01-03", "signal", "5000", "100", "5000", "5000"}},
		},
		{
			name: "filling at the close", to: "2025-01-31", request: atTheClose(),
			bars:     []dcaBar{{at: "2025-01-06", open: 80, close: 125, signal: position.SignalBuy}},
			expected: []expectedOrder{{"2025-01-06", "signal", "5000", "125", "5000", "5000"}},
		},
		{
			name: "a forced purchase for the last 2 days fills at the last day's open", to: "2025-01-31", request: forcedFor(2),
			bars: []dcaBar{buyingOn("2025-01-06"), {at: "2025-01-31", open: 80, close: 90}},
			expected: []expectedOrder{
				{"2025-01-07", "signal", "5000", "100", "5000", "5000"},
				{"2025-01-31", byForce, "5000", "80", "0", "0"}},
		},
		{
			name: "a forced purchase for the last day stays inside the month", to: "2025-01-31", request: forcedFor(1),
			bars:     []dcaBar{{at: "2025-01-31", open: 80, close: 90}},
			expected: []expectedOrder{{"2025-01-31", byForce, "10000", "90", "0", "0"}},
		},
		{
			name: "a forced purchase for the last day leaves the next month's deposit alone", to: "2025-02-14", request: forcedFor(1),
			bars:     []dcaBar{{at: "2025-01-31", open: 80, close: 90}},
			expected: []expectedOrder{{"2025-01-31", byForce, "10000", "90", "0", "0"}},
		},
		{
			name: "a forced purchase filling at the close fills on the deciding day", to: "2025-01-31",
			request:  atTheClose(forcedFor(2)),
			bars:     []dcaBar{{at: "2025-01-30", open: 80, close: 90}},
			expected: []expectedOrder{{"2025-01-30", byForce, "10000", "90", "0", "0"}},
		},
		{
			name: "a forced purchase ignores that scale-in is off", to: "2025-01-31",
			request: func(requestDto *BacktestRequestDto) {
				withoutScaleIn(requestDto)
				forcedFor(2)(requestDto)
			},
			bars: []dcaBar{buyingOn("2025-01-06")},
			expected: []expectedOrder{
				{"2025-01-07", "signal", "5000", "100", "5000", "5000"},
				{"2025-01-31", byForce, "5000", "100", "0", "0"}},
		},
		{
			name: "no forced purchase when no day count is given", to: "2025-01-31", request: func(*BacktestRequestDto) {},
			expected: []expectedOrder{},
		},
		{
			name: "no forced purchase in the month the stretch does not finish", to: "2025-02-14", request: forcedFor(2),
			expected: []expectedOrder{{"2025-01-31", byForce, "10000", "100", "0", "0"}},
		},
		{
			name: "no forced purchase when the budget is already spent", to: "2025-01-31", request: forcedFor(2),
			bars: []dcaBar{buyingOn("2025-01-06"), buyingOn("2025-01-08")},
			expected: []expectedOrder{
				{"2025-01-07", "signal", "5000", "100", "5000", "5000"},
				{"2025-01-09", "signal", "5000", "100", "0", "0"}},
		},
		{
			name: "more forced days than the month has decide on its first day", to: "2025-01-31", request: forcedFor(40),
			expected: []expectedOrder{{"2025-01-03", byForce, "10000", "100", "0", "0"}},
		},
		{
			name: "the signal of a month's last day buys from next month's budget", to: "2025-02-14",
			request: func(*BacktestRequestDto) {},
			bars:    []dcaBar{buyingOn("2025-01-31"), {at: "2025-02-03", open: 80, close: 90}},
			// 20000 is in cash by then, but only February's 10000 is budget.
			expected: []expectedOrder{{"2025-02-03", "signal", "5000", "80", "5000", "15000"}},
		},
		{
			name: "the signal of the final candle never fills", to: "2025-01-31", request: func(*BacktestRequestDto) {},
			bars:     []dcaBar{buyingOn("2025-01-31")},
			expected: []expectedOrder{},
		},
		{
			name: "a price of zero buys nothing", to: "2025-01-31", request: atTheClose(),
			bars:     []dcaBar{{at: "2025-01-06", open: 100, close: 0, signal: position.SignalBuy}},
			expected: []expectedOrder{},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			requestDto := dcaRequest(t, "2025-01-02", testCase.to)
			testCase.request(&requestDto)

			resultDto := replayDca(t, requestDto, testsupport.TaiwanStockMarket(),
				weekdayBars(t, "2025-01-02", testCase.to, testCase.bars...))

			assertOrders(t, testCase.expected, resultDto.Orders)
			assert.Equal(t, len(testCase.expected), resultDto.Summary.PositionOpenCount)
		})
	}
}

func TestBacktestDomain_DcaScalingInRecalculatesTheAverageCost(t *testing.T) {
	requestDto := dcaRequest(t, "2025-01-02", "2025-01-31")
	requestDto.EntryCostPercentage = decimal.RequireFromString("0.0855")
	requestDto.SlippagePercentage = decimal.RequireFromString("0.05")

	resultDto := replayDca(t, requestDto, testsupport.TaiwanStockMarket(), weekdayBars(t, "2025-01-02", "2025-01-31",
		dcaBar{at: "2025-01-02", close: 100, signal: position.SignalBuy},
		// The month's 10th trading day.
		dcaBar{at: "2025-01-15", close: 100, signal: position.SignalBuy},
		dcaBar{at: "2025-01-16", open: 80, close: 90}))

	require.Len(t, resultDto.Orders, 2)
	first, scaledIn := resultDto.Orders[0], resultDto.Orders[1]
	assert.Equal(t, "2025-01-16", scaledIn.Time.Format(time.DateOnly))
	assertDecimalEqual(t, "5000", scaledIn.Amount)
	assertDecimalEqual(t, "0", scaledIn.RemainingBudget)
	// A unit costs its slipped price plus the fee; equal money at two prices averages to their harmonic mean.
	firstUnitCost, secondUnitCost := 100*1.0005*1.000855, 80*1.0005*1.000855
	assert.InDelta(t, firstUnitCost, first.AverageEntryPrice.InexactFloat64(), 1e-9)
	assert.InDelta(t, 2/(1/firstUnitCost+1/secondUnitCost), scaledIn.AverageEntryPrice.InexactFloat64(), 1e-9)
}

func TestBacktestDomain_DcaForcedPurchaseIsDecidedOnTheDaysLastCandle(t *testing.T) {
	requestDto := dcaRequest(t, "2025-01-30", "2025-01-31")
	requestDto.EndTime = dcaMoment(t, "2025-01-31T06:00")
	requestDto.AggregationInterval = "1h"
	requestDto.FillTiming = "close"
	requestDto.Execution.RecurringDeposit.ForceDeployDaysBeforeEnd = 2

	resultDto := replayDca(t, requestDto, testsupport.TaiwanStockMarket(), []dcaBar{
		{at: "2025-01-30T01:00", close: 100}, {at: "2025-01-30T02:00", close: 110},
		{at: "2025-01-31T01:00", close: 120}, {at: "2025-01-31T02:00", close: 130}})

	assertOrders(t, []expectedOrder{
		{"2025-01-30T02:00", "forceDeployAtPeriodEnd", "10000", "110", "0", "0"}}, resultDto.Orders)
}

func TestBacktestDomain_DcaWeeksAreFinishedOnTheirLastWeekday(t *testing.T) {
	testCases := []struct {
		name     string
		market   market.MarketDomain
		to       string
		expected int
	}{
		{"a stock week is over on Friday", testsupport.TaiwanStockMarket(), "2025-01-10", 1},
		{"a stock week is not over on Thursday", testsupport.TaiwanStockMarket(), "2025-01-09", 0},
		{"a week without closing is not over on Friday", testsupport.CryptoMarket(), "2025-01-10", 0},
		{"a week without closing is over on Sunday", testsupport.CryptoMarket(), "2025-01-12", 1},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			requestDto := dcaRequest(t, "2025-01-06", testCase.to)
			requestDto.Execution.RecurringDeposit.Interval = "weekly"
			requestDto.Execution.RecurringDeposit.ForceDeployDaysBeforeEnd = 1

			resultDto := replayDca(t, requestDto, testCase.market, weekdayBars(t, "2025-01-06", testCase.to))

			assert.Len(t, resultDto.Orders, testCase.expected)
		})
	}
}

func TestBacktestDomain_DcaCostsComeOutOfTheAmountSpent(t *testing.T) {
	requestDto := dcaRequest(t, "2025-01-02", "2025-01-31")
	requestDto.FillTiming = "close"
	requestDto.EntryCostPercentage = decimal.RequireFromString("0.0855")
	requestDto.SlippagePercentage = decimal.RequireFromString("0.05")
	requestDto.Execution.OrderSizing.Value = decimal.NewFromInt(10000)

	resultDto := replayDca(t, requestDto, testsupport.TaiwanStockMarket(), weekdayBars(t, "2025-01-02", "2025-01-31",
		dcaBar{at: "2025-01-06", close: 100, signal: position.SignalBuy}))

	require.Len(t, resultDto.Orders, 1)
	order := resultDto.Orders[0]
	assertDecimalEqual(t, "100.05", order.Price)
	assert.Equal(t, "8.5427", order.TransactionCost.StringFixed(4))
	assert.Equal(t, "99.8646", order.Units.StringFixed(4))
	assert.Equal(t, "100.1355", order.AverageEntryPrice.StringFixed(4))
	assertDecimalEqual(t, "0", order.CashBalance)
	assertDecimalEqual(t, order.TransactionCost.String(), resultDto.Summary.TotalTransactionCost)
}

func TestBacktestDomain_DcaBaselineComparison(t *testing.T) {
	t.Run("waiting for a cheaper day", func(t *testing.T) {
		requestDto := dcaRequest(t, "2025-01-02", "2025-01-31")
		requestDto.FillTiming = "close"

		resultDto := replayDca(t, requestDto, testsupport.TaiwanStockMarket(), weekdayBars(t, "2025-01-02", "2025-01-31",
			dcaBar{at: "2025-01-02", close: 100, signal: position.SignalBuy},
			dcaBar{at: "2025-01-06", close: 80, signal: position.SignalBuy}))

		comparison := resultDto.DcaBaselineComparison
		require.NotNil(t, comparison)
		assertDecimalEqual(t, "100", comparison.BaselineAverageEntryPrice.Decimal)
		assert.Equal(t, "88.89", comparison.StrategyAverageEntryPrice.Decimal.StringFixed(2))
		require.NotNil(t, comparison.CostReductionRate)
		assert.InDelta(t, 0.1111, *comparison.CostReductionRate, 0.0001)
		assertDecimalEqual(t, "12.5", comparison.ExcessShares)
	})

	t.Run("the baseline buys at the open when fills wait for the next open", func(t *testing.T) {
		resultDto := replayDca(t, dcaRequest(t, "2025-01-02", "2025-01-31"), testsupport.TaiwanStockMarket(),
			weekdayBars(t, "2025-01-02", "2025-01-31", dcaBar{at: "2025-01-02", open: 80, close: 100}))

		assertDecimalEqual(t, "80", resultDto.DcaBaselineComparison.BaselineAverageEntryPrice.Decimal)
	})

	t.Run("never buying leaves the strategy's average unavailable", func(t *testing.T) {
		resultDto := replayDca(t, dcaRequest(t, "2025-01-02", "2025-01-31"), testsupport.TaiwanStockMarket(),
			weekdayBars(t, "2025-01-02", "2025-01-31"))

		comparison := resultDto.DcaBaselineComparison
		require.NotNil(t, comparison)
		assert.False(t, comparison.StrategyAverageEntryPrice.Valid)
		assert.Nil(t, comparison.CostReductionRate)
		assertDecimalEqual(t, "-100", comparison.ExcessShares)
	})
}

func TestBacktestDomain_DcaMonthlyLines(t *testing.T) {
	monthsOf := func(resultDto BacktestResultDto) []string {
		months := make([]string, 0)
		for _, monthlyStat := range resultDto.MonthlyStats {
			months = append(months, monthlyStat.Month)
		}

		return months
	}

	t.Run("a month the stretch enters halfway has no line", func(t *testing.T) {
		resultDto := replayDca(t, dcaRequest(t, "2025-01-15", "2025-03-31"), testsupport.TaiwanStockMarket(),
			weekdayBars(t, "2025-01-15", "2025-03-31"))

		assert.Equal(t, []string{"2025-02", "2025-03"}, monthsOf(resultDto))
	})

	t.Run("a whole year has twelve", func(t *testing.T) {
		resultDto := replayDca(t, dcaRequest(t, "2025-01-01", "2025-12-31"), testsupport.TaiwanStockMarket(),
			weekdayBars(t, "2025-01-01", "2025-12-31"))

		assert.Len(t, resultDto.MonthlyStats, 12)
	})

	t.Run("without a whole month there is no line and no win rate", func(t *testing.T) {
		resultDto := replayDca(t, dcaRequest(t, "2025-01-15", "2025-02-14"), testsupport.TaiwanStockMarket(),
			weekdayBars(t, "2025-01-15", "2025-02-14"))

		assert.NotNil(t, resultDto.MonthlyStats)
		assert.Empty(t, resultDto.MonthlyStats)
		assert.Nil(t, resultDto.MonthlyWinRate)
	})

	t.Run("three of four months gaining is 75 percent, and a line says what the month did", func(t *testing.T) {
		requestDto := dcaRequest(t, "2025-01-02", "2025-04-30")
		requestDto.StartTime = dcaMoment(t, "2025-01-01")
		requestDto.FillTiming = "close"
		bars := weekdayBars(t, "2025-01-02", "2025-04-30", dcaBar{at: "2025-01-02", close: 100, signal: position.SignalBuy})
		// 100 all January, then 110, 121 and 99 from each month's first day; January itself stays flat until its last
		// day.
		for barIndex := range bars {
			switch bars[barIndex].at[:7] {
			case "2025-02":
				bars[barIndex].close = 110
			case "2025-03":
				bars[barIndex].close = 121
			case "2025-04":
				bars[barIndex].close = 99
			}
			if bars[barIndex].at == "2025-01-31" {
				bars[barIndex].close = 105
			}
		}

		resultDto := replayDca(t, requestDto, testsupport.TaiwanStockMarket(), bars)

		require.NotNil(t, resultDto.MonthlyWinRate)
		assert.InDelta(t, 0.75, *resultDto.MonthlyWinRate, 1e-12)
		january := resultDto.MonthlyStats[0]
		assertDecimalEqual(t, "10000", january.Deposited)
		assertDecimalEqual(t, "5000", january.Deployed)
		assertDecimalEqual(t, "100", january.AverageEntryPrice.Decimal)
		// 50 shares at 105 and 5000 in cash.
		assertDecimalEqual(t, "10250", january.MonthEndEquity)
		assert.InDelta(t, 0.025, january.MonthlyReturnRate, 1e-12)
		february := resultDto.MonthlyStats[1]
		assertDecimalEqual(t, "0", february.Deployed)
		assert.False(t, february.AverageEntryPrice.Valid)
	})

	t.Run("a flat month is not a gain", func(t *testing.T) {
		resultDto := replayDca(t, dcaRequest(t, "2025-01-01", "2025-01-31"), testsupport.TaiwanStockMarket(),
			weekdayBars(t, "2025-01-01", "2025-01-31", dcaBar{at: "2025-01-02", close: 100, signal: position.SignalBuy}))

		require.NotNil(t, resultDto.MonthlyWinRate)
		assert.Zero(t, *resultDto.MonthlyWinRate)
	})
}

func TestBacktestDomain_DcaSummaryMeasuresGrowthWithoutDeposits(t *testing.T) {
	requestDto := dcaRequest(t, "2025-01-01", "2025-02-28")
	requestDto.FillTiming = "close"
	requestDto.Execution.OrderSizing.Value = decimal.NewFromInt(10000)
	bars := weekdayBars(t, "2025-01-01", "2025-02-28",
		dcaBar{at: "2025-01-01", close: 100, signal: position.SignalBuy}, dcaBar{at: "2025-02-28", close: 120})

	resultDto := replayDca(t, requestDto, testsupport.TaiwanStockMarket(), bars)

	summary := resultDto.Summary
	assertDecimalEqual(t, "0", summary.InitialCapital)
	// 100 shares at 120 and February's untouched 10000.
	assertDecimalEqual(t, "22000", summary.FinalEquity)
	assertDecimalEqual(t, "22000", resultDto.EquityCurve[len(resultDto.EquityCurve)-1].Equity)
	assertDecimalEqual(t, "20000", resultDto.TotalDepositedCapital)
	assert.InDelta(t, 0.1, summary.TotalReturnRate, 1e-12)
	assert.Equal(t, summary.TotalReturnRate, resultDto.TimeWeightedReturn)
	require.NotNil(t, resultDto.MoneyWeightedReturn)
	assert.Zero(t, summary.MaximumDrawdown)
	assert.Nil(t, summary.WinRate)
	assert.False(t, summary.Expectancy.Valid)
	assert.NotNil(t, summary.SharpeRatio)
	assert.InDelta(t, 0.2, *summary.BuyAndHoldTotalReturnRate, 1e-12)
	assert.InDelta(t, -0.1, *summary.ExcessReturn, 1e-12)
	assert.Equal(t, []position.ClosedTradeDto{}, resultDto.ClosedTrades)
	assert.Equal(t, "close", resultDto.FillTiming)
	assert.Equal(t, "2330", resultDto.Symbol)
	assert.Equal(t, len(bars), resultDto.UsedCandleCount)
}

func TestBacktestDomain_DcaFillsAtTheNextOpenUnlessToldOtherwise(t *testing.T) {
	resultDto := replayDca(t, dcaRequest(t, "2025-01-02", "2025-01-31"), testsupport.TaiwanStockMarket(),
		weekdayBars(t, "2025-01-02", "2025-01-31"))

	assert.Equal(t, "nextOpen", resultDto.FillTiming)
}

func TestBacktestDomain_DcaReportJsonNames(t *testing.T) {
	requestDto := dcaRequest(t, "2025-01-01", "2025-01-31")
	resultDto := replayDca(t, requestDto, testsupport.TaiwanStockMarket(), weekdayBars(t, "2025-01-01", "2025-01-31",
		dcaBar{at: "2025-01-02", close: 100, signal: position.SignalBuy}))

	encoded, err := json.Marshal(resultDto)
	require.NoError(t, err)
	report := map[string]any{}
	require.NoError(t, json.Unmarshal(encoded, &report))

	keysOf := func(value any) []string {
		keys := make([]string, 0)
		for key := range value.(map[string]any) {
			keys = append(keys, key)
		}

		return keys
	}
	for _, name := range []string{"totalDepositedCapital", "twr", "xirr", "monthlyWinRate"} {
		assert.Contains(t, report, name)
	}
	assert.ElementsMatch(t, []string{"baselineAvgEntryPrice", "strategyAvgEntryPrice", "costReductionPct", "excessShares"},
		keysOf(report["dcaBaselineComparison"]))
	assert.ElementsMatch(t, []string{"month", "deposited", "deployed", "avgEntryPrice", "monthEndEquity", "monthlyReturnPct"},
		keysOf(report["monthlyStats"].([]any)[0]))
	assert.ElementsMatch(t, []string{"symbol", "time", "amount", "cashBalance", "currentMonthRemainingBudget", "totalDepositedCapital"},
		keysOf(report["deposits"].([]any)[0]))
	assert.ElementsMatch(t, []string{"symbol", "time", "reason", "amount", "price", "units", "transactionCost",
		"cashBalance", "currentMonthRemainingBudget", "avgEntryPrice"}, keysOf(report["orders"].([]any)[0]))
}
