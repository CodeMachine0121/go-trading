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

// BacktestSubmissionUseCase queues replays of strategy scripts.
type BacktestSubmissionUseCase struct {
	strategyScriptAccessUseCase *strategyscript.StrategyScriptAccessUseCase
	backtestRunUseCase          *BacktestRunUseCase
}

func NewBacktestSubmissionUseCase(
	strategyScriptAccessUseCase *strategyscript.StrategyScriptAccessUseCase,
	backtestRunUseCase *BacktestRunUseCase,
) *BacktestSubmissionUseCase {
	return &BacktestSubmissionUseCase{
		strategyScriptAccessUseCase: strategyScriptAccessUseCase,
		backtestRunUseCase:          backtestRunUseCase,
	}
}

// Submit queues a spot replay of the named strategy script or the caller's own algorithm; the value kind is ignored
// because a replay always reads signals.
func (u *BacktestSubmissionUseCase) Submit(
	ctx context.Context, viewerID uint, submissionDto BacktestSubmissionDto,
) (BacktestRunDto, error) {
	runSubjectDomain, err := submissionDto.RunSubject.ToDomain()
	if err != nil {
		return BacktestRunDto{}, err
	}
	runnableStrategyScriptDto, err := u.resolveReplayable(
		ctx, viewerID, runSubjectDomain, market.MarketDataKindKCandle)
	if err != nil {
		return BacktestRunDto{}, err
	}

	return u.submit(ctx, viewerID, runSubjectDomain,
		BacktestRunSpotScript, submissionDto.ToRunRequestDto(runnableStrategyScriptDto))
}

func (u *BacktestSubmissionUseCase) SubmitContract(
	ctx context.Context, viewerID uint, submissionDto ContractBacktestSubmissionDto,
) (BacktestRunDto, error) {
	runSubjectDomain, err := submissionDto.RunSubject.ToDomain()
	if err != nil {
		return BacktestRunDto{}, err
	}
	runnableStrategyScriptDto, err := u.resolveReplayable(
		ctx, viewerID, runSubjectDomain, market.MarketDataKindContractKCandle)
	if err != nil {
		return BacktestRunDto{}, err
	}

	return u.submit(ctx, viewerID, runSubjectDomain,
		BacktestRunContractScript, submissionDto.ToRunRequestDto(runnableStrategyScriptDto))
}

// submit names the run after the script it replays only once the request is accepted; an unsaved algorithm or a script
// the viewer cannot read by name has no name to give.
func (u *BacktestSubmissionUseCase) submit(
	ctx context.Context,
	viewerID uint,
	runSubjectDomain strategyscript.RunSubjectDomain,
	kind BacktestRunKindVo,
	runRequest BacktestRunRequestDto,
) (BacktestRunDto, error) {
	if err := u.backtestRunUseCase.ValidateRequest(
		ctx, kind, runRequest); err != nil {
		return BacktestRunDto{}, err
	}

	submission := BacktestRunSubmissionDto{Kind: string(kind), Request: runRequest}
	if strategyScriptID, namesAStrategyScript := runSubjectDomain.NamedStrategyScriptID(); namesAStrategyScript {
		submission.StrategyScriptID = &strategyScriptID
		if strategyScriptDto, err := u.strategyScriptAccessUseCase.Get(
			ctx, viewerID, strategyScriptID); err == nil {
			submission.SubjectName = strategyScriptDto.Name
		}
	}

	return u.backtestRunUseCase.Submit(ctx, viewerID, submission)
}

// resolveReplayable returns the written script or the visible named one, refusing a named script built for the other
// market kind rather than reporting it as malformed.
func (u *BacktestSubmissionUseCase) resolveReplayable(
	ctx context.Context,
	viewerID uint,
	runSubjectDomain strategyscript.RunSubjectDomain,
	replayedMarketDataKind market.MarketDataKindVo,
) (strategyscript.RunnableStrategyScriptDto, error) {
	strategyScriptID, namesAStrategyScript := runSubjectDomain.NamedStrategyScriptID()
	if !namesAStrategyScript {
		return runSubjectDomain.ToRunnableDto(), nil
	}

	resolved, err := u.strategyScriptAccessUseCase.ResolveRunnable(
		ctx, viewerID, strategyScriptID)
	if err != nil {
		return strategyscript.RunnableStrategyScriptDto{}, err
	}

	marketDataKind, err := market.NewMarketDataKindDomain(resolved.MarketDataKind)
	if err != nil {
		return strategyscript.RunnableStrategyScriptDto{}, err
	}
	if mismatchError := strategyscript.NewStrategyScriptMarketDataKindDomain(marketDataKind).
		CheckReplayableAs(replayedMarketDataKind); mismatchError != nil {
		return strategyscript.RunnableStrategyScriptDto{}, mismatchError
	}

	usage, err := strategyscript.NewStrategyScriptUsageDomain(resolved.Usage)
	if err != nil {
		return strategyscript.RunnableStrategyScriptDto{}, err
	}
	if calculationError := usage.CheckCalculation("回測"); calculationError != nil {
		return strategyscript.RunnableStrategyScriptDto{}, calculationError
	}

	return resolved, nil
}

