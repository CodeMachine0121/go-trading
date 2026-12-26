package backtest

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/contractorderflow"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// minimumBacktestKCandleCount is two because a single candle gives a decision no later price to be judged at.
const minimumBacktestKCandleCount = 2

// backtestSpareBucketCount is the extra bucket a read reaches over, so the earliest bucket the limit may cut in half is never replayed.
const backtestSpareBucketCount = 1

// BacktestDomain validates what may be replayed; running the replay belongs to BacktestSimulationDomain.
type BacktestDomain struct {
	symbol         string
	interval       market.AggregationIntervalDomain
	parameters     strategyscript.StrategyScriptParametersDomain
	initialCapital decimal.Decimal
	positionTerms  position.BacktestPositionTermsDomain
	// dcaPlan is what replaces the single position when the replay accumulates.
	dcaPlan    DcaPlanDomain
	fillTiming BacktestFillTimingDomain
	segments   BacktestSegmentsDomain
	startTime  time.Time
	// endTime is the requested end, which only decides the months and deposit periods the stretch covers whole.
	endTime time.Time
	// readCutoff excludes the still-running last bucket: only buckets opened strictly before it are replayed.
	readCutoff time.Time
	// warmupBarCount is read before the stretch so indicators are settled on its first bar; those bars are never traded.
	warmupBarCount int
	// readAlignment, when set, moves the read start back to its bucket start so a coarser source's first bar is whole.
	readAlignment market.AggregationIntervalDomain
}

// effectiveEndTime treats a zero or future end as now, since the market cannot be read past the present.
func effectiveEndTime(declaredEndTime time.Time, now time.Time) time.Time {
	if declaredEndTime.IsZero() || declaredEndTime.After(now) {
		return now
	}

	return declaredEndTime
}

