package backtest

import (
	"cmp"
	"context"
	"fmt"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/contractorderflow"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

// ContractBacktestUseCase is the application layer's only entry point for contract replays on an isolated account; it only sequences the domain steps.
type ContractBacktestUseCase struct {
	contractKCandleRepository               contractkcandle.IContractKCandleRepository
	contractFundingRateSettlementRepository contractmarketdata.IContractFundingRateSettlementRepository
	contractPositionStatisticRepository     contractmarketdata.IContractPositionStatisticRepository
	contractTradingSymbolReader             IContractTradingSymbolReader
	contractMaintenanceMarginTierRepository contractmarketdata.IContractMaintenanceMarginTierRepository
	contractIndicatorScriptProxy            indicator.IContractIndicatorScriptProxy
	contractOrderFlowUseCase                *contractorderflow.ContractOrderFlowUseCase
	now                                     func() time.Time
	maxCandleCount                          int
	defaultWarmupBarCount                   int
}

func NewContractBacktestUseCase(
	contractKCandleRepository contractkcandle.IContractKCandleRepository,
	contractFundingRateSettlementRepository contractmarketdata.IContractFundingRateSettlementRepository,
	contractPositionStatisticRepository contractmarketdata.IContractPositionStatisticRepository,
	contractTradingSymbolReader IContractTradingSymbolReader,
	contractMaintenanceMarginTierRepository contractmarketdata.IContractMaintenanceMarginTierRepository,
	contractIndicatorScriptProxy indicator.IContractIndicatorScriptProxy,
	contractOrderFlowUseCase *contractorderflow.ContractOrderFlowUseCase,
	now func() time.Time,
	maxCandleCount int,
	defaultWarmupBarCount int,
) *ContractBacktestUseCase {
	return &ContractBacktestUseCase{
		contractKCandleRepository:               contractKCandleRepository,
		contractFundingRateSettlementRepository: contractFundingRateSettlementRepository,
		contractPositionStatisticRepository:     contractPositionStatisticRepository,
		contractTradingSymbolReader:             contractTradingSymbolReader,
		contractMaintenanceMarginTierRepository: contractMaintenanceMarginTierRepository,
		contractIndicatorScriptProxy:            contractIndicatorScriptProxy,
		contractOrderFlowUseCase:                contractOrderFlowUseCase,
		now:                                     now,
		maxCandleCount:                          maxCandleCount,
		defaultWarmupBarCount:                   defaultWarmupBarCount,
	}
}

// ValidateContractBacktests judges one or more requests for the same symbol exactly as a replay would, venue rules included, before reading any bar; it answers the index of the first request refused, or -1 when none was or the venue rules cannot be read.
func (contractBacktestUseCase *ContractBacktestUseCase) ValidateContractBacktests(
	executionContext context.Context, requestDtos []ContractBacktestRequestDto,
) (int, error) {
	// Refused before the venue rules are read, since a portfolio may name no symbol to read them for.
	for requestIndex, requestDto := range requestDtos {
		if _, spotOnlyRefusal := NewContractReplayExecutionDomain(
			requestDto.Execution, requestDto.Portfolio); spotOnlyRefusal != nil {
			return requestIndex, spotOnlyRefusal
		}
	}

	tradingRules, rulesError := contractBacktestUseCase.readTradingRules(executionContext, requestDtos[0].Symbol)
	if rulesError != nil {
		return -1, rulesError
	}
	for requestIndex, requestDto := range requestDtos {
		requestDto.DefaultWarmupBarCount = cmp.Or(
			requestDto.DefaultWarmupBarCount, contractBacktestUseCase.defaultWarmupBarCount)
		if _, validationError := NewContractBacktestDomain(requestDto, tradingRules,
			contractBacktestUseCase.maxCandleCount, contractBacktestUseCase.now()); validationError != nil {
			return requestIndex, validationError
		}
	}

	return -1, nil
}

// ValidateContractTradingStrategyBacktests is ValidateContractBacktests for trading strategies.
func (contractBacktestUseCase *ContractBacktestUseCase) ValidateContractTradingStrategyBacktests(
	executionContext context.Context, requestDtos []ContractTradingStrategyBacktestRequestDto,
) (int, error) {
	// Refused before the venue rules are read, since a portfolio may name no symbol to read them for.
	for requestIndex, requestDto := range requestDtos {
		if _, spotOnlyRefusal := NewContractReplayExecutionDomain(
			requestDto.Execution, requestDto.Portfolio); spotOnlyRefusal != nil {
			return requestIndex, spotOnlyRefusal
		}
	}

	tradingRules, rulesError := contractBacktestUseCase.readTradingRules(executionContext, requestDtos[0].Symbol)
	if rulesError != nil {
		return -1, rulesError
	}
	for requestIndex, requestDto := range requestDtos {
		requestDto.DefaultWarmupBarCount = cmp.Or(
			requestDto.DefaultWarmupBarCount, contractBacktestUseCase.defaultWarmupBarCount)
		if _, validationError := NewContractTradingStrategyBacktestDomain(requestDto, tradingRules,
			contractBacktestUseCase.maxCandleCount, contractBacktestUseCase.now()); validationError != nil {
			return requestIndex, validationError
		}
	}

	return -1, nil
}

// RunContractBacktest replays one contract script once per finished bar, each run seeing the bars up to its own within the declared look-back; nothing is stored.
func (contractBacktestUseCase *ContractBacktestUseCase) RunContractBacktest(
	executionContext context.Context,
	requestDto ContractBacktestRequestDto,
	progress indicator.IReplayProgressSink,
) (ContractBacktestResultDto, error) {
	allowance := NewReplayAllowanceDomain(requestDto.TimeAllowance)
	replayContext, stopReplaying := allowance.Bound(executionContext)
	defer stopReplaying()

	tradingRules, rulesError := contractBacktestUseCase.readTradingRules(replayContext, requestDto.Symbol)
	if rulesError != nil {
		return ContractBacktestResultDto{}, allowance.RefusalFor(replayContext, rulesError)
	}

	requestDto.DefaultWarmupBarCount = cmp.Or(
		requestDto.DefaultWarmupBarCount, contractBacktestUseCase.defaultWarmupBarCount)
	contractBacktestDomain, validationError := NewContractBacktestDomain(
		requestDto, tradingRules, contractBacktestUseCase.maxCandleCount, contractBacktestUseCase.now())
	if validationError != nil {
		return ContractBacktestResultDto{}, validationError
	}

	bars, readError := contractBacktestUseCase.readReplayBars(replayContext, contractBacktestDomain)
	if readError != nil {
		return ContractBacktestResultDto{}, allowance.RefusalFor(replayContext, readError)
	}
	signals, signalsError := contractBacktestUseCase.signalsOver(replayContext, contractBacktestDomain,
		SignalScriptVo{Script: requestDto.Script, Parameters: contractBacktestDomain.Parameters()}, bars, progress)
	if signalsError != nil {
		return ContractBacktestResultDto{}, allowance.RefusalFor(replayContext, signalsError)
	}

	return contractBacktestDomain.ReplayOver(bars.Alignment, signals, bars.Settlements, nil), nil
}

// RunContractBacktestOn replays one contract script on market data prepared by the caller instead of the stored minute candles; position statistics read as absent.
func (contractBacktestUseCase *ContractBacktestUseCase) RunContractBacktestOn(
	executionContext context.Context,
	requestDto ContractBacktestRequestDto,
	replayInput ContractReplayInputDomain,
	progress indicator.IReplayProgressSink,
) (ContractBacktestResultDto, error) {
	allowance := NewReplayAllowanceDomain(requestDto.TimeAllowance)
	replayContext, stopReplaying := allowance.Bound(executionContext)
	defer stopReplaying()

	tradingRules, rulesError := replayInput.TradingRules()
	if rulesError != nil {
		return ContractBacktestResultDto{}, rulesError
	}

	requestDto.DefaultWarmupBarCount = cmp.Or(
		requestDto.DefaultWarmupBarCount, contractBacktestUseCase.defaultWarmupBarCount)
	contractBacktestDomain, validationError := NewContractBacktestDomain(
		requestDto, tradingRules, contractBacktestUseCase.maxCandleCount, contractBacktestUseCase.now())
	if validationError != nil {
		return ContractBacktestResultDto{}, validationError
	}

	alignment, selectionError := contractBacktestDomain.SelectInput(
		replayInput.CandlesIn(contractBacktestDomain.KCandleQuery()))
	if selectionError != nil {
		return ContractBacktestResultDto{}, selectionError
	}

	settlements := replayInput.SettlementsIn(alignment.SettlementQuery())
	if leadInSettlement, hasLeadIn := replayInput.LatestSettlementBefore(alignment.SettlementLeadInCutoff()); hasLeadIn {
		settlements = append(settlements, leadInSettlement)
	}

	bars := ContractReplayBarsVo{
		Alignment: alignment, ScriptBars: alignment.Aligning(settlements, nil), Settlements: settlements,
	}
	signals, signalsError := contractBacktestUseCase.signalsOver(replayContext, contractBacktestDomain,
		SignalScriptVo{Script: requestDto.Script, Parameters: contractBacktestDomain.Parameters()}, bars, progress)
	if signalsError != nil {
		return ContractBacktestResultDto{}, allowance.RefusalFor(replayContext, signalsError)
	}

	return contractBacktestDomain.ReplayOver(alignment, signals, settlements, nil), nil
}

// RunContractTradingStrategyBacktest replays a contract trading strategy by its trading mode; bars are read once so every source sees the identical stretch.
func (contractBacktestUseCase *ContractBacktestUseCase) RunContractTradingStrategyBacktest(
	executionContext context.Context,
	requestDto ContractTradingStrategyBacktestRequestDto,
	progress indicator.IReplayProgressSink,
) (ContractBacktestResultDto, error) {
	allowance := NewReplayAllowanceDomain(requestDto.TimeAllowance)
	replayContext, stopReplaying := allowance.Bound(executionContext)
	defer stopReplaying()

	tradingRules, rulesError := contractBacktestUseCase.readTradingRules(replayContext, requestDto.Symbol)
	if rulesError != nil {
		return ContractBacktestResultDto{}, allowance.RefusalFor(replayContext, rulesError)
	}

	requestDto.DefaultWarmupBarCount = cmp.Or(
		requestDto.DefaultWarmupBarCount, contractBacktestUseCase.defaultWarmupBarCount)
	strategyBacktestDomain, validationError := NewContractTradingStrategyBacktestDomain(
		requestDto, tradingRules, contractBacktestUseCase.maxCandleCount, contractBacktestUseCase.now())
	if validationError != nil {
		return ContractBacktestResultDto{}, validationError
	}

	contractBacktestDomain := strategyBacktestDomain.ContractBacktest()
	bars, readError := contractBacktestUseCase.readReplayBars(replayContext, contractBacktestDomain)
	if readError != nil {
		return ContractBacktestResultDto{}, allowance.RefusalFor(replayContext, readError)
	}

	sourceCount := strategyBacktestDomain.SourceCount()
	signalsBySource := make([][]position.SignalDomain, 0, sourceCount)
	for sourceIndex := range sourceCount {
		sourceBars, hasFinishedBar := strategyBacktestDomain.SourceBars(sourceIndex, bars)
		sourceSignals := []position.SignalDomain(nil)
		if hasFinishedBar {
			// Each source gets footprints at its own price step; sources sharing a step share remembered days.
			executed, signalsError := contractBacktestUseCase.signalsOver(replayContext, contractBacktestDomain,
				strategyBacktestDomain.SourceSignalScript(sourceIndex), sourceBars,
				newSourceReplayProgress(progress, sourceIndex, sourceCount))
			// One failing source ends the replay; missing signals would silently make conditions false.
			if signalsError != nil {
				return ContractBacktestResultDto{}, allowance.RefusalFor(replayContext, signalsError)
			}
			sourceSignals = executed
		}

		signalsBySource = append(signalsBySource, strategyBacktestDomain.SignalsAtPace(
			sourceIndex, sourceBars.Alignment, sourceSignals, bars.Alignment))
	}

	return strategyBacktestDomain.ReplayOver(bars.Alignment, signalsBySource, bars.Settlements), nil
}

// signalsOver runs one script over the bars it reads, once per bar, with the footprints it declared attached.
func (contractBacktestUseCase *ContractBacktestUseCase) signalsOver(
	replayContext context.Context,
	contractBacktestDomain ContractBacktestDomain,
	signalScript SignalScriptVo,
	bars ContractReplayBarsVo,
	progress indicator.IReplayProgressSink,
) ([]position.SignalDomain, error) {
	orderFlowReach, reachError := bars.Alignment.DeclaredOrderFlowReach(signalScript.Parameters)
	if reachError != nil {
		return nil, reachError
	}

	contractKCandles, attachError := contractBacktestUseCase.contractOrderFlowUseCase.AttachFootprints(
		replayContext, orderFlowReach, bars.ScriptBars, 0)
	if attachError != nil {
		return nil, attachError
	}

	perBarIndicatorValues, executionError := contractBacktestUseCase.contractIndicatorScriptProxy.ExecuteForEachCandle(
		replayContext, signalScript.Script, contractBacktestDomain.ResultType(), contractKCandles,
		signalScript.Parameters, progress)
	if executionError != nil {
		return nil, executionError
	}

	return signalsOf(perBarIndicatorValues), nil
}

// readTradingRules reads the symbol's specification and margin ladder first, since the allowed leverage depends on them.
func (contractBacktestUseCase *ContractBacktestUseCase) readTradingRules(
	executionContext context.Context, declaredSymbol string,
) (position.ContractTradingRulesDomain, error) {
	contractSymbol, symbolError := market.NewTradingSymbolDomain(declaredSymbol)
	if symbolError != nil {
		return position.ContractTradingRulesDomain{}, fmt.Errorf(
			"%w: %w", ErrBacktestValidation, symbolError)
	}

	contractTradingSymbol, isRegistered, findSymbolError := contractBacktestUseCase.
		contractTradingSymbolReader.FindBySymbol(executionContext, contractSymbol.Value())
	if findSymbolError != nil {
		return position.ContractTradingRulesDomain{}, findSymbolError
	}

	maintenanceMarginTiers, findTiersError := contractBacktestUseCase.
		contractMaintenanceMarginTierRepository.ListBySymbol(executionContext, contractSymbol.Value())
	if findTiersError != nil {
		return position.ContractTradingRulesDomain{}, findTiersError
	}

	return NewReplayContractTradingRulesDomain(contractTradingSymbol, isRegistered, maintenanceMarginTiers)
}

// readReplayBars merges stored contract K candles into bars with funding and positioning aligned, exactly as indicator calculation does.
func (contractBacktestUseCase *ContractBacktestUseCase) readReplayBars(
	executionContext context.Context, contractBacktestDomain ContractBacktestDomain,
) (ContractReplayBarsVo, error) {
	contractKCandles, findCandlesError := contractBacktestUseCase.contractKCandleRepository.ListInRange(
		executionContext, contractBacktestDomain.KCandleQuery(), contractBacktestDomain.SourceCandleLimit())
	if findCandlesError != nil {
		return ContractReplayBarsVo{}, findCandlesError
	}

	alignment, selectionError := contractBacktestDomain.SelectInput(contractKCandles)
	if selectionError != nil {
		return ContractReplayBarsVo{}, selectionError
	}

	settlements, findSettlementsError := contractBacktestUseCase.contractFundingRateSettlementRepository.
		ListInRange(executionContext, alignment.SettlementQuery(), alignment.SettlementReadLimit())
	if findSettlementsError != nil {
		return ContractReplayBarsVo{}, findSettlementsError
	}

	leadInSettlement, hasLeadIn, findLeadInError := contractBacktestUseCase.
		contractFundingRateSettlementRepository.
		FindLatestBefore(executionContext, contractBacktestDomain.Symbol(), alignment.SettlementLeadInCutoff())
	if findLeadInError != nil {
		return ContractReplayBarsVo{}, findLeadInError
	}
	if hasLeadIn {
		settlements = append(settlements, leadInSettlement)
	}

	statistics, findStatisticsError := contractBacktestUseCase.contractPositionStatisticRepository.
		ListInRange(executionContext, alignment.StatisticQuery(), alignment.StatisticReadLimit())
	if findStatisticsError != nil {
		return ContractReplayBarsVo{}, findStatisticsError
	}

	return ContractReplayBarsVo{
		Alignment:        alignment,
		ScriptBars:       alignment.Aligning(settlements, statistics),
		Settlements:      settlements,
		Statistics:       statistics,
		ContractKCandles: contractKCandles,
	}, nil
}
