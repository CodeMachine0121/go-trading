package backtest

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestBacktestSummaryFiguresVo_ReadTheSummaryPresent(t *testing.T) {
	winRate := 0.5
	testCases := []struct {
		name     string
		summary  ParameterSweepSummaryDto
		expected BacktestSummaryFiguresVo
	}{
		{name: "a spot summary", summary: ParameterSweepSummaryDto{Spot: &BacktestSummaryDto{
			TotalReturnRate: 0.1, MaximumDrawdown: 0.2, WinRate: &winRate, PositionOpenCount: 3}},
			expected: BacktestSummaryFiguresVo{TotalReturnRate: 0.1, MaximumDrawdown: 0.2, WinRate: &winRate, PositionOpenCount: 3}},
		{name: "a contract summary", summary: ParameterSweepSummaryDto{Contract: &ContractBacktestSummaryDto{
			TotalReturnRate: -0.1, MaximumDrawdown: 0.3, PositionOpenCount: 1}},
			expected: BacktestSummaryFiguresVo{TotalReturnRate: -0.1, MaximumDrawdown: 0.3, PositionOpenCount: 1}},
		{name: "no summary", summary: ParameterSweepSummaryDto{}, expected: BacktestSummaryFiguresVo{}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			assert.Equal(t, testCase.expected, NewBacktestSummaryFiguresVo(testCase.summary))
		})
	}
}
