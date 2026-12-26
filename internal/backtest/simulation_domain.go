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

// BacktestSimulationDomain replays a strategy script candle by candle as pure arithmetic (no storage, clock or interpreter), so trading rules are table-testable.
type BacktestSimulationDomain struct {
	initialCapital decimal.Decimal
	positionTerms  position.BacktestPositionTermsDomain
	fillTiming     BacktestFillTimingDomain
	inputKCandles  []kcandle.KCandleVo
	// signals holds exactly one opinion per candle; the script runner guarantees equal length.
	signals []position.SignalDomain
	// tradingDaysPerYear belongs to the replayed symbol's market and only annualises the risk-adjusted returns.
	tradingDaysPerYear int
}

// NewBacktestSimulationDomain expects signals[n] to be the opinion produced on inputKCandles[n].
func NewBacktestSimulationDomain(
	initialCapital decimal.Decimal,
	positionTerms position.BacktestPositionTermsDomain,
	fillTiming BacktestFillTimingDomain,
	inputKCandles []kcandle.KCandleVo,
	signals []position.SignalDomain,
	tradingDaysPerYear int,
) BacktestSimulationDomain {
	return BacktestSimulationDomain{
		initialCapital:     initialCapital,
		positionTerms:      positionTerms,
		fillTiming:         fillTiming,
		inputKCandles:      inputKCandles,
		signals:            signals,
		tradingDaysPerYear: tradingDaysPerYear,
	}
}

// ToDto produces the summary, trades and equity curve in a single walk so they cannot disagree.
func (backtestSimulationDomain BacktestSimulationDomain) ToDto() BacktestResultDto {
	account := NewBacktestAccountDomain(
		backtestSimulationDomain.initialCapital,
		backtestSimulationDomain.positionTerms)
	equityCurve := NewBacktestEquityCurveDomain(backtestSimulationDomain.initialCapital)
	buyAndHold := NewBacktestBuyAndHoldDomain(
		backtestSimulationDomain.initialCapital,
		backtestSimulationDomain.positionTerms.TransactionCosts(),
		backtestSimulationDomain.positionTerms.Slippage())

	for candleIndex, inputKCandle := range backtestSimulationDomain.inputKCandles {
		candleTime := time.Unix(inputKCandle.OpenTimeUnixSeconds, 0).UTC()
		closePrice := decimal.NewFromFloat(inputKCandle.Close)

		// Next-open fills apply the previous bar's signal at this bar's open before checking exits, since this bar's high and low come after that fill; the last bar's signal is never filled.
		if backtestSimulationDomain.fillTiming.FillsAtNextOpen() {
			if candleIndex > 0 {
				previousSignal := backtestSimulationDomain.signals[candleIndex-1]
				openPrice := decimal.NewFromFloat(inputKCandle.Open)
				account.Apply(previousSignal, candleTime, openPrice)
				buyAndHold.FillAt(openPrice)
			}
			account.ApplyExitLevels(inputKCandle, candleTime)
			equityCurve.Record(candleTime, account.EquityAt(closePrice))
			buyAndHold.Record(candleTime, closePrice)

			continue
		}

		// Close fills check exits before the signal, so a position opened at this close is first examined on the next candle.
		account.ApplyExitLevels(inputKCandle, candleTime)
		account.Apply(backtestSimulationDomain.signals[candleIndex], candleTime, closePrice)
		buyAndHold.FillAt(closePrice)
		equityCurve.Record(candleTime, account.EquityAt(closePrice))
		buyAndHold.Record(candleTime, closePrice)
	}

	backtestSummaryDto := BacktestSummaryDto{
		InitialCapital:             backtestSimulationDomain.initialCapital,
		FinalEquity:                equityCurve.FinalEquity(),
		TotalReturnRate:            equityCurve.TotalReturnRate(),
		MaximumDrawdown:            equityCurve.MaximumDrawdown(),
		PositionOpenCount:          account.PositionOpenCount(),
		StopLossExitCount:          account.ExitCountFor(position.TradeExitReasonStopLoss),
		TakeProfitExitCount:        account.ExitCountFor(position.TradeExitReasonTakeProfit),
		TotalTransactionCost:       account.TotalTransactionCost(),
		BacktestTradeStatisticsDto: account.TradeStatisticsDto(),
		BacktestRiskAdjustedReturnDto: equityCurve.RiskAdjustedReturnDto(
			backtestSimulationDomain.tradingDaysPerYear),
		BacktestBuyAndHoldBenchmarkDto: buyAndHold.ToDto(equityCurve.FinalEquity()),
	}
	// WinRate stays absent when nothing closed, so "no trades" is not reported as "every trade lost".
	if winRate, isApplicable := account.WinRate(); isApplicable {
		backtestSummaryDto.WinRate = &winRate
	}

	return BacktestResultDto{
		FillTiming:      string(backtestSimulationDomain.fillTiming.Value()),
		UsedCandleCount: len(backtestSimulationDomain.inputKCandles),
		Summary:         backtestSummaryDto,
		ClosedTrades:    account.ClosedTradeDtos(),
		EquityCurve:     equityCurve.PointDtos(),
	}
}

