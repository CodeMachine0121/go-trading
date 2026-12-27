package symbolscreening

import (
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

const symbolScreeningQuoteAsset = "USDT"

// symbolScreeningSettlementLeadIn reaches back past the first bar so it opens with the funding rate then in force.
const symbolScreeningSettlementLeadIn = 24 * time.Hour

// symbolScreeningSettlementFreshness skips asking for settlements when the last one kept is this close to the period's end.
const symbolScreeningSettlementFreshness = 8 * time.Hour

// SymbolScreeningMarketDataDomain is what the venue says about one symbol; only a trading contract has candles and an input
// to replay.
type SymbolScreeningMarketDataDomain struct {
	symbol      string
	listing     tradingsymbol.ContractSymbolListingVo
	kCandles    []contractkcandle.KCandleContract
	replayInput backtest.ContractReplayInputDomain
}

func NewSymbolScreeningMarketDataDomain(
	symbol string,
	listing tradingsymbol.ContractSymbolListingVo,
	kCandles []contractkcandle.KCandleContract,
	replayInput backtest.ContractReplayInputDomain,
) SymbolScreeningMarketDataDomain {
	return SymbolScreeningMarketDataDomain{symbol: symbol, listing: listing, kCandles: kCandles, replayInput: replayInput}
}

func (marketDataDomain SymbolScreeningMarketDataDomain) Symbol() string {
	return marketDataDomain.symbol
}

// IsKnownContract is false for a symbol the venue lacks, or one not settled in the quote asset screening compares in.
func (marketDataDomain SymbolScreeningMarketDataDomain) IsKnownContract() bool {
	return strings.HasSuffix(marketDataDomain.symbol, symbolScreeningQuoteAsset) && marketDataDomain.listing.IsKnownToVenue
}

func (marketDataDomain SymbolScreeningMarketDataDomain) IsTrading() bool {
	return marketDataDomain.listing.IsListed
}

func (marketDataDomain SymbolScreeningMarketDataDomain) ReplayInput() backtest.ContractReplayInputDomain {
	return marketDataDomain.replayInput
}

// HistoryDaysUntil counts whole days from the earliest candle, and is zero without one.
func (marketDataDomain SymbolScreeningMarketDataDomain) HistoryDaysUntil(endTime time.Time) int {
	firstOpenTime := time.Time{}
	for _, kCandle := range marketDataDomain.kCandles {
		if firstOpenTime.IsZero() || kCandle.OpenTime.Before(firstOpenTime) {
			firstOpenTime = kCandle.OpenTime
		}
	}
	if firstOpenTime.IsZero() {
		return 0
	}

	return int(endTime.Sub(firstOpenTime) / symbolScreeningDay)
}

// AverageDailyQuoteVolumeUntil averages the turnover of the last days before the moment; a day without candles counts as none.
func (marketDataDomain SymbolScreeningMarketDataDomain) AverageDailyQuoteVolumeUntil(endTime time.Time) decimal.Decimal {
	recentStart := endTime.Add(-symbolScreeningRecentDays * symbolScreeningDay)
	recentQuoteVolume := decimal.Zero
	for _, kCandle := range marketDataDomain.kCandles {
		if !kCandle.OpenTime.Before(recentStart) && kCandle.OpenTime.Before(endTime) {
			recentQuoteVolume = recentQuoteVolume.Add(kCandle.QuoteVolume)
		}
	}

	return recentQuoteVolume.Div(decimal.NewFromInt(symbolScreeningRecentDays))
}

// SymbolScreeningKeptKCandlesDomain is what is already kept of the candles a period needs. It is only built on when it starts
// with the period's first candle and has no hole; otherwise everything is asked for again.
type SymbolScreeningKeptKCandlesDomain struct {
	kCandles []SymbolScreeningKCandle
	window   kcandle.AggregatedKCandleFetchWindowVo
}

func NewSymbolScreeningKeptKCandlesDomain(
	kCandles []SymbolScreeningKCandle, window kcandle.AggregatedKCandleFetchWindowVo,
) SymbolScreeningKeptKCandlesDomain {
	isContinuous := len(kCandles) > 0 && !kCandles[0].OpenTime.After(window.StartTime) &&
		kCandles[len(kCandles)-1].OpenTime.Sub(kCandles[0].OpenTime) == time.Duration(len(kCandles)-1)*window.Step
	if !isContinuous {
		kCandles = nil
	}

	return SymbolScreeningKeptKCandlesDomain{kCandles: kCandles, window: window}
}

// MissingWindow is the stretch still to be fetched, and reports false when the kept candles reach the end.
func (keptDomain SymbolScreeningKeptKCandlesDomain) MissingWindow(
	endTime time.Time,
) (kcandle.AggregatedKCandleFetchWindowVo, bool) {
	missing := keptDomain.window
	if len(keptDomain.kCandles) > 0 {
		missing.StartTime = keptDomain.kCandles[len(keptDomain.kCandles)-1].OpenTime.Add(missing.Step)
	}

	return missing, missing.StartTime.Before(endTime)
}

// Fetched turns the venue's candles into ones to keep. A bar the venue reports no mark price for is marked at its traded
// prices rather than dropped, so the series stays continuous.
func (keptDomain SymbolScreeningKeptKCandlesDomain) Fetched(
	venueKCandles []contractkcandle.ContractMarketKCandleVo, fetchedAt time.Time,
) []SymbolScreeningKCandle {
	fetched := make([]SymbolScreeningKCandle, 0, len(venueKCandles))
	for _, kCandle := range venueKCandles {
		markOpen, markHigh, markLow, markClose := kCandle.Open, kCandle.High, kCandle.Low, kCandle.Close
		if kCandle.MarkClose.Valid {
			markOpen, markHigh = kCandle.MarkOpen.Decimal, kCandle.MarkHigh.Decimal
			markLow, markClose = kCandle.MarkLow.Decimal, kCandle.MarkClose.Decimal
		}
		fetched = append(fetched, SymbolScreeningKCandle{
			Symbol: keptDomain.window.Symbol, Interval: keptDomain.window.Interval, OpenTime: kCandle.OpenTime.UTC(),
			Open: kCandle.Open, High: kCandle.High, Low: kCandle.Low, Close: kCandle.Close,
			Volume: kCandle.Volume, QuoteVolume: kCandle.QuoteVolume,
			TakerBuyBaseVolume: kCandle.TakerBuyBaseVolume, TakerBuyQuoteVolume: kCandle.TakerBuyQuoteVolume,
			TradeCount: kCandle.TradeCount,
			MarkOpen:   markOpen, MarkHigh: markHigh, MarkLow: markLow, MarkClose: markClose,
			FetchedAt: fetchedAt,
		})
	}

	return fetched
}

// CompletedWith is the whole series: what was kept followed by what was fetched, which may be nothing.
func (keptDomain SymbolScreeningKeptKCandlesDomain) CompletedWith(
	fetched []SymbolScreeningKCandle,
) []contractkcandle.KCandleContract {
	kCandleContracts := make([]contractkcandle.KCandleContract, 0, len(keptDomain.kCandles)+len(fetched))
	for _, kCandles := range [][]SymbolScreeningKCandle{keptDomain.kCandles, fetched} {
		for _, kCandle := range kCandles {
			kCandleContracts = append(kCandleContracts, kCandle.ToKCandleContract())
		}
	}

	return kCandleContracts
}

// SymbolScreeningKeptSettlementsDomain is what is already kept of the funding settlements a period needs. It is only built on
// when it reaches back to the period's lead-in; otherwise everything is asked for again.
type SymbolScreeningKeptSettlementsDomain struct {
	settlements []SymbolScreeningFundingRateSettlement
	period      SymbolScreeningPeriodDomain
}

func NewSymbolScreeningKeptSettlementsDomain(
	settlements []SymbolScreeningFundingRateSettlement, period SymbolScreeningPeriodDomain,
) SymbolScreeningKeptSettlementsDomain {
	reachesBack := len(settlements) > 0 && !settlements[0].SettlementTime.After(
		period.SettlementStartTime().Add(symbolScreeningSettlementFreshness))
	if !reachesBack {
		settlements = nil
	}

	return SymbolScreeningKeptSettlementsDomain{settlements: settlements, period: period}
}

// MissingAfter is the moment to ask for settlements from, and reports false when the kept ones are recent enough.
func (keptDomain SymbolScreeningKeptSettlementsDomain) MissingAfter() (time.Time, bool) {
	if len(keptDomain.settlements) == 0 {
		return keptDomain.period.SettlementStartTime(), true
	}
	lastSettlementTime := keptDomain.settlements[len(keptDomain.settlements)-1].SettlementTime

	return lastSettlementTime, lastSettlementTime.Before(keptDomain.period.EndTime().Add(-symbolScreeningSettlementFreshness))
}

// Fetched turns the venue's settlements into ones to keep, leaving out those from the period's end on.
func (keptDomain SymbolScreeningKeptSettlementsDomain) Fetched(
	symbol string, venueSettlements []contractmarketdata.ContractFundingRateSettlementVo, fetchedAt time.Time,
) []SymbolScreeningFundingRateSettlement {
	fetched := make([]SymbolScreeningFundingRateSettlement, 0, len(venueSettlements))
	for _, settlement := range venueSettlements {
		if !settlement.SettlementTime.Before(keptDomain.period.EndTime()) {
			continue
		}
		fetched = append(fetched, SymbolScreeningFundingRateSettlement{
			Symbol: symbol, SettlementTime: settlement.SettlementTime.UTC(), FundingRate: settlement.FundingRate,
			MarkPrice: settlement.MarkPrice, FetchedAt: fetchedAt,
		})
	}

	return fetched
}

// CompletedWith is every settlement: what was kept followed by what was fetched, which may be nothing.
func (keptDomain SymbolScreeningKeptSettlementsDomain) CompletedWith(
	fetched []SymbolScreeningFundingRateSettlement,
) []contractmarketdata.ContractFundingRateSettlement {
	completed := make([]contractmarketdata.ContractFundingRateSettlement, 0, len(keptDomain.settlements)+len(fetched))
	for _, settlements := range [][]SymbolScreeningFundingRateSettlement{keptDomain.settlements, fetched} {
		for _, settlement := range settlements {
			completed = append(completed, settlement.ToContractFundingRateSettlement())
		}
	}

	return completed
}
