package backtest

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// TradingStrategyBacktestDomain delegates the replay to BacktestDomain and signal
// combination to TradingStrategyReplaySourcesDomain, adding only the spot-only checks.
type TradingStrategyBacktestDomain struct {
	backtest BacktestDomain
	sources  TradingStrategyReplaySourcesDomain
}

// NewTradingStrategyBacktestDomain refuses contract trading strategies before any other rule.
func NewTradingStrategyBacktestDomain(
	requestDto TradingStrategyBacktestRequestDto, maxCandleCount int, now time.Time,
) (TradingStrategyBacktestDomain, error) {
	tradingStrategyKind, kindError := market.NewMarketDataKindDomain(requestDto.TradingStrategyMarketDataKind)
	if kindError != nil {
		return TradingStrategyBacktestDomain{}, fmt.Errorf("%w: %w", ErrBacktestValidation, kindError)
	}
	if tradingStrategyKind.Value() != market.MarketDataKindKCandle {
		return TradingStrategyBacktestDomain{}, fmt.Errorf(
			"%w: 這份交易策略吃的是%s，不能拿來做現貨重演——請改用合約重演",
			ErrBacktestValidation, tradingStrategyKind.Label())
	}

	sources, sourcesError := NewTradingStrategyReplaySourcesDomain(
		requestDto.SignalSources, requestDto.BuyCondition, requestDto.SellCondition, tradingStrategyKind)
	if sourcesError != nil {
		return TradingStrategyBacktestDomain{}, sourcesError
	}

	// The interval comes from the trading strategy's sources, not the caller.
	pace := sources.Pace()
	backtestDomain, backtestError := NewBacktestDomain(
		requestDto.ToBacktestRequestDto(string(pace.Interval().Value())), maxCandleCount, now)
	if backtestError != nil {
		return TradingStrategyBacktestDomain{}, backtestError
	}

	backtestDomain, paceError := backtestDomain.pacedBy(pace, maxCandleCount)
	if paceError != nil {
		return TradingStrategyBacktestDomain{}, paceError
	}

	return TradingStrategyBacktestDomain{backtest: backtestDomain, sources: sources}, nil
}

func (tradingStrategyBacktestDomain TradingStrategyBacktestDomain) Symbol() string {
	return tradingStrategyBacktestDomain.backtest.Symbol()
}

func (tradingStrategyBacktestDomain TradingStrategyBacktestDomain) KCandleQuery() kcandle.KCandleQueryDomain {
	return tradingStrategyBacktestDomain.backtest.KCandleQuery()
}

func (tradingStrategyBacktestDomain TradingStrategyBacktestDomain) SourceCandleLimit() int {
	return tradingStrategyBacktestDomain.backtest.SourceCandleLimit()
}

func (tradingStrategyBacktestDomain TradingStrategyBacktestDomain) ReplayedCandles(
	kCandles []kcandle.KCandle,
) []kcandle.KCandle {
	return tradingStrategyBacktestDomain.backtest.ReplayedCandles(kCandles)
}

func (tradingStrategyBacktestDomain TradingStrategyBacktestDomain) SelectInputCandles(
	kCandles []kcandle.KCandle,
) ([]kcandle.KCandleVo, error) {
	return tradingStrategyBacktestDomain.backtest.SelectInputCandles(kCandles)
}

func (tradingStrategyBacktestDomain TradingStrategyBacktestDomain) SourceIsAtPace(index int) bool {
	return tradingStrategyBacktestDomain.sources.SourceIsAtPace(index)
}

// SourceInputCandles is what a source coarser than the pace reads: its own finished bars from the same candles.
func (tradingStrategyBacktestDomain TradingStrategyBacktestDomain) SourceInputCandles(
	index int, kCandles []kcandle.KCandle,
) []kcandle.KCandleVo {
	return tradingStrategyBacktestDomain.backtest.FinishedCandlesAt(
		tradingStrategyBacktestDomain.sources.SourceInterval(index), kCandles)
}

// SignalsAtPace lets a coarser source speak on each pace candle with its last finished bar only.
func (tradingStrategyBacktestDomain TradingStrategyBacktestDomain) SignalsAtPace(
	index int, sourceKCandles []kcandle.KCandleVo, sourceSignals []position.SignalDomain, paceKCandles []kcandle.KCandleVo,
) []position.SignalDomain {
	return tradingStrategyBacktestDomain.sources.Pace().SignalsAtPace(
		tradingStrategyBacktestDomain.sources.SourceInterval(index),
		tradingStrategyBacktestDomain.backtest.openTimesOf(sourceKCandles),
		sourceSignals,
		tradingStrategyBacktestDomain.backtest.openTimesOf(paceKCandles))
}

