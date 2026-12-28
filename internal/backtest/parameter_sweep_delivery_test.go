package backtest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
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

func TestBacktestHandler_EndpointsTakeAParameterSweep(t *testing.T) {
	t.Run("a spot script sweep is queued as one run", func(t *testing.T) {
		fixture := newBacktestRouterUnderTest(t)
		saved := fixture.runs.expectQueued()

		response := fixture.post(withSweep(backtestBody, stopLossSweep))

		require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())
		assert.Equal(t, float64(3), describedCellCount(t, response.Body.Bytes()))
		require.NotNil(t, saved.Request.ParameterSweep)
		assert.Equal(t, "stopLossPercentage", saved.Request.ParameterSweep.Axes[0].Field)
	})

	t.Run("a single spot replay answers exactly as before, with no sweep key", func(t *testing.T) {
		fixture := newBacktestRouterUnderTest(t)
		fixture.runs.expectQueued()

		response := fixture.post(backtestBody)

		require.Equal(t, http.StatusAccepted, response.Code)
		answer := map[string]any{}
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &answer))
		assert.NotContains(t, answer, "parameterSweep")
	})

	t.Run("a spot script sweep it cannot take is a bad request", func(t *testing.T) {
		fixture := newBacktestRouterUnderTest(t)

		response := fixture.post(withSweep(backtestBody, leverageSweep))

		assert.Equal(t, http.StatusBadRequest, response.Code)
		assert.Contains(t, response.Body.String(), "現貨回測不能掃槓桿")
	})

	t.Run("a spot trading strategy sweep is queued, and one it cannot take is a bad request", func(t *testing.T) {
		fixture := newTradingStrategyBacktestRouterUnderTest(t)
		fixture.tradingStrategyRepository.EXPECT().FindByID(mock.Anything, uint(11)).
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
		fixture.tradingStrategyRepository.EXPECT().FindByID(mock.Anything, contractRouterStrategyID).
			Return(aContractRouterStrategy(), nil).Once()

		response := fixture.post(fmt.Sprintf("/trading-strategies/%d/contract-backtests", contractRouterStrategyID),
			fmt.Sprintf(contractTradingStrategyBacktestBody,
				`,"parameterSweep":{"axes":[{"field":"strategyScriptParameter","strategyScriptParameterName":"均線週期","values":["10"]}]}`))

		assert.Equal(t, http.StatusBadRequest, response.Code)
		assert.Contains(t, response.Body.String(), "要指明是哪一個信號來源")
	})
}

// stakingNinetyPercentAt submits a 90% stake at the given leverage and entry cost, swept by leverage × entry cost.
func stakingNinetyPercentAt(leverage string, entryCostPercentage string, sweep string) string {
	return fmt.Sprintf(`,"leverage":%q,"entryCostPercentage":%q,"positionSizingMode":"percentage","positionSizingValue":"90",%s`,
		leverage, entryCostPercentage, sweep)
}

const leverageAgainstEntryCostSweep = `"parameterSweep":{"axes":[` +
	`{"field":"leverage","values":["%s","%s"]},{"field":"entryCostPercentage","values":["0.05","1"]}]}`

func TestBacktestHandler_ContractEndpointsJudgeASweepByTheCellsThatWillRun(t *testing.T) {
	type contractRoute struct {
		name string
		path string
		body func(extra string) string
	}
	routes := []contractRoute{
		{name: "a contract script", path: "/contract-backtests", body: func(extra string) string {
			return fmt.Sprintf(contractBacktestBody, contractRouterScriptID, extra)
		}},
		{name: "a contract trading strategy",
			path: fmt.Sprintf("/trading-strategies/%d/contract-backtests", contractRouterStrategyID),
			body: func(extra string) string { return fmt.Sprintf(contractTradingStrategyBacktestBody, extra) }},
	}
	testCases := []struct {
		name             string
		extra            string
		expectedStatus   int
		expectedReasons  []string
		expectedCellSize float64
	}{
		{
			// Leverage 20 at a 1% entry cost would never open a 90% stake, but no cell pairs them: the submitted 20 is
			// swept away.
			name:           "every cell affordable though the submitted leverage is not beside the dearest entry cost",
			extra:          stakingNinetyPercentAt("20", "0.05", fmt.Sprintf(leverageAgainstEntryCostSweep, "1", "2")),
			expectedStatus: http.StatusAccepted, expectedCellSize: 4,
		},
		{
			name:           "a cell that never opens anything",
			extra:          stakingNinetyPercentAt("1", "0.05", fmt.Sprintf(leverageAgainstEntryCostSweep, "1", "20")),
			expectedStatus: http.StatusBadRequest, expectedReasons: []string{"槓桿 20 × 進場成本率 1 這一格 不合法"},
		},
		{
			name:           "a value refused on its own",
			extra:          `,"parameterSweep":{"axes":[{"field":"leverage","values":["2","0.5"]}]}`,
			expectedStatus: http.StatusBadRequest, expectedReasons: []string{"槓桿 的 0.5 不合法"},
		},
	}
	for _, route := range routes {
		for _, testCase := range testCases {
			t.Run(route.name+": "+testCase.name, func(t *testing.T) {
				fixture := newContractBacktestRouterUnderTest(t)
				fixture.expectASpecifiedSymbol()
				fixture.tradingStrategyRepository.EXPECT().FindByID(mock.Anything, contractRouterStrategyID).
					Return(aContractRouterStrategy(), nil).Maybe()
				if testCase.expectedStatus == http.StatusAccepted {
					fixture.runs.expectQueued()
				}

				response := fixture.post(route.path, route.body(testCase.extra))

				require.Equal(t, testCase.expectedStatus, response.Code, response.Body.String())
				if testCase.expectedStatus == http.StatusAccepted {
					assert.Equal(t, testCase.expectedCellSize, describedCellCount(t, response.Body.Bytes()))
				}
				for _, expectedReason := range testCase.expectedReasons {
					assert.Contains(t, response.Body.String(), expectedReason)
				}
			})
		}
	}
}
