package kcandle

import (
	"sync"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// kCandleIngestionMarketClosureLedger remembers which markets were judged shut for which of their own trading days (not
// wall-clock dates), and holds nothing else.
type kCandleIngestionMarketClosureLedger struct {
	marketCatalogDomain market.MarketCatalogDomain
	mutex               sync.Mutex
	closedOnDate        map[market.MarketVo]time.Time
}

func newKCandleIngestionMarketClosureLedger(
	marketCatalogDomain market.MarketCatalogDomain,
) *kCandleIngestionMarketClosureLedger {
	return &kCandleIngestionMarketClosureLedger{
		marketCatalogDomain: marketCatalogDomain,
		closedOnDate:        make(map[market.MarketVo]time.Time),
	}
}

// judge latches a market shut for the day when every symbol asked about it answered with no candles, so holidays need
// no maintained calendar; unreachable sources never count. Only overwriting runs may be judged: a history sync of an
// already-held stretch stores nothing and would latch an open market shut.
func (k *kCandleIngestionMarketClosureLedger) judge(
	report KCandleIngestionReportDto, ingestionDomain KCandleIngestionDomain,
) {
	hasProduced := make(map[market.MarketVo]bool)
	for _, symbolReport := range report.SymbolReports {
		if symbolReport.WasAsked {
			askedMarket := market.MarketVo(symbolReport.Market)
			hasProduced[askedMarket] = hasProduced[askedMarket] ||
				symbolReport.StoredCount > 0 || len(symbolReport.SkippedKCandles) > 0
		}
	}

	k.mutex.Lock()
	defer k.mutex.Unlock()

	currentTime := ingestionDomain.CurrentTime()
	for askedMarket, isOpen := range hasProduced {
		marketDomain := k.marketCatalogDomain.MarketOf(string(askedMarket))
		// Round-the-clock markets have no holidays.
		if isOpen || marketDomain.NeverCloses() {
			continue
		}

		// Silence counts only after the session has run at least as long as the round covers, otherwise one late candle
		// after the open looks like a holiday.
		if marketDomain.SessionElapsedAt(currentTime) < ingestionDomain.RoundCoverage() {
			continue
		}

		k.closedOnDate[askedMarket] = marketDomain.TradingDateOf(currentTime)
	}
}

// reconsider forgets the closure decision, since it is only an inference (a late source looks like a holiday) and a
// manual request should re-ask the source.
func (k *kCandleIngestionMarketClosureLedger) reconsider(
	market market.MarketVo,
) {
	k.mutex.Lock()
	defer k.mutex.Unlock()

	delete(k.closedOnDate, market)
}

// isPresumedClosed reports whether the market was judged shut for the trading day of that moment; any other day is
// judged afresh.
func (k *kCandleIngestionMarketClosureLedger) isPresumedClosed(
	marketDomain market.MarketDomain, moment time.Time,
) bool {
	k.mutex.Lock()
	defer k.mutex.Unlock()

	closedOnDate, wasPresumedClosed := k.closedOnDate[marketDomain.Value()]

	return wasPresumedClosed && closedOnDate.Equal(marketDomain.TradingDateOf(moment))
}