func (tradingStrategyBacktestDomain TradingStrategyBacktestDomain) ResultType() strategyscript.IndicatorResultTypeDomain {
	return tradingStrategyBacktestDomain.backtest.ResultType()
}

func (tradingStrategyBacktestDomain TradingStrategyBacktestDomain) SourceCount() int {
	return tradingStrategyBacktestDomain.sources.SourceCount()
}

func (tradingStrategyBacktestDomain TradingStrategyBacktestDomain) SourceScript(index int) string {
	return tradingStrategyBacktestDomain.sources.SourceScript(index)
}

func (tradingStrategyBacktestDomain TradingStrategyBacktestDomain) SourceParameters(
	index int,
) strategyscript.StrategyScriptParametersDomain {
	return tradingStrategyBacktestDomain.sources.SourceParameters(index)
}

// ReadyToReplay combines each candle's source signals into one opinion, noting the candles where both conditions held.
func (tradingStrategyBacktestDomain TradingStrategyBacktestDomain) ReadyToReplay(
	inputKCandles []kcandle.KCandleVo, signalsBySource [][]position.SignalDomain, market market.MarketDomain,
) BacktestReplayDomain {
	verdicts, conflictedFlags := tradingStrategyBacktestDomain.sources.Combine(
		len(inputKCandles), signalsBySource)

	return tradingStrategyBacktestDomain.backtest.ReadyToReplay(inputKCandles, verdicts, conflictedFlags, market)
}

// ContractTradingStrategyBacktestDomain combines TradingStrategyReplaySourcesDomain for signals with ContractBacktestDomain for the account, requiring contract-bar sources and the strategy's own trading mode.
type ContractTradingStrategyBacktestDomain struct {
	contractBacktest ContractBacktestDomain
	sources          TradingStrategyReplaySourcesDomain
}

func NewContractTradingStrategyBacktestDomain(
	requestDto ContractTradingStrategyBacktestRequestDto,
	tradingRules position.ContractTradingRulesDomain,
	maxCandleCount int,
	now time.Time,
) (ContractTradingStrategyBacktestDomain, error) {
	tradingStrategyKind, kindError := market.NewMarketDataKindDomain(requestDto.TradingStrategyMarketDataKind)
	if kindError != nil {
		return ContractTradingStrategyBacktestDomain{}, fmt.Errorf("%w: %w", ErrBacktestValidation, kindError)
	}
	if tradingStrategyKind.Value() != market.MarketDataKindContractKCandle {
		return ContractTradingStrategyBacktestDomain{}, fmt.Errorf(
			"%w: 這份交易策略吃的是%s，不能拿來做合約重演——請改用現貨重演",
			ErrBacktestValidation, tradingStrategyKind.Label())
	}

	sources, sourcesError := NewTradingStrategyReplaySourcesDomain(
		requestDto.SignalSources, requestDto.BuyCondition, requestDto.SellCondition, tradingStrategyKind)
	if sourcesError != nil {
		return ContractTradingStrategyBacktestDomain{}, sourcesError
	}

	pace := sources.Pace()
	contractBacktest, contractBacktestError := NewContractBacktestDomain(
		requestDto.ToContractBacktestRequestDto(string(pace.Interval().Value())), tradingRules, maxCandleCount, now)
	if contractBacktestError != nil {
		return ContractTradingStrategyBacktestDomain{}, contractBacktestError
	}

	pacedBacktest, paceError := contractBacktest.backtest.pacedBy(pace, maxCandleCount)
	if paceError != nil {
		return ContractTradingStrategyBacktestDomain{}, paceError
	}
	contractBacktest.backtest = pacedBacktest

	for sourceIndex := range sources.SourceCount() {
		if reachError := contractBacktest.backtest.requireOrderFlowReach(
			sources.SourceParameters(sourceIndex)); reachError != nil {
			return ContractTradingStrategyBacktestDomain{}, reachError
		}
	}

	return ContractTradingStrategyBacktestDomain{contractBacktest: contractBacktest, sources: sources}, nil
}

func (strategyBacktestDomain ContractTradingStrategyBacktestDomain) ContractBacktest() ContractBacktestDomain {
	return strategyBacktestDomain.contractBacktest
}

