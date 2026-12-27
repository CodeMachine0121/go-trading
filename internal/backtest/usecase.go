package backtest

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// BacktestApplication queues replays of strategy scripts.
type BacktestApplication struct {
	strategyScriptAccessUseCase *strategyscript.StrategyScriptAccessUseCase
	backtestRunService          *BacktestRunService
}

func NewBacktestApplication(
	strategyScriptAccessUseCase *strategyscript.StrategyScriptAccessUseCase,
	backtestRunService *BacktestRunService,
) *BacktestApplication {
	return &BacktestApplication{
		strategyScriptAccessUseCase: strategyScriptAccessUseCase,
		backtestRunService:          backtestRunService,
	}
}

// SubmitBacktest queues a spot replay of the named strategy script or the caller's own algorithm; the value kind is ignored because a replay always reads signals.
func (backtestApplication *BacktestApplication) SubmitBacktest(
	executionContext context.Context, viewerID uint, submissionDto BacktestSubmissionDto,
) (BacktestRunDto, error) {
	runSubjectDomain, subjectError := submissionDto.RunSubject.ToDomain()
	if subjectError != nil {
		return BacktestRunDto{}, subjectError
	}
	runnableStrategyScriptDto, resolveError := backtestApplication.resolveReplayable(
		executionContext, viewerID, runSubjectDomain, market.MarketDataKindKCandle)
	if resolveError != nil {
		return BacktestRunDto{}, resolveError
	}

	return backtestApplication.submit(executionContext, viewerID, runSubjectDomain,
		BacktestRunSpotScript, submissionDto.ToRunRequestDto(runnableStrategyScriptDto))
}

func (backtestApplication *BacktestApplication) SubmitContractBacktest(
	executionContext context.Context, viewerID uint, submissionDto ContractBacktestSubmissionDto,
) (BacktestRunDto, error) {
	runSubjectDomain, subjectError := submissionDto.RunSubject.ToDomain()
	if subjectError != nil {
		return BacktestRunDto{}, subjectError
	}
	runnableStrategyScriptDto, resolveError := backtestApplication.resolveReplayable(
		executionContext, viewerID, runSubjectDomain, market.MarketDataKindContractKCandle)
	if resolveError != nil {
		return BacktestRunDto{}, resolveError
	}

	return backtestApplication.submit(executionContext, viewerID, runSubjectDomain,
		BacktestRunContractScript, submissionDto.ToRunRequestDto(runnableStrategyScriptDto))
}

// submit names the run after the script it replays only once the request is accepted; an unsaved algorithm or a script the viewer cannot read by name has no name to give.
func (backtestApplication *BacktestApplication) submit(
	executionContext context.Context,
	viewerID uint,
	runSubjectDomain strategyscript.RunSubjectDomain,
	kind BacktestRunKindVo,
	runRequest BacktestRunRequestDto,
) (BacktestRunDto, error) {
	if validationError := backtestApplication.backtestRunService.ValidateRequest(
		executionContext, kind, runRequest); validationError != nil {
		return BacktestRunDto{}, validationError
	}

	submission := BacktestRunSubmissionDto{Kind: string(kind), Request: runRequest}
	if strategyScriptID, namesAStrategyScript := runSubjectDomain.NamedStrategyScriptID(); namesAStrategyScript {
		submission.StrategyScriptID = &strategyScriptID
		if strategyScriptDto, readError := backtestApplication.strategyScriptAccessUseCase.GetStrategyScript(
			executionContext, viewerID, strategyScriptID); readError == nil {
			submission.SubjectName = strategyScriptDto.Name
		}
	}

	return backtestApplication.backtestRunService.Submit(executionContext, viewerID, submission)
}