// BacktestAccountDomain holds a replay's free cash, at most one open position (by shape, not by check) and the finished round trips.
type BacktestAccountDomain struct {
	positionTerms     position.BacktestPositionTermsDomain
	availableCash     decimal.Decimal
	openPosition      position.BacktestPositionDomain
	hasOpenPosition   bool
	positionOpenCount int
	closedTrades      []position.ClosedTradeVo
}

func NewBacktestAccountDomain(
	initialCapital decimal.Decimal,
	positionTerms position.BacktestPositionTermsDomain,
) *BacktestAccountDomain {
	return &BacktestAccountDomain{
		positionTerms: positionTerms,
		availableCash: initialCapital,
		closedTrades:  make([]position.ClosedTradeVo, 0),
	}
}

// ApplyExitLevels closes the open position if this candle reached its stop or target, and is a no-op without distances.
// It runs before the candle's signal, so an entry candle cannot stop itself out and a stopped-out candle still hears its signal.
func (backtestAccountDomain *BacktestAccountDomain) ApplyExitLevels(
	kCandle kcandle.KCandleVo, candleTime time.Time,
) {
	if !backtestAccountDomain.hasOpenPosition {
		return
	}

	closedTrade, isExited := backtestAccountDomain.openPosition.ExitOn(kCandle, candleTime)
	if !isExited {
		return
	}

	backtestAccountDomain.settleOpenPosition(closedTrade)
}

// Apply carries out one candle's target position (see SignalDomain.TargetPosition) at the fill price; asking for what is already held does nothing.
func (backtestAccountDomain *BacktestAccountDomain) Apply(
	signal position.SignalDomain, candleTime time.Time, fillPrice decimal.Decimal,
) {
	targetPosition := signal.TargetPosition()
	// An unchanged target must leave an open position alone, whereas a flat target closes it.
	if targetPosition == position.TargetPositionUnchanged {
		return
	}

	wantsPosition := targetPosition.WantsPosition()

	if backtestAccountDomain.hasOpenPosition {
		if wantsPosition {
			return
		}

		backtestAccountDomain.settleOpenPosition(
			backtestAccountDomain.openPosition.ClosedBySignalAt(candleTime, fillPrice))
	}

	if !wantsPosition {
		return
	}

	// An unaffordable opening is silently skipped; sizing, costs and exit levels all come from the position terms.
	openedPosition, isOpened := backtestAccountDomain.positionTerms.OpenFor(
		candleTime, fillPrice, backtestAccountDomain.availableCash)
	if !isOpened {
		return
	}

	// Stake and entry cost are withdrawn together; the terms already guaranteed both fit.
	backtestAccountDomain.availableCash = backtestAccountDomain.availableCash.
		Sub(openedPosition.Stake()).Sub(openedPosition.EntryCost())
	backtestAccountDomain.openPosition = openedPosition
	backtestAccountDomain.hasOpenPosition = true
	backtestAccountDomain.positionOpenCount++
}