// NewBacktestDomain takes now as a parameter so validation stays deterministic.
func NewBacktestDomain(
	requestDto BacktestRequestDto, maxCandleCount int, now time.Time,
) (BacktestDomain, error) {
	tradingSymbol, symbolError := market.NewTradingSymbolDomain(requestDto.Symbol)
	if symbolError != nil {
		return BacktestDomain{}, fmt.Errorf("%w: %w", ErrBacktestValidation, symbolError)
	}

	// Spot-only is checked first because it refuses a different kind of replay entirely.
	if _, spotOnlyRefusal := position.NewSpotOnlyReplayDomain(
		requestDto.TradingMode, requestDto.Leverage,
		requestDto.MaintenanceMarginRate); spotOnlyRefusal != nil {
		refusedField := BacktestLeverageField
		if errors.Is(spotOnlyRefusal, position.ErrSpotOnlyTradingMode) {
			refusedField = BacktestTradingModeField
		}

		return BacktestDomain{}, BacktestValidationFailure(
			refusedField, spotOnlyRefusal.Error())
	}

	interval, intervalError := market.NewAggregationIntervalDomain(requestDto.AggregationInterval)
	if intervalError != nil {
		return BacktestDomain{}, fmt.Errorf("%w: %w", ErrBacktestValidation, intervalError)
	}

	dcaPlan, planError := NewDcaPlanDomain(requestDto.Execution)
	if planError != nil {
		return BacktestDomain{}, planError
	}
	requestDto, settleError := dcaPlan.Settle(requestDto)
	if settleError != nil {
		return BacktestDomain{}, settleError
	}

	if !dcaPlan.Accumulates() && !requestDto.InitialCapital.IsPositive() {
		return BacktestDomain{}, BacktestValidationFailure(
			BacktestInitialCapitalField, "初始資金必須大於零")
	}

	positionSizing, positionSizingError := position.NewPositionSizingDomain(
		requestDto.PositionSizingMode, requestDto.PositionSizingValue)
	if positionSizingError != nil {
		// Only a bad figure names a field; an unknown mode is answered by listing the valid modes.
		if position.PositionSizingFailureAboutFigure(positionSizingError) {
			return BacktestDomain{}, BacktestValidationFailure(
				BacktestPositionSizingValueField, positionSizingError.Error())
		}

		return BacktestDomain{}, fmt.Errorf(
			"%w: %w", ErrBacktestValidation, positionSizingError)
	}

	exitLevels, exitLevelsError := position.NewBacktestExitLevelsDomain(
		requestDto.StopLossPercentage, requestDto.TakeProfitPercentage)
	if exitLevelsError != nil {
		return BacktestDomain{}, BacktestValidationFailure(
			BacktestExitLevelsField, exitLevelsError.Error())
	}

	transactionCosts, transactionCostsError := position.NewBacktestTransactionCostsDomain(
		requestDto.EntryCostPercentage, requestDto.ExitCostPercentage)
	if transactionCostsError != nil {
		return BacktestDomain{}, BacktestValidationFailure(
			BacktestTransactionCostsField, transactionCostsError.Error())
	}

	slippage, slippageError := position.NewBacktestSlippageDomain(requestDto.SlippagePercentage)
	if slippageError != nil {
		return BacktestDomain{}, BacktestValidationFailure(
			BacktestSlippageField, slippageError.Error())
	}

	// A percentage whose entry cost is unaffordable would never open a trade, so refuse it on the sizing field rather than return an empty report.
	positionTerms := position.NewBacktestPositionTermsDomain(
		positionSizing, exitLevels, transactionCosts, slippage)

	if positionTerms.NeverOpensAnything() {
		return BacktestDomain{}, BacktestValidationFailure(
			BacktestPositionSizingValueField,
			"這個百分比連同它的進場成本付不起，每一次開倉都會被跳過，"+
				"這次重演一筆交易都不會有。要押滿請改用全押——它會自己留出手續費")
	}

	declaredParameters, parametersError := strategyscript.NewStrategyScriptParametersDomain(requestDto.Parameters)
	if parametersError != nil {
		return BacktestDomain{}, fmt.Errorf("%w: %w", ErrBacktestValidation, parametersError)
	}

	parameters, applyError := declaredParameters.Applying(requestDto.ParameterValues)
	if applyError != nil {
		return BacktestDomain{}, fmt.Errorf("%w: %w", ErrBacktestValidation, applyError)
	}

	fillTiming, fillTimingError := NewBacktestFillTimingDomain(requestDto.FillTiming)
	if fillTimingError != nil {
		return BacktestDomain{}, BacktestValidationFailure(BacktestFillTimingField, fillTimingError.Error())
	}

	startTime := requestDto.StartTime.UTC()
	endTime := effectiveEndTime(requestDto.EndTime, now)
	// The bucket the stretch ends in is still running, so it is excluded, matching the indicator calculation rule.
	readCutoff := interval.BucketStart(endTime)

	// An inverted stretch or one shorter than a bucket gets the same not-enough-candles refusal.
	if !readCutoff.After(startTime) {
		return BacktestDomain{}, notEnoughKCandlesForBacktest(0)
	}

	// The validation start is judged only once the stretch is known to be non-empty.
	segments, segmentsError := NewBacktestSegmentsDomain(requestDto.ValidationStartTime, startTime, endTime)
	if segmentsError != nil {
		return BacktestDomain{}, segmentsError
	}

	bucketCount := interval.BucketCount(startTime, readCutoff)
	if bucketCount > maxCandleCount {
		return BacktestDomain{}, BacktestValidationFailure(
			BacktestTimeRangeField,
			fmt.Sprintf("這一段以這個彙總刻度要用到 %d 根，超過一次重演可用的最大根數（最多 %d 根）",
				bucketCount, maxCandleCount))
	}

	warmupBarCount := parameters.MaximumLookbackCount()
	if warmupBarCount == 0 {
		warmupBarCount = max(requestDto.DefaultWarmupBarCount, 0)
	}

	return BacktestDomain{
		symbol:         tradingSymbol.Value(),
		interval:       interval,
		parameters:     parameters,
		initialCapital: requestDto.InitialCapital,
		positionTerms:  positionTerms,
		dcaPlan:        dcaPlan,
		fillTiming:     fillTiming,
		segments:       segments,
		startTime:      startTime,
		endTime:        endTime,
		readCutoff:     readCutoff,
		warmupBarCount: warmupBarCount,
	}, nil
}

