package backtest

import (
	"fmt"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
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

// Backtest is the replay's own rules, which the sources do not change.
func (t TradingStrategyBacktestDomain) Backtest() BacktestDomain {
	return t.backtest
}

// SourceCandles is what a source reads: the pace's bars, or for a coarser source its own finished bars from the same candles, empty when none has finished.
func (t TradingStrategyBacktestDomain) SourceCandles(
	index int, candles SpotReplayCandlesVo,
) []kcandle.KCandleVo {
	if t.sources.SourceIsAtPace(index) {
		return candles.InputKCandles
	}

	return t.backtest.FinishedCandlesAt(
		t.sources.SourceInterval(index), candles.KCandles)
}

// SignalsAtPace lets a coarser source speak on each pace candle with its last finished bar only; a source at the pace already does.
func (t TradingStrategyBacktestDomain) SignalsAtPace(
	index int, sourceKCandles []kcandle.KCandleVo, sourceSignals []position.SignalDomain, paceKCandles []kcandle.KCandleVo,
) []position.SignalDomain {
	if t.sources.SourceIsAtPace(index) {
		return sourceSignals
	}

	return t.sources.Pace().SignalsAtPace(
		t.sources.SourceInterval(index),
		t.backtest.openTimesOf(sourceKCandles),
		sourceSignals,
		t.backtest.openTimesOf(paceKCandles))
}

func (t TradingStrategyBacktestDomain) SourceCount() int {
	return t.sources.SourceCount()
}

func (t TradingStrategyBacktestDomain) SourceSignalScript(index int) SignalScriptVo {
	return t.sources.SourceSignalScript(index)
}

// ReadyToReplay combines each candle's source signals into one opinion, noting the candles where both conditions held.
func (t TradingStrategyBacktestDomain) ReadyToReplay(
	inputKCandles []kcandle.KCandleVo, signalsBySource [][]position.SignalDomain, market market.MarketDomain,
) BacktestReplayDomain {
	verdicts, conflictedFlags := t.sources.Combine(
		len(inputKCandles), signalsBySource)

	return t.backtest.ReadyToReplay(inputKCandles, verdicts, conflictedFlags, market)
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
		if reachError := contractBacktest.backtest.checkOrderFlowReach(
			sources.SourceParameters(sourceIndex)); reachError != nil {
			return ContractTradingStrategyBacktestDomain{}, reachError
		}
	}

	return ContractTradingStrategyBacktestDomain{contractBacktest: contractBacktest, sources: sources}, nil
}

func (c ContractTradingStrategyBacktestDomain) ContractBacktest() ContractBacktestDomain {
	return c.contractBacktest
}

func (c ContractTradingStrategyBacktestDomain) SourceCount() int {
	return c.sources.SourceCount()
}

func (c ContractTradingStrategyBacktestDomain) SourceSignalScript(index int) SignalScriptVo {
	return c.sources.SourceSignalScript(index)
}

// SourceBars is what a source reads: the pace's bars, or for a coarser source its own finished bars from the same
// contract K candles; false when not one of its bars has finished within what was read.
func (c ContractTradingStrategyBacktestDomain) SourceBars(
	index int, bars ContractReplayBarsVo,
) (ContractReplayBarsVo, bool) {
	if c.sources.SourceIsAtPace(index) {
		return bars, true
	}

	sourceAlignment, hasFinishedBar := c.contractBacktest.FinishedAlignmentAt(
		c.sources.SourceInterval(index), bars.ContractKCandles)
	bars.Alignment = sourceAlignment
	if hasFinishedBar {
		bars.ScriptBars = sourceAlignment.Aligning(bars.Settlements, bars.Statistics)
	}

	return bars, hasFinishedBar
}

// SignalsAtPace lets a coarser source speak on each pace bar with its last finished bar only; a source at the pace already does.
func (c ContractTradingStrategyBacktestDomain) SignalsAtPace(
	index int,
	sourceAlignment indicator.ContractKCandleAlignmentDomain,
	sourceSignals []position.SignalDomain,
	paceAlignment indicator.ContractKCandleAlignmentDomain,
) []position.SignalDomain {
	if c.sources.SourceIsAtPace(index) {
		return sourceSignals
	}

	return c.sources.Pace().SignalsAtPace(
		c.sources.SourceInterval(index),
		sourceAlignment.OpenTimes(),
		sourceSignals,
		paceAlignment.OpenTimes())
}

// ReplayOver combines each bar's source signals into one verdict and replays the contract account over them, recording conflicted bars.
func (c ContractTradingStrategyBacktestDomain) ReplayOver(
	alignment indicator.ContractKCandleAlignmentDomain,
	signalsBySource [][]position.SignalDomain,
	settlements []contractmarketdata.ContractFundingRateSettlement,
) ContractBacktestResultDto {
	verdicts, conflictedFlags := c.sources.Combine(
		len(alignment.Buckets()), signalsBySource)

	return c.contractBacktest.ReplayOver(alignment, verdicts, settlements, conflictedFlags)
}
