package domains

import (
	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

// BacktestReplayDomain is a judged request with its candles and every candle's opinion in hand: all that is left is to turn it into a report.
type BacktestReplayDomain struct {
	backtest        BacktestDomain
	inputKCandles   []kcandle.KCandleVo
	signals         []position.SignalDomain
	conflictedFlags []bool
	market          market.MarketDomain
}

func (replayDomain BacktestReplayDomain) ToDto() dto.BacktestResultDto {
	return replayDomain.backtest.ReplayOver(
		replayDomain.inputKCandles, replayDomain.signals, replayDomain.conflictedFlags, replayDomain.market)
}

// ToSleeve keeps, beside the report, only what a portfolio adds together, so the candles can be let go before the next symbol is read.
func (replayDomain BacktestReplayDomain) ToSleeve() BacktestSleeveDomain {
	backtestDomain := replayDomain.backtest
	inputOpenTimes := backtestDomain.openTimesOf(replayDomain.inputKCandles)
	tradeStartIndex := backtestDomain.tradeStartIndex(inputOpenTimes)
	openTimes := inputOpenTimes[tradeStartIndex:]

	sleeve := BacktestSleeveDomain{
		resultDto:   replayDomain.ToDto(),
		market:      replayDomain.market,
		dailyCloses: make([]vo.DailyCloseVo, 0),
	}
	buyAndHold := NewBacktestBuyAndHoldDomain(
		backtestUnitCapital, backtestDomain.positionTerms.TransactionCosts(), backtestDomain.positionTerms.Slippage())
	for candleIndex, inputKCandle := range replayDomain.inputKCandles[tradeStartIndex:] {
		candleTime, closePrice := openTimes[candleIndex], decimal.NewFromFloat(inputKCandle.Close)
		switch {
		case !backtestDomain.fillTiming.FillsAtNextOpen():
			buyAndHold.FillAt(closePrice)
		case candleIndex > 0:
			buyAndHold.FillAt(decimal.NewFromFloat(inputKCandle.Open))
		}
		buyAndHold.Record(candleTime, closePrice)

		date := replayDomain.market.CalendarDateOf(candleTime)
		if lastIndex := len(sleeve.dailyCloses) - 1; lastIndex >= 0 && sleeve.dailyCloses[lastIndex].Date.Equal(date) {
			sleeve.dailyCloses[lastIndex].Close = closePrice
			continue
		}
		sleeve.dailyCloses = append(sleeve.dailyCloses, vo.DailyCloseVo{Date: date, Close: closePrice})
	}
	sleeve.buyAndHoldPoints = buyAndHold.equityCurve.PointDtos()
	if backtestDomain.dcaPlan.Accumulates() {
		sleeve.completeMonths = backtestDomain.depositCalendarOver(openTimes, replayDomain.market).CompleteMonths()
	}

	return sleeve
}