// pacedBy keeps the default warm-up when no source declares one, as a single script does; mixed intervals start the read on a whole coarsest bar.
func (backtestDomain BacktestDomain) pacedBy(pace ReplayPaceDomain, maxCandleCount int) (BacktestDomain, error) {
	if pace.WarmupBarCount() > 0 {
		backtestDomain.warmupBarCount = pace.WarmupBarCount()
	}

	if !pace.MixesIntervals() {
		return backtestDomain, nil
	}

	if backtestDomain.warmupBarCount > maxCandleCount {
		return BacktestDomain{}, BacktestValidationFailure(BacktestSignalSourcesField, fmt.Sprintf(
			"較粗的信號來源要回看的行情，換成 %s 要 %d 根，超過一次重演可用的最大根數（最多 %d 根）——"+
				"請減少那個來源的回看根數，或縮短重演期間",
			backtestDomain.interval.Value(), backtestDomain.warmupBarCount, maxCandleCount))
	}

	backtestDomain.readAlignment = pace.CoarsestInterval()

	return backtestDomain, nil
}

func (backtestDomain BacktestDomain) readStart() time.Time {
	readStart := backtestDomain.startTime
	if backtestDomain.warmupBarCount > 0 {
		readStart = backtestDomain.interval.BucketStart(backtestDomain.startTime).Add(
			-time.Duration(backtestDomain.warmupBarCount) * backtestDomain.interval.Duration())
	}

	if backtestDomain.readAlignment.Duration() > 0 {
		return backtestDomain.readAlignment.BucketStart(readStart)
	}

	return readStart
}

// isFinishedBy ignores the front edge because the read starts on a coarsest bucket edge.
func (backtestDomain BacktestDomain) isFinishedBy(interval market.AggregationIntervalDomain, bucketOpenTime time.Time) bool {
	return !bucketOpenTime.Add(interval.Duration()).After(backtestDomain.readCutoff)
}

// FinishedCandlesAt aggregates the read candles into another interval, keeping only finished buckets.
func (backtestDomain BacktestDomain) FinishedCandlesAt(
	interval market.AggregationIntervalDomain, kCandles []kcandle.KCandle,
) []kcandle.KCandleVo {
	buckets := kcandle.NewKCandleSeriesDomain(backtestDomain.symbol, interval, kCandles).Buckets()

	finishedKCandleVos := make([]kcandle.KCandleVo, 0, len(buckets))
	for _, bucket := range buckets {
		if backtestDomain.isFinishedBy(interval, bucket.OpenTime()) {
			finishedKCandleVos = append(finishedKCandleVos, bucket.ToVo())
		}
	}

	return finishedKCandleVos
}

func (backtestDomain BacktestDomain) tradeStartIndex(barOpenTimes []time.Time) int {
	tradeStart := backtestDomain.interval.BucketStart(backtestDomain.startTime)
	for barIndex, barOpenTime := range barOpenTimes {
		if !barOpenTime.Before(tradeStart) {
			return barIndex
		}
	}

	return len(barOpenTimes)
}

func (backtestDomain BacktestDomain) Symbol() string {
	return backtestDomain.symbol
}

func (backtestDomain BacktestDomain) Interval() market.AggregationIntervalDomain {
	return backtestDomain.interval
}

// Parameters already carry each declared parameter's resolved value.
// RequireSpotParameters refuses an order flow declaration on a spot replay, whose bars carry no footprint; contract replays never ask.
func (backtestDomain BacktestDomain) RequireSpotParameters() error {
	if kindError := backtestDomain.parameters.RequireMarketDataKind(
		market.NewSpotMarketDataKindDomain()); kindError != nil {
		return fmt.Errorf("%w: %w", ErrBacktestValidation, kindError)
	}

	return nil
}

func (backtestDomain BacktestDomain) Parameters() strategyscript.StrategyScriptParametersDomain {
	return backtestDomain.parameters
}

// ResultType is always the signal kind, since a replay acts on an opinion per candle.
func (backtestDomain BacktestDomain) ResultType() strategyscript.IndicatorResultTypeDomain {
	return strategyscript.NewSignalIndicatorResultTypeDomain()
}

// KCandleQuery reads from the warm-up up to and including the cut-off (one harmless extra candle); the replay itself excludes it.
func (backtestDomain BacktestDomain) KCandleQuery() kcandle.KCandleQueryDomain {
	return kcandle.NewKCandleStretchQueryDomain(backtestDomain.symbol, backtestDomain.readStart(), backtestDomain.readCutoff)
}

