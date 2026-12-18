package controller_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const stopLossSweep = `"parameterSweep":{"axes":[{"field":"stopLossPercentage","from":"1","to":"3","step":"1"}]}`

const leverageSweep = `"parameterSweep":{"axes":[{"field":"leverage","values":["2","3"]}]}`

// withSweep adds a sweep to a JSON body that ends in its closing brace.
func withSweep(body string, sweep string) string {
	closing := strings.LastIndex(body, "}")

	return body[:closing] + "," + sweep + body[closing:]
}

func describedCellCount(t *testing.T, responseBody []byte) float64 {
	t.Helper()
	answer := map[string]any{}
	require.NoError(t, json.Unmarshal(responseBody, &answer))
	sweep, isSweep := answer["parameterSweep"].(map[string]any)
	require.True(t, isSweep, string(responseBody))

	return sweep["cellCount"].(float64)
}

func TestBacktestEndpointsTakeAParameterSweep(t *testing.T) {
	t.Run("a spot script sweep is queued as one run", func(t *testing.T) {
		fixture := newBacktestRouterUnderTest(t)
		saved := fixture.runs.expectQueued()

		response := fixture.post(withSweep(backtestBody, stopLossSweep))

		require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())
		assert.Equal(t, float64(3), describedCellCount(t, response.Body.Bytes()))
		require.NotNil(t, saved.Request.ParameterSweep)
		assert.Equal(t, "stopLossPercentage", saved.Request.ParameterSweep.Axes[0].Field)
	})

	t.Run("a single spot replay still answers with no sweep", func(t *testing.T) {
		fixture := newBacktestRouterUnderTest(t)
		fixture.runs.expectQueued()

		response := fixture.post(backtestBody)

		require.Equal(t, http.StatusAccepted, response.Code)
		answer := map[string]any{}
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &answer))
		assert.Contains(t, answer, "parameterSweep")
		assert.Nil(t, answer["parameterSweep"])
	})

	t.Run("a spot script sweep it cannot take is a bad request", func(t *testing.T) {
		fixture := newBacktestRouterUnderTest(t)

		response := fixture.post(withSweep(backtestBody, leverageSweep))

		assert.Equal(t, http.StatusBadRequest, response.Code)
		assert.Contains(t, response.Body.String(), "現貨回測不能掃槓桿")
	})

	t.Run("a spot trading strategy sweep is queued, and one it cannot take is a bad request", func(t *testing.T) {
		fixture := newTradingStrategyBacktestRouterUnderTest(t)
		fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), uint(11)).
			Return(aRoutedTradingStrategy("1h"), nil).Times(2)
		fixture.runs.expectQueued()

		accepted := fixture.send("/trading-strategies/11/backtests", withSweep(tradingStrategyBacktestBody, stopLossSweep))
		refused := fixture.send("/trading-strategies/11/backtests", withSweep(tradingStrategyBacktestBody, leverageSweep))

		require.Equal(t, http.StatusAccepted, accepted.Code, accepted.Body.String())
		assert.Equal(t, float64(3), describedCellCount(t, accepted.Body.Bytes()))
		assert.Equal(t, http.StatusBadRequest, refused.Code)
		assert.Contains(t, refused.Body.String(), "現貨回測不能掃槓桿")
	})

	t.Run("a contract script sweep is queued, and a repeated value is a bad request", func(t *testing.T) {
		fixture := newContractBacktestRouterUnderTest(t)
		fixture.expectASpecifiedSymbol()
		fixture.runs.expectQueued()

		accepted := fixture.post("/contract-backtests",
			fmt.Sprintf(contractBacktestBody, contractRouterScriptID, ","+leverageSweep))
		refused := fixture.post("/contract-backtests", fmt.Sprintf(contractBacktestBody, contractRouterScriptID,
			`,"parameterSweep":{"axes":[{"field":"leverage","values":["2","2"]}]}`))

		require.Equal(t, http.StatusAccepted, accepted.Code, accepted.Body.String())
		assert.Equal(t, float64(2), describedCellCount(t, accepted.Body.Bytes()))
		assert.Equal(t, http.StatusBadRequest, refused.Code)
		assert.Contains(t, refused.Body.String(), "重複")
	})

	t.Run("a contract trading strategy sweep it cannot take is a bad request", func(t *testing.T) {
		fixture := newContractBacktestRouterUnderTest(t)
		fixture.expectASpecifiedSymbol()
		fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), contractRouterStrategyID).
			Return(aContractRouterStrategy(), nil)

		response := fixture.post(fmt.Sprintf("/trading-strategies/%d/contract-backtests", contractRouterStrategyID),
			fmt.Sprintf(contractTradingStrategyBacktestBody,
				`,"parameterSweep":{"axes":[{"field":"strategyScriptParameter","strategyScriptParameterName":"均線週期","values":["10"]}]}`))

		assert.Equal(t, http.StatusBadRequest, response.Code)
		assert.Contains(t, response.Body.String(), "要指明是哪一個信號來源")
	})
}
