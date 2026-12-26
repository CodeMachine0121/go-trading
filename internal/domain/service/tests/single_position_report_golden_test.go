package service_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	domaininterface "github.com/CodeMachine0121/go-trading/internal/domain/interface"
	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/tradingsymboltest"
)

var goldenReportStart = time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)

// goldenReportService replays eight days that open below and close above each other, buying on days one and five and selling on day three.
func goldenReportService(t *testing.T) *service.BacktestService {
	t.Helper()
	controller := gomock.NewController(t)

	kCandles := make([]kcandle.KCandle, 0, 8)
	for day, closePrice := range []string{"100", "104", "110", "107", "101", "96", "103", "108"} {
		closing := decimal.RequireFromString(closePrice)
		kCandles = append(kCandles, kcandle.KCandle{
			Symbol: "BTCUSDT", OpenTime: goldenReportStart.AddDate(0, 0, day),
			Open: closing.Sub(decimal.NewFromInt(1)), High: closing.Add(decimal.NewFromInt(2)),
			Low: closing.Sub(decimal.NewFromInt(3)), Close: closing, Volume: decimal.NewFromInt(10),
		})
	}
	kCandleRepository := kcandle.NewMockKCandleRepository(controller)
	kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).Return(kCandles, nil)

	indicatorScriptProxy := mocks.NewMockIIndicatorScriptProxy(controller)
	indicatorScriptProxy.EXPECT().
		ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			_ context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain, replayedKCandles []kcandle.KCandleVo,
			_ strategyscript.StrategyScriptParametersDomain, _ domaininterface.IReplayProgressSink,
		) ([]map[string]vo.IndicatorValueVo, error) {
			signals := []position.SignalVo{
				position.SignalBuy, position.SignalHold, position.SignalSell, position.SignalHold,
				position.SignalBuy, position.SignalBuy, position.SignalHold, position.SignalHold,
			}
			perCandleIndicatorValues := make([]map[string]vo.IndicatorValueVo, 0, len(replayedKCandles))
			for candleIndex := range replayedKCandles {
				perCandleIndicatorValues = append(perCandleIndicatorValues,
					map[string]vo.IndicatorValueVo{position.SignalIndicatorKey: {Signal: signals[candleIndex]}})
			}

			return perCandleIndicatorValues, nil
		})
	clockProxy := mocks.NewMockIClockProxy(controller)
	clockProxy.EXPECT().Now().Return(goldenReportStart.AddDate(0, 1, 0)).AnyTimes()

	return service.NewBacktestService(kCandleRepository, indicatorScriptProxy, clockProxy,
		tradingsymboltest.Unregistered(t), testsupport.CryptoOnlyMarketCatalog(), 1000, 0)
}

var longRatio = regexp.MustCompile(`: -?\d+\.\d{10,}(e[-+]\d+)?`)

// steadyRatios keeps ten figures of every bare ratio, since the last ones differ between processors; money is quoted and stays exact.
func steadyRatios(t *testing.T, report string) string {
	t.Helper()

	return longRatio.ReplaceAllStringFunc(report, func(ratio string) string {
		value, parseError := strconv.ParseFloat(ratio[2:], 64)
		require.NoError(t, parseError)

		return ": " + strconv.FormatFloat(value, 'g', 10, 64)
	})
}

// TestSinglePositionReportKeepsItsJson compares with reports captured before accumulation existed, so not one key may appear, vanish or move.
func TestSinglePositionReportKeepsItsJson(t *testing.T) {
	testCases := []struct {
		name       string
		goldenFile string
		request    func(*dto.BacktestRequestDto)
	}{
		{"filling at the close", "single_position_close.golden.json", func(*dto.BacktestRequestDto) {}},
		{"naming the single position out loud", "single_position_close.golden.json", func(requestDto *dto.BacktestRequestDto) {
			requestDto.Execution.ExecutionMode = "singlePosition"
		}},
		{"filling at the next open, split for validation", "single_position_next_open_split.golden.json",
			func(requestDto *dto.BacktestRequestDto) {
				requestDto.FillTiming = "nextOpen"
				requestDto.ValidationStartTime = goldenReportStart.AddDate(0, 0, 4)
				requestDto.StopLossPercentage = decimal.NewFromInt(4)
			}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			requestDto := dto.BacktestRequestDto{
				Symbol: "BTCUSDT", AggregationInterval: "1d", Script: "the script",
				StartTime: goldenReportStart, EndTime: goldenReportStart.AddDate(0, 0, 8),
				InitialCapital: decimal.NewFromInt(10000), PositionSizingMode: "allIn",
				EntryCostPercentage: decimal.RequireFromString("0.0855"),
				ExitCostPercentage:  decimal.RequireFromString("0.3855"),
				SlippagePercentage:  decimal.RequireFromString("0.05"),
			}
			testCase.request(&requestDto)

			resultDto, replayError := goldenReportService(t).RunBacktest(context.Background(), requestDto, nil)
			require.NoError(t, replayError)
			report, encodeError := json.MarshalIndent(dto.BacktestRunResultDto{Spot: &resultDto}, "", "  ")
			require.NoError(t, encodeError)

			goldenReport, readError := os.ReadFile(filepath.Join("testdata", testCase.goldenFile))
			require.NoError(t, readError)
			assert.Equal(t, steadyRatios(t, string(goldenReport)), steadyRatios(t, string(report)+"\n"))
		})
	}
}