// requireOrderFlowReach refuses a replay whose whole stretch, warm-up included, spans more days of order flow than one run may hold, so it is refused when submitted rather than after it was queued; a script declaring no price step is never refused.
func (backtestDomain BacktestDomain) requireOrderFlowReach(parameters strategyscript.StrategyScriptParametersDomain) error {
	priceStep, declaresOrderFlow := parameters.OrderFlowPriceStep()
	if !declaresOrderFlow {
		return nil
	}

	if _, reachError := contractorderflow.NewOrderFlowReachDomain(backtestDomain.symbol, priceStep, backtestDomain.interval.Duration(),
		backtestDomain.readStart(), backtestDomain.readCutoff); reachError != nil {
		return fmt.Errorf("%w: %w", ErrBacktestValidation, reachError)
	}

	return nil
}

// SourceCandleLimit allows one spare bucket so the read is never cut short yet stays bounded.
func (backtestDomain BacktestDomain) SourceCandleLimit() int {
	return backtestDomain.interval.SourceCandleCount(
		backtestDomain.interval.BucketCount(backtestDomain.readStart(), backtestDomain.readCutoff) +
			backtestSpareBucketCount)
}

// ReplayedCandles drops what KCandleQuery reads beyond the replay, so nothing measured across the candles is swayed by one that is never replayed.
func (backtestDomain BacktestDomain) ReplayedCandles(kCandles []kcandle.KCandle) []kcandle.KCandle {
	replayedKCandles := make([]kcandle.KCandle, 0, len(kCandles))
	for _, kCandle := range kCandles {
		if kCandle.OpenTime.Before(backtestDomain.readCutoff) {
			replayedKCandles = append(replayedKCandles, kCandle)
		}
	}

	return replayedKCandles
}

// SelectInputCandles aggregates into finished buckets, oldest first, refusing fewer than two.
func (backtestDomain BacktestDomain) SelectInputCandles(
	kCandles []kcandle.KCandle,
) ([]kcandle.KCandleVo, error) {
	buckets := kcandle.NewKCandleSeriesDomain(
		backtestDomain.symbol, backtestDomain.interval, kCandles).Buckets()

	inputKCandleVos := make([]kcandle.KCandleVo, 0, len(buckets))
	for _, bucket := range buckets {
		if !bucket.OpenTime().Before(backtestDomain.readCutoff) {
			continue
		}

		inputKCandleVos = append(inputKCandleVos, bucket.ToVo())
	}

	tradedKCandleVos := inputKCandleVos[backtestDomain.tradeStartIndex(backtestDomain.openTimesOf(inputKCandleVos)):]
	if len(tradedKCandleVos) < minimumBacktestKCandleCount {
		return nil, notEnoughKCandlesForBacktest(len(tradedKCandleVos))
	}

	// Refuse a split lacking a bar on either side before any script runs.
	if _, splitError := backtestDomain.splitIndexOf(tradedKCandleVos); splitError != nil {
		return nil, splitError
	}

	return inputKCandleVos, nil
}

// splitIndexOf returns the full length for an unsplit replay.
func (backtestDomain BacktestDomain) splitIndexOf(tradedKCandles []kcandle.KCandleVo) (int, error) {
	if !backtestDomain.segments.IsSplit() {
		return len(tradedKCandles), nil
	}

	return backtestDomain.segments.SplitIndex(backtestDomain.openTimesOf(tradedKCandles))
}

func (backtestDomain BacktestDomain) openTimesOf(kCandles []kcandle.KCandleVo) []time.Time {
	openTimes := make([]time.Time, 0, len(kCandles))
	for _, kCandle := range kCandles {
		openTimes = append(openTimes, time.Unix(kCandle.OpenTimeUnixSeconds, 0).UTC())
	}

	return openTimes
}

// ReadyToReplay brings the request together with what was read for it; see ReplayOver for what each part means.
func (backtestDomain BacktestDomain) ReadyToReplay(
	inputKCandles []kcandle.KCandleVo, signals []position.SignalDomain, conflictedFlags []bool, market market.MarketDomain,
) BacktestReplayDomain {
	return BacktestReplayDomain{
		backtest:        backtestDomain,
		inputKCandles:   inputKCandles,
		signals:         signals,
		conflictedFlags: conflictedFlags,
		market:          market,
	}
}

func (backtestDomain BacktestDomain) depositCalendarOver(
	openTimes []time.Time, market market.MarketDomain,
) DepositPeriodCalendarDomain {
	return NewDepositPeriodCalendarDomain(
		backtestDomain.dcaPlan, market, openTimes, backtestDomain.startTime, backtestDomain.endTime)
}

