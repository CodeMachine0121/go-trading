package kcandle

import (
	"errors"
	"fmt"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// ErrKCandleIngestionValidation marks an unusable ingestion setting, as opposed to a K candle failing its own rules.
var ErrKCandleIngestionValidation = errors.New("k candle ingestion validation failed")

// ErrMarketDataNotHeld is the source plainly saying it holds no K candles for that symbol on that day, which a history sync presumes is a closed day; any other failure stays a refusal, because mistaking a refusal for a holiday means hammering a refusing source.
var ErrMarketDataNotHeld = errors.New("market data not held by source")

// KCandleIngestionDomain owns every "which candles" rule of automatic ingestion, so the periodic round and startup backfill share one path and differ only in window.
type KCandleIngestionDomain struct {
	currentTime      time.Time
	roundCandleCount int
	backfillLookback time.Duration
}

// NewKCandleIngestionDomain refuses non-positive settings and raises a lookback below one coarsest bucket to that bucket, since bucket alignment would otherwise far overshoot a tiny lookback.
func NewKCandleIngestionDomain(
	currentTime time.Time,
	roundCandleCount int,
	backfillLookback time.Duration,
) (KCandleIngestionDomain, error) {
	if roundCandleCount <= 0 {
		return KCandleIngestionDomain{}, fmt.Errorf(
			"%w: 單輪取回根數必須大於零", ErrKCandleIngestionValidation)
	}

	if backfillLookback <= 0 {
		return KCandleIngestionDomain{}, fmt.Errorf(
			"%w: 回補上限必須大於零", ErrKCandleIngestionValidation)
	}

	return KCandleIngestionDomain{
		currentTime:      currentTime.UTC(),
		roundCandleCount: roundCandleCount,
		backfillLookback: max(backfillLookback, coarsestBucketSpan()),
	}, nil
}

// coarsestBucketSpan is read off the interval set so it cannot drift when a coarser interval is added.
func coarsestBucketSpan() time.Duration {
	return time.Duration(
		market.NewCoarsestAggregationIntervalDomain().SourceCandleCount(1)) * market.KCandleInterval
}

// CurrentTime is exposed so fetched candles are judged "in the future" against the same moment the window was built from.
func (kCandleIngestionDomain KCandleIngestionDomain) CurrentTime() time.Time {
	return kCandleIngestionDomain.currentTime
}

// LatestClosedOpenTime is the newest candle whose interval has fully elapsed.
func (kCandleIngestionDomain KCandleIngestionDomain) LatestClosedOpenTime() time.Time {
	interval := kCandleIngestionDomain.interval()

	return kCandleIngestionDomain.currentTime.Truncate(interval).Add(-interval)
}

// ScheduledWindow covers the newest closed candle and a few before it to absorb source corrections and refill failed rounds; market hours are narrowed afterwards by the market.
func (kCandleIngestionDomain KCandleIngestionDomain) ScheduledWindow(
	symbol string, symbolMarket market.MarketVo,
) market.KCandleFetchWindowVo {
	endTime := kCandleIngestionDomain.LatestClosedOpenTime()
	candlesBefore := time.Duration(kCandleIngestionDomain.roundCandleCount-1) *
		kCandleIngestionDomain.interval()

	return market.NewKCandleFetchWindowVo(symbol, symbolMarket, endTime.Add(-candlesBefore), endTime)
}

// BackfillWindow covers the gap since the latest stored candle (zero means never stored), or the whole lookback, and may come back empty.
// A lookback-derived start is rounded down to a coarsest-bucket edge so no bucket starts partway through; a stored-data start is left as is to avoid refetching.
func (kCandleIngestionDomain KCandleIngestionDomain) BackfillWindow(
	symbol string,
	symbolMarket market.MarketVo,
	latestStoredOpenTime time.Time,
) market.KCandleFetchWindowVo {
	startTime := market.NewCoarsestAggregationIntervalDomain().BucketStart(
		kCandleIngestionDomain.currentTime.Add(-kCandleIngestionDomain.backfillLookback))

	if !latestStoredOpenTime.IsZero() {
		nextAfterStored := latestStoredOpenTime.UTC().Add(kCandleIngestionDomain.interval())
		if nextAfterStored.After(startTime) {
			startTime = nextAfterStored
		}
	}

	return market.NewKCandleFetchWindowVo(
		symbol, symbolMarket, startTime, kCandleIngestionDomain.LatestClosedOpenTime())
}

// HistoryWindow ignores stored data so holes in the middle of history get refetched, which a backfill never does; its start is bucket-aligned like BackfillWindow's.
func (kCandleIngestionDomain KCandleIngestionDomain) HistoryWindow(
	symbol string, symbolMarket market.MarketVo, lookback time.Duration,
) market.KCandleFetchWindowVo {
	startTime := market.NewCoarsestAggregationIntervalDomain().BucketStart(
		kCandleIngestionDomain.currentTime.Add(-lookback))

	return market.NewKCandleFetchWindowVo(
		symbol, symbolMarket, startTime, kCandleIngestionDomain.LatestClosedOpenTime())
}

// HistoryChunks splits HistoryWindow into contiguous one-day chunks, oldest first, bounding memory per chunk and leaving any interruption as a recent-end gap the backfill closes.
func (kCandleIngestionDomain KCandleIngestionDomain) HistoryChunks(
	symbol string, symbolMarket market.MarketVo, lookback time.Duration,
) []market.KCandleFetchWindowVo {
	wholeWindow := kCandleIngestionDomain.HistoryWindow(symbol, symbolMarket, lookback)
	if wholeWindow.IsEmpty() {
		return []market.KCandleFetchWindowVo{}
	}

	coarsestInterval := market.NewCoarsestAggregationIntervalDomain()

	chunks := make([]market.KCandleFetchWindowVo, 0)
	for chunkStart := wholeWindow.StartTime; !chunkStart.After(wholeWindow.EndTime); {
		chunkEnd := coarsestInterval.BucketStart(chunkStart).
			Add(coarsestInterval.Duration()).Add(-kCandleIngestionDomain.interval())
		if chunkEnd.After(wholeWindow.EndTime) {
			chunkEnd = wholeWindow.EndTime
		}

		chunks = append(chunks,
			market.NewKCandleFetchWindowVo(symbol, symbolMarket, chunkStart, chunkEnd))

		chunkStart = chunkEnd.Add(kCandleIngestionDomain.interval())
	}

	return chunks
}

// SelectClosed drops any candle whose interval has not finished, however the source reported it.
func (kCandleIngestionDomain KCandleIngestionDomain) SelectClosed(
	marketKCandles []MarketKCandleVo,
) []MarketKCandleVo {
	latestClosedOpenTime := kCandleIngestionDomain.LatestClosedOpenTime()

	closedKCandles := make([]MarketKCandleVo, 0, len(marketKCandles))
	for _, marketKCandle := range marketKCandles {
		if !marketKCandle.OpenTime.UTC().After(latestClosedOpenTime) {
			closedKCandles = append(closedKCandles, marketKCandle)
		}
	}

	return closedKCandles
}

// RoundCoverage is the time one scheduled round asks about, needed to judge whether an empty answer means anything.
func (kCandleIngestionDomain KCandleIngestionDomain) RoundCoverage() time.Duration {
	return time.Duration(kCandleIngestionDomain.roundCandleCount) * kCandleIngestionDomain.interval()
}

func (kCandleIngestionDomain KCandleIngestionDomain) interval() time.Duration {
	return market.KCandleInterval
}

// ErrKCandleHistoryLookback marks a lookback that is non-positive or beyond the configured ceiling.
var ErrKCandleHistoryLookback = errors.New("k candle history lookback rejected")

// ErrKCandleHistorySyncInProgress refuses rather than queues a second sync for the same symbol, since both would race over the same source allowance and rows.
var ErrKCandleHistorySyncInProgress = errors.New("k candle history sync already running")

func KCandleHistorySyncInProgress(symbol string) error {
	return fmt.Errorf(
		"%w: %s 已經有一趟歷史同步在跑了，等它結束再開下一趟",
		ErrKCandleHistorySyncInProgress, symbol)
}

// KCandleHistoryLookbackDomain is a history sync's reach in whole days, bounded by an operator-configured ceiling.
type KCandleHistoryLookbackDomain struct {
	days int
}

// NewKCandleHistoryLookbackDomain has no default because choosing how far back is the whole point of the request.
func NewKCandleHistoryLookbackDomain(
	days int, ceilingDays int,
) (KCandleHistoryLookbackDomain, error) {
	if days < 1 {
		return KCandleHistoryLookbackDomain{}, fmt.Errorf(
			"%w: 回溯天數必須至少 1 天，收到 %d", ErrKCandleHistoryLookback, days)
	}

	if days > ceilingDays {
		return KCandleHistoryLookbackDomain{}, fmt.Errorf(
			"%w: 回溯天數最多 %d 天，收到 %d", ErrKCandleHistoryLookback, ceilingDays, days)
	}

	return KCandleHistoryLookbackDomain{days: days}, nil
}

func (kCandleHistoryLookbackDomain KCandleHistoryLookbackDomain) Duration() time.Duration {
	return time.Duration(kCandleHistoryLookbackDomain.days) * 24 * time.Hour
}

// maxNamedSkippedKCandles is generous on purpose; it only stops a broken source from producing an unreadable report.
const maxNamedSkippedKCandles = 200

// maxPresumedClosedDaysInARow is well past Taiwan's longest closure (Lunar New Year, about eight trading days), so a longer unbroken run of "nothing held" is a source that does not know the symbol or a wrong address, not a holiday.
const maxPresumedClosedDaysInARow = 15

// KCandleSymbolIngestionReportDomain accumulates one symbol's fetch outcome under shared spot/contract rules; it is mutated in place, hence the pointer.
type KCandleSymbolIngestionReportDomain struct {
	symbol                   string
	market                   market.MarketVo
	wasAsked                 bool
	storedCount              int
	skippedCount             int
	skippedKCandles          []SkippedKCandleDto
	skippedKCandlesTruncated bool
	fetchFailureReason       string
	presumedClosedDayCount   int
	// presumedClosedDaysInARow restarts on any day known to have traded (answered, or already held in full), so only an unbroken run counts against the limit.
	presumedClosedDaysInARow int
}

// NewKCandleSymbolIngestionReportDomain starts the skipped list empty rather than nil so every exit path answers with a list.
func NewKCandleSymbolIngestionReportDomain(
	symbol string, market market.MarketVo,
) *KCandleSymbolIngestionReportDomain {
	return &KCandleSymbolIngestionReportDomain{
		symbol:          symbol,
		market:          market,
		skippedKCandles: make([]SkippedKCandleDto, 0),
	}
}

// NoteAsked distinguishes "the source said nothing" from "never asked"; only the former lets a market be presumed shut.
func (reportDomain *KCandleSymbolIngestionReportDomain) NoteAsked() {
	reportDomain.wasAsked = true
	reportDomain.presumedClosedDaysInARow = 0
}

// NoteHeldInFull marks a day skipped because it is already stored in full; that day traded, so it breaks a run of nothing-held days just as an answer does, or a re-sync of mostly stored years would add up scattered holidays into a false "unknown symbol".
func (reportDomain *KCandleSymbolIngestionReportDomain) NoteHeldInFull() {
	reportDomain.presumedClosedDaysInARow = 0
}

func (reportDomain *KCandleSymbolIngestionReportDomain) NoteStored(storedCount int) {
	reportDomain.storedCount += storedCount
}

// NoteSkipped counts every skip and names them up to maxNamedSkippedKCandles.
func (reportDomain *KCandleSymbolIngestionReportDomain) NoteSkipped(
	skippedKCandles ...SkippedKCandleDto,
) {
	for _, skippedKCandle := range skippedKCandles {
		reportDomain.skippedCount++

		if len(reportDomain.skippedKCandles) >= maxNamedSkippedKCandles {
			reportDomain.skippedKCandlesTruncated = true

			continue
		}

		reportDomain.skippedKCandles = append(reportDomain.skippedKCandles, skippedKCandle)
	}
}

// NoteFetchFailure records a source refusal, which is not this system's fault.
func (reportDomain *KCandleSymbolIngestionReportDomain) NoteFetchFailure(reason string) {
	reportDomain.fetchFailureReason = reason
}

// NotePresumedClosedDay counts a day the source said it holds nothing for and answers whether to keep going; once the run in a row passes any real closure it is noted as a refusal instead, so an unknown symbol is not asked about every day of a decade.
// It leaves wasAsked alone because "nothing held" is not "answered with no candles".
func (reportDomain *KCandleSymbolIngestionReportDomain) NotePresumedClosedDay(notHeldReason string) bool {
	reportDomain.presumedClosedDayCount++
	reportDomain.presumedClosedDaysInARow++

	if reportDomain.presumedClosedDaysInARow < maxPresumedClosedDaysInARow {
		return true
	}

	reportDomain.fetchFailureReason = fmt.Sprintf(
		"the source held nothing for %d trading days in a row, longer than any market closure, so it may not know this symbol; last answer: %s",
		reportDomain.presumedClosedDaysInARow, notHeldReason)

	return false
}

func (reportDomain *KCandleSymbolIngestionReportDomain) ToDto() KCandleSymbolIngestionReportDto {
	return KCandleSymbolIngestionReportDto{
		Symbol:                   reportDomain.symbol,
		Market:                   string(reportDomain.market),
		WasAsked:                 reportDomain.wasAsked,
		StoredCount:              reportDomain.storedCount,
		SkippedCount:             reportDomain.skippedCount,
		SkippedKCandles:          reportDomain.skippedKCandles,
		SkippedKCandlesTruncated: reportDomain.skippedKCandlesTruncated,
		FetchFailureReason:       reportDomain.fetchFailureReason,
		PresumedClosedDayCount:   reportDomain.presumedClosedDayCount,
	}
}
