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

// ContractBacktestUseCase is the application layer's only entry point for contract replays on an isolated account; it
// only sequences the domain steps.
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

// Validate judges one or more requests for the same symbol exactly as a replay would, venue rules included, before
// reading any bar; it answers the index of the first request refused, or -1 when none was or the venue rules cannot be
// read.
func (u *ContractBacktestUseCase) Validate(
	ctx context.Context, requestDtos []ContractBacktestRequestDto,
) (int, error) {
	// Refused before the venue rules are read, since a portfolio may name no symbol to read them for.
	for requestIndex, requestDto := range requestDtos {
		if _, spotOnlyRefusal := NewContractReplayExecutionDomain(
			requestDto.Execution, requestDto.Portfolio); spotOnlyRefusal != nil {
			return requestIndex, spotOnlyRefusal
		}
	}

	tradingRules, err := u.readTradingRules(ctx, requestDtos[0].Symbol)
	if err != nil {
		return -1, err
	}
	for requestIndex, requestDto := range requestDtos {
		requestDto.DefaultWarmupBarCount = cmp.Or(
			requestDto.DefaultWarmupBarCount, u.defaultWarmupBarCount)
		if _, validationError := NewContractBacktestDomain(requestDto, tradingRules,
			u.maxCandleCount, u.now()); validationError != nil {
			return requestIndex, validationError
		}
	}

	return -1, nil
}

// ValidateTradingStrategies is Validate for trading strategies.
func (u *ContractBacktestUseCase) ValidateTradingStrategies(
	ctx context.Context, requestDtos []ContractTradingStrategyBacktestRequestDto,
) (int, error) {
	// Refused before the venue rules are read, since a portfolio may name no symbol to read them for.
	for requestIndex, requestDto := range requestDtos {
		if _, spotOnlyRefusal := NewContractReplayExecutionDomain(
			requestDto.Execution, requestDto.Portfolio); spotOnlyRefusal != nil {
			return requestIndex, spotOnlyRefusal
		}
	}

	tradingRules, err := u.readTradingRules(ctx, requestDtos[0].Symbol)
	if err != nil {
		return -1, err
	}
	for requestIndex, requestDto := range requestDtos {
		requestDto.DefaultWarmupBarCount = cmp.Or(
			requestDto.DefaultWarmupBarCount, u.defaultWarmupBarCount)
		if _, validationError := NewContractTradingStrategyBacktestDomain(requestDto, tradingRules,
			u.maxCandleCount, u.now()); validationError != nil {
			return requestIndex, validationError
		}
	}

	return -1, nil
}

// Run replays one contract script once per finished bar, each run seeing the bars up to its own within the declared
// look-back; nothing is stored.
func (u *ContractBacktestUseCase) Run(
	ctx context.Context,
	requestDto ContractBacktestRequestDto,
	progress indicator.IReplayProgressSink,
) (ContractBacktestResultDto, error) {
	allowance := NewReplayAllowanceDomain(requestDto.TimeAllowance)
	replayContext, stopReplaying := allowance.Bound(ctx)
	defer stopReplaying()

	tradingRules, err := u.readTradingRules(replayContext, requestDto.Symbol)
	if err != nil {
		return ContractBacktestResultDto{}, allowance.RefusalFor(replayContext, err)
	}

	requestDto.DefaultWarmupBarCount = cmp.Or(
		requestDto.DefaultWarmupBarCount, u.defaultWarmupBarCount)
	contractBacktestDomain, err := NewContractBacktestDomain(
		requestDto, tradingRules, u.maxCandleCount, u.now())
	if err != nil {
		return ContractBacktestResultDto{}, err
	}

	bars, err := u.readReplayBars(replayContext, contractBacktestDomain)
	if err != nil {
		return ContractBacktestResultDto{}, allowance.RefusalFor(replayContext, err)
	}
	signals, err := u.signalsOver(replayContext, contractBacktestDomain,
		SignalScriptVo{Script: requestDto.Script, Parameters: contractBacktestDomain.Parameters()}, bars, progress)
	if err != nil {
		return ContractBacktestResultDto{}, allowance.RefusalFor(replayContext, err)
	}

	return contractBacktestDomain.ReplayOver(bars.Alignment, signals, bars.Settlements, nil), nil
}