// resolveReplayable returns the written script or the visible named one, refusing a named script built for the other market kind rather than reporting it as malformed.
func (backtestApplication *BacktestApplication) resolveReplayable(
	executionContext context.Context,
	viewerID uint,
	runSubjectDomain strategyscript.RunSubjectDomain,
	replayedMarketDataKind market.MarketDataKindVo,
) (strategyscript.RunnableStrategyScriptDto, error) {
	strategyScriptID, namesAStrategyScript := runSubjectDomain.NamedStrategyScriptID()
	if !namesAStrategyScript {
		return runSubjectDomain.ToRunnableDto(), nil
	}

	resolved, resolveError := backtestApplication.strategyScriptAccessUseCase.ResolveRunnableStrategyScript(
		executionContext, viewerID, strategyScriptID)
	if resolveError != nil {
		return strategyscript.RunnableStrategyScriptDto{}, resolveError
	}

	marketDataKind, kindError := market.NewMarketDataKindDomain(resolved.MarketDataKind)
	if kindError != nil {
		return strategyscript.RunnableStrategyScriptDto{}, kindError
	}
	if mismatchError := strategyscript.NewStrategyScriptMarketDataKindDomain(marketDataKind).
		RequireReplayableAs(replayedMarketDataKind); mismatchError != nil {
		return strategyscript.RunnableStrategyScriptDto{}, mismatchError
	}

	usage, usageError := strategyscript.NewStrategyScriptUsageDomain(resolved.Usage)
	if usageError != nil {
		return strategyscript.RunnableStrategyScriptDto{}, usageError
	}
	if calculationError := usage.RequireCalculation("回測"); calculationError != nil {
		return strategyscript.RunnableStrategyScriptDto{}, calculationError
	}

	return resolved, nil
}

// BacktestService is the application layer's only entry point for replaying strategy scripts over past market data; it only sequences the domain steps.
type BacktestService struct {
	kCandleRepository    kcandle.IKCandleRepository
	indicatorScriptProxy indicator.IIndicatorScriptProxy
	now                  func() time.Time
	// tradingSymbolReader and marketCatalogDomain only tell a replay which market's year to annualise by.
	tradingSymbolReader   ITradingSymbolReader
	marketCatalogDomain   market.MarketCatalogDomain
	maxCandleCount        int
	defaultWarmupBarCount int
}

func NewBacktestService(
	kCandleRepository kcandle.IKCandleRepository,
	indicatorScriptProxy indicator.IIndicatorScriptProxy,
	now func() time.Time,
	tradingSymbolReader ITradingSymbolReader,
	marketCatalogDomain market.MarketCatalogDomain,
	maxCandleCount int,
	defaultWarmupBarCount int,
) *BacktestService {
	return &BacktestService{
		kCandleRepository:     kCandleRepository,
		indicatorScriptProxy:  indicatorScriptProxy,
		now:                   now,
		tradingSymbolReader:   tradingSymbolReader,
		marketCatalogDomain:   marketCatalogDomain,
		maxCandleCount:        maxCandleCount,
		defaultWarmupBarCount: defaultWarmupBarCount,
	}
}

// ValidateBacktest judges a request exactly as a replay would before reading any candle, so nothing invalid is ever queued.
func (backtestService *BacktestService) ValidateBacktest(requestDto BacktestRequestDto) error {
	backtestDomain, validationError := NewBacktestDomain(
		requestDto, backtestService.maxCandleCount, backtestService.now())
	if validationError != nil {
		return validationError
	}

	return backtestDomain.RequireSpotParameters()
}

func (backtestService *BacktestService) ValidateTradingStrategyBacktest(
	requestDto TradingStrategyBacktestRequestDto,
) error {
	_, validationError := NewTradingStrategyBacktestDomain(
		requestDto, backtestService.maxCandleCount, backtestService.now())

	return validationError
}

// RunBacktest replays the script over every finished candle, oldest first, each run seeing the candles up to its own within the declared look-back; progress, when a sink is given, is reported per candle.
func (backtestService *BacktestService) RunBacktest(
	executionContext context.Context,
	requestDto BacktestRequestDto,
	progress indicator.IReplayProgressSink,
) (BacktestResultDto, error) {
	replay, replayError := backtestService.replayScript(executionContext, requestDto, progress)
	if replayError != nil {
		return BacktestResultDto{}, replayError
	}

	return replay.ToDto(), nil
}

// RunBacktestSleeve is RunBacktest for one symbol of a portfolio, keeping what the portfolio's own figures need.
func (backtestService *BacktestService) RunBacktestSleeve(
	executionContext context.Context,
	requestDto BacktestRequestDto,
	progress indicator.IReplayProgressSink,
) (BacktestSleeveDomain, error) {
	replay, replayError := backtestService.replayScript(executionContext, requestDto, progress)
	if replayError != nil {
		return BacktestSleeveDomain{}, replayError
	}

	return replay.ToSleeve(), nil
}

