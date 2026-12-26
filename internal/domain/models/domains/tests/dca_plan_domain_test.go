package domains_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
)

func TestDcaSettingsThatDoNotFitAreRefusedByName(t *testing.T) {
	testCases := []struct {
		name            string
		request         func(*backtest.BacktestRequestDto)
		expectedField   string
		expectedMessage string
	}{
		{"no recurring deposit", func(requestDto *backtest.BacktestRequestDto) { requestDto.Execution.RecurringDeposit = nil },
			"recurringDeposit", "入金"},
		{"a deposit of zero", func(requestDto *backtest.BacktestRequestDto) {
			requestDto.Execution.RecurringDeposit.Amount = decimal.Zero
		}, "recurringDeposit.amount", "大於零"},
		{"an unknown deposit interval", func(requestDto *backtest.BacktestRequestDto) {
			requestDto.Execution.RecurringDeposit.Interval = "daily"
		}, "recurringDeposit.interval", "monthly"},
		{"an unknown deposit day", func(requestDto *backtest.BacktestRequestDto) {
			requestDto.Execution.RecurringDeposit.DepositDay = "lastTradingDay"
		}, "recurringDeposit.depositDay", "firstTradingDay"},
		{"a negative forced-purchase day count", func(requestDto *backtest.BacktestRequestDto) {
			requestDto.Execution.RecurringDeposit.ForceDeployDaysBeforeEnd = -1
		}, "recurringDeposit.forceDeployDaysBeforeEnd", "不得為負"},
		{"no order sizing", func(requestDto *backtest.BacktestRequestDto) { requestDto.Execution.OrderSizing = nil },
			"orderSizing", "買入信號"},
		{"an unknown order sizing", func(requestDto *backtest.BacktestRequestDto) {
			requestDto.Execution.OrderSizing.Mode = "everything"
		}, "orderSizing.mode", "halfRemainingBudget"},
		{"a fixed order of zero", func(requestDto *backtest.BacktestRequestDto) {
			requestDto.Execution.OrderSizing.Value = decimal.Zero
		}, "orderSizing.value", "大於零"},
		{"an initial capital", func(requestDto *backtest.BacktestRequestDto) {
			requestDto.InitialCapital = decimal.NewFromInt(1)
		}, "initialCapital", "初始資金"},
		{"a single-position sizing mode", func(requestDto *backtest.BacktestRequestDto) {
			requestDto.PositionSizingMode = "allIn"
		}, "positionSizingValue", "orderSizing"},
		{"a single-position sizing figure", func(requestDto *backtest.BacktestRequestDto) {
			requestDto.PositionSizingValue = decimal.NewFromInt(1)
		}, "positionSizingValue", "orderSizing"},
		{"a stop loss", func(requestDto *backtest.BacktestRequestDto) {
			requestDto.StopLossPercentage = decimal.NewFromInt(1)
		}, "exitLevels", "停損"},
		{"a take profit", func(requestDto *backtest.BacktestRequestDto) {
			requestDto.TakeProfitPercentage = decimal.NewFromInt(1)
		}, "exitLevels", "停利"},
		{"a validation start", func(requestDto *backtest.BacktestRequestDto) {
			requestDto.ValidationStartTime = requestDto.StartTime.AddDate(0, 0, 7)
		}, "validationStartTime", "驗證"},
		{"an unknown execution mode", func(requestDto *backtest.BacktestRequestDto) {
			requestDto.Execution.ExecutionMode = "martingale"
		}, "executionMode", "dcaAccumulation"},
		{"a recurring deposit on a single position", func(requestDto *backtest.BacktestRequestDto) {
			requestDto.Execution.ExecutionMode = ""
		}, "recurringDeposit", "定期定額累積"},
		{"an order sizing on a single position", func(requestDto *backtest.BacktestRequestDto) {
			requestDto.Execution = backtest.BacktestExecutionDto{
				ExecutionMode: "singlePosition", OrderSizing: &backtest.OrderSizingDto{Mode: "halfRemainingBudget"}}
		}, "orderSizing", "定期定額累積"},
		{"scaling in on a single position", func(requestDto *backtest.BacktestRequestDto) {
			requestDto.Execution = backtest.BacktestExecutionDto{AllowScaleIn: new(true)}
		}, "allowScaleIn", "定期定額累積"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			requestDto := dcaRequest(t, "2025-01-02", "2025-01-31")
			testCase.request(&requestDto)

			_, validationError := domains.NewBacktestDomain(
				requestDto, 10000, time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC))

			require.ErrorIs(t, validationError, domains.ErrBacktestValidation)
			field, namesField := domains.BacktestFieldName(validationError)
			require.True(t, namesField)
			assert.Equal(t, testCase.expectedField, field)
			assert.Contains(t, validationError.Error(), testCase.expectedMessage)
		})
	}
}

