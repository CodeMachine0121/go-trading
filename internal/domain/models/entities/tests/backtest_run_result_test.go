package entities_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
)

// A report stored before risk-adjusted returns existed is read back unchanged, without recomputing them.
func TestAStoredReportWithoutRiskAdjustedReturnsReadsThemAsNotApplicable(t *testing.T) {
	testCases := []struct {
		name         string
		storedResult string
	}{
		{"a spot report", `{"SpotResult":{"summary":{"initialCapital":"10000","totalReturnRate":0.1,"maximumDrawdown":0.05}}}`},
		{"a contract report", `{"ContractResult":{"summary":{"initialCapital":"10000","totalReturnRate":0.1,"maximumDrawdown":0.05}}}`},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			storedRunResult := entities.BacktestRunResult{}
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
func TestAReportStoresEveryRiskAdjustedReturnByName(t *testing.T) {
	testCases := []struct {
		name      string
		runResult entities.BacktestRunResult
	}{
		{"a spot report", entities.BacktestRunResult{SpotResult: &backtest.BacktestResultDto{}}},
		{"a contract report", entities.BacktestRunResult{ContractResult: &backtest.ContractBacktestResultDto{}}},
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
