package domains

import (
	"fmt"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// ContractTradingStrategyBacktestDomain combines TradingStrategyReplaySourcesDomain for signals with ContractBacktestDomain for the account, requiring contract-bar sources and the strategy's own trading mode.
type ContractTradingStrategyBacktestDomain struct {
	contractBacktest ContractBacktestDomain
	sources          TradingStrategyReplaySourcesDomain
}

func NewContractTradingStrategyBacktestDomain(
	requestDto backtest.ContractTradingStrategyBacktestRequestDto,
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
) backtest.ContractBacktestResultDto {
	verdicts, conflictedFlags := strategyBacktestDomain.sources.Combine(
		len(alignment.Buckets()), signalsBySource)

	return strategyBacktestDomain.contractBacktest.ReplayOver(alignment, verdicts, settlements, conflictedFlags)
}