func (strategyBacktestDomain ContractTradingStrategyBacktestDomain) SourceCount() int {
	return strategyBacktestDomain.sources.SourceCount()
}

func (strategyBacktestDomain ContractTradingStrategyBacktestDomain) SourceScript(index int) string {
	return strategyBacktestDomain.sources.SourceScript(index)
}

func (strategyBacktestDomain ContractTradingStrategyBacktestDomain) SourceParameters(
	index int,
) strategyscript.StrategyScriptParametersDomain {
	return strategyBacktestDomain.sources.SourceParameters(index)
}

func (strategyBacktestDomain ContractTradingStrategyBacktestDomain) SourceIsAtPace(index int) bool {
	return strategyBacktestDomain.sources.SourceIsAtPace(index)
}

// SourceAlignment is what a source coarser than the pace reads: its own finished bars from the same
// contract K candles; false when not one of its bars has finished within what was read.
func (strategyBacktestDomain ContractTradingStrategyBacktestDomain) SourceAlignment(
	index int, kCandleContracts []contractkcandle.KCandleContract,
) (indicator.ContractKCandleAlignmentDomain, bool) {
	return strategyBacktestDomain.contractBacktest.FinishedAlignmentAt(
		strategyBacktestDomain.sources.SourceInterval(index), kCandleContracts)
}

// SignalsAtPace lets a coarser source speak on each pace bar with its last finished bar only.
func (strategyBacktestDomain ContractTradingStrategyBacktestDomain) SignalsAtPace(
	index int,
	sourceAlignment indicator.ContractKCandleAlignmentDomain,
	sourceSignals []position.SignalDomain,
	paceAlignment indicator.ContractKCandleAlignmentDomain,
) []position.SignalDomain {
	return strategyBacktestDomain.sources.Pace().SignalsAtPace(
		strategyBacktestDomain.sources.SourceInterval(index),
		sourceAlignment.OpenTimes(),
		sourceSignals,
		paceAlignment.OpenTimes())
}

// ReplayOver combines each bar's source signals into one verdict and replays the contract account over them, recording conflicted bars.
func (strategyBacktestDomain ContractTradingStrategyBacktestDomain) ReplayOver(
	alignment indicator.ContractKCandleAlignmentDomain,
	signalsBySource [][]position.SignalDomain,
	settlements []contractmarketdata.ContractFundingRateSettlement,
) ContractBacktestResultDto {
	verdicts, conflictedFlags := strategyBacktestDomain.sources.Combine(
		len(alignment.Buckets()), signalsBySource)

	return strategyBacktestDomain.contractBacktest.ReplayOver(alignment, verdicts, settlements, conflictedFlags)
}

// ReplayPaceDomain is the finest interval among a trading strategy's sources; coarser sources
// speak through it only with bars already finished, so a replay never reads the future.
type ReplayPaceDomain struct {
	interval         market.AggregationIntervalDomain
	coarsestInterval market.AggregationIntervalDomain
	warmupBarCount   int
}

// NewReplayPaceDomain expects at least one source; each lookback is counted in its own source's interval.
func NewReplayPaceDomain(
	sourceIntervals []market.AggregationIntervalDomain, sourceLookbackCounts []int,
) ReplayPaceDomain {
	interval := sourceIntervals[0]
	coarsestInterval := sourceIntervals[0]
	for _, sourceInterval := range sourceIntervals {
		if sourceInterval.Duration() < interval.Duration() {
			interval = sourceInterval
		}
		if sourceInterval.Duration() > coarsestInterval.Duration() {
			coarsestInterval = sourceInterval
		}
	}

	warmupBarCount := 0
	for sourceIndex, sourceInterval := range sourceIntervals {
		coveredDuration := time.Duration(sourceLookbackCounts[sourceIndex]) * sourceInterval.Duration()
		paceBarCount := int((coveredDuration + interval.Duration() - 1) / interval.Duration())
		warmupBarCount = max(warmupBarCount, paceBarCount)
	}

	return ReplayPaceDomain{
		interval:         interval,
		coarsestInterval: coarsestInterval,
		warmupBarCount:   warmupBarCount,
	}
}

func (replayPaceDomain ReplayPaceDomain) Interval() market.AggregationIntervalDomain {
	return replayPaceDomain.interval
}

func (replayPaceDomain ReplayPaceDomain) CoarsestInterval() market.AggregationIntervalDomain {
	return replayPaceDomain.coarsestInterval
}

