package service

import (
	"context"

	domaininterface "github.com/CodeMachine0121/go-trading/internal/domain/interface"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// BacktestService is the application layer's only entry point for replaying strategy scripts over past market data; it only sequences the domain steps.
type BacktestService struct {
	kCandleRepository    kcandle.IKCandleRepository
	indicatorScriptProxy domaininterface.IIndicatorScriptProxy
	clockProxy           domaininterface.IClockProxy
	// tradingSymbolRepository and marketCatalogDomain only tell a replay which market's year to annualise by.
	tradingSymbolRepository tradingsymbol.ITradingSymbolRepository
	marketCatalogDomain     market.MarketCatalogDomain
	maxCandleCount          int
	defaultWarmupBarCount   int
}

func NewBacktestService(
	kCandleRepository kcandle.IKCandleRepository,
	indicatorScriptProxy domaininterface.IIndicatorScriptProxy,
	clockProxy domaininterface.IClockProxy,
	tradingSymbolRepository tradingsymbol.ITradingSymbolRepository,
	marketCatalogDomain market.MarketCatalogDomain,
	maxCandleCount int,
	defaultWarmupBarCount int,
) *BacktestService {
	return &BacktestService{
		kCandleRepository:       kCandleRepository,
		indicatorScriptProxy:    indicatorScriptProxy,
		clockProxy:              clockProxy,
		tradingSymbolRepository: tradingSymbolRepository,
		marketCatalogDomain:     marketCatalogDomain,
		maxCandleCount:          maxCandleCount,
		defaultWarmupBarCount:   defaultWarmupBarCount,
	}
}

// ValidateBacktest judges a request exactly as a replay would before reading any candle, so nothing invalid is ever queued.
func (backtestService *BacktestService) ValidateBacktest(requestDto dto.BacktestRequestDto) error {
	backtestDomain, validationError := domains.NewBacktestDomain(
		requestDto, backtestService.maxCandleCount, backtestService.clockProxy.Now())
	if validationError != nil {
		return validationError
	}

	return backtestDomain.RequireSpotParameters()
}

func (backtestService *BacktestService) ValidateTradingStrategyBacktest(
	requestDto dto.TradingStrategyBacktestRequestDto,
) error {
	_, validationError := domains.NewTradingStrategyBacktestDomain(
		requestDto, backtestService.maxCandleCount, backtestService.clockProxy.Now())

	return validationError
}

// RunBacktest replays the script over every finished candle, oldest first, each run seeing the candles up to its own within the declared look-back; progress, when a sink is given, is reported per candle.
func (backtestService *BacktestService) RunBacktest(
	executionContext context.Context,
	requestDto dto.BacktestRequestDto,
	progress domaininterface.IReplayProgressSink,
) (dto.BacktestResultDto, error) {
	replay, replayError := backtestService.replayScript(executionContext, requestDto, progress)
	if replayError != nil {
		return dto.BacktestResultDto{}, replayError
	}

	return replay.ToDto(), nil
}

// RunBacktestSleeve is RunBacktest for one symbol of a portfolio, keeping what the portfolio's own figures need.
func (backtestService *BacktestService) RunBacktestSleeve(
	executionContext context.Context,
	requestDto dto.BacktestRequestDto,
	progress domaininterface.IReplayProgressSink,
) (domains.BacktestSleeveDomain, error) {
	replay, replayError := backtestService.replayScript(executionContext, requestDto, progress)
	if replayError != nil {
		return domains.BacktestSleeveDomain{}, replayError
	}

	return replay.ToSleeve(), nil
}

// RunTradingStrategyBacktest replays a whole trading strategy; candles are read once so every source sees the identical stretch, and progress counts every source's bars.
func (backtestService *BacktestService) RunTradingStrategyBacktest(
	executionContext context.Context,
	requestDto dto.TradingStrategyBacktestRequestDto,
	progress domaininterface.IReplayProgressSink,
) (dto.BacktestResultDto, error) {
	replay, replayError := backtestService.replayTradingStrategy(executionContext, requestDto, progress)
	if replayError != nil {
		return dto.BacktestResultDto{}, replayError
	}

	return replay.ToDto(), nil
}

// RunTradingStrategyBacktestSleeve is RunTradingStrategyBacktest for one symbol of a portfolio.
func (backtestService *BacktestService) RunTradingStrategyBacktestSleeve(
	executionContext context.Context,
	requestDto dto.TradingStrategyBacktestRequestDto,
	progress domaininterface.IReplayProgressSink,
) (domains.BacktestSleeveDomain, error) {
	replay, replayError := backtestService.replayTradingStrategy(executionContext, requestDto, progress)
	if replayError != nil {
		return domains.BacktestSleeveDomain{}, replayError
	}

	return replay.ToSleeve(), nil
}

func (backtestService *BacktestService) replayScript(
	executionContext context.Context,
	requestDto dto.BacktestRequestDto,
	progress domaininterface.IReplayProgressSink,
) (domains.BacktestReplayDomain, error) {
	allowance := domains.NewReplayAllowanceDomain(requestDto.TimeAllowance)
	replayContext, stopReplaying := allowance.Bound(executionContext)
	defer stopReplaying()

	if requestDto.DefaultWarmupBarCount == 0 {
		requestDto.DefaultWarmupBarCount = backtestService.defaultWarmupBarCount
	}
	backtestDomain, validationError := domains.NewBacktestDomain(
		requestDto, backtestService.maxCandleCount, backtestService.clockProxy.Now())
	if validationError != nil {
		return domains.BacktestReplayDomain{}, validationError
	}
	if kindError := backtestDomain.RequireSpotParameters(); kindError != nil {
		return domains.BacktestReplayDomain{}, kindError
	}

	market, marketError := backtestService.marketOf(replayContext, backtestDomain.Symbol())
	if marketError != nil {
		return domains.BacktestReplayDomain{}, allowance.RefusalFor(replayContext, marketError)
	}

	kCandles, findError := backtestService.kCandleRepository.FindInRange(
		replayContext, backtestDomain.KCandleQuery(), backtestDomain.SourceCandleLimit())
	if findError != nil {
		return domains.BacktestReplayDomain{}, allowance.RefusalFor(replayContext, findError)
	}

	// Adjusted once, before anything reads them, so signals, fills and the benchmark all see one series.
	kCandles = kcandle.NewPriceAdjustmentDomain(market).Adjusted(backtestDomain.ReplayedCandles(kCandles))

	inputKCandles, selectionError := backtestDomain.SelectInputCandles(kCandles)
	if selectionError != nil {
		return domains.BacktestReplayDomain{}, allowance.RefusalFor(replayContext, selectionError)
	}

	perCandleIndicatorValues, executionError := backtestService.indicatorScriptProxy.ExecuteForEachCandle(
		replayContext,
		requestDto.Script,
		backtestDomain.ResultType(),
		inputKCandles,
		backtestDomain.Parameters(),
		progress)
	if executionError != nil {
		return domains.BacktestReplayDomain{}, allowance.RefusalFor(replayContext, executionError)
	}

	return backtestDomain.ReadyToReplay(
		inputKCandles, signalsOf(perCandleIndicatorValues), nil, market), nil
}

func (backtestService *BacktestService) replayTradingStrategy(
	executionContext context.Context,
	requestDto dto.TradingStrategyBacktestRequestDto,
	progress domaininterface.IReplayProgressSink,
) (domains.BacktestReplayDomain, error) {
	allowance := domains.NewReplayAllowanceDomain(requestDto.TimeAllowance)
	replayContext, stopReplaying := allowance.Bound(executionContext)
	defer stopReplaying()

	if requestDto.DefaultWarmupBarCount == 0 {
		requestDto.DefaultWarmupBarCount = backtestService.defaultWarmupBarCount
	}
	tradingStrategyBacktestDomain, validationError := domains.NewTradingStrategyBacktestDomain(
		requestDto, backtestService.maxCandleCount, backtestService.clockProxy.Now())
	if validationError != nil {
		return domains.BacktestReplayDomain{}, validationError
	}

	market, marketError := backtestService.marketOf(replayContext, tradingStrategyBacktestDomain.Symbol())
	if marketError != nil {
		return domains.BacktestReplayDomain{}, allowance.RefusalFor(replayContext, marketError)
	}

	kCandles, findError := backtestService.kCandleRepository.FindInRange(
		replayContext,
		tradingStrategyBacktestDomain.KCandleQuery(),
		tradingStrategyBacktestDomain.SourceCandleLimit())
	if findError != nil {
		return domains.BacktestReplayDomain{}, allowance.RefusalFor(replayContext, findError)
	}

	// Adjusted once, before anything reads them, so signals, fills and the benchmark all see one series.
	kCandles = kcandle.NewPriceAdjustmentDomain(market).Adjusted(tradingStrategyBacktestDomain.ReplayedCandles(kCandles))

	inputKCandles, selectionError := tradingStrategyBacktestDomain.SelectInputCandles(kCandles)
	if selectionError != nil {
		return domains.BacktestReplayDomain{}, allowance.RefusalFor(replayContext, selectionError)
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
			return domains.BacktestReplayDomain{}, allowance.RefusalFor(replayContext, executionError)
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
	registeredSymbol, _, findSymbolError := backtestService.tradingSymbolRepository.
		FindBySymbol(executionContext, symbol)
	if findSymbolError != nil {
		return market.MarketDomain{}, findSymbolError
	}

	return backtestService.marketCatalogDomain.MarketOf(registeredSymbol.Market), nil
}

func signalsOf(perCandleIndicatorValues []map[string]vo.IndicatorValueVo) []position.SignalDomain {
	signals := make([]position.SignalDomain, 0, len(perCandleIndicatorValues))
	for _, indicatorValues := range perCandleIndicatorValues {
		signals = append(signals, position.NewSignalDomain(indicatorValues[position.SignalIndicatorKey].Signal))
	}

	return signals
}