// settleOpenPosition is shared by both exit paths so the cash return can never be forgotten in one of them.
func (backtestAccountDomain *BacktestAccountDomain) settleOpenPosition(
	closedTrade position.ClosedTradeVo,
) {
	backtestAccountDomain.closedTrades = append(
		backtestAccountDomain.closedTrades, closedTrade)
	backtestAccountDomain.availableCash = backtestAccountDomain.availableCash.
		Add(backtestAccountDomain.openPosition.CashReturnedFor(closedTrade))
	backtestAccountDomain.hasOpenPosition = false
}

// EquityAt values any open position as if closed at price.
func (backtestAccountDomain *BacktestAccountDomain) EquityAt(
	price decimal.Decimal,
) decimal.Decimal {
	if !backtestAccountDomain.hasOpenPosition {
		return backtestAccountDomain.availableCash
	}

	return backtestAccountDomain.availableCash.Add(
		backtestAccountDomain.openPosition.ValueAt(price))
}

// ClosedTradeDtos returns finished round trips earliest first, excluding any open position.
func (backtestAccountDomain *BacktestAccountDomain) ClosedTradeDtos() []position.ClosedTradeDto {
	closedTradeDtos := make([]position.ClosedTradeDto, 0, len(backtestAccountDomain.closedTrades))
	for _, closedTrade := range backtestAccountDomain.closedTrades {
		closedTradeDtos = append(closedTradeDtos, closedTrade.ToDto())
	}

	return closedTradeDtos
}

// ExitCountFor is derived from the trade list rather than a separate counter, so it can never disagree with it.
func (backtestAccountDomain *BacktestAccountDomain) ExitCountFor(
	exitReason position.TradeExitReasonVo,
) int {
	exitCount := 0
	for _, closedTrade := range backtestAccountDomain.closedTrades {
		if closedTrade.ExitReason == exitReason {
			exitCount++
		}
	}

	return exitCount
}

// TotalTransactionCost sums both charges on finished trades plus the already-paid entry charge of an open position, derived from the trade list.
func (backtestAccountDomain *BacktestAccountDomain) TotalTransactionCost() decimal.Decimal {
	totalTransactionCost := decimal.Zero
	for _, closedTrade := range backtestAccountDomain.closedTrades {
		totalTransactionCost = totalTransactionCost.
			Add(closedTrade.EntryCost).Add(closedTrade.ExitCost)
	}

	if backtestAccountDomain.hasOpenPosition {
		totalTransactionCost = totalTransactionCost.Add(
			backtestAccountDomain.openPosition.EntryCost())
	}

	return totalTransactionCost
}

// PositionOpenCount excludes openings skipped for lack of cash.
func (backtestAccountDomain *BacktestAccountDomain) PositionOpenCount() int {
	return backtestAccountDomain.positionOpenCount
}

// WinRate returns false when no trade has finished, so "nothing finished" is distinguishable from "every trade lost".
func (backtestAccountDomain *BacktestAccountDomain) WinRate() (float64, bool) {
	if len(backtestAccountDomain.closedTrades) == 0 {
		return 0, false
	}

	winCount := 0
	for _, closedTrade := range backtestAccountDomain.closedTrades {
		if closedTrade.IsWin() {
			winCount++
		}
	}

	return float64(winCount) / float64(len(backtestAccountDomain.closedTrades)), true
}

// TradeStatisticsDto summarises finished round trips only.
func (backtestAccountDomain *BacktestAccountDomain) TradeStatisticsDto() BacktestTradeStatisticsDto {
	outcomes := make([]position.TradeOutcomeVo, 0, len(backtestAccountDomain.closedTrades))
	for _, closedTrade := range backtestAccountDomain.closedTrades {
		outcomes = append(outcomes, closedTrade.ToOutcomeVo())
	}

	return NewBacktestTradeStatisticsDomain(outcomes).ToDto()
}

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
