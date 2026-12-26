package controller_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
)

// overThreeDays moves a body's stretch to three whole days before now, room for two one-day windows.
func overThreeDays(body string) string {
	return strings.NewReplacer(`"startTime":"2026-08-29T00:00:00Z"`, `"startTime":"2026-08-27T00:00:00Z"`,
		`"endTime":"2026-08-29T04:00:00Z"`, `"endTime":"2026-08-29T23:00:00Z"`).Replace(body)
}

func walkingForwardBy(validationDays int) string {
	return fmt.Sprintf(`"walkForwardValidation":{"tuningStretchDays":1,"validationStretchDays":%d,"selectionMetric":"winRate"}`,
		validationDays)
}

func describedWindowCount(t *testing.T, responseBody []byte) float64 {
	t.Helper()
	answer := map[string]any{}
	require.NoError(t, json.Unmarshal(responseBody, &answer))
	walkForward, isWalkForward := answer["walkForwardValidation"].(map[string]any)
	require.True(t, isWalkForward, string(responseBody))

	return walkForward["windowCount"].(float64)
}

func TestBacktestEndpointsTakeAWalkForwardValidation(t *testing.T) {
	t.Run("a spot script walk-forward validation is queued as one run", func(t *testing.T) {
		fixture := newBacktestRouterUnderTest(t)
		saved := fixture.runs.expectQueued()

		response := fixture.post(withSweep(withSweep(overThreeDays(backtestBody), stopLossSweep), walkingForwardBy(1)))

		require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())
		assert.Equal(t, float64(2), describedWindowCount(t, response.Body.Bytes()))
		require.NotNil(t, saved.Request.WalkForwardValidation)
		assert.Equal(t, "winRate", saved.Request.WalkForwardValidation.SelectionMetric)
		assert.Equal(t, 1, saved.Request.WalkForwardValidation.TuningStretchDays)
	})

	t.Run("a spot script walk-forward validation it cannot take is a bad request", func(t *testing.T) {
		fixture := newBacktestRouterUnderTest(t)

		response := fixture.post(withSweep(withSweep(overThreeDays(backtestBody), stopLossSweep), walkingForwardBy(0)))

		assert.Equal(t, http.StatusBadRequest, response.Code)
		assert.Contains(t, response.Body.String(), "驗證段長度要是正整數天")
	})

	t.Run("a spot trading strategy walk-forward validation it cannot take is a bad request", func(t *testing.T) {
		fixture := newTradingStrategyBacktestRouterUnderTest(t)
		fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), uint(11)).Return(aRoutedTradingStrategy("1h"), nil)

		response := fixture.send("/trading-strategies/11/backtests",
			withSweep(withSweep(overThreeDays(tradingStrategyBacktestBody), stopLossSweep), walkingForwardBy(5)))

		assert.Equal(t, http.StatusBadRequest, response.Code)
		assert.Contains(t, response.Body.String(), "放不下任何一個窗格")
	})

	t.Run("a contract script walk-forward validation is queued, and one it cannot take is a bad request", func(t *testing.T) {
		fixture := newContractBacktestRouterUnderTest(t)
		fixture.expectASpecifiedSymbol()
		fixture.runs.expectQueued()
		body := func(validationDays int) string {
			return overThreeDays(fmt.Sprintf(contractBacktestBody, contractRouterScriptID,
				","+leverageSweep+","+walkingForwardBy(validationDays)))
		}

		accepted := fixture.post("/contract-backtests", body(1))
		refused := fixture.post("/contract-backtests", body(0))

		require.Equal(t, http.StatusAccepted, accepted.Code, accepted.Body.String())
		assert.Equal(t, float64(2), describedWindowCount(t, accepted.Body.Bytes()))
		assert.Equal(t, http.StatusBadRequest, refused.Code)
		assert.Contains(t, refused.Body.String(), "驗證段長度要是正整數天")
	})

	t.Run("a contract trading strategy walk-forward validation it cannot take is a bad request", func(t *testing.T) {
		fixture := newContractBacktestRouterUnderTest(t)
		fixture.expectASpecifiedSymbol()
		fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), contractRouterStrategyID).
			Return(aContractRouterStrategy(), nil)

		response := fixture.post(fmt.Sprintf("/trading-strategies/%d/contract-backtests", contractRouterStrategyID),
			overThreeDays(fmt.Sprintf(contractTradingStrategyBacktestBody, ","+leverageSweep+","+walkingForwardBy(0))))

		assert.Equal(t, http.StatusBadRequest, response.Code)
		assert.Contains(t, response.Body.String(), "驗證段長度要是正整數天")
	})
}

func TestGetBacktestRunEndpointAnswersAWalkForwardValidationsWindows(t *testing.T) {
	fixture := newBacktestRunRouterUnderTest(t)
	fixture.clockProxy.EXPECT().Now().Return(backtestRouterNow).AnyTimes()
	combined, efficiency := 0.045, 0.5
	walkingRun := aSucceededBacktestRun(12, vo.BacktestRunSpotScript)
	walkingRun.StartTime = backtestRouterStart.AddDate(0, 0, -2)
	walkingRun.EndTime = backtestRouterStart.Add(23 * time.Hour)
	walkingRun.Request = dto.BacktestRunRequestDto{
		SpotScript: &dto.BacktestRequestDto{Symbol: "BTCUSDT", StartTime: walkingRun.StartTime, EndTime: walkingRun.EndTime},
		ParameterSweep: &dto.ParameterSweepDto{Axes: []dto.ParameterSweepAxisDto{
			{Field: "stopLossPercentage", Values: []decimal.Decimal{decimal.NewFromInt(1), decimal.NewFromInt(2)}}}},
		WalkForwardValidation: &dto.WalkForwardValidationDto{TuningStretchDays: 1, ValidationStretchDays: 1},
	}
	walkingRun.CombinedValidationReturnRate, walkingRun.WalkForwardEfficiency = &combined, &efficiency
	fixture.runs.runRepository.EXPECT().FindOneOwned(gomock.Any(), testsupport.SignedInViewerID, uint(12)).Return(walkingRun, true, nil)
	fixture.runs.resultRepository.EXPECT().FindOne(gomock.Any(), uint(12)).Return(entities.BacktestRunResult{
		BacktestRunID: 12, WalkForwardValidationResult: &dto.WalkForwardValidationResultDto{
			SelectionMetric:              "totalReturnRate",
			Windows:                      []dto.WalkForwardWindowDto{{NoSelectableValues: true}, {NoSelectableValues: true}},
			CombinedValidationReturnRate: &combined, WalkForwardEfficiency: &efficiency,
		}}, true, nil)

	response := fixture.send(http.MethodGet, "/backtest-runs/12")

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	answer := map[string]any{}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &answer))
	assert.Equal(t, float64(2), describedWindowCount(t, response.Body.Bytes()))
	walkForward := answer["walkForwardValidation"].(map[string]any)
	assert.Equal(t, 0.5, walkForward["walkForwardEfficiency"])
	assert.Equal(t, 0.045, walkForward["combinedValidationReturnRate"])
	assert.Nil(t, answer["totalReturnRate"])
	result := answer["result"].(map[string]any)
	assert.Len(t, result["windows"], 2)
	assert.Equal(t, 0.045, result["combinedValidationReturnRate"])
}
