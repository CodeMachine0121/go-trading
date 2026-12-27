package backtest

import (
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

// declarableFillTimings is also the order offered in the error message.
var declarableFillTimings = []FillTimingVo{FillTimingClose, FillTimingNextOpen}

// BacktestFillTimingDomain is whether a replay fills signals at the signalling bar's close or the next bar's open; it is per replay, never saved on a strategy.
type BacktestFillTimingDomain struct {
	value FillTimingVo
}

// NewBacktestFillTimingDomain defaults an empty declaration to the close.
func NewBacktestFillTimingDomain(declared string) (BacktestFillTimingDomain, error) {
	normalizedDeclaration := strings.TrimSpace(declared)
	if normalizedDeclaration == "" {
		return BacktestFillTimingDomain{value: FillTimingClose}, nil
	}

	for _, declarableFillTiming := range declarableFillTimings {
		if strings.EqualFold(string(declarableFillTiming), normalizedDeclaration) {
			return BacktestFillTimingDomain{value: declarableFillTiming}, nil
		}
	}

	return BacktestFillTimingDomain{}, fmt.Errorf(
		"成交時點只能是 %s（收盤成交）或 %s（下一格開盤成交）",
		FillTimingClose, FillTimingNextOpen)
}

func (fillTimingDomain BacktestFillTimingDomain) Value() FillTimingVo {
	if fillTimingDomain.value == "" {
		return FillTimingClose
	}

	return fillTimingDomain.value
}

func (fillTimingDomain BacktestFillTimingDomain) FillsAtNextOpen() bool {
	return fillTimingDomain.value == FillTimingNextOpen
}

// BacktestReplayDomain is a judged request with its candles and every candle's opinion in hand: all that is left is to turn it into a report.
type BacktestReplayDomain struct {
	backtest        BacktestDomain
	inputKCandles   []kcandle.KCandleVo
	signals         []position.SignalDomain
	conflictedFlags []bool
	market          market.MarketDomain
}

func (replayDomain BacktestReplayDomain) ToDto() BacktestResultDto {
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
		dailyCloses: make([]DailyCloseVo, 0),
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
		sleeve.dailyCloses = append(sleeve.dailyCloses, DailyCloseVo{Date: date, Close: closePrice})
	}
	sleeve.buyAndHoldPoints = buyAndHold.equityCurve.PointDtos()
	if backtestDomain.dcaPlan.Accumulates() {
		sleeve.completeMonths = backtestDomain.depositCalendarOver(openTimes, replayDomain.market).CompleteMonths()
	}

	return sleeve
}

// BacktestSegmentsDomain is an optional validation split; each part is replayed independently from the initial capital and flat, in addition to the whole.
type BacktestSegmentsDomain struct {
	validationStartTime time.Time
	isSplit             bool
}

// NewBacktestSegmentsDomain requires the validation start to fall strictly inside the stretch; zero means no split.
func NewBacktestSegmentsDomain(
	validationStartTime time.Time, stretchStart time.Time, stretchEnd time.Time,
) (BacktestSegmentsDomain, error) {
	if validationStartTime.IsZero() {
		return BacktestSegmentsDomain{}, nil
	}

	validationStartTime = validationStartTime.UTC()
	if !validationStartTime.After(stretchStart) || !validationStartTime.Before(stretchEnd) {
		return BacktestSegmentsDomain{}, BacktestValidationFailure(BacktestValidationStartTimeField,
			"驗證起點必須落在這次期間之內——晚於起點、早於終點")
	}

	return BacktestSegmentsDomain{validationStartTime: validationStartTime, isSplit: true}, nil
}

func (segmentsDomain BacktestSegmentsDomain) IsSplit() bool {
	return segmentsDomain.isSplit
}

// ValidationStartTime is nil when the replay is not split.
func (segmentsDomain BacktestSegmentsDomain) ValidationStartTime() *time.Time {
	if !segmentsDomain.isSplit {
		return nil
	}

	validationStartTime := segmentsDomain.validationStartTime

	return &validationStartTime
}

// SplitIndex is the first bar opening at or after the validation start; either part being empty is refused.
func (segmentsDomain BacktestSegmentsDomain) SplitIndex(barOpenTimes []time.Time) (int, error) {
	splitIndex := len(barOpenTimes)
	for barIndex, barOpenTime := range barOpenTimes {
		if !barOpenTime.Before(segmentsDomain.validationStartTime) {
			splitIndex = barIndex
			break
		}
	}

	if splitIndex == 0 {
		return 0, BacktestValidationFailure(BacktestValidationStartTimeField,
			"調參段湊不出任何一格走完的刻度區間——把驗證起點往後挪")
	}
	if splitIndex == len(barOpenTimes) {
		return 0, BacktestValidationFailure(BacktestValidationStartTimeField,
			"驗證段湊不出任何一格走完的刻度區間——把驗證起點往前挪，或把期間拉長")
	}

	return splitIndex, nil
}
