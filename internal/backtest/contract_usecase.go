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

// ContractBacktestService is the application layer's only entry point for contract replays on an isolated account; it only sequences the domain steps.
type ContractBacktestService struct {
	kCandleContractRepository               contractkcandle.IKCandleContractRepository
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

func NewContractBacktestService(
	kCandleContractRepository contractkcandle.IKCandleContractRepository,
	contractFundingRateSettlementRepository contractmarketdata.IContractFundingRateSettlementRepository,
	contractPositionStatisticRepository contractmarketdata.IContractPositionStatisticRepository,
	contractTradingSymbolReader IContractTradingSymbolReader,
	contractMaintenanceMarginTierRepository contractmarketdata.IContractMaintenanceMarginTierRepository,
	contractIndicatorScriptProxy indicator.IContractIndicatorScriptProxy,
	contractOrderFlowUseCase *contractorderflow.ContractOrderFlowUseCase,
	now func() time.Time,
	maxCandleCount int,
	defaultWarmupBarCount int,
) *ContractBacktestService {
	return &ContractBacktestService{
		kCandleContractRepository:               kCandleContractRepository,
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
func (contractBacktestService *ContractBacktestService) ValidateContractBacktests(
	executionContext context.Context, requestDtos []ContractBacktestRequestDto,
) (int, error) {
	// Refused before the venue rules are read, since a portfolio may name no symbol to read them for.
	for requestIndex, requestDto := range requestDtos {
		if _, spotOnlyRefusal := NewContractReplayExecutionDomain(
			requestDto.Execution, requestDto.Portfolio); spotOnlyRefusal != nil {
			return requestIndex, spotOnlyRefusal
		}
	}

	tradingRules, rulesError := contractBacktestService.readTradingRules(executionContext, requestDtos[0].Symbol)
	if rulesError != nil {
		return -1, rulesError
	}
	for requestIndex, requestDto := range requestDtos {
		requestDto.DefaultWarmupBarCount = cmp.Or(
			requestDto.DefaultWarmupBarCount, contractBacktestService.defaultWarmupBarCount)
		if _, validationError := NewContractBacktestDomain(requestDto, tradingRules,
			contractBacktestService.maxCandleCount, contractBacktestService.now()); validationError != nil {
			return requestIndex, validationError
		}
	}

	return -1, nil
}

// ValidateContractTradingStrategyBacktests is ValidateContractBacktests for trading strategies.
func (contractBacktestService *ContractBacktestService) ValidateContractTradingStrategyBacktests(
	executionContext context.Context, requestDtos []ContractTradingStrategyBacktestRequestDto,
) (int, error) {
	// Refused before the venue rules are read, since a portfolio may name no symbol to read them for.
	for requestIndex, requestDto := range requestDtos {
		if _, spotOnlyRefusal := NewContractReplayExecutionDomain(
			requestDto.Execution, requestDto.Portfolio); spotOnlyRefusal != nil {
			return requestIndex, spotOnlyRefusal
		}
	}

	tradingRules, rulesError := contractBacktestService.readTradingRules(executionContext, requestDtos[0].Symbol)
	if rulesError != nil {
		return -1, rulesError
	}
	for requestIndex, requestDto := range requestDtos {
		requestDto.DefaultWarmupBarCount = cmp.Or(
			requestDto.DefaultWarmupBarCount, contractBacktestService.defaultWarmupBarCount)
		if _, validationError := NewContractTradingStrategyBacktestDomain(requestDto, tradingRules,
			contractBacktestService.maxCandleCount, contractBacktestService.now()); validationError != nil {
			return requestIndex, validationError
		}
	}

	return -1, nil
}

// RunContractBacktest replays one contract script once per finished bar, each run seeing the bars up to its own within the declared look-back; nothing is stored.
func (contractBacktestService *ContractBacktestService) RunContractBacktest(
	executionContext context.Context,
	requestDto ContractBacktestRequestDto,
	progress indicator.IReplayProgressSink,
) (ContractBacktestResultDto, error) {
	allowance := NewReplayAllowanceDomain(requestDto.TimeAllowance)
	replayContext, stopReplaying := allowance.Bound(executionContext)
	defer stopReplaying()

	tradingRules, rulesError := contractBacktestService.readTradingRules(replayContext, requestDto.Symbol)
	if rulesError != nil {
		return ContractBacktestResultDto{}, allowance.RefusalFor(replayContext, rulesError)
	}

	requestDto.DefaultWarmupBarCount = cmp.Or(
		requestDto.DefaultWarmupBarCount, contractBacktestService.defaultWarmupBarCount)
	contractBacktestDomain, validationError := NewContractBacktestDomain(
		requestDto, tradingRules, contractBacktestService.maxCandleCount, contractBacktestService.now())
	if validationError != nil {
		return ContractBacktestResultDto{}, validationError
	}

	bars, readError := contractBacktestService.readReplayBars(replayContext, contractBacktestDomain)
	if readError != nil {
		return ContractBacktestResultDto{}, allowance.RefusalFor(replayContext, readError)
	}
	signals, signalsError := contractBacktestService.signalsOver(replayContext, contractBacktestDomain,
		SignalScriptVo{Script: requestDto.Script, Parameters: contractBacktestDomain.Parameters()}, bars, progress)
	if signalsError != nil {
		return ContractBacktestResultDto{}, allowance.RefusalFor(replayContext, signalsError)
	}

	return contractBacktestDomain.ReplayOver(bars.Alignment, signals, bars.Settlements, nil), nil
}

// RunContractBacktestOn replays one contract script on market data prepared by the caller instead of the stored minute candles; position statistics read as absent.
func (contractBacktestService *ContractBacktestService) RunContractBacktestOn(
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
		requestDto.DefaultWarmupBarCount, contractBacktestService.defaultWarmupBarCount)
	contractBacktestDomain, validationError := NewContractBacktestDomain(
		requestDto, tradingRules, contractBacktestService.maxCandleCount, contractBacktestService.now())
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
	signals, signalsError := contractBacktestService.signalsOver(replayContext, contractBacktestDomain,
		SignalScriptVo{Script: requestDto.Script, Parameters: contractBacktestDomain.Parameters()}, bars, progress)
	if signalsError != nil {
		return ContractBacktestResultDto{}, allowance.RefusalFor(replayContext, signalsError)
	}

	return contractBacktestDomain.ReplayOver(alignment, signals, settlements, nil), nil
}

// RunContractTradingStrategyBacktest replays a contract trading strategy by its trading mode; bars are read once so every source sees the identical stretch.
func (contractBacktestService *ContractBacktestService) RunContractTradingStrategyBacktest(
	executionContext context.Context,
	requestDto ContractTradingStrategyBacktestRequestDto,
	progress indicator.IReplayProgressSink,
) (ContractBacktestResultDto, error) {
	allowance := NewReplayAllowanceDomain(requestDto.TimeAllowance)
	replayContext, stopReplaying := allowance.Bound(executionContext)
	defer stopReplaying()

	tradingRules, rulesError := contractBacktestService.readTradingRules(replayContext, requestDto.Symbol)
	if rulesError != nil {
		return ContractBacktestResultDto{}, allowance.RefusalFor(replayContext, rulesError)
	}

	requestDto.DefaultWarmupBarCount = cmp.Or(
		requestDto.DefaultWarmupBarCount, contractBacktestService.defaultWarmupBarCount)
	strategyBacktestDomain, validationError := NewContractTradingStrategyBacktestDomain(
		requestDto, tradingRules, contractBacktestService.maxCandleCount, contractBacktestService.now())
	if validationError != nil {
		return ContractBacktestResultDto{}, validationError
	}

	contractBacktestDomain := strategyBacktestDomain.ContractBacktest()
	bars, readError := contractBacktestService.readReplayBars(replayContext, contractBacktestDomain)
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
			executed, signalsError := contractBacktestService.signalsOver(replayContext, contractBacktestDomain,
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
func (contractBacktestService *ContractBacktestService) signalsOver(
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

	contractKCandles, attachError := contractBacktestService.contractOrderFlowUseCase.AttachFootprints(
		replayContext, orderFlowReach, bars.ScriptBars, 0)
	if attachError != nil {
		return nil, attachError
	}

	perBarIndicatorValues, executionError := contractBacktestService.contractIndicatorScriptProxy.ExecuteForEachCandle(
		replayContext, signalScript.Script, contractBacktestDomain.ResultType(), contractKCandles,
		signalScript.Parameters, progress)
	if executionError != nil {
		return nil, executionError
	}

	return signalsOf(perBarIndicatorValues), nil
}

// readTradingRules reads the symbol's specification and margin ladder first, since the allowed leverage depends on them.
func (contractBacktestService *ContractBacktestService) readTradingRules(
	executionContext context.Context, declaredSymbol string,
) (position.ContractTradingRulesDomain, error) {
	contractSymbol, symbolError := market.NewTradingSymbolDomain(declaredSymbol)
	if symbolError != nil {
		return position.ContractTradingRulesDomain{}, fmt.Errorf(
			"%w: %w", ErrBacktestValidation, symbolError)
	}

	contractTradingSymbol, isRegistered, findSymbolError := contractBacktestService.
		contractTradingSymbolReader.FindBySymbol(executionContext, contractSymbol.Value())
	if findSymbolError != nil {
		return position.ContractTradingRulesDomain{}, findSymbolError
	}

	maintenanceMarginTiers, findTiersError := contractBacktestService.
		contractMaintenanceMarginTierRepository.FindBySymbol(executionContext, contractSymbol.Value())
	if findTiersError != nil {
		return position.ContractTradingRulesDomain{}, findTiersError
	}

	return NewReplayContractTradingRulesDomain(contractTradingSymbol, isRegistered, maintenanceMarginTiers)
}

// readReplayBars merges stored contract K candles into bars with funding and positioning aligned, exactly as indicator calculation does.
func (contractBacktestService *ContractBacktestService) readReplayBars(
	executionContext context.Context, contractBacktestDomain ContractBacktestDomain,
) (ContractReplayBarsVo, error) {
	kCandleContracts, findCandlesError := contractBacktestService.kCandleContractRepository.FindInRange(
		executionContext, contractBacktestDomain.KCandleQuery(), contractBacktestDomain.SourceCandleLimit())
	if findCandlesError != nil {
		return ContractReplayBarsVo{}, findCandlesError
	}

	alignment, selectionError := contractBacktestDomain.SelectInput(kCandleContracts)
	if selectionError != nil {
		return ContractReplayBarsVo{}, selectionError
	}

	settlements, findSettlementsError := contractBacktestService.contractFundingRateSettlementRepository.
		FindInRange(executionContext, alignment.SettlementQuery(), alignment.SettlementReadLimit())
	if findSettlementsError != nil {
		return ContractReplayBarsVo{}, findSettlementsError
	}

	leadInSettlement, hasLeadIn, findLeadInError := contractBacktestService.
		contractFundingRateSettlementRepository.
		FindLatestBefore(executionContext, contractBacktestDomain.Symbol(), alignment.SettlementLeadInCutoff())
	if findLeadInError != nil {
		return ContractReplayBarsVo{}, findLeadInError
	}
	if hasLeadIn {
		settlements = append(settlements, leadInSettlement)
	}

	statistics, findStatisticsError := contractBacktestService.contractPositionStatisticRepository.
		FindInRange(executionContext, alignment.StatisticQuery(), alignment.StatisticReadLimit())
	if findStatisticsError != nil {
		return ContractReplayBarsVo{}, findStatisticsError
	}

	return ContractReplayBarsVo{
		Alignment:        alignment,
		ScriptBars:       alignment.Aligning(settlements, statistics),
		Settlements:      settlements,
		Statistics:       statistics,
		KCandleContracts: kCandleContracts,
	}, nil
}
