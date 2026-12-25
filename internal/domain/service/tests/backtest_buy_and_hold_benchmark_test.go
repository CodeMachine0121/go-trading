package service_test

import (
	"context"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
)

func TestEveryReplayCarriesTheBuyAndHoldBenchmark(t *testing.T) {
	registeredAsTaiwanStock := func(tradingSymbolRepository *mocks.MockITradingSymbolRepository) {
		tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "2330").
			Return(entities.TradingSymbol{Symbol: "2330", Market: string(vo.MarketTaiwanStock)}, true, nil)
	}

	testCases := []struct {
		name string
		// The strategy buys all in at the first close and holds, exactly as the benchmark does.
		replay          func(*testing.T) (dto.BacktestSummaryDto, error)
		wantTotalReturn float64
	}{
		{"replaying a script", func(t *testing.T) (dto.BacktestSummaryDto, error) {
			resultDto, err := riskAdjustedBacktestService(t, registeredAsTaiwanStock, true).
				RunBacktest(context.Background(), riskAdjustedScriptRequest(), nil)

			return resultDto.Summary, err
		}, 0.089},
		{"replaying a trading strategy", func(t *testing.T) (dto.BacktestSummaryDto, error) {
			resultDto, err := riskAdjustedBacktestService(t, registeredAsTaiwanStock, true).
				RunTradingStrategyBacktest(context.Background(), riskAdjustedStrategyRequest(), nil)

			return resultDto.Summary, err
		}, 0.089},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			summaryDto, err := testCase.replay(t)

			require.NoError(t, err)
			assert.Equal(t, testCase.wantTotalReturn, roundedToThreePlaces(t, summaryDto.BuyAndHoldTotalReturnRate))
			assert.Equal(t, 0.1, roundedToThreePlaces(t, summaryDto.BuyAndHoldMaximumDrawdown))
			require.NotNil(t, summaryDto.ExcessReturn)
			assert.Zero(t, *summaryDto.ExcessReturn)
		})
	}

	contractTestCases := []struct {
		name   string
		replay func(*testing.T) (dto.ContractBacktestSummaryDto, error)
	}{
		{"replaying a contract script", func(t *testing.T) (dto.ContractBacktestSummaryDto, error) {
			resultDto, err := newContractBacktestServiceUnderTest(t, func(contractBacktestServiceMocks) {}).
				RunContractBacktest(context.Background(), contractBacktestServiceRequest(), nil)

			return resultDto.Summary, err
		}},
		{"replaying a contract trading strategy", func(t *testing.T) (dto.ContractBacktestSummaryDto, error) {
			resultDto, err := newContractBacktestServiceUnderTest(t, func(contractBacktestServiceMocks) {}).
				RunContractTradingStrategyBacktest(context.Background(), contractTradingStrategyBacktestServiceRequest(), nil)

			return resultDto.Summary, err
		}},
	}

	for _, testCase := range contractTestCases {
		t.Run(testCase.name, func(t *testing.T) {
			summaryDto, err := testCase.replay(t)

			require.NoError(t, err)
			// The stored bars stay flat at 100.
			assert.Equal(t, 0.0, roundedToThreePlaces(t, summaryDto.BuyAndHoldTotalReturnRate))
			assert.Equal(t, 0.0, roundedToThreePlaces(t, summaryDto.BuyAndHoldMaximumDrawdown))
			assert.NotNil(t, summaryDto.ExcessReturn)
		})
	}
}

func roundedToThreePlaces(t *testing.T, figure *float64) float64 {
	t.Helper()

	require.NotNil(t, figure)

	return math.Round(*figure*1000) / 1000
}
