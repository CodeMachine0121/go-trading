package backtest

import (
	"cmp"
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

// ValidateBacktestSleeve is ValidateBacktest, or ValidateTradingStrategyBacktest, for one symbol of a portfolio.
func (backtestService *BacktestService) ValidateBacktestSleeve(sleeveRequest BacktestRunRequestDto) error {
	if sleeveRequest.SpotScript != nil {
		return backtestService.ValidateBacktest(*sleeveRequest.SpotScript)
	}

	return backtestService.ValidateTradingStrategyBacktest(*sleeveRequest.SpotTradingStrategy)
}

// RunBacktestSleeve replays one symbol of a portfolio, keeping what the portfolio's own figures need.
func (backtestService *BacktestService) RunBacktestSleeve(
	executionContext context.Context,
	sleeveRequest BacktestRunRequestDto,
	progress indicator.IReplayProgressSink,
) (BacktestSleeveDomain, error) {
	if sleeveRequest.SpotScript != nil {
		return sleeveOf(backtestService.replayScript(executionContext, *sleeveRequest.SpotScript, progress))
	}

	return sleeveOf(backtestService.replayTradingStrategy(executionContext, *sleeveRequest.SpotTradingStrategy, progress))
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

func (backtestService *BacktestService) replayScript(
	executionContext context.Context,
	requestDto BacktestRequestDto,
	progress indicator.IReplayProgressSink,
) (BacktestReplayDomain, error) {
	allowance := NewReplayAllowanceDomain(requestDto.TimeAllowance)
	replayContext, stopReplaying := allowance.Bound(executionContext)
	defer stopReplaying()

	requestDto.DefaultWarmupBarCount = cmp.Or(requestDto.DefaultWarmupBarCount, backtestService.defaultWarmupBarCount)
	backtestDomain, validationError := NewBacktestDomain(
		requestDto, backtestService.maxCandleCount, backtestService.now())
	if validationError != nil {
		return BacktestReplayDomain{}, validationError
	}
	if kindError := backtestDomain.RequireSpotParameters(); kindError != nil {
		return BacktestReplayDomain{}, kindError
	}

	candles, readError := backtestService.readReplayCandles(replayContext, backtestDomain)
	if readError != nil {
		return BacktestReplayDomain{}, allowance.RefusalFor(replayContext, readError)
	}
	signals, signalsError := backtestService.signalsOver(replayContext, backtestDomain,
		SignalScriptVo{Script: requestDto.Script, Parameters: backtestDomain.Parameters()}, candles.InputKCandles, progress)
	if signalsError != nil {
		return BacktestReplayDomain{}, allowance.RefusalFor(replayContext, signalsError)
	}

	return backtestDomain.ReadyToReplay(candles.InputKCandles, signals, nil, candles.Market), nil
}

func (backtestService *BacktestService) replayTradingStrategy(
	executionContext context.Context,
	requestDto TradingStrategyBacktestRequestDto,
	progress indicator.IReplayProgressSink,
) (BacktestReplayDomain, error) {
	allowance := NewReplayAllowanceDomain(requestDto.TimeAllowance)
	replayContext, stopReplaying := allowance.Bound(executionContext)
	defer stopReplaying()

	requestDto.DefaultWarmupBarCount = cmp.Or(requestDto.DefaultWarmupBarCount, backtestService.defaultWarmupBarCount)
	tradingStrategyBacktestDomain, validationError := NewTradingStrategyBacktestDomain(
		requestDto, backtestService.maxCandleCount, backtestService.now())
	if validationError != nil {
		return BacktestReplayDomain{}, validationError
	}

	backtestDomain := tradingStrategyBacktestDomain.Backtest()
	candles, readError := backtestService.readReplayCandles(replayContext, backtestDomain)
	if readError != nil {
		return BacktestReplayDomain{}, allowance.RefusalFor(replayContext, readError)
	}

	sourceCount := tradingStrategyBacktestDomain.SourceCount()
	signalsBySource := make([][]position.SignalDomain, 0, sourceCount)
	for sourceIndex := range sourceCount {
		sourceKCandles := tradingStrategyBacktestDomain.SourceCandles(sourceIndex, candles)
		sourceSignals := []position.SignalDomain(nil)
		// A coarser source with not one finished bar has nothing to run on.
		if len(sourceKCandles) > 0 {
			executed, signalsError := backtestService.signalsOver(replayContext, backtestDomain,
				tradingStrategyBacktestDomain.SourceSignalScript(sourceIndex), sourceKCandles,
				newSourceReplayProgress(progress, sourceIndex, sourceCount))
			// One failing source ends the replay; missing signals would silently make conditions false.
			if signalsError != nil {
				return BacktestReplayDomain{}, allowance.RefusalFor(replayContext, signalsError)
			}
			sourceSignals = executed
		}

		signalsBySource = append(signalsBySource, tradingStrategyBacktestDomain.SignalsAtPace(
			sourceIndex, sourceKCandles, sourceSignals, candles.InputKCandles))
	}

	return tradingStrategyBacktestDomain.ReadyToReplay(candles.InputKCandles, signalsBySource, candles.Market), nil
}

// readReplayCandles reads an unregistered symbol as the round-the-clock fallback market, as every other spot path does.
func (backtestService *BacktestService) readReplayCandles(
	replayContext context.Context, backtestDomain BacktestDomain,
) (SpotReplayCandlesVo, error) {
	registeredSymbol, _, findSymbolError := backtestService.tradingSymbolReader.
		FindBySymbol(replayContext, backtestDomain.Symbol())
	if findSymbolError != nil {
		return SpotReplayCandlesVo{}, findSymbolError
	}
	market := backtestService.marketCatalogDomain.MarketOf(registeredSymbol.Market)

	kCandles, findError := backtestService.kCandleRepository.FindInRange(
		replayContext, backtestDomain.KCandleQuery(), backtestDomain.SourceCandleLimit())
	if findError != nil {
		return SpotReplayCandlesVo{}, findError
	}

	// Adjusted once, before anything reads them, so signals, fills and the benchmark all see one series.
	kCandles = kcandle.NewPriceAdjustmentDomain(market).Adjusted(backtestDomain.ReplayedCandles(kCandles))

	inputKCandles, selectionError := backtestDomain.SelectInputCandles(kCandles)
	if selectionError != nil {
		return SpotReplayCandlesVo{}, selectionError
	}

	return SpotReplayCandlesVo{Market: market, KCandles: kCandles, InputKCandles: inputKCandles}, nil
}

// signalsOver runs one script over the candles it reads, once per candle.
func (backtestService *BacktestService) signalsOver(
	replayContext context.Context,
	backtestDomain BacktestDomain,
	signalScript SignalScriptVo,
	kCandles []kcandle.KCandleVo,
	progress indicator.IReplayProgressSink,
) ([]position.SignalDomain, error) {
	perCandleIndicatorValues, executionError := backtestService.indicatorScriptProxy.ExecuteForEachCandle(
		replayContext, signalScript.Script, backtestDomain.ResultType(), kCandles, signalScript.Parameters, progress)
	if executionError != nil {
		return nil, executionError
	}

	return signalsOf(perCandleIndicatorValues), nil
}

func sleeveOf(replay BacktestReplayDomain, replayError error) (BacktestSleeveDomain, error) {
	if replayError != nil {
		return BacktestSleeveDomain{}, replayError
	}

	return replay.ToSleeve(), nil
}

func signalsOf(perCandleIndicatorValues []map[string]indicator.IndicatorValueVo) []position.SignalDomain {
	signals := make([]position.SignalDomain, 0, len(perCandleIndicatorValues))
	for _, indicatorValues := range perCandleIndicatorValues {
		signals = append(signals, position.NewSignalDomain(indicatorValues[position.SignalIndicatorKey].Signal))
	}

	return signals
}
