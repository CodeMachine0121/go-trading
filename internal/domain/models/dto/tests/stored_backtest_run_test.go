package dto_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
)

func TestRunsStoredBeforeAccumulationAndPortfoliosStillDecode(t *testing.T) {
	request := dto.BacktestRunRequestDto{}
	require.NoError(t, json.Unmarshal(
		[]byte(`{"spotScript":{"Symbol":"BTCUSDT","InitialCapital":"10000","PositionSizingMode":"allIn"}}`), &request))
	result := dto.BacktestResultDto{}
	require.NoError(t, json.Unmarshal([]byte(`{"symbol":"BTCUSDT","summary":{"finalEquity":"12000"},
		"closedTrades":[{"side":"long","profit":"2000"}],"equityCurve":[]}`), &result))

	assert.Equal(t, "BTCUSDT", request.SpotScript.Symbol)
	assert.Zero(t, request.SpotScript.Execution)
	assert.Nil(t, request.Portfolio)
	assert.Equal(t, "12000", result.Summary.FinalEquity.String())
	assert.Nil(t, result.DcaReportDto)
	assert.Nil(t, result.PortfolioReportDto)
	assert.Empty(t, result.ClosedTrades[0].Symbol)
}

func TestAPortfolioRequestSurvivesBeingStored(t *testing.T) {
	stated := `{"spotScript":null,"portfolio":{"symbols":["0050","2330"],"weights":["0.6","0.4"]}}`
	request := dto.BacktestRunRequestDto{}
	require.NoError(t, json.Unmarshal([]byte(stated), &request))

	stored, encodeError := json.Marshal(request)

	require.NoError(t, encodeError)
	assert.JSONEq(t, `{"symbols":["0050","2330"],"weights":["0.6","0.4"]}`, string(fieldOf(t, stored, "portfolio")))
}

func fieldOf(t *testing.T, encoded []byte, name string) json.RawMessage {
	t.Helper()
	fields := map[string]json.RawMessage{}
	require.NoError(t, json.Unmarshal(encoded, &fields))

	return fields[name]
}
