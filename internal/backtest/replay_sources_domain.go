package backtest

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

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
	sources       []ReplaySignalSourceDomain
	buyCondition  tradingstrategy.TradingStrategyConditionDomain
	sellCondition tradingstrategy.TradingStrategyConditionDomain
}

// ReplaySignalSourceDomain is one source ready to replay, its parameters settled.
type ReplaySignalSourceDomain struct {
	label      string
	script     string
	interval   market.AggregationIntervalDomain
	parameters strategyscript.StrategyScriptParametersDomain
}

func NewReplaySignalSourceDomain(
	signalSource ResolvedSignalSourceDto, replayedMarketDataKind market.MarketDataKindDomain,
) (ReplaySignalSourceDomain, error) {
	label := strings.TrimSpace(signalSource.Label)

	interval, intervalError := market.NewAggregationIntervalDomain(signalSource.AggregationInterval)
	if intervalError != nil {
		return ReplaySignalSourceDomain{}, BacktestValidationFailure(
			BacktestSignalSourcesField, fmt.Sprintf("信號來源 %q 的彙總刻度不對：%s", label, intervalError.Error()))
	}

	sourceKind, kindError := market.NewMarketDataKindDomain(signalSource.MarketDataKind)
	if kindError != nil {
		return ReplaySignalSourceDomain{}, fmt.Errorf("%w: %w", ErrBacktestValidation, kindError)
	}
	if sourceKind.Value() != replayedMarketDataKind.Value() {
		return ReplaySignalSourceDomain{}, BacktestValidationFailure(
			BacktestSignalSourcesField, fmt.Sprintf(
				"信號來源 %q 指名的那支策略腳本吃的是%s，這一種重演走的是%s——"+
					"一份交易策略的每一個信號來源都要吃同一種行情",
				label, sourceKind.Label(), replayedMarketDataKind.Label()))
	}

	declaredParameters, parametersError := strategyscript.NewStrategyScriptParametersDomain(signalSource.Parameters)
	if parametersError != nil {
		return ReplaySignalSourceDomain{}, fmt.Errorf(
			"%w: %w", ErrBacktestValidation, parametersError)
	}

	parameters, applyError := declaredParameters.Applying(signalSource.ParameterValues)
	if applyError != nil {
		return ReplaySignalSourceDomain{}, fmt.Errorf(
			"%w: %w", ErrBacktestValidation, applyError)
	}

	if kindError := parameters.RequireMarketDataKind(replayedMarketDataKind); kindError != nil {
		return ReplaySignalSourceDomain{}, fmt.Errorf("%w: %w", ErrBacktestValidation, kindError)
	}

	return ReplaySignalSourceDomain{
		label:      label,
		script:     signalSource.Script,
		interval:   interval,
		parameters: parameters,
	}, nil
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

	sources := make([]ReplaySignalSourceDomain, 0, len(signalSources))
	labels := make([]string, 0, len(signalSources))
	for _, signalSource := range signalSources {
		source, sourceError := NewReplaySignalSourceDomain(signalSource, replayedMarketDataKind)
		if sourceError != nil {
			return TradingStrategyReplaySourcesDomain{}, sourceError
		}
		sources = append(sources, source)
		labels = append(labels, source.label)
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

func (replaySourcesDomain TradingStrategyReplaySourcesDomain) SourceSignalScript(index int) SignalScriptVo {
	return SignalScriptVo{
		Script:     replaySourcesDomain.sources[index].script,
		Parameters: replaySourcesDomain.SourceParameters(index),
	}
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