func (replayPaceDomain ReplayPaceDomain) WarmupBarCount() int {
	return replayPaceDomain.warmupBarCount
}

func (replayPaceDomain ReplayPaceDomain) MixesIntervals() bool {
	return replayPaceDomain.coarsestInterval.Duration() != replayPaceDomain.interval.Duration()
}

// SignalsAtPace gives each pace bar the signal of the last source bar closed by the pace bar's
// close, holding while none has closed yet.
func (replayPaceDomain ReplayPaceDomain) SignalsAtPace(
	sourceInterval market.AggregationIntervalDomain,
	sourceBarOpenTimes []time.Time,
	sourceSignals []position.SignalDomain,
	paceBarOpenTimes []time.Time,
) []position.SignalDomain {
	signalsAtPace := make([]position.SignalDomain, 0, len(paceBarOpenTimes))
	for _, paceBarOpenTime := range paceBarOpenTimes {
		paceBarCloseTime := paceBarOpenTime.Add(replayPaceDomain.interval.Duration())
		closedSourceBarCount := sort.Search(len(sourceBarOpenTimes), func(sourceIndex int) bool {
			return sourceBarOpenTimes[sourceIndex].Add(sourceInterval.Duration()).After(paceBarCloseTime)
		})

		if closedSourceBarCount == 0 {
			signalsAtPace = append(signalsAtPace, position.NewSignalDomain(position.SignalHold))

			continue
		}

		signalsAtPace = append(signalsAtPace, sourceSignals[closedSourceBarCount-1])
	}

	return signalsAtPace
}

// TradingStrategyReplaySourcesDomain is shared by spot and contract replays and judges
// through StrategyBotVerdictDomain, so replays and live rounds reach the same signal.
type TradingStrategyReplaySourcesDomain struct {
	pace          ReplayPaceDomain
	sources       []resolvedSignalSource
	buyCondition  tradingstrategy.TradingStrategyConditionDomain
	sellCondition tradingstrategy.TradingStrategyConditionDomain
}

type resolvedSignalSource struct {
	label      string
	script     string
	interval   market.AggregationIntervalDomain
	parameters strategyscript.StrategyScriptParametersDomain
}

// NewTradingStrategyReplaySourcesDomain refuses sources of the wrong market data kind by name,
// since sources saved before that rule may still be one.
func NewTradingStrategyReplaySourcesDomain(
	signalSources []ResolvedSignalSourceDto,
	buyConditionDto tradingstrategy.TradingStrategyConditionDto,
	sellConditionDto tradingstrategy.TradingStrategyConditionDto,
	replayedMarketDataKind market.MarketDataKindDomain,
) (TradingStrategyReplaySourcesDomain, error) {
	if len(signalSources) == 0 {
		return TradingStrategyReplaySourcesDomain{}, BacktestValidationFailure(
			BacktestSignalSourcesField, "這一份交易策略沒有任何信號來源")
	}

	sources := make([]resolvedSignalSource, 0, len(signalSources))
	labels := make([]string, 0, len(signalSources))
	for _, signalSource := range signalSources {
		label := strings.TrimSpace(signalSource.Label)

		interval, intervalError := market.NewAggregationIntervalDomain(signalSource.AggregationInterval)
		if intervalError != nil {
			return TradingStrategyReplaySourcesDomain{}, BacktestValidationFailure(
				BacktestSignalSourcesField, fmt.Sprintf("信號來源 %q 的彙總刻度不對：%s", label, intervalError.Error()))
		}

		sourceKind, kindError := market.NewMarketDataKindDomain(signalSource.MarketDataKind)
		if kindError != nil {
			return TradingStrategyReplaySourcesDomain{}, fmt.Errorf("%w: %w", ErrBacktestValidation, kindError)
		}
		if sourceKind.Value() != replayedMarketDataKind.Value() {
			return TradingStrategyReplaySourcesDomain{}, BacktestValidationFailure(
				BacktestSignalSourcesField, fmt.Sprintf(
					"信號來源 %q 指名的那支策略腳本吃的是%s，這一種重演走的是%s——"+
						"一份交易策略的每一個信號來源都要吃同一種行情",
					label, sourceKind.Label(), replayedMarketDataKind.Label()))
		}

		declaredParameters, parametersError := strategyscript.NewStrategyScriptParametersDomain(signalSource.Parameters)
		if parametersError != nil {
			return TradingStrategyReplaySourcesDomain{}, fmt.Errorf(
				"%w: %w", ErrBacktestValidation, parametersError)
		}

		parameters, applyError := declaredParameters.Applying(signalSource.ParameterValues)
		if applyError != nil {
			return TradingStrategyReplaySourcesDomain{}, fmt.Errorf(
				"%w: %w", ErrBacktestValidation, applyError)
		}

		if kindError := parameters.RequireMarketDataKind(replayedMarketDataKind); kindError != nil {
			return TradingStrategyReplaySourcesDomain{}, fmt.Errorf("%w: %w", ErrBacktestValidation, kindError)
		}

		sources = append(sources, resolvedSignalSource{
			label:      label,
			script:     signalSource.Script,
			interval:   interval,
			parameters: parameters,
		})
		labels = append(labels, label)
	}

	buyCondition, buyError := tradingstrategy.NewTradingStrategyConditionDomain(buyConditionDto, labels)
	if buyError != nil {
		return TradingStrategyReplaySourcesDomain{}, fmt.Errorf("%w（買入條件）", buyError)
	}

	sellCondition, sellError := tradingstrategy.NewTradingStrategyConditionDomain(sellConditionDto, labels)
	if sellError != nil {
		return TradingStrategyReplaySourcesDomain{}, fmt.Errorf("%w（賣出條件）", sellError)
	}

	intervals := make([]market.AggregationIntervalDomain, 0, len(sources))
	lookbackCounts := make([]int, 0, len(sources))
	for _, source := range sources {
		intervals = append(intervals, source.interval)
		lookbackCounts = append(lookbackCounts, source.parameters.MaximumLookbackCount())
	}

	return TradingStrategyReplaySourcesDomain{
		pace:          NewReplayPaceDomain(intervals, lookbackCounts),
		sources:       sources,
		buyCondition:  buyCondition,
		sellCondition: sellCondition,
	}, nil
}