// ReplayOver replays the whole stretch and, when split, each part again from the initial capital, using the same signals throughout.
// conflictedFlags marks candles where both of a trading strategy's trees held; strategy script replays pass nil.
// market supplies the trading days per year, so each part annualises its own risk-adjusted returns the same way.
func (backtestDomain BacktestDomain) ReplayOver(
	inputKCandles []kcandle.KCandleVo, signals []position.SignalDomain, conflictedFlags []bool, market market.MarketDomain,
) BacktestResultDto {
	if conflictedFlags == nil {
		conflictedFlags = make([]bool, len(inputKCandles))
	}

	// The warm-up bars shaped the signals but are never traded, so the report starts at the stretch.
	tradeStartIndex := backtestDomain.tradeStartIndex(backtestDomain.openTimesOf(inputKCandles))
	inputKCandles = inputKCandles[tradeStartIndex:]
	signals = signals[tradeStartIndex:]
	conflictedFlags = conflictedFlags[tradeStartIndex:]

	replayed := func(
		partKCandles []kcandle.KCandleVo, partSignals []position.SignalDomain, partConflictedFlags []bool,
	) BacktestResultDto {
		simulate := NewBacktestSimulationDomain(
			backtestDomain.initialCapital,
			backtestDomain.positionTerms,
			backtestDomain.fillTiming,
			partKCandles,
			partSignals,
			market.TradingDaysPerYear()).ToDto
		if backtestDomain.dcaPlan.Accumulates() {
			simulate = NewDcaSimulationDomain(
				backtestDomain.symbol,
				backtestDomain.dcaPlan,
				backtestDomain.positionTerms,
				backtestDomain.fillTiming,
				backtestDomain.depositCalendarOver(backtestDomain.openTimesOf(partKCandles), market),
				partKCandles,
				partSignals,
				market.TradingDaysPerYear()).ToDto
		}
		backtestResultDto := simulate()

		backtestResultDto.Symbol = backtestDomain.symbol
		backtestResultDto.Interval = string(backtestDomain.interval.Value())
		backtestResultDto.StartTime = backtestResultDto.EquityCurve[0].OpenTime
		backtestResultDto.EndTime =
			backtestResultDto.EquityCurve[len(backtestResultDto.EquityCurve)-1].OpenTime
		for _, isConflicted := range partConflictedFlags {
			if isConflicted {
				backtestResultDto.Summary.ConflictedCandleCount++
			}
		}

		return backtestResultDto
	}

	wholeResultDto := replayed(inputKCandles, signals, conflictedFlags)
	if !backtestDomain.segments.IsSplit() {
		return wholeResultDto
	}

	// Already checked in SelectInputCandles; if it fails anyway, the whole replay still stands.
	splitIndex, splitError := backtestDomain.splitIndexOf(inputKCandles)
	if splitError != nil {
		return wholeResultDto
	}

	inSampleResultDto := replayed(
		inputKCandles[:splitIndex], signals[:splitIndex], conflictedFlags[:splitIndex])
	validationResultDto := replayed(
		inputKCandles[splitIndex:], signals[splitIndex:], conflictedFlags[splitIndex:])
	wholeResultDto.ValidationStartTime = backtestDomain.segments.ValidationStartTime()
	wholeResultDto.InSample = &inSampleResultDto
	wholeResultDto.Validation = &validationResultDto

	return wholeResultDto
}

// ErrBacktestValidation marks a replay request the caller must fix; knob mismatches and script failures keep their own sentinels.
var ErrBacktestValidation = errors.New("backtest validation failed")

