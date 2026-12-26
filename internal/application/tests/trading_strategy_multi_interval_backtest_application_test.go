package application_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/indicatortest"
)

// A paces at one hour and B reads four hours: B's first bar finishes with the fourth hour, so the
// strategy can only buy there, never on the earlier hours B had not yet spoken for.
func TestTradingStrategyBacktestHearsACoarserSourceOnlyOnceItsBarHasFinished(t *testing.T) {
	fixture := newTradingStrategyBacktestUnderTest(t)
	fixture.tradingStrategyRepository.EXPECT().
		FindOne(gomock.Any(), replayedTradingStrategyID).
		Return(aReplayedTradingStrategy("1h", "4h"), nil)

	hourlyCandles := []kcandle.KCandle{}
	for hour := range 8 {
		hourlyCandles = append(hourlyCandles, storedHourlyCandle(hour, fmt.Sprintf("%d", 100+10*hour)))
	}
	fixture.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(hourlyCandles, nil)

	candleCountsBySource := []int{}
	answers := [][]position.SignalVo{
		{position.SignalBuy, position.SignalBuy, position.SignalBuy, position.SignalBuy, position.SignalBuy, position.SignalBuy, position.SignalBuy, position.SignalSell},
		{position.SignalBuy, position.SignalSell},
	}
	fixture.indicatorScriptProxy.EXPECT().
		ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			_ context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain, kCandles []kcandle.KCandleVo,
			_ strategyscript.StrategyScriptParametersDomain, _ indicator.IReplayProgressSink,
		) ([]map[string]indicator.IndicatorValueVo, error) {
			answer := answers[len(candleCountsBySource)]
			candleCountsBySource = append(candleCountsBySource, len(kCandles))

			return indicatortest.SignalsSaying(answer...), nil
		}).Times(2)

	requestDto := tradingStrategyBacktestRequestDto()
	requestDto.EndTime = backtestStart.Add(8 * time.Hour)

	resultDto, runError := fixture.application.RunTradingStrategyBacktest(
		context.Background(), backtestViewerID, replayedTradingStrategyID, requestDto)

	require.NoError(t, runError)
	assert.Equal(t, "1h", resultDto.Interval)
	assert.Equal(t, []int{8, 2}, candleCountsBySource)
	require.Len(t, resultDto.ClosedTrades, 1)
	assert.Equal(t, backtestStart.Add(3*time.Hour), resultDto.ClosedTrades[0].EntryTime)
	assert.True(t, decimal.RequireFromString("130").Equal(resultDto.ClosedTrades[0].EntryPrice))
	assert.True(t, decimal.RequireFromString("170").Equal(resultDto.ClosedTrades[0].ExitPrice))
}

// Two read hours finish no four-hour bar, so B is never run and holds; A alone never opens.
func TestTradingStrategyBacktestDoesNotRunACoarserSourceWithNoFinishedBar(t *testing.T) {
	fixture := newTradingStrategyBacktestUnderTest(t)
	fixture.tradingStrategyRepository.EXPECT().
		FindOne(gomock.Any(), replayedTradingStrategyID).
		Return(aReplayedTradingStrategy("1h", "4h"), nil)
	fixture.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return([]kcandle.KCandle{storedHourlyCandle(0, "100"), storedHourlyCandle(1, "110")}, nil)
	fixture.indicatorScriptProxy.EXPECT().
		ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(indicatortest.SignalsSaying(position.SignalBuy, position.SignalBuy), nil).Times(1)

	requestDto := tradingStrategyBacktestRequestDto()
	requestDto.EndTime = backtestStart.Add(2 * time.Hour)

	resultDto, runError := fixture.application.RunTradingStrategyBacktest(
		context.Background(), backtestViewerID, replayedTradingStrategyID, requestDto)

	require.NoError(t, runError)
	assert.Equal(t, 0, resultDto.Summary.PositionOpenCount)
}
