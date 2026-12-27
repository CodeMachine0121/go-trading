package kcandle

import (
	"context"
	"errors"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// KCandleIngester is the one path every fetched K candle takes into storage, whatever market reported it: fetch a
// window, keep what has closed and passes that market's rules, store it, and note the outcome on the symbol's report.
type KCandleIngester[Reported IReportedKCandle[Candle], Candle IOpenedCandle] struct {
	candleRepository IIngestedCandleRepository[Candle]
	candleSource     IReportedKCandleSource[Reported]
}

func NewKCandleIngester[Reported IReportedKCandle[Candle], Candle IOpenedCandle](
	candleRepository IIngestedCandleRepository[Candle], candleSource IReportedKCandleSource[Reported],
) KCandleIngester[Reported, Candle] {
	return KCandleIngester[Reported, Candle]{candleRepository: candleRepository, candleSource: candleSource}
}

// BackfillWindow asks from the target's latest stored candle, bounded by the lookback.
func (ingester KCandleIngester[Reported, Candle]) BackfillWindow(
	executionContext context.Context, ingestionDomain KCandleIngestionDomain, target KCandleIngestionTargetVo,
) (market.KCandleFetchWindowVo, error) {
	latestStored, findError := ingester.candleRepository.FindLatest(executionContext, target.Symbol, 1)
	if findError != nil {
		return market.KCandleFetchWindowVo{}, findError
	}

	if len(latestStored) == 0 {
		return ingestionDomain.BackfillWindow(target.Symbol, target.Market.Value(), time.Time{}), nil
	}

	return ingestionDomain.BackfillWindow(
		target.Symbol, target.Market.Value(), latestStored[0].OpenedAt()), nil
}

// IngestWindow fetches one target's window, clamped to its trading session so closed hours are simply empty windows,
// and replaces what is stored of it. A source or window failure ends only this target; a candle that breaks its rules
// or cannot be stored only skips itself.
func (ingester KCandleIngester[Reported, Candle]) IngestWindow(
	executionContext context.Context,
	ingestionDomain KCandleIngestionDomain,
	target KCandleIngestionTargetVo,
	windowOf func(target KCandleIngestionTargetVo) (market.KCandleFetchWindowVo, error),
) KCandleSymbolIngestionReportDto {
	symbolReport := NewKCandleSymbolIngestionReportDomain(target.Symbol, target.Market.Value())

	window, windowError := windowOf(target)
	if windowError != nil {
		symbolReport.NoteFetchFailure(windowError.Error())

		return symbolReport.ToDto()
	}

	tradableWindow := target.Market.ClampToTradingSession(window)
	if tradableWindow.IsEmpty() {
		return symbolReport.ToDto()
	}

	candles, fetchError := ingester.fetch(executionContext, ingestionDomain, tradableWindow, symbolReport)
	if fetchError != nil {
		symbolReport.NoteFetchFailure(fetchError.Error())

		return symbolReport.ToDto()
	}

	for _, candle := range candles {
		if _, saveError := ingester.candleRepository.Save(executionContext, candle); saveError != nil {
			symbolReport.NoteSkipped(SkippedKCandleDto{
				OpenTime: candle.OpenedAt().UTC(),
				Reason:   saveError.Error(),
			})
			continue
		}

		symbolReport.NoteStored(1)
	}

	return symbolReport.ToDto()
}

// WalkHistory fills a stretch chunk by chunk with only the candles it misses, so memory stays flat and a failed walk
// keeps the chunks already stored; chunks already complete are not asked for.
// Progress is reported through recordProgress, not the return, so partial work is recorded even when the walk stops
// early; the error is only this system breaking, never the source refusing.
func (ingester KCandleIngester[Reported, Candle]) WalkHistory(
	executionContext context.Context,
	ingestionDomain KCandleIngestionDomain,
	target KCandleIngestionTargetVo,
	chunks []market.KCandleFetchWindowVo,
	recordProgress func(completedChunks int, symbolReport KCandleSymbolIngestionReportDto),
) error {
	symbolReport := NewKCandleSymbolIngestionReportDomain(target.Symbol, target.Market.Value())

	for chunkIndex, chunk := range chunks {
		recordProgress(chunkIndex, symbolReport.ToDto())

		tradableChunk := target.Market.ClampToTradingSession(chunk)
		if tradableChunk.IsEmpty() {
			continue
		}

		alreadyHeld, countError := ingester.candleRepository.CountInRange(
			executionContext, target.Symbol, tradableChunk.StartTime, tradableChunk.EndTime)
		if countError != nil {
			recordProgress(chunkIndex, symbolReport.ToDto())

			return countError
		}
		if alreadyHeld >= target.Market.TradingKCandleCountBetween(tradableChunk.StartTime, tradableChunk.EndTime) {
			symbolReport.NoteHeldInFull()

			continue
		}

		candles, fetchError := ingester.fetch(executionContext, ingestionDomain, tradableChunk, symbolReport)
		if fetchError != nil {
			// A chunk is one trading day, so a source holding nothing for it is a closed day the calendar did not
			// know; skip it rather than give up on the years after it.
			isHeldNowhere := errors.Is(fetchError, ErrMarketDataNotHeld)
			if isHeldNowhere && symbolReport.NotePresumedClosedDay(fetchError.Error()) {
				continue
			}
			if !isHeldNowhere {
				symbolReport.NoteFetchFailure(fetchError.Error())
			}

			// Abandon the rest instead of hammering a refusing source into a ban; stored chunks stay and a rerun
			// resumes from them.
			recordProgress(chunkIndex, symbolReport.ToDto())

			return nil
		}

		storedCount, saveError := ingester.candleRepository.SaveAllIfAbsent(executionContext, candles)
		if saveError != nil {
			recordProgress(chunkIndex, symbolReport.ToDto())

			return saveError
		}

		symbolReport.NoteStored(storedCount)
	}

	recordProgress(len(chunks), symbolReport.ToDto())

	return nil
}

// fetch returns the candles worth storing and notes the ones that broke their rules; the still-running minute is
// dropped without a word, because its figures are provisional. A refusal is returned without being noted.
func (ingester KCandleIngester[Reported, Candle]) fetch(
	executionContext context.Context,
	ingestionDomain KCandleIngestionDomain,
	window market.KCandleFetchWindowVo,
	symbolReport *KCandleSymbolIngestionReportDomain,
) ([]Candle, error) {
	reportedCandles, fetchError := ingester.candleSource.FetchKCandles(executionContext, window)
	if fetchError != nil {
		return nil, fetchError
	}
	symbolReport.NoteAsked()

	candles := make([]Candle, 0, len(reportedCandles))
	for _, reportedCandle := range reportedCandles {
		if !ingestionDomain.HasClosed(reportedCandle.OpenedAt()) {
			continue
		}

		candle, validationError := reportedCandle.ToStoredCandle(ingestionDomain.CurrentTime())
		if validationError != nil {
			symbolReport.NoteSkipped(SkippedKCandleDto{
				OpenTime: reportedCandle.OpenedAt().UTC(),
				Reason:   validationError.Error(),
			})
			continue
		}

		candles = append(candles, candle)
	}

	return candles, nil
}