// Field names a refusal can point at; callers translate them into their own UI labels.
const (
	// BacktestTimeRangeField covers both moments and the aggregation interval.
	BacktestTimeRangeField           = "timeRange"
	BacktestInitialCapitalField      = "initialCapital"
	BacktestPositionSizingValueField = "positionSizingValue"
	BacktestTradingModeField         = "tradingMode"
	// BacktestExitLevelsField covers both exit distances; the message says which.
	BacktestExitLevelsField = "exitLevels"
	// BacktestTransactionCostsField covers both cost rates; the message says which.
	BacktestTransactionCostsField = "transactionCosts"
	// BacktestLeverageField covers the multiplier and maintenance margin rate; the message says which.
	BacktestLeverageField      = "leverage"
	BacktestSignalSourcesField = "signalSources"
	// BacktestSlippageField is how far every replay fill lands on the wrong side of its price.
	BacktestSlippageField = "slippage"
	// BacktestMaintenanceMarginRateField marks a rate the caller supplied, which only the symbol's ladder may set.
	BacktestMaintenanceMarginRateField = "maintenanceMarginRate"
	BacktestFillTimingField            = "fillTiming"
	BacktestValidationStartTimeField   = "validationStartTime"

	BacktestExecutionModeField            = "executionMode"
	BacktestAllowScaleInField             = "allowScaleIn"
	BacktestRecurringDepositField         = "recurringDeposit"
	BacktestRecurringDepositAmountField   = "recurringDeposit.amount"
	BacktestRecurringDepositIntervalField = "recurringDeposit.interval"
	BacktestRecurringDepositDayField      = "recurringDeposit.depositDay"
	BacktestForceDeployDaysBeforeEndField = "recurringDeposit.forceDeployDaysBeforeEnd"
	BacktestOrderSizingField              = "orderSizing"
	BacktestOrderSizingModeField          = "orderSizing.mode"
	BacktestOrderSizingValueField         = "orderSizing.value"
	BacktestPortfolioSymbolsField         = "portfolio.symbols"
	BacktestPortfolioWeightsField         = "portfolio.weights"
	BacktestParameterSweepField           = "parameterSweep"
	BacktestWalkForwardValidationField    = "walkForwardValidation"
)

// BacktestFieldName extracts the field a refusal is about, so callers never match on message text.
func BacktestFieldName(err error) (string, bool) {
	var fieldError *backtestFieldError
	if !errors.As(err, &fieldError) {
		return "", false
	}

	return fieldError.field, true
}

func BacktestValidationFailure(field string, reason string) error {
	return &backtestFieldError{field: field, reason: reason}
}

type backtestFieldError struct {
	field  string
	reason string
}

func (fieldError *backtestFieldError) Error() string {
	return fmt.Sprintf("%v: %s", ErrBacktestValidation, fieldError.reason)
}

func (fieldError *backtestFieldError) Unwrap() error {
	return ErrBacktestValidation
}

// notEnoughKCandlesForBacktest is the single refusal for any stretch too short to replay.
func notEnoughKCandlesForBacktest(availableKCandleCount int) error {
	return BacktestValidationFailure(BacktestTimeRangeField, fmt.Sprintf(
		"這段期間湊不出足夠的 K 線，目前湊得出 %d 根，至少需要 %d 根",
		availableKCandleCount, minimumBacktestKCandleCount))
}

// ErrBacktestTimeAllowanceSpent marks a replay that exceeded its run-time allowance; partial results are never returned.
var ErrBacktestTimeAllowanceSpent = errors.New("backtest time allowance spent")

func BacktestTimeAllowanceSpent(allowance time.Duration) error {
	return fmt.Errorf("%w: 重演在 %s 秒內沒跑完，已中止——請縮短期間，或改用粗一點的彙總刻度",
		ErrBacktestTimeAllowanceSpent, strconv.FormatFloat(allowance.Seconds(), 'f', -1, 64))
}

// errReplayTimeAllowanceSpent tells the replay's own allowance running out apart from the caller giving up.
var errReplayTimeAllowanceSpent = errors.New("replay time allowance spent")

// ReplayAllowanceDomain is the time one whole replay may take, reading plus every script run; zero leaves only the caller's context to bound it.
type ReplayAllowanceDomain struct {
	duration time.Duration
}

func NewReplayAllowanceDomain(duration time.Duration) ReplayAllowanceDomain {
	return ReplayAllowanceDomain{duration: max(duration, 0)}
}

func (replayAllowanceDomain ReplayAllowanceDomain) Bound(
	executionContext context.Context,
) (context.Context, context.CancelFunc) {
	if replayAllowanceDomain.duration == 0 {
		return context.WithCancel(executionContext)
	}

	return context.WithTimeoutCause(executionContext, replayAllowanceDomain.duration, errReplayTimeAllowanceSpent)
}

// RefusalFor names the allowance first, even when it ran out while the replay waited for a compartment.
func (replayAllowanceDomain ReplayAllowanceDomain) RefusalFor(replayContext context.Context, executionError error) error {
	if errors.Is(context.Cause(replayContext), errReplayTimeAllowanceSpent) {
		return BacktestTimeAllowanceSpent(replayAllowanceDomain.duration)
	}

	return executionError
}
