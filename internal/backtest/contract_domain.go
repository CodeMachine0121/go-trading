package backtest

import (
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// smallestBacktestLeverage borrows nothing.
var smallestBacktestLeverage = decimal.NewFromInt(1)

// ContractBacktestDomain validates a contract replay; everything shared with spot is validated by BacktestDomain so both give identical messages, and only leverage, trading mode and venue rules are read here.
type ContractBacktestDomain struct {
	backtest      BacktestDomain
	tradingMode   position.ContractTradingModeDomain
	positionTerms position.ContractPositionTermsDomain
	tradingRules  position.ContractTradingRulesDomain
}

func NewContractBacktestDomain(
	requestDto ContractBacktestRequestDto,
	tradingRules position.ContractTradingRulesDomain,
	maxCandleCount int,
	now time.Time,
) (ContractBacktestDomain, error) {
	if _, executionRefusal := NewContractReplayExecutionDomain(
		requestDto.Execution, requestDto.Portfolio); executionRefusal != nil {
		return ContractBacktestDomain{}, executionRefusal
	}

	backtestDomain, backtestError := NewBacktestDomain(requestDto.ToBacktestRequestDto(), maxCandleCount, now)
	if backtestError != nil {
		return ContractBacktestDomain{}, backtestError
	}

	if reachError := backtestDomain.checkOrderFlowReach(backtestDomain.Parameters()); reachError != nil {
		return ContractBacktestDomain{}, reachError
	}

	if !requestDto.MaintenanceMarginRate.IsZero() {
		return ContractBacktestDomain{}, BacktestValidationFailure(BacktestMaintenanceMarginRateField,
			"維持保證金率由這個合約標的的分級決定，重演時不能另外指定")
	}

	tradingMode, tradingModeError := position.NewContractTradingModeDomain(requestDto.TradingMode)
	if tradingModeError != nil {
		return ContractBacktestDomain{}, BacktestValidationFailure(
			BacktestTradingModeField, tradingModeError.Error())
	}

	leverage := requestDto.Leverage
	if leverage.IsZero() {
		leverage = smallestBacktestLeverage
	}
	if leverage.LessThan(smallestBacktestLeverage) {
		return ContractBacktestDomain{}, BacktestValidationFailure(
			BacktestLeverageField, position.ErrLeverageMultiplierBelowOne.Error())
	}
	if maximumLeverage, isLimited := tradingRules.MaximumLeverage(); isLimited &&
		leverage.GreaterThan(decimal.NewFromInt(int64(maximumLeverage))) {
		return ContractBacktestDomain{}, BacktestValidationFailure(BacktestLeverageField, fmt.Sprintf(
			"這個合約標的最高只能開 %d 倍槓桿", maximumLeverage))
	}

	positionTerms := position.NewContractPositionTermsDomain(backtestDomain.positionTerms, leverage, tradingRules)
	if positionTerms.NeverOpensAnything() {
		return ContractBacktestDomain{}, BacktestValidationFailure(
			BacktestPositionSizingValueField,
			"這個百分比連同它照名目收的進場成本付不起，每一次開倉都會被跳過，"+
				"這次重演一筆交易都不會有。要押滿請改用全押——它會自己留出手續費")
	}

	return ContractBacktestDomain{
		backtest:      backtestDomain,
		tradingMode:   tradingMode,
		positionTerms: positionTerms,
		tradingRules:  tradingRules,
	}, nil
}

func (c ContractBacktestDomain) Symbol() string {
	return c.backtest.Symbol()
}

func (c ContractBacktestDomain) Parameters() strategyscript.StrategyScriptParametersDomain {
	return c.backtest.Parameters()
}

func (c ContractBacktestDomain) ResultType() strategyscript.IndicatorResultTypeDomain {
	return c.backtest.ResultType()
}

// KCandleQuery is the same stretch a spot replay of the request would read.
func (c ContractBacktestDomain) KCandleQuery() kcandle.KCandleQueryDomain {
	return c.backtest.KCandleQuery()
}

func (c ContractBacktestDomain) SourceCandleLimit() int {
	return c.backtest.SourceCandleLimit()
}

// SelectInput merges contract K candles into finished bars, earliest first, returning the alignment for funding and positioning; fewer than two bars is refused.
func (c ContractBacktestDomain) SelectInput(
	contractKCandles []contractkcandle.ContractKCandle,
) (indicator.ContractKCandleAlignmentDomain, error) {
	mergedBuckets := contractkcandle.NewContractKCandleSeriesDomain(
		c.backtest.symbol,
		c.backtest.interval,
		contractKCandles,
	).ToDto().KCandles

	finishedBuckets := make([]contractkcandle.ContractKCandleDto, 0, len(mergedBuckets))
	for _, bucket := range mergedBuckets {
		if bucket.OpenTime.Before(c.backtest.readCutoff) {
			finishedBuckets = append(finishedBuckets, bucket)
		}
	}

	tradedBuckets := finishedBuckets[c.tradeStartIndex(finishedBuckets):]
	if len(tradedBuckets) < minimumBacktestKCandleCount {
		return indicator.ContractKCandleAlignmentDomain{}, notEnoughKCandlesForBacktest(len(tradedBuckets))
	}

	// Refuse a split lacking a bar on either side before any script runs.
	if _, splitError := c.splitIndexOf(tradedBuckets); splitError != nil {
		return indicator.ContractKCandleAlignmentDomain{}, splitError
	}

	return indicator.NewContractKCandleAlignmentDomain(c.backtest.interval, finishedBuckets), nil
}

// FinishedAlignmentAt merges the read contract K candles into another interval, keeping only finished buckets.
func (c ContractBacktestDomain) FinishedAlignmentAt(
	interval market.AggregationIntervalDomain, contractKCandles []contractkcandle.ContractKCandle,
) (indicator.ContractKCandleAlignmentDomain, bool) {
	mergedBuckets := contractkcandle.NewContractKCandleSeriesDomain(
		c.backtest.symbol, interval, contractKCandles).ToDto().KCandles

	finishedBuckets := make([]contractkcandle.ContractKCandleDto, 0, len(mergedBuckets))
	for _, bucket := range mergedBuckets {
		if c.backtest.isFinishedBy(interval, bucket.OpenTime) {
			finishedBuckets = append(finishedBuckets, bucket)
		}
	}

	if len(finishedBuckets) == 0 {
		return indicator.ContractKCandleAlignmentDomain{}, false
	}

	return indicator.NewContractKCandleAlignmentDomain(interval, finishedBuckets), true
}

func (c ContractBacktestDomain) tradeStartIndex(buckets []contractkcandle.ContractKCandleDto) int {
	return c.backtest.tradeStartIndex(c.openTimesOf(buckets))
}

// splitIndexOf returns the full length for an unsplit replay.
func (c ContractBacktestDomain) splitIndexOf(tradedBuckets []contractkcandle.ContractKCandleDto) (int, error) {
	if !c.backtest.segments.IsSplit() {
		return len(tradedBuckets), nil
	}

	return c.backtest.segments.SplitIndex(c.openTimesOf(tradedBuckets))
}

func (c ContractBacktestDomain) openTimesOf(buckets []contractkcandle.ContractKCandleDto) []time.Time {
	openTimes := make([]time.Time, 0, len(buckets))
	for _, bucket := range buckets {
		openTimes = append(openTimes, bucket.OpenTime.UTC())
	}

	return openTimes
}

// ReplayOver replays the bars with funding settlements and, when split, each part again from the initial capital and flat.
// conflictedFlags marks bars where both of a trading strategy's trees held; strategy script replays pass nil.
func (c ContractBacktestDomain) ReplayOver(
	alignment indicator.ContractKCandleAlignmentDomain,
	signals []position.SignalDomain,
	settlements []contractmarketdata.ContractFundingRateSettlement,
	conflictedFlags []bool,
) ContractBacktestResultDto {
	buckets := alignment.Buckets()
	if conflictedFlags == nil {
		conflictedFlags = make([]bool, len(buckets))
	}

	// The warm-up bars shaped the signals but are never traded, so the report starts at the stretch.
	tradeStartIndex := c.tradeStartIndex(buckets)
	buckets = buckets[tradeStartIndex:]
	signals = signals[tradeStartIndex:]
	conflictedFlags = conflictedFlags[tradeStartIndex:]

	replayed := func(
		partBuckets []contractkcandle.ContractKCandleDto, partSignals []position.SignalDomain, partConflictedFlags []bool,
	) ContractBacktestResultDto {
		resultDto := NewContractBacktestSimulationDomain(
			c, partBuckets, partSignals, settlements).ToDto()

		resultDto.Symbol = c.backtest.symbol
		resultDto.Interval = string(c.backtest.interval.Value())
		for _, isConflicted := range partConflictedFlags {
			if isConflicted {
				resultDto.Summary.ConflictedCandleCount++
			}
		}

		return resultDto
	}

	wholeResultDto := replayed(buckets, signals, conflictedFlags)
	if !c.backtest.segments.IsSplit() {
		return wholeResultDto
	}

	// Already checked in SelectInput; if it fails anyway, the whole replay still stands.
	splitIndex, splitError := c.splitIndexOf(buckets)
	if splitError != nil {
		return wholeResultDto
	}

	inSampleResultDto := replayed(buckets[:splitIndex], signals[:splitIndex], conflictedFlags[:splitIndex])
	validationResultDto := replayed(buckets[splitIndex:], signals[splitIndex:], conflictedFlags[splitIndex:])
	wholeResultDto.ValidationStartTime = c.backtest.segments.ValidationStartTime()
	wholeResultDto.InSample = &inSampleResultDto
	wholeResultDto.Validation = &validationResultDto

	return wholeResultDto
}

// ContractReplayExecutionDomain is a gate that refuses spot-only ways of spending money on a contract replay; it carries no state.
type ContractReplayExecutionDomain struct{}

// NewContractReplayExecutionDomain refuses any such declaration, the single-position default included, rather than reporting a replay that ignored it.
func NewContractReplayExecutionDomain(
	execution BacktestExecutionDto, portfolio *BacktestPortfolioDto,
) (ContractReplayExecutionDomain, error) {
	refusedField := ""
	switch {
	case execution.ExecutionMode != "":
		refusedField = BacktestExecutionModeField
	case execution.AllowScaleIn != nil:
		refusedField = BacktestAllowScaleInField
	case execution.RecurringDeposit != nil:
		refusedField = BacktestRecurringDepositField
	case execution.OrderSizing != nil:
		refusedField = BacktestOrderSizingField
	case portfolio != nil:
		refusedField = BacktestPortfolioSymbolsField
	default:
		return ContractReplayExecutionDomain{}, nil
	}

	return ContractReplayExecutionDomain{}, BacktestValidationFailure(
		refusedField, "只有現貨回測支援執行模式、定期定額累積與投資組合，合約回測不能帶")
}