// BacktestUseCase is the application layer's only entry point for replaying strategy scripts over past market data; it
// only sequences the domain steps.
type BacktestUseCase struct {
	kCandleRepository    kcandle.IKCandleRepository
	indicatorScriptProxy indicator.IIndicatorScriptProxy
	now                  func() time.Time
	// tradingSymbolReader and marketCatalogDomain only tell a replay which market's year to annualise by.
	tradingSymbolReader   ITradingSymbolReader
	marketCatalogDomain   market.MarketCatalogDomain
	maxCandleCount        int
	defaultWarmupBarCount int
}

func NewBacktestUseCase(
	kCandleRepository kcandle.IKCandleRepository,
	indicatorScriptProxy indicator.IIndicatorScriptProxy,
	now func() time.Time,
	tradingSymbolReader ITradingSymbolReader,
	marketCatalogDomain market.MarketCatalogDomain,
	maxCandleCount int,
	defaultWarmupBarCount int,
) *BacktestUseCase {
	return &BacktestUseCase{
		kCandleRepository:     kCandleRepository,
		indicatorScriptProxy:  indicatorScriptProxy,
		now:                   now,
		tradingSymbolReader:   tradingSymbolReader,
		marketCatalogDomain:   marketCatalogDomain,
		maxCandleCount:        maxCandleCount,
		defaultWarmupBarCount: defaultWarmupBarCount,
	}
}

// Validate judges a request exactly as a replay would before reading any candle, so nothing invalid is ever queued.
func (u *BacktestUseCase) Validate(requestDto BacktestRequestDto) error {
	backtestDomain, err := NewBacktestDomain(
		requestDto, u.maxCandleCount, u.now())
	if err != nil {
		return err
	}

	return backtestDomain.CheckSpotParameters()
}

func (u *BacktestUseCase) ValidateTradingStrategy(
	requestDto TradingStrategyBacktestRequestDto,
) error {
	_, err := NewTradingStrategyBacktestDomain(
		requestDto, u.maxCandleCount, u.now())

	return err
}

// Run replays the script over every finished candle, oldest first, each run seeing the candles up to its own within the
// declared look-back; progress, when a sink is given, is reported per candle.
func (u *BacktestUseCase) Run(
	ctx context.Context,
	requestDto BacktestRequestDto,
	progress indicator.IReplayProgressSink,
) (BacktestResultDto, error) {
	replay, err := u.replayScript(ctx, requestDto, progress)
	if err != nil {
		return BacktestResultDto{}, err
	}

	return replay.ToDto(), nil
}

// ValidateSleeve is Validate, or ValidateTradingStrategy, for one symbol of a portfolio.
func (u *BacktestUseCase) ValidateSleeve(sleeveRequest BacktestRunRequestDto) error {
	if sleeveRequest.SpotScript != nil {
		return u.Validate(*sleeveRequest.SpotScript)
	}

	return u.ValidateTradingStrategy(*sleeveRequest.SpotTradingStrategy)
}

// RunSleeve replays one symbol of a portfolio, keeping what the portfolio's own figures need.
func (u *BacktestUseCase) RunSleeve(
	ctx context.Context,
	sleeveRequest BacktestRunRequestDto,
	progress indicator.IReplayProgressSink,
) (BacktestSleeveDomain, error) {
	if sleeveRequest.SpotScript != nil {
		return sleeveOf(u.replayScript(ctx, *sleeveRequest.SpotScript, progress))
	}

	return sleeveOf(u.replayTradingStrategy(ctx, *sleeveRequest.SpotTradingStrategy, progress))
}

// RunTradingStrategy replays a whole trading strategy; candles are read once so every source sees the identical
// stretch, and progress counts every source's bars.
func (u *BacktestUseCase) RunTradingStrategy(
	ctx context.Context,
	requestDto TradingStrategyBacktestRequestDto,
	progress indicator.IReplayProgressSink,
) (BacktestResultDto, error) {
	replay, err := u.replayTradingStrategy(ctx, requestDto, progress)
	if err != nil {
		return BacktestResultDto{}, err
	}

	return replay.ToDto(), nil
}

