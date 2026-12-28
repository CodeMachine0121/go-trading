package tradingstrategy

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// Parameter values must serialize with the names they are read by, since bots round-trip
// them and unknown names are refused.
func TestTradingStrategySignalSourceDto_IsWrittenInTheShapeItIsReadIn(t *testing.T) {
	signalSource := TradingStrategySignalSourceDto{
		Label:               "A",
		StrategyScriptID:    30,
		AggregationInterval: "5m",
		ParameterValues: []strategyscript.StrategyScriptParameterValueDto{
			{Name: "快線期數", Value: 10},
		},
	}

	written, err := json.Marshal(signalSource)
	require.NoError(t, err)

	assert.JSONEq(t, `{
		"label": "A",
		"strategyScriptId": 30,
		"aggregationInterval": "5m",
		"parameterValues": [{"name": "快線期數", "value": 10}]
	}`, string(written))
}