// RunTradingStrategyBacktest replays a whole trading strategy; candles are read once so every source sees the identical stretch, and progress counts every source's bars.
func (backtestService *BacktestService) RunTradingStrategyBacktest(
	executionContext context.Context,
	requestDto TradingStrategyBacktestRequestDto,
	progress indicator.IReplayProgressSink,
) (BacktestResultDto, error) {
	replay, replayError := backtestService.replayTradingStrategy(executionContext, requestDto, progress)
	if replayError != nil {
		return BacktestResultDto{}, replayError
	}

	return replay.ToDto(), nil
}

// RunTradingStrategyBacktestSleeve is RunTradingStrategyBacktest for one symbol of a portfolio.
func (backtestService *BacktestService) RunTradingStrategyBacktestSleeve(
	executionContext context.Context,
	requestDto TradingStrategyBacktestRequestDto,
	progress indicator.IReplayProgressSink,
) (BacktestSleeveDomain, error) {
	replay, replayError := backtestService.replayTradingStrategy(executionContext, requestDto, progress)
	if replayError != nil {
		return BacktestSleeveDomain{}, replayError
	}

	return replay.ToSleeve(), nil
}

func (backtestService *BacktestService) replayScript(
	executionContext context.Context,
	requestDto BacktestRequestDto,
	progress indicator.IReplayProgressSink,
) (BacktestReplayDomain, error) {
	allowance := NewReplayAllowanceDomain(requestDto.TimeAllowance)
	replayContext, stopReplaying := allowance.Bound(executionContext)
	defer stopReplaying()

	if requestDto.DefaultWarmupBarCount == 0 {
		requestDto.DefaultWarmupBarCount = backtestService.defaultWarmupBarCount
	}
	backtestDomain, validationError := NewBacktestDomain(
		requestDto, backtestService.maxCandleCount, backtestService.now())
	if validationError != nil {
		return BacktestReplayDomain{}, validationError
	}
	if kindError := backtestDomain.RequireSpotParameters(); kindError != nil {
		return BacktestReplayDomain{}, kindError
	}

	market, marketError := backtestService.marketOf(replayContext, backtestDomain.Symbol())
	if marketError != nil {
		return BacktestReplayDomain{}, allowance.RefusalFor(replayContext, marketError)
	}

	kCandles, findError := backtestService.kCandleRepository.FindInRange(
		replayContext, backtestDomain.KCandleQuery(), backtestDomain.SourceCandleLimit())
	if findError != nil {
		return BacktestReplayDomain{}, allowance.RefusalFor(replayContext, findError)
	}

	// Adjusted once, before anything reads them, so signals, fills and the benchmark all see one series.
	kCandles = kcandle.NewPriceAdjustmentDomain(market).Adjusted(backtestDomain.ReplayedCandles(kCandles))

	inputKCandles, selectionError := backtestDomain.SelectInputCandles(kCandles)
	if selectionError != nil {
		return BacktestReplayDomain{}, allowance.RefusalFor(replayContext, selectionError)
	}

	perCandleIndicatorValues, executionError := backtestService.indicatorScriptProxy.ExecuteForEachCandle(
		replayContext,
		requestDto.Script,
		backtestDomain.ResultType(),
		inputKCandles,
		backtestDomain.Parameters(),
		progress)
	if executionError != nil {
		return BacktestReplayDomain{}, allowance.RefusalFor(replayContext, executionError)
	}

	return backtestDomain.ReadyToReplay(
		inputKCandles, signalsOf(perCandleIndicatorValues), nil, market), nil
}