func (u *BacktestUseCase) replayScript(
	ctx context.Context,
	requestDto BacktestRequestDto,
	progress indicator.IReplayProgressSink,
) (BacktestReplayDomain, error) {
	allowance := NewReplayAllowanceDomain(requestDto.TimeAllowance)
	replayContext, stopReplaying := allowance.Bound(ctx)
	defer stopReplaying()

	requestDto.DefaultWarmupBarCount = cmp.Or(requestDto.DefaultWarmupBarCount, u.defaultWarmupBarCount)
	backtestDomain, err := NewBacktestDomain(
		requestDto, u.maxCandleCount, u.now())
	if err != nil {
		return BacktestReplayDomain{}, err
	}
	if kindError := backtestDomain.CheckSpotParameters(); kindError != nil {
		return BacktestReplayDomain{}, kindError
	}

	candles, err := u.readReplayCandles(replayContext, backtestDomain)
	if err != nil {
		return BacktestReplayDomain{}, allowance.RefusalFor(replayContext, err)
	}
	signals, err := u.signalsOver(replayContext, backtestDomain,
		SignalScriptVo{Script: requestDto.Script, Parameters: backtestDomain.Parameters()}, candles.InputKCandles, progress)
	if err != nil {
		return BacktestReplayDomain{}, allowance.RefusalFor(replayContext, err)
	}

	return backtestDomain.ReadyToReplay(candles.InputKCandles, signals, nil, candles.Market), nil
}

func (u *BacktestUseCase) replayTradingStrategy(
	ctx context.Context,
	requestDto TradingStrategyBacktestRequestDto,
	progress indicator.IReplayProgressSink,
) (BacktestReplayDomain, error) {
	allowance := NewReplayAllowanceDomain(requestDto.TimeAllowance)
	replayContext, stopReplaying := allowance.Bound(ctx)
	defer stopReplaying()

	requestDto.DefaultWarmupBarCount = cmp.Or(requestDto.DefaultWarmupBarCount, u.defaultWarmupBarCount)
	tradingStrategyBacktestDomain, err := NewTradingStrategyBacktestDomain(
		requestDto, u.maxCandleCount, u.now())
	if err != nil {
		return BacktestReplayDomain{}, err
	}

	backtestDomain := tradingStrategyBacktestDomain.Backtest()
	candles, err := u.readReplayCandles(replayContext, backtestDomain)
	if err != nil {
		return BacktestReplayDomain{}, allowance.RefusalFor(replayContext, err)
	}

	sourceCount := tradingStrategyBacktestDomain.SourceCount()
	signalsBySource := make([][]position.SignalDomain, 0, sourceCount)
	for sourceIndex := range sourceCount {
		sourceKCandles := tradingStrategyBacktestDomain.SourceCandles(sourceIndex, candles)
		sourceSignals := []position.SignalDomain(nil)
		// A coarser source with not one finished bar has nothing to run on.
		if len(sourceKCandles) > 0 {
			executed, signalsError := u.signalsOver(replayContext, backtestDomain,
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
func (u *BacktestUseCase) readReplayCandles(
	ctx context.Context, backtestDomain BacktestDomain,
) (SpotReplayCandlesVo, error) {
	registeredSymbol, _, err := u.tradingSymbolReader.
		FindBySymbol(ctx, backtestDomain.Symbol())
	if err != nil {
		return SpotReplayCandlesVo{}, err
	}
	market := u.marketCatalogDomain.MarketOf(registeredSymbol.Market)

	kCandles, err := u.kCandleRepository.ListInRange(
		ctx, backtestDomain.KCandleQuery(), backtestDomain.SourceCandleLimit())
	if err != nil {
		return SpotReplayCandlesVo{}, err
	}

	// Adjusted once, before anything reads them, so signals, fills and the benchmark all see one series.
	kCandles = kcandle.NewPriceAdjustmentDomain(market).Adjusted(backtestDomain.ReplayedCandles(kCandles))

	inputKCandles, err := backtestDomain.SelectInputCandles(kCandles)
	if err != nil {
		return SpotReplayCandlesVo{}, err
	}

	return SpotReplayCandlesVo{Market: market, KCandles: kCandles, InputKCandles: inputKCandles}, nil
}

// signalsOver runs one script over the candles it reads, once per candle.
func (u *BacktestUseCase) signalsOver(
	ctx context.Context,
	backtestDomain BacktestDomain,
	signalScript SignalScriptVo,
	kCandles []kcandle.KCandleVo,
	progress indicator.IReplayProgressSink,
) ([]position.SignalDomain, error) {
	perCandleIndicatorValues, err := u.indicatorScriptProxy.ExecuteForEachCandle(
		ctx, signalScript.Script, backtestDomain.ResultType(), kCandles, signalScript.Parameters, progress)
	if err != nil {
		return nil, err
	}

	return signalsOf(perCandleIndicatorValues), nil
}

func sleeveOf(replay BacktestReplayDomain, err error) (BacktestSleeveDomain, error) {
	if err != nil {
		return BacktestSleeveDomain{}, err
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
