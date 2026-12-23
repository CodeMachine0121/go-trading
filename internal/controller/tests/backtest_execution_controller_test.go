package controller_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	accumulating = `"executionMode":"dcaAccumulation"`
	depositing   = `"recurringDeposit":{"amount":10000,"interval":"weekly","depositDay":"firstTradingDay","forceDeployDaysBeforeEnd":2}`
	halving      = `"orderSizing":{"mode":"halfRemainingBudget"}`
)

// accumulatingBody turns a single-position body into one that starts from nothing and deposits.
func accumulatingBody(singlePositionBody string, settings ...string) string {
	withoutCapital := strings.NewReplacer(`"initialCapital":"10000"`, `"initialCapital":"0"`,
		`"positionSizingMode":"allIn"`, `"allowScaleIn":false`).Replace(singlePositionBody)

	return withSweep(withoutCapital, strings.Join(settings, ","))
}

func requireRefusalNaming(t *testing.T, response *httptest.ResponseRecorder, expectedField string, expectedMessage string) {
	t.Helper()

	require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
	refusal := struct {
		Message string `json:"message"`
		Field   string `json:"field"`
	}{}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &refusal))
	assert.Equal(t, expectedField, refusal.Field)
	assert.Contains(t, refusal.Message, expectedMessage)
}

func TestSpotSubmitsQueueAnAccumulatingReplay(t *testing.T) {
	t.Run("a script", func(t *testing.T) {
		fixture := newBacktestRouterUnderTest(t)
		saved := fixture.runs.expectQueued()

		response := fixture.post(accumulatingBody(backtestBody, accumulating, depositing, halving))

		require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())
		execution := saved.Request.SpotScript.Execution
		assert.Equal(t, "dcaAccumulation", execution.ExecutionMode)
		require.NotNil(t, execution.AllowScaleIn)
		assert.False(t, *execution.AllowScaleIn)
		assert.Equal(t, "10000", execution.RecurringDeposit.Amount.String())
		assert.Equal(t, "weekly", execution.RecurringDeposit.Interval)
		assert.Equal(t, "firstTradingDay", execution.RecurringDeposit.DepositDay)
		assert.Equal(t, 2, execution.RecurringDeposit.ForceDeployDaysBeforeEnd)
		assert.Equal(t, "halfRemainingBudget", execution.OrderSizing.Mode)
	})

	t.Run("a trading strategy", func(t *testing.T) {
		fixture := newTradingStrategyBacktestRouterUnderTest(t)
		fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), uint(11)).Return(aRoutedTradingStrategy("1h"), nil)
		saved := fixture.runs.expectQueued()

		response := fixture.send("/trading-strategies/11/backtests", accumulatingBody(
			tradingStrategyBacktestBody, accumulating, depositing, `"orderSizing":{"mode":"fixedAmount","value":"5000"}`))

		require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())
		execution := saved.Request.SpotTradingStrategy.Execution
		assert.Equal(t, "dcaAccumulation", execution.ExecutionMode)
		assert.Equal(t, "5000", execution.OrderSizing.Value.String())
	})
}

func TestSpotSubmitsRefuseWhatAccumulationCannotTake(t *testing.T) {
	testCases := []struct {
		name            string
		settings        []string
		expectedField   string
		expectedMessage string
	}{
		{"a negative forced-purchase day count",
			[]string{accumulating, `"recurringDeposit":{"amount":10000,"forceDeployDaysBeforeEnd":-1}`, halving},
			"recurringDeposit.forceDeployDaysBeforeEnd", "不得為負"},
		{"a missing order sizing", []string{accumulating, depositing}, "orderSizing", "買入信號"},
		{"a parameter sweep", []string{accumulating, depositing, halving, stopLossSweep}, "parameterSweep", "參數掃描"},
		{"a walk-forward validation", []string{accumulating, depositing, halving, walkingForwardBy(1)},
			"walkForwardValidation", "滾動驗證"},
		{"a recurring deposit without accumulating", []string{depositing}, "recurringDeposit", "定期定額累積"},
		{"a word where a number belongs", []string{accumulating, `"recurringDeposit":{"amount":"many"}`, halving}, "", ""},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name+", on a script", func(t *testing.T) {
			response := newBacktestRouterUnderTest(t).post(accumulatingBody(backtestBody, testCase.settings...))

			requireRefusalNaming(t, response, testCase.expectedField, testCase.expectedMessage)
		})

		t.Run(testCase.name+", on a trading strategy", func(t *testing.T) {
			fixture := newTradingStrategyBacktestRouterUnderTest(t)
			fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), uint(11)).
				Return(aRoutedTradingStrategy("1h"), nil).AnyTimes()

			response := fixture.send("/trading-strategies/11/backtests",
				accumulatingBody(tradingStrategyBacktestBody, testCase.settings...))

			requireRefusalNaming(t, response, testCase.expectedField, testCase.expectedMessage)
		})
	}
}

func TestContractSubmitsRefuseSpotOnlyExecution(t *testing.T) {
	for _, target := range []struct{ name, path, body string }{
		{"a script", "/contract-backtests", fmt.Sprintf(contractBacktestBody, contractRouterScriptID, ","+accumulating)},
		{"a trading strategy", "/trading-strategies/11/contract-backtests",
			fmt.Sprintf(contractTradingStrategyBacktestBody, ","+accumulating)},
	} {
		t.Run(target.name, func(t *testing.T) {
			fixture := newContractBacktestRouterUnderTest(t)
			fixture.expectASpecifiedSymbol()
			fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), contractRouterStrategyID).
				Return(aContractRouterStrategy(), nil).AnyTimes()

			requireRefusalNaming(t, fixture.post(target.path, target.body), "executionMode", "只有現貨回測支援")
		})
	}
}
