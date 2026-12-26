package strategyscript

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// aStrategyScriptWriteDtoUsedAs passes every rule, so each test changes only the usage.
func aStrategyScriptWriteDtoUsedAs(usage string) StrategyScriptWriteDto {
	return StrategyScriptWriteDto{
		OwnerID:    7,
		Name:       "均線",
		Script:     "package main",
		ResultType: string(IndicatorResultTypeFloatList),
		Usage:      usage,
	}
}

func TestNewStrategyScriptDomainSettlesTheUsageOnCreation(t *testing.T) {
	testCases := []struct {
		name          string
		declared      string
		expectedUsage StrategyScriptUsageVo
	}{
		{name: "a chart script", declared: "chart", expectedUsage: StrategyScriptUsageChart},
		{name: "a calculation script", declared: "calculation", expectedUsage: StrategyScriptUsageCalculation},
		{name: "nothing said is a calculation script", declared: "", expectedUsage: StrategyScriptUsageCalculation},
		{name: "blanks and letter case are forgiven", declared: "  Chart ", expectedUsage: StrategyScriptUsageChart},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			strategyScript, buildError := NewStrategyScriptDomain(aStrategyScriptWriteDtoUsedAs(testCase.declared))

			require.NoError(t, buildError)
			assert.Equal(t, string(testCase.expectedUsage), strategyScript.ToEntity().Usage)
		})
	}
}

func TestNewStrategyScriptDomainRefusesAUsageOutsideTheTwo(t *testing.T) {
	_, buildError := NewStrategyScriptDomain(aStrategyScriptWriteDtoUsedAs("backtest"))

	require.ErrorIs(t, buildError, ErrStrategyScriptValidation)
	assert.Contains(t, buildError.Error(), "策略腳本的用途只能是 chart、calculation 其中之一")
}

func TestStrategyScriptUsageDomainLetsOnlyCalculationScriptsCompute(t *testing.T) {
	testCases := []struct {
		name         string
		declared     string
		expectRefuse bool
	}{
		{name: "a calculation script computes", declared: "calculation", expectRefuse: false},
		{name: "a chart script is refused", declared: "chart", expectRefuse: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			usage, parseError := NewStrategyScriptUsageDomain(testCase.declared)
			require.NoError(t, parseError)

			calculationError := usage.RequireCalculation("當信號來源")

			if !testCase.expectRefuse {
				assert.NoError(t, calculationError)
				return
			}
			require.ErrorIs(t, calculationError, ErrStrategyScriptUsageNotCalculation)
			assert.Contains(t, calculationError.Error(), "這支策略腳本是圖表用，不能當信號來源")
		})
	}
}

func TestStrategyScriptMarketplaceCopyTakesTheUsageItHasWhenAdopted(t *testing.T) {
	testCases := []struct {
		name  string
		usage string
	}{
		{name: "a chart script stays a chart script", usage: "chart"},
		{name: "a calculation script stays a calculation script", usage: "calculation"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			copied := NewStrategyScriptMarketplaceCopyDomain(
				StrategyScript{Name: "動能", Usage: testCase.usage}, 2, time.Now()).
				NamedAvoiding(map[string]bool{}).ToEntity()

			assert.Equal(t, testCase.usage, copied.Usage)
		})
	}
}

func TestPublishedStrategyScriptShowsTheScriptsCurrentUsage(t *testing.T) {
	published := PublishedStrategyScript{
		StrategyScript: StrategyScript{ID: 3, Usage: "chart"},
	}

	assert.Equal(t, "chart", published.ToDto().Usage)
}
