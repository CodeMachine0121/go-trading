package backtest

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A report stored before risk-adjusted returns existed is read back unchanged, without recomputing them.
func TestBacktestRunResult_AStoredReportWithoutRiskAdjustedReturnsReadsThemAsNotApplicable(t *testing.T) {
	testCases := []struct {
		name         string
		storedResult string
	}{
		{"a spot report", `{"SpotResult":{"summary":{"initialCapital":"10000","totalReturnRate":0.1,"maximumDrawdown":0.05}}}`},
		{"a contract report", `{"ContractResult":{"summary":{"initialCapital":"10000","totalReturnRate":0.1,"maximumDrawdown":0.05}}}`},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			storedRunResult := BacktestRunResult{}
			require.NoError(t, json.Unmarshal([]byte(testCase.storedResult), &storedRunResult))

			runResultDto := storedRunResult.ToDto()

			if runResultDto.Spot != nil {
				summary := runResultDto.Spot.Summary
				assert.Nil(t, summary.SharpeRatio)
				assert.Nil(t, summary.SortinoRatio)
				assert.Nil(t, summary.CalmarRatio)
				assert.Equal(t, 0.1, summary.TotalReturnRate)
				assert.Equal(t, 0.05, summary.MaximumDrawdown)

				return
			}
			require.NotNil(t, runResultDto.Contract)
			summary := runResultDto.Contract.Summary
			assert.Nil(t, summary.SharpeRatio)
			assert.Nil(t, summary.SortinoRatio)
			assert.Nil(t, summary.CalmarRatio)
			assert.Equal(t, 0.1, summary.TotalReturnRate)
			assert.Equal(t, 0.05, summary.MaximumDrawdown)
		})
	}
}

// The connector and the web page read the three figures by these names, null meaning not applicable.
func TestBacktestRunResult_StoresEveryRiskAdjustedReturnByName(t *testing.T) {
	testCases := []struct {
		name      string
		runResult BacktestRunResult
	}{
		{"a spot report", BacktestRunResult{SpotResult: &BacktestResultDto{}}},
		{"a contract report", BacktestRunResult{ContractResult: &ContractBacktestResultDto{}}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			encoded, err := json.Marshal(testCase.runResult)
			require.NoError(t, err)

			assert.Contains(t, string(encoded), `"sharpeRatio":null`)
			assert.Contains(t, string(encoded), `"sortinoRatio":null`)
			assert.Contains(t, string(encoded), `"calmarRatio":null`)
		})
	}
}