func (replaySourcesDomain TradingStrategyReplaySourcesDomain) Pace() ReplayPaceDomain {
	return replaySourcesDomain.pace
}

func (replaySourcesDomain TradingStrategyReplaySourcesDomain) SourceInterval(index int) market.AggregationIntervalDomain {
	return replaySourcesDomain.sources[index].interval
}

// SourceIsAtPace tells whether a source reads the pace bars themselves, so its signals need no alignment.
func (replaySourcesDomain TradingStrategyReplaySourcesDomain) SourceIsAtPace(index int) bool {
	return replaySourcesDomain.sources[index].interval.Duration() == replaySourcesDomain.pace.interval.Duration()
}

func (replaySourcesDomain TradingStrategyReplaySourcesDomain) SourceCount() int {
	return len(replaySourcesDomain.sources)
}

func (replaySourcesDomain TradingStrategyReplaySourcesDomain) SourceScript(index int) string {
	return replaySourcesDomain.sources[index].script
}

func (replaySourcesDomain TradingStrategyReplaySourcesDomain) SourceParameters(
	index int,
) strategyscript.StrategyScriptParametersDomain {
	return replaySourcesDomain.sources[index].parameters
}

// Combine returns each bar's signal and whether both trees held; conflicted bars are holds,
// reported per bar so each part of a split replay counts its own.
func (replaySourcesDomain TradingStrategyReplaySourcesDomain) Combine(
	candleCount int, signalsBySource [][]position.SignalDomain,
) ([]position.SignalDomain, []bool) {
	verdicts := make([]position.SignalDomain, 0, candleCount)
	conflictedFlags := make([]bool, 0, candleCount)

	for candleIndex := range candleCount {
		signalsByLabel := make(map[string]position.SignalVo, len(replaySourcesDomain.sources))
		for sourceIndex, source := range replaySourcesDomain.sources {
			signalsByLabel[source.label] = signalsBySource[sourceIndex][candleIndex].Value()
		}

		verdictDomain := tradingstrategy.NewStrategyBotVerdictDomain(
			replaySourcesDomain.buyCondition.Holds(signalsByLabel),
			replaySourcesDomain.sellCondition.Holds(signalsByLabel),
			"")

		conflictedFlags = append(conflictedFlags, verdictDomain.IsConflicting())

		signal, hasSignal := verdictDomain.Signal()
		if !hasSignal {
			signal = position.SignalHold
		}

		verdicts = append(verdicts, position.NewSignalDomain(signal))
	}

	return verdicts, conflictedFlags
}