// RunOn replays one contract script on market data prepared by the caller instead of the stored minute candles;
// position statistics read as absent.
func (u *ContractBacktestUseCase) RunOn(
	ctx context.Context,
	requestDto ContractBacktestRequestDto,
	replayInput ContractReplayInputDomain,
	progress indicator.IReplayProgressSink,
) (ContractBacktestResultDto, error) {
	allowance := NewReplayAllowanceDomain(requestDto.TimeAllowance)
	replayContext, stopReplaying := allowance.Bound(ctx)
	defer stopReplaying()

	tradingRules, err := replayInput.TradingRules()
	if err != nil {
		return ContractBacktestResultDto{}, err
	}

	requestDto.DefaultWarmupBarCount = cmp.Or(
		requestDto.DefaultWarmupBarCount, u.defaultWarmupBarCount)
	contractBacktestDomain, err := NewContractBacktestDomain(
		requestDto, tradingRules, u.maxCandleCount, u.now())
	if err != nil {
		return ContractBacktestResultDto{}, err
	}

	alignment, err := contractBacktestDomain.SelectInput(
		replayInput.CandlesIn(contractBacktestDomain.KCandleQuery()))
	if err != nil {
		return ContractBacktestResultDto{}, err
	}

	settlements := replayInput.SettlementsIn(alignment.SettlementQuery())
	if leadInSettlement, hasLeadIn := replayInput.LatestSettlementBefore(alignment.SettlementLeadInCutoff()); hasLeadIn {
		settlements = append(settlements, leadInSettlement)
	}

	bars := ContractReplayBarsVo{
		Alignment: alignment, ScriptBars: alignment.Aligning(settlements, nil), Settlements: settlements,
	}
	signals, err := u.signalsOver(replayContext, contractBacktestDomain,
		SignalScriptVo{Script: requestDto.Script, Parameters: contractBacktestDomain.Parameters()}, bars, progress)
	if err != nil {
		return ContractBacktestResultDto{}, allowance.RefusalFor(replayContext, err)
	}

	return contractBacktestDomain.ReplayOver(alignment, signals, settlements, nil), nil
}