func TestSinglePositionAcceptsScaleInBeingOff(t *testing.T) {
	requestDto := backtestRequest()
	requestDto.Execution = backtest.BacktestExecutionDto{ExecutionMode: "SinglePosition", AllowScaleIn: new(false)}

	_, validationError := domains.NewBacktestDomain(requestDto, backtestMaxCandleCount, submittedBacktestNow)

	assert.NoError(t, validationError)
}

func TestARequestWithoutAnExecutionModeIsStoredAsBefore(t *testing.T) {
	for name, request := range map[string]any{
		"spot script":               backtest.BacktestRequestDto{},
		"spot trading strategy":     backtest.TradingStrategyBacktestRequestDto{},
		"contract script":           backtest.ContractBacktestRequestDto{},
		"contract trading strategy": backtest.ContractTradingStrategyBacktestRequestDto{},
	} {
		t.Run(name, func(t *testing.T) {
			stored, encodeError := json.Marshal(request)

			require.NoError(t, encodeError)
			assert.NotContains(t, string(stored), "Execution")
		})
	}
}

func TestADcaRequestReadsBackAsItWasStored(t *testing.T) {
	requestDto := dcaRequest(t, "2025-01-02", "2025-01-31")
	stored, encodeError := json.Marshal(backtest.BacktestRunRequestDto{SpotScript: &requestDto})
	require.NoError(t, encodeError)

	readBack := backtest.BacktestRunRequestDto{}
	require.NoError(t, json.Unmarshal(stored, &readBack))

	assert.Equal(t, "dcaAccumulation", readBack.SpotScript.Execution.ExecutionMode)
	assertDecimalEqual(t, "10000", readBack.SpotScript.Execution.RecurringDeposit.Amount)
	assertDecimalEqual(t, "5000", readBack.SpotScript.Execution.OrderSizing.Value)
}

func TestAReportStoredBeforeAccumulationStillReads(t *testing.T) {
	resultDto := backtest.BacktestResultDto{}
	require.NoError(t, json.Unmarshal([]byte(`{"symbol":"BTCUSDT","summary":{"initialCapital":"10000"},"closedTrades":[]}`), &resultDto))

	assert.Equal(t, "BTCUSDT", resultDto.Symbol)
	assert.Nil(t, resultDto.DcaReportDto)
}

func TestContractReplaysRefuseEverySpotOnlyExecutionSetting(t *testing.T) {
	testCases := []struct {
		name          string
		execution     backtest.BacktestExecutionDto
		portfolio     *backtest.BacktestPortfolioDto
		expectedField string
	}{
		{"an execution mode", backtest.BacktestExecutionDto{ExecutionMode: "dcaAccumulation"}, nil, "executionMode"},
		{"scaling in", backtest.BacktestExecutionDto{AllowScaleIn: new(true)}, nil, "allowScaleIn"},
		{"a recurring deposit", backtest.BacktestExecutionDto{RecurringDeposit: &backtest.RecurringDepositDto{}}, nil, "recurringDeposit"},
		{"an order sizing", backtest.BacktestExecutionDto{OrderSizing: &backtest.OrderSizingDto{}}, nil, "orderSizing"},
		{"a portfolio", backtest.BacktestExecutionDto{}, &backtest.BacktestPortfolioDto{}, "portfolio.symbols"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, refusal := domains.NewContractReplayExecutionDomain(testCase.execution, testCase.portfolio)

			require.ErrorIs(t, refusal, domains.ErrBacktestValidation)
			field, _ := domains.BacktestFieldName(refusal)
			assert.Equal(t, testCase.expectedField, field)
			assert.Contains(t, refusal.Error(), "只有現貨回測支援")
		})
	}
}
