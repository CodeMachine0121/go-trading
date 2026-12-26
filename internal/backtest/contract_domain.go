package backtest

import (
	"fmt"
	"slices"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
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

	if reachError := backtestDomain.requireOrderFlowReach(backtestDomain.Parameters()); reachError != nil {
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

func (contractBacktestDomain ContractBacktestDomain) Symbol() string {
	return contractBacktestDomain.backtest.Symbol()
}

func (contractBacktestDomain ContractBacktestDomain) Parameters() strategyscript.StrategyScriptParametersDomain {
	return contractBacktestDomain.backtest.Parameters()
}

func (contractBacktestDomain ContractBacktestDomain) ResultType() strategyscript.IndicatorResultTypeDomain {
	return contractBacktestDomain.backtest.ResultType()
}

// KCandleQuery is the same stretch a spot replay of the request would read.
func (contractBacktestDomain ContractBacktestDomain) KCandleQuery() kcandle.KCandleQueryDomain {
	return contractBacktestDomain.backtest.KCandleQuery()
}

func (contractBacktestDomain ContractBacktestDomain) SourceCandleLimit() int {
	return contractBacktestDomain.backtest.SourceCandleLimit()
}

// SelectInput merges contract K candles into finished bars, earliest first, returning the alignment for funding and positioning; fewer than two bars is refused.
func (contractBacktestDomain ContractBacktestDomain) SelectInput(
	kCandleContracts []contractkcandle.KCandleContract,
) (indicator.ContractKCandleAlignmentDomain, error) {
	mergedBuckets := contractkcandle.NewKCandleContractSeriesDomain(
		contractBacktestDomain.backtest.symbol,
		contractBacktestDomain.backtest.interval,
		kCandleContracts,
	).ToDto().KCandles

	finishedBuckets := make([]contractkcandle.KCandleContractDto, 0, len(mergedBuckets))
	for _, bucket := range mergedBuckets {
		if bucket.OpenTime.Before(contractBacktestDomain.backtest.readCutoff) {
			finishedBuckets = append(finishedBuckets, bucket)
		}
	}

	tradedBuckets := finishedBuckets[contractBacktestDomain.tradeStartIndex(finishedBuckets):]
	if len(tradedBuckets) < minimumBacktestKCandleCount {
		return indicator.ContractKCandleAlignmentDomain{}, notEnoughKCandlesForBacktest(len(tradedBuckets))
	}

	// Refuse a split lacking a bar on either side before any script runs.
	if _, splitError := contractBacktestDomain.splitIndexOf(tradedBuckets); splitError != nil {
		return indicator.ContractKCandleAlignmentDomain{}, splitError
	}

	return indicator.NewContractKCandleAlignmentDomain(contractBacktestDomain.backtest.interval, finishedBuckets), nil
}

// FinishedAlignmentAt merges the read contract K candles into another interval, keeping only finished buckets.
func (contractBacktestDomain ContractBacktestDomain) FinishedAlignmentAt(
	interval market.AggregationIntervalDomain, kCandleContracts []contractkcandle.KCandleContract,
) (indicator.ContractKCandleAlignmentDomain, bool) {
	mergedBuckets := contractkcandle.NewKCandleContractSeriesDomain(
		contractBacktestDomain.backtest.symbol, interval, kCandleContracts).ToDto().KCandles

	finishedBuckets := make([]contractkcandle.KCandleContractDto, 0, len(mergedBuckets))
	for _, bucket := range mergedBuckets {
		if contractBacktestDomain.backtest.isFinishedBy(interval, bucket.OpenTime) {
			finishedBuckets = append(finishedBuckets, bucket)
		}
	}

	if len(finishedBuckets) == 0 {
		return indicator.ContractKCandleAlignmentDomain{}, false
	}

	return indicator.NewContractKCandleAlignmentDomain(interval, finishedBuckets), true
}

func (contractBacktestDomain ContractBacktestDomain) tradeStartIndex(buckets []contractkcandle.KCandleContractDto) int {
	return contractBacktestDomain.backtest.tradeStartIndex(contractBacktestDomain.openTimesOf(buckets))
}

// splitIndexOf returns the full length for an unsplit replay.
func (contractBacktestDomain ContractBacktestDomain) splitIndexOf(tradedBuckets []contractkcandle.KCandleContractDto) (int, error) {
	if !contractBacktestDomain.backtest.segments.IsSplit() {
		return len(tradedBuckets), nil
	}

	return contractBacktestDomain.backtest.segments.SplitIndex(contractBacktestDomain.openTimesOf(tradedBuckets))
}

func (contractBacktestDomain ContractBacktestDomain) openTimesOf(buckets []contractkcandle.KCandleContractDto) []time.Time {
	openTimes := make([]time.Time, 0, len(buckets))
	for _, bucket := range buckets {
		openTimes = append(openTimes, bucket.OpenTime.UTC())
	}

	return openTimes
}

// ReplayOver replays the bars with funding settlements and, when split, each part again from the initial capital and flat.
// conflictedFlags marks bars where both of a trading strategy's trees held; strategy script replays pass nil.
func (contractBacktestDomain ContractBacktestDomain) ReplayOver(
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
	tradeStartIndex := contractBacktestDomain.tradeStartIndex(buckets)
	buckets = buckets[tradeStartIndex:]
	signals = signals[tradeStartIndex:]
	conflictedFlags = conflictedFlags[tradeStartIndex:]

	replayed := func(
		partBuckets []contractkcandle.KCandleContractDto, partSignals []position.SignalDomain, partConflictedFlags []bool,
	) ContractBacktestResultDto {
		resultDto := NewContractBacktestSimulationDomain(
			contractBacktestDomain.backtest.initialCapital,
			contractBacktestDomain.positionTerms,
			contractBacktestDomain.tradingMode,
			contractBacktestDomain.backtest.fillTiming,
			contractBacktestDomain.tradingRules,
			contractBacktestDomain.backtest.interval,
			partBuckets,
			partSignals,
			settlements,
		).ToDto()

		resultDto.Symbol = contractBacktestDomain.backtest.symbol
		resultDto.Interval = string(contractBacktestDomain.backtest.interval.Value())
		for _, isConflicted := range partConflictedFlags {
			if isConflicted {
				resultDto.Summary.ConflictedCandleCount++
			}
		}

		return resultDto
	}

	wholeResultDto := replayed(buckets, signals, conflictedFlags)
	if !contractBacktestDomain.backtest.segments.IsSplit() {
		return wholeResultDto
	}

	// Already checked in SelectInput; if it fails anyway, the whole replay still stands.
	splitIndex, splitError := contractBacktestDomain.splitIndexOf(buckets)
	if splitError != nil {
		return wholeResultDto
	}

	inSampleResultDto := replayed(buckets[:splitIndex], signals[:splitIndex], conflictedFlags[:splitIndex])
	validationResultDto := replayed(buckets[splitIndex:], signals[splitIndex:], conflictedFlags[splitIndex:])
	wholeResultDto.ValidationStartTime = contractBacktestDomain.backtest.segments.ValidationStartTime()
	wholeResultDto.InSample = &inSampleResultDto
	wholeResultDto.Validation = &validationResultDto

	return wholeResultDto
}

// ContractBacktestAccountDomain holds a contract replay's free cash, at most one isolated position, finished round trips and the count of openings the venue's rules blocked.
type ContractBacktestAccountDomain struct {
	positionTerms       position.ContractPositionTermsDomain
	availableCash       decimal.Decimal
	openPosition        position.ContractBacktestPositionDomain
	hasOpenPosition     bool
	positionOpenCount   int
	blockedOpeningCount int
	closedTrades        []position.ContractClosedTradeVo
}

func NewContractBacktestAccountDomain(
	initialCapital decimal.Decimal, positionTerms position.ContractPositionTermsDomain,
) *ContractBacktestAccountDomain {
	return &ContractBacktestAccountDomain{
		positionTerms: positionTerms,
		availableCash: initialCapital,
		closedTrades:  make([]position.ContractClosedTradeVo, 0),
	}
}

// SettleFundingWithin applies the bar's own settlements (from its open up to but excluding its close) to the position carried into it; a settlement without a mark price uses the bar's mark close.
func (accountDomain *ContractBacktestAccountDomain) SettleFundingWithin(
	bucket contractkcandle.KCandleContractDto, settlements []contractmarketdata.ContractFundingRateSettlement,
) {
	if !accountDomain.hasOpenPosition {
		return
	}

	for _, settlement := range settlements {
		markPrice := bucket.MarkClose
		if settlement.MarkPrice.Valid {
			markPrice = settlement.MarkPrice.Decimal
		}

		accountDomain.openPosition.SettleFunding(settlement.FundingRate, markPrice)
	}
}

// ApplyExitLevels closes the open position if the bar reached its stop, liquidation price or take profit.
func (accountDomain *ContractBacktestAccountDomain) ApplyExitLevels(
	bucket contractkcandle.KCandleContractDto, candleTime time.Time,
) {
	if !accountDomain.hasOpenPosition {
		return
	}

	closedTrade, isExited := accountDomain.openPosition.ExitOn(bucket, candleTime)
	if !isExited {
		return
	}

	accountDomain.settleOpenPosition(closedTrade)
}

// Apply keeps a position already facing the target way, otherwise closes it first and opens from the resulting cash, so an unaffordable reversal leaves the account flat.
func (accountDomain *ContractBacktestAccountDomain) Apply(
	targetPosition position.TargetPositionVo, candleTime time.Time, closePrice decimal.Decimal,
) {
	if targetPosition == position.TargetPositionUnchanged {
		return
	}

	targetDirection := position.PositionDirectionLong
	if targetPosition == position.TargetPositionShort {
		targetDirection = position.PositionDirectionShort
	}
	wantsPosition := targetPosition != position.TargetPositionFlat

	if accountDomain.hasOpenPosition {
		if wantsPosition && accountDomain.openPosition.Direction() == targetDirection {
			return
		}

		accountDomain.settleOpenPosition(
			accountDomain.openPosition.ClosedBySignalAt(candleTime, closePrice))
	}

	if !wantsPosition {
		return
	}

	openedPosition, openingOutcome := accountDomain.positionTerms.OpenFor(
		targetDirection, candleTime, closePrice, accountDomain.availableCash)
	if openingOutcome == position.ContractOpeningBlockedByTradingRules {
		accountDomain.blockedOpeningCount++
	}
	if openingOutcome != position.ContractOpeningOpened {
		return
	}

	accountDomain.availableCash = accountDomain.availableCash.
		Sub(openedPosition.OpeningMargin()).Sub(openedPosition.EntryCost())
	accountDomain.openPosition = openedPosition
	accountDomain.hasOpenPosition = true
	accountDomain.positionOpenCount++
}

// settleOpenPosition is shared by level exits and signal exits.
func (accountDomain *ContractBacktestAccountDomain) settleOpenPosition(
	closedTrade position.ContractClosedTradeVo,
) {
	accountDomain.closedTrades = append(accountDomain.closedTrades, closedTrade)
	accountDomain.availableCash = accountDomain.availableCash.
		Add(accountDomain.openPosition.CashReturnedFor(closedTrade))
	accountDomain.hasOpenPosition = false
}

func (accountDomain *ContractBacktestAccountDomain) EquityAt(price decimal.Decimal) decimal.Decimal {
	if !accountDomain.hasOpenPosition {
		return accountDomain.availableCash
	}

	return accountDomain.availableCash.Add(accountDomain.openPosition.ValueAt(price))
}

// OpenPositionEntryTime is when the position still held at the end was opened; false when nothing is held.
func (accountDomain *ContractBacktestAccountDomain) OpenPositionEntryTime() (time.Time, bool) {
	return accountDomain.openPosition.EntryTime(), accountDomain.hasOpenPosition
}

// ClosedTradeDtos returns finished round trips earliest first.
func (accountDomain *ContractBacktestAccountDomain) ClosedTradeDtos() []position.ContractClosedTradeDto {
	closedTradeDtos := make([]position.ContractClosedTradeDto, 0, len(accountDomain.closedTrades))
	for _, closedTrade := range accountDomain.closedTrades {
		closedTradeDtos = append(closedTradeDtos, closedTrade.ToDto())
	}

	return closedTradeDtos
}

// SummaryDto covers trade-derived figures only (equity, return and drawdown come from the curve), all counted from the trade list rather than running totals.
func (accountDomain *ContractBacktestAccountDomain) SummaryDto() ContractBacktestSummaryDto {
	summaryDto := ContractBacktestSummaryDto{
		PositionOpenCount:    accountDomain.positionOpenCount,
		BlockedOpeningCount:  accountDomain.blockedOpeningCount,
		TotalTransactionCost: decimal.Zero,
		TotalFundingFee:      decimal.Zero,
	}

	winCountByDirection := map[position.PositionDirectionVo]int{}
	outcomes := make([]position.TradeOutcomeVo, 0, len(accountDomain.closedTrades))
	for _, closedTrade := range accountDomain.closedTrades {
		outcomes = append(outcomes, closedTrade.ToOutcomeVo())
		summaryDto.TotalTransactionCost = summaryDto.TotalTransactionCost.
			Add(closedTrade.EntryCost).Add(closedTrade.ExitCost)
		summaryDto.TotalFundingFee = summaryDto.TotalFundingFee.Add(closedTrade.FundingFee)

		switch closedTrade.ExitReason {
		case position.TradeExitReasonStopLoss:
			summaryDto.StopLossExitCount++
		case position.TradeExitReasonTakeProfit:
			summaryDto.TakeProfitExitCount++
		case position.TradeExitReasonLiquidation:
			summaryDto.LiquidationExitCount++
		}

		if closedTrade.Direction == position.PositionDirectionShort {
			summaryDto.ShortTradeCount++
		} else {
			summaryDto.LongTradeCount++
		}
		if closedTrade.IsWin() {
			winCountByDirection[closedTrade.Direction]++
		}
	}

	if accountDomain.hasOpenPosition {
		summaryDto.TotalTransactionCost = summaryDto.TotalTransactionCost.
			Add(accountDomain.openPosition.EntryCost())
		summaryDto.TotalFundingFee = summaryDto.TotalFundingFee.
			Add(accountDomain.openPosition.FundingFeePaid())
	}

	summaryDto.BacktestTradeStatisticsDto = NewBacktestTradeStatisticsDomain(outcomes).ToDto()

	// A side with no finished trades has no win rate, so "no trades" is not read as "every trade lost".
	shareOf := func(winCount int, tradeCount int) *float64 {
		if tradeCount == 0 {
			return nil
		}

		share := float64(winCount) / float64(tradeCount)

		return &share
	}

	summaryDto.WinRate = shareOf(
		winCountByDirection[position.PositionDirectionLong]+winCountByDirection[position.PositionDirectionShort],
		len(accountDomain.closedTrades))
	summaryDto.LongWinRate = shareOf(
		winCountByDirection[position.PositionDirectionLong], summaryDto.LongTradeCount)
	summaryDto.ShortWinRate = shareOf(
		winCountByDirection[position.PositionDirectionShort], summaryDto.ShortTradeCount)

	return summaryDto
}

// ContractBacktestSimulationDomain replays a contract account bar by bar as pure arithmetic, kept separate from the spot simulation because it follows venue rules.
type ContractBacktestSimulationDomain struct {
	initialCapital decimal.Decimal
	positionTerms  position.ContractPositionTermsDomain
	tradingMode    position.ContractTradingModeDomain
	fillTiming     BacktestFillTimingDomain
	tradingRules   position.ContractTradingRulesDomain
	interval       market.AggregationIntervalDomain
	buckets        []contractkcandle.KCandleContractDto
	// signals holds exactly one opinion per bar.
	signals     []position.SignalDomain
	settlements []contractmarketdata.ContractFundingRateSettlement
}

func NewContractBacktestSimulationDomain(
	initialCapital decimal.Decimal,
	positionTerms position.ContractPositionTermsDomain,
	tradingMode position.ContractTradingModeDomain,
	fillTiming BacktestFillTimingDomain,
	tradingRules position.ContractTradingRulesDomain,
	interval market.AggregationIntervalDomain,
	buckets []contractkcandle.KCandleContractDto,
	signals []position.SignalDomain,
	settlements []contractmarketdata.ContractFundingRateSettlement,
) ContractBacktestSimulationDomain {
	return ContractBacktestSimulationDomain{
		initialCapital: initialCapital,
		positionTerms:  positionTerms,
		tradingMode:    tradingMode,
		fillTiming:     fillTiming,
		tradingRules:   tradingRules,
		interval:       interval,
		buckets:        buckets,
		signals:        signals,
		settlements:    settlements,
	}
}

// ToDto walks each bar as funding, then exit levels, then the bar's signal at its close, so ambiguous intrabar moves never favour the strategy.
func (simulationDomain ContractBacktestSimulationDomain) ToDto() ContractBacktestResultDto {
	account := NewContractBacktestAccountDomain(simulationDomain.initialCapital, simulationDomain.positionTerms)
	equityCurve := NewBacktestEquityCurveDomain(simulationDomain.initialCapital)
	buyAndHold := NewBacktestBuyAndHoldDomain(
		simulationDomain.initialCapital, simulationDomain.positionTerms.TransactionCosts(), simulationDomain.positionTerms.Slippage())

	earliestFirstSettlements := slices.Clone(simulationDomain.settlements)
	slices.SortFunc(earliestFirstSettlements, func(former, latter contractmarketdata.ContractFundingRateSettlement) int {
		return former.SettlementTime.Compare(latter.SettlementTime)
	})
	nextSettlement := 0

	for bucketIndex, bucket := range simulationDomain.buckets {
		bucketStart := bucket.OpenTime.UTC()
		bucketEnd := bucketStart.Add(simulationDomain.interval.Duration())

		for nextSettlement < len(earliestFirstSettlements) &&
			earliestFirstSettlements[nextSettlement].SettlementTime.Before(bucketStart) {
			nextSettlement++
		}
		settlementsInBucket := nextSettlement
		for settlementsInBucket < len(earliestFirstSettlements) &&
			earliestFirstSettlements[settlementsInBucket].SettlementTime.Before(bucketEnd) {
			settlementsInBucket++
		}

		settlementsOfBucket := earliestFirstSettlements[nextSettlement:settlementsInBucket]
		nextSettlement = settlementsInBucket

		// Next-open fills: settlements at or before the open are paid by the carried position, then the previous bar's signal fills at the open, then later settlements and exit levels apply; the last bar's signal is never filled.
		if simulationDomain.fillTiming.FillsAtNextOpen() {
			settledAtOpen := 0
			for settledAtOpen < len(settlementsOfBucket) &&
				!settlementsOfBucket[settledAtOpen].SettlementTime.After(bucketStart) {
				settledAtOpen++
			}

			account.SettleFundingWithin(bucket, settlementsOfBucket[:settledAtOpen])
			if bucketIndex > 0 {
				account.Apply(
					simulationDomain.tradingMode.TargetFor(simulationDomain.signals[bucketIndex-1]),
					bucketStart, bucket.Open)
				buyAndHold.FillAt(bucket.Open)
			}
			account.SettleFundingWithin(bucket, settlementsOfBucket[settledAtOpen:])
			account.ApplyExitLevels(bucket, bucketStart)
			equityCurve.Record(bucketStart, account.EquityAt(bucket.Close))
			buyAndHold.Record(bucketStart, bucket.Close)

			continue
		}

		account.SettleFundingWithin(bucket, settlementsOfBucket)
		account.ApplyExitLevels(bucket, bucketStart)
		account.Apply(
			simulationDomain.tradingMode.TargetFor(simulationDomain.signals[bucketIndex]),
			bucketStart, bucket.Close)
		buyAndHold.FillAt(bucket.Close)
		equityCurve.Record(bucketStart, account.EquityAt(bucket.Close))
		buyAndHold.Record(bucketStart, bucket.Close)
	}

	summaryDto := account.SummaryDto()
	summaryDto.InitialCapital = simulationDomain.initialCapital
	summaryDto.FinalEquity = equityCurve.FinalEquity()
	summaryDto.TotalReturnRate = equityCurve.TotalReturnRate()
	summaryDto.MaximumDrawdown = equityCurve.MaximumDrawdown()
	summaryDto.BacktestRiskAdjustedReturnDto = equityCurve.RiskAdjustedReturnDto(market.RoundTheClockTradingDaysPerYear)
	summaryDto.BacktestBuyAndHoldBenchmarkDto = buyAndHold.ToDto(equityCurve.FinalEquity())
	summaryDto.MaintenanceMarginBasis = simulationDomain.tradingRules.MaintenanceMarginBasisDto()

	equityPointDtos := equityCurve.PointDtos()
	openPositionEntryTime := (*time.Time)(nil)
	if entryTime, isHolding := account.OpenPositionEntryTime(); isHolding {
		openPositionEntryTime = &entryTime
	}

	return ContractBacktestResultDto{
		OpenPositionEntryTime: openPositionEntryTime,
		TradingMode:           string(simulationDomain.tradingMode.Value()),
		FillTiming:            string(simulationDomain.fillTiming.Value()),
		Leverage:              simulationDomain.positionTerms.Leverage(),
		StartTime:             equityPointDtos[0].OpenTime,
		EndTime:               equityPointDtos[len(equityPointDtos)-1].OpenTime,
		UsedCandleCount:       len(simulationDomain.buckets),
		Summary:               summaryDto,
		ClosedTrades:          account.ClosedTradeDtos(),
		EquityCurve:           equityPointDtos,
	}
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

// ContractReplayInputDomain is market data prepared outside the stored minute candles, so a replay can run on candles the venue already aggregated.
type ContractReplayInputDomain struct {
	symbol        string
	specification tradingsymbol.ContractTradingSpecificationVo
	marginTiers   []contractmarketdata.ContractMaintenanceMarginTierVo
	kCandles      []contractkcandle.KCandleContract
	settlements   []contractmarketdata.ContractFundingRateSettlement
	confirmedAt   time.Time
}

func NewContractReplayInputDomain(
	symbol string,
	specification tradingsymbol.ContractTradingSpecificationVo,
	marginTiers []contractmarketdata.ContractMaintenanceMarginTierVo,
	kCandles []contractkcandle.KCandleContract,
	settlements []contractmarketdata.ContractFundingRateSettlement,
	confirmedAt time.Time,
) ContractReplayInputDomain {
	return ContractReplayInputDomain{
		symbol:        symbol,
		specification: specification,
		marginTiers:   marginTiers,
		kCandles:      kCandles,
		settlements:   settlements,
		confirmedAt:   confirmedAt.UTC(),
	}
}

// NewReplayContractTradingRulesDomain is NewContractTradingRulesDomain for a replay, which is refused when the contract has no trading rules.
func NewReplayContractTradingRulesDomain(
	contractTradingSymbol tradingsymbol.ContractTradingSymbol,
	isRegistered bool,
	maintenanceMarginTiers []contractmarketdata.ContractMaintenanceMarginTier,
) (position.ContractTradingRulesDomain, error) {
	tradingRules, rulesError := position.NewContractTradingRulesDomain(contractTradingSymbol, isRegistered, maintenanceMarginTiers)
	if rulesError != nil {
		return position.ContractTradingRulesDomain{}, fmt.Errorf("%w: %w", ErrBacktestValidation, rulesError)
	}

	return tradingRules, nil
}

// TradingRules falls back to the specification's base rate when the margin ladder is missing or unreadable, as a replay of a followed contract does.
func (replayInputDomain ContractReplayInputDomain) TradingRules() (position.ContractTradingRulesDomain, error) {
	specificationDomain, specificationError := tradingsymbol.NewContractTradingSpecificationDomain(replayInputDomain.specification)
	if specificationError != nil {
		return position.ContractTradingRulesDomain{}, specificationError
	}
	contractTradingSymbol := specificationDomain.ApplyTo(
		tradingsymbol.ContractTradingSymbol{Symbol: replayInputDomain.symbol}, replayInputDomain.confirmedAt)

	storedTiers := []contractmarketdata.ContractMaintenanceMarginTier{}
	if ladderDomain, ladderError := contractmarketdata.NewContractMaintenanceMarginLadderDomain(contractmarketdata.ContractMaintenanceMarginLadderVo{
		Symbol: replayInputDomain.symbol, Tiers: replayInputDomain.marginTiers,
	}); ladderError == nil {
		storedTiers = ladderDomain.ToEntities(replayInputDomain.confirmedAt)
	}

	return NewReplayContractTradingRulesDomain(contractTradingSymbol, true, storedTiers)
}

func (replayInputDomain ContractReplayInputDomain) CandlesIn(query kcandle.KCandleQueryDomain) []contractkcandle.KCandleContract {
	inside := make([]contractkcandle.KCandleContract, 0, len(replayInputDomain.kCandles))
	for _, kCandle := range replayInputDomain.kCandles {
		if !kCandle.OpenTime.Before(query.StartTime()) && !kCandle.OpenTime.After(query.EndTime()) {
			inside = append(inside, kCandle)
		}
	}

	return inside
}

func (replayInputDomain ContractReplayInputDomain) SettlementsIn(
	query kcandle.KCandleQueryDomain,
) []contractmarketdata.ContractFundingRateSettlement {
	inside := make([]contractmarketdata.ContractFundingRateSettlement, 0, len(replayInputDomain.settlements))
	for _, settlement := range replayInputDomain.settlements {
		if !settlement.SettlementTime.Before(query.StartTime()) && !settlement.SettlementTime.After(query.EndTime()) {
			inside = append(inside, settlement)
		}
	}

	return inside
}

func (replayInputDomain ContractReplayInputDomain) LatestSettlementBefore(
	cutoff time.Time,
) (contractmarketdata.ContractFundingRateSettlement, bool) {
	latest := contractmarketdata.ContractFundingRateSettlement{}
	found := false
	for _, settlement := range replayInputDomain.settlements {
		if settlement.SettlementTime.Before(cutoff) && (!found || settlement.SettlementTime.After(latest.SettlementTime)) {
			latest, found = settlement, true
		}
	}

	return latest, found
}