// RunTradingStrategy replays a contract trading strategy by its trading mode; bars are read once so every source sees
// the identical stretch.
func (u *ContractBacktestUseCase) RunTradingStrategy(
	ctx context.Context,
	requestDto ContractTradingStrategyBacktestRequestDto,
	progress indicator.IReplayProgressSink,
) (ContractBacktestResultDto, error) {
	allowance := NewReplayAllowanceDomain(requestDto.TimeAllowance)
	replayContext, stopReplaying := allowance.Bound(ctx)
	defer stopReplaying()

	tradingRules, err := u.readTradingRules(replayContext, requestDto.Symbol)
	if err != nil {
		return ContractBacktestResultDto{}, allowance.RefusalFor(replayContext, err)
	}

	requestDto.DefaultWarmupBarCount = cmp.Or(
		requestDto.DefaultWarmupBarCount, u.defaultWarmupBarCount)
	strategyBacktestDomain, err := NewContractTradingStrategyBacktestDomain(
		requestDto, tradingRules, u.maxCandleCount, u.now())
	if err != nil {
		return ContractBacktestResultDto{}, err
	}

	contractBacktestDomain := strategyBacktestDomain.ContractBacktest()
	bars, err := u.readReplayBars(replayContext, contractBacktestDomain)
	if err != nil {
		return ContractBacktestResultDto{}, allowance.RefusalFor(replayContext, err)
	}

	sourceCount := strategyBacktestDomain.SourceCount()
	signalsBySource := make([][]position.SignalDomain, 0, sourceCount)
	for sourceIndex := range sourceCount {
		sourceBars, hasFinishedBar := strategyBacktestDomain.SourceBars(sourceIndex, bars)
		sourceSignals := []position.SignalDomain(nil)
		if hasFinishedBar {
			// Each source gets footprints at its own price step; sources sharing a step share remembered days.
			executed, signalsError := u.signalsOver(replayContext, contractBacktestDomain,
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
func (u *ContractBacktestUseCase) signalsOver(
	ctx context.Context,
	contractBacktestDomain ContractBacktestDomain,
	signalScript SignalScriptVo,
	bars ContractReplayBarsVo,
	progress indicator.IReplayProgressSink,
) ([]position.SignalDomain, error) {
	orderFlowReach, err := bars.Alignment.DeclaredOrderFlowReach(signalScript.Parameters)
	if err != nil {
		return nil, err
	}

	contractKCandles, err := u.contractOrderFlowUseCase.AttachFootprints(
		ctx, orderFlowReach, bars.ScriptBars, 0)
	if err != nil {
		return nil, err
	}

	perBarIndicatorValues, err := u.contractIndicatorScriptProxy.ExecuteForEachCandle(
		ctx, signalScript.Script, contractBacktestDomain.ResultType(), contractKCandles,
		signalScript.Parameters, progress)
	if err != nil {
		return nil, err
	}

	return signalsOf(perBarIndicatorValues), nil
}

// readTradingRules reads the symbol's specification and margin ladder first, since the allowed leverage depends on
// them.
func (u *ContractBacktestUseCase) readTradingRules(
	ctx context.Context, declaredSymbol string,
) (position.ContractTradingRulesDomain, error) {
	contractSymbol, err := market.NewTradingSymbolDomain(declaredSymbol)
	if err != nil {
		return position.ContractTradingRulesDomain{}, fmt.Errorf(
			"%w: %w", ErrBacktestValidation, err)
	}

	contractTradingSymbol, isRegistered, err := u.
		contractTradingSymbolReader.FindBySymbol(ctx, contractSymbol.Value())
	if err != nil {
		return position.ContractTradingRulesDomain{}, err
	}

	maintenanceMarginTiers, err := u.
		contractMaintenanceMarginTierRepository.ListBySymbol(ctx, contractSymbol.Value())
	if err != nil {
		return position.ContractTradingRulesDomain{}, err
	}

	return NewReplayContractTradingRulesDomain(contractTradingSymbol, isRegistered, maintenanceMarginTiers)
}

// readReplayBars merges stored contract K candles into bars with funding and positioning aligned, exactly as indicator
// calculation does.
func (u *ContractBacktestUseCase) readReplayBars(
	ctx context.Context, contractBacktestDomain ContractBacktestDomain,
) (ContractReplayBarsVo, error) {
	contractKCandles, err := u.contractKCandleRepository.ListInRange(
		ctx, contractBacktestDomain.KCandleQuery(), contractBacktestDomain.SourceCandleLimit())
	if err != nil {
		return ContractReplayBarsVo{}, err
	}

	alignment, err := contractBacktestDomain.SelectInput(contractKCandles)
	if err != nil {
		return ContractReplayBarsVo{}, err
	}

	settlements, err := u.contractFundingRateSettlementRepository.
		ListInRange(ctx, alignment.SettlementQuery(), alignment.SettlementReadLimit())
	if err != nil {
		return ContractReplayBarsVo{}, err
	}

	leadInSettlement, hasLeadIn, err := u.
		contractFundingRateSettlementRepository.
		FindLatestBefore(ctx, contractBacktestDomain.Symbol(), alignment.SettlementLeadInCutoff())
	if err != nil {
		return ContractReplayBarsVo{}, err
	}
	if hasLeadIn {
		settlements = append(settlements, leadInSettlement)
	}

	statistics, err := u.contractPositionStatisticRepository.
		ListInRange(ctx, alignment.StatisticQuery(), alignment.StatisticReadLimit())
	if err != nil {
		return ContractReplayBarsVo{}, err
	}

	return ContractReplayBarsVo{
		Alignment:        alignment,
		ScriptBars:       alignment.Aligning(settlements, statistics),
		Settlements:      settlements,
		Statistics:       statistics,
		ContractKCandles: contractKCandles,
	}, nil
}
