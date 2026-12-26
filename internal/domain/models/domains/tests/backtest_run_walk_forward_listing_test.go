package domains_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
)

func TestBacktestRunListsAWalkForwardValidationWithItsFigures(t *testing.T) {
	yearRequest := walkForwardSpotRequest(walkForwardDate(2025, 1, 1), walkForwardDayEnd(2025, 12, 31),
		backtest.WalkForwardValidationDto{TuningStretchDays: 180, ValidationStretchDays: 30})
	unreadableRequest := walkForwardSpotRequest(walkForwardDate(2025, 1, 1), walkForwardDayEnd(2025, 12, 31),
		backtest.WalkForwardValidationDto{TuningStretchDays: 0, ValidationStretchDays: 30})
	submitted := domains.NewBacktestRunDomain(entities.BacktestRun{
		Kind: "spotScript", Status: "running", Request: yearRequest, SubmittedAt: walkForwardCutAt,
	})
	combined, efficiency := 0.045, 0.5

	finished := submitted.Succeeded(backtest.BacktestRunSummaryDto{
		CombinedValidationReturnRate: &combined, WalkForwardEfficiency: &efficiency,
	}, walkForwardCutAt.Add(time.Hour))
	listed := finished.ToDto()
	unreadable := domains.NewBacktestRunDomain(entities.BacktestRun{
		Kind: "spotScript", Status: "queued", Request: unreadableRequest, SubmittedAt: walkForwardCutAt,
	}).ToDto()

	assert.Equal(t, &combined, finished.ToEntity().CombinedValidationReturnRate)
	assert.Equal(t, &efficiency, finished.ToEntity().WalkForwardEfficiency)
	require.NotNil(t, listed.WalkForwardValidation)
	assert.Equal(t, backtest.WalkForwardValidationDescriptionDto{
		TuningStretchDays: 180, ValidationStretchDays: 30, SelectionMetric: "totalReturnRate", WindowCount: 6,
		WalkForwardEfficiency: &efficiency, CombinedValidationReturnRate: &combined,
	}, *listed.WalkForwardValidation)
	require.NotNil(t, listed.ParameterSweep)
	assert.Equal(t, 2, listed.ParameterSweep.CellCount)
	assert.Nil(t, listed.TotalReturnRate)
	assert.Nil(t, listed.MaximumDrawdown)
	assert.Nil(t, listed.TradeCount)
	assert.Nil(t, submitted.ToDto().WalkForwardValidation.WalkForwardEfficiency)

	assert.Nil(t, unreadable.WalkForwardValidation)
	assert.NotNil(t, unreadable.ParameterSweep)
}