func (backtestService *BacktestService) replayTradingStrategy(
	executionContext context.Context,
	requestDto TradingStrategyBacktestRequestDto,
	progress indicator.IReplayProgressSink,
) (BacktestReplayDomain, error) {
	allowance := NewReplayAllowanceDomain(requestDto.TimeAllowance)
	replayContext, stopReplaying := allowance.Bound(executionContext)
	defer stopReplaying()

	if requestDto.DefaultWarmupBarCount == 0 {
		requestDto.DefaultWarmupBarCount = backtestService.defaultWarmupBarCount
	}
	tradingStrategyBacktestDomain, validationError := NewTradingStrategyBacktestDomain(
		requestDto, backtestService.maxCandleCount, backtestService.now())
	if validationError != nil {
		return BacktestReplayDomain{}, validationError
	}

	market, marketError := backtestService.marketOf(replayContext, tradingStrategyBacktestDomain.Symbol())
	if marketError != nil {
		return BacktestReplayDomain{}, allowance.RefusalFor(replayContext, marketError)
	}

	kCandles, findError := backtestService.kCandleRepository.FindInRange(
		replayContext,
		tradingStrategyBacktestDomain.KCandleQuery(),
		tradingStrategyBacktestDomain.SourceCandleLimit())
	if findError != nil {
		return BacktestReplayDomain{}, allowance.RefusalFor(replayContext, findError)
	}

	// Adjusted once, before anything reads them, so signals, fills and the benchmark all see one series.
	kCandles = kcandle.NewPriceAdjustmentDomain(market).Adjusted(tradingStrategyBacktestDomain.ReplayedCandles(kCandles))

	inputKCandles, selectionError := tradingStrategyBacktestDomain.SelectInputCandles(kCandles)
	if selectionError != nil {
		return BacktestReplayDomain{}, allowance.RefusalFor(replayContext, selectionError)
	}

	sourceCount := tradingStrategyBacktestDomain.SourceCount()
	signalsBySource := make([][]position.SignalDomain, 0, sourceCount)
	for sourceIndex := range sourceCount {
		sourceKCandles := inputKCandles
		if !tradingStrategyBacktestDomain.SourceIsAtPace(sourceIndex) {
			sourceKCandles = tradingStrategyBacktestDomain.SourceInputCandles(sourceIndex, kCandles)
			if len(sourceKCandles) == 0 {
				signalsBySource = append(signalsBySource, tradingStrategyBacktestDomain.SignalsAtPace(
					sourceIndex, nil, nil, inputKCandles))

				continue
			}
		}

		perCandleIndicatorValues, executionError := backtestService.indicatorScriptProxy.ExecuteForEachCandle(
			replayContext,
			tradingStrategyBacktestDomain.SourceScript(sourceIndex),
			tradingStrategyBacktestDomain.ResultType(),
			sourceKCandles,
			tradingStrategyBacktestDomain.SourceParameters(sourceIndex),
			newSourceReplayProgress(progress, sourceIndex, sourceCount))
		// One failing source ends the replay; missing signals would silently make conditions false.
		if executionError != nil {
			return BacktestReplayDomain{}, allowance.RefusalFor(replayContext, executionError)
		}

		sourceSignals := signalsOf(perCandleIndicatorValues)
		if !tradingStrategyBacktestDomain.SourceIsAtPace(sourceIndex) {
			sourceSignals = tradingStrategyBacktestDomain.SignalsAtPace(
				sourceIndex, sourceKCandles, sourceSignals, inputKCandles)
		}

		signalsBySource = append(signalsBySource, sourceSignals)
	}

	return tradingStrategyBacktestDomain.ReadyToReplay(inputKCandles, signalsBySource, market), nil
}

// marketOf reads an unregistered symbol as the round-the-clock fallback market, as every other spot path does.
func (backtestService *BacktestService) marketOf(
	executionContext context.Context, symbol string,
) (market.MarketDomain, error) {
	registeredSymbol, _, findSymbolError := backtestService.tradingSymbolReader.
		FindBySymbol(executionContext, symbol)
	if findSymbolError != nil {
		return market.MarketDomain{}, findSymbolError
	}

	return backtestService.marketCatalogDomain.MarketOf(registeredSymbol.Market), nil
}

func signalsOf(perCandleIndicatorValues []map[string]indicator.IndicatorValueVo) []position.SignalDomain {
	signals := make([]position.SignalDomain, 0, len(perCandleIndicatorValues))
	for _, indicatorValues := range perCandleIndicatorValues {
		signals = append(signals, position.NewSignalDomain(indicatorValues[position.SignalIndicatorKey].Signal))
	}

	return signals
}
