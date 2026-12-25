package vo_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
)

func TestBacktestSummaryFiguresReadTheSummaryPresent(t *testing.T) {
	winRate := 0.5
	testCases := []struct {
		name     string
		summary  dto.ParameterSweepSummaryDto
		expected vo.BacktestSummaryFiguresVo
	}{
		{name: "a spot summary", summary: dto.ParameterSweepSummaryDto{Spot: &dto.BacktestSummaryDto{
			TotalReturnRate: 0.1, MaximumDrawdown: 0.2, WinRate: &winRate, PositionOpenCount: 3}},
			expected: vo.BacktestSummaryFiguresVo{TotalReturnRate: 0.1, MaximumDrawdown: 0.2, WinRate: &winRate, PositionOpenCount: 3}},
		{name: "a contract summary", summary: dto.ParameterSweepSummaryDto{Contract: &dto.ContractBacktestSummaryDto{
			TotalReturnRate: -0.1, MaximumDrawdown: 0.3, PositionOpenCount: 1}},
			expected: vo.BacktestSummaryFiguresVo{TotalReturnRate: -0.1, MaximumDrawdown: 0.3, PositionOpenCount: 1}},
		{name: "no summary", summary: dto.ParameterSweepSummaryDto{}, expected: vo.BacktestSummaryFiguresVo{}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			assert.Equal(t, testCase.expected, vo.NewBacktestSummaryFiguresVo(testCase.summary))
		})
	}
}
