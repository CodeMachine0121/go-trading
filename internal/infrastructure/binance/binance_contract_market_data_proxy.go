package binance

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/venuehttp"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
)

// contractSourceRow carries the open time parsed once, since answers are aligned and paged by it.
type contractSourceRow struct {
	openTime time.Time
	kLine    binanceKLine
}

// The index price is queried by pair while every other series uses symbol; for perpetuals they are spelled the same.
const (
	symbolParameter = "symbol"
	pairParameter   = "pair"
)

// BinanceContractMarketDataProxy assembles each contract K candle from four endpoints aligned on open time; the traded klines decide which minutes exist, and other readings without one are dropped.
type BinanceContractMarketDataProxy struct {
	baseUrl         string
	markPriceUrl    string
	indexPriceUrl   string
	premiumIndexUrl string
	source          binancePublicSource
}

func NewBinanceContractMarketDataProxy(
	baseUrl string,
	markPriceUrl string,
	indexPriceUrl string,
	premiumIndexUrl string,
	requestTimeout time.Duration,
	pacer venuehttp.RequestPacer,
) *BinanceContractMarketDataProxy {
	return &BinanceContractMarketDataProxy{
		baseUrl:         baseUrl,
		markPriceUrl:    markPriceUrl,
		indexPriceUrl:   indexPriceUrl,
		premiumIndexUrl: premiumIndexUrl,
		source: binancePublicSource{
			name: "contract market source", httpClient: venuehttp.NewHttpClient(requestTimeout), pacer: pacer,
		},
	}
}

// FetchKCandles returns candles oldest first with mark, index and premium readings where available; an empty window is not an error, but any failed request fails the whole call.
func (binanceContractMarketDataProxy *BinanceContractMarketDataProxy) FetchKCandles(
	executionContext context.Context, window market.KCandleFetchWindowVo,
) ([]contractkcandle.ContractMarketKCandleVo, error) {
	minuteWindow := kcandle.AggregatedKCandleFetchWindowVo{
		Symbol: window.Symbol, Interval: kCandleInterval, Step: intervalStep,
		StartTime: window.StartTime, EndTime: window.EndTime,
	}
	tradedRows, tradedError := binanceContractMarketDataProxy.fetchRows(
		executionContext, binanceContractMarketDataProxy.baseUrl, symbolParameter, minuteWindow)
	if tradedError != nil {
		return nil, tradedError
	}

	contractKCandles := make([]contractkcandle.ContractMarketKCandleVo, 0, len(tradedRows))
	for _, tradedRow := range tradedRows {
		contractKCandle, convertError := tradedRow.kLine.toContractMarketKCandleVo(window.Symbol)
		if convertError != nil {
			return nil, convertError
		}
		contractKCandles = append(contractKCandles, contractKCandle)
	}

	if len(contractKCandles) == 0 {
		// Nothing traded, so skip the other three requests to save the rate allowance.
		return contractKCandles, nil
	}

	markPrices, markError := binanceContractMarketDataProxy.fetchPriceLine(
		executionContext, binanceContractMarketDataProxy.markPriceUrl, symbolParameter, minuteWindow)
	if markError != nil {
		return nil, markError
	}

	indexPrices, indexError := binanceContractMarketDataProxy.fetchPriceLine(
		executionContext, binanceContractMarketDataProxy.indexPriceUrl, pairParameter, minuteWindow)
	if indexError != nil {
		return nil, indexError
	}

	premiumIndexes, premiumIndexError := binanceContractMarketDataProxy.fetchPriceLine(
		executionContext, binanceContractMarketDataProxy.premiumIndexUrl, symbolParameter, minuteWindow)
	if premiumIndexError != nil {
		return nil, premiumIndexError
	}

	// A missing line is left absent rather than dropping the candle, so the domain can reject it and record which line was missing.
	for index, contractKCandle := range contractKCandles {
		openTime := contractKCandle.OpenTime.UnixMilli()

		if markPrice, hasMarkPrice := markPrices[openTime]; hasMarkPrice {
			contractKCandles[index].MarkOpen, contractKCandles[index].MarkHigh,
				contractKCandles[index].MarkLow, contractKCandles[index].MarkClose =
				markPrice.toNullDecimals()
		}

		if indexPrice, hasIndexPrice := indexPrices[openTime]; hasIndexPrice {
			contractKCandles[index].IndexOpen, contractKCandles[index].IndexHigh,
				contractKCandles[index].IndexLow, contractKCandles[index].IndexClose =
				indexPrice.toNullDecimals()
		}

		if premiumIndex, hasPremiumIndex := premiumIndexes[openTime]; hasPremiumIndex {
			contractKCandles[index].PremiumIndexOpen, contractKCandles[index].PremiumIndexHigh,
				contractKCandles[index].PremiumIndexLow, contractKCandles[index].PremiumIndexClose =
				premiumIndex.toNullDecimals()
		}
	}

	return contractKCandles, nil
}

// FetchAggregatedKCandles returns the venue's own coarse candles with their mark price, oldest first; index and premium lines are left absent.
func (binanceContractMarketDataProxy *BinanceContractMarketDataProxy) FetchAggregatedKCandles(
	executionContext context.Context, window kcandle.AggregatedKCandleFetchWindowVo,
) ([]contractkcandle.ContractMarketKCandleVo, error) {
	tradedRows, tradedError := binanceContractMarketDataProxy.fetchRows(
		executionContext, binanceContractMarketDataProxy.baseUrl, symbolParameter, window)
	if tradedError != nil {
		return nil, tradedError
	}
	if len(tradedRows) == 0 {
		return []contractkcandle.ContractMarketKCandleVo{}, nil
	}

	markPrices, markError := binanceContractMarketDataProxy.fetchPriceLine(
		executionContext, binanceContractMarketDataProxy.markPriceUrl, symbolParameter, window)
	if markError != nil {
		return nil, markError
	}

	contractKCandles := make([]contractkcandle.ContractMarketKCandleVo, 0, len(tradedRows))
	for _, tradedRow := range tradedRows {
		contractKCandle, convertError := tradedRow.kLine.toContractMarketKCandleVo(window.Symbol)
		if convertError != nil {
			return nil, convertError
		}
		if markPrice, hasMarkPrice := markPrices[contractKCandle.OpenTime.UnixMilli()]; hasMarkPrice {
			contractKCandle.MarkOpen, contractKCandle.MarkHigh, contractKCandle.MarkLow, contractKCandle.MarkClose =
				markPrice.toNullDecimals()
		}
		contractKCandles = append(contractKCandles, contractKCandle)
	}

	return contractKCandles, nil
}

// fetchPriceLine fetches a price-only series and keys it by open time.
func (binanceContractMarketDataProxy *BinanceContractMarketDataProxy) fetchPriceLine(
	executionContext context.Context,
	address string,
	contractParameter string,
	window kcandle.AggregatedKCandleFetchWindowVo,
) (map[int64]priceLineFigures, error) {
	rows, fetchError := binanceContractMarketDataProxy.fetchRows(
		executionContext, address, contractParameter, window)
	if fetchError != nil {
		return nil, fetchError
	}

	pricesByOpenTime := make(map[int64]priceLineFigures, len(rows))
	for _, row := range rows {
		prices, convertError := row.kLine.toPriceLineFigures()
		if convertError != nil {
			return nil, convertError
		}
		pricesByOpenTime[row.openTime.UnixMilli()] = prices
	}

	return pricesByOpenTime, nil
}

// fetchRows pages until the source stops returning rows inside the window, so out-of-window rows cannot loop forever.
func (binanceContractMarketDataProxy *BinanceContractMarketDataProxy) fetchRows(
	executionContext context.Context,
	address string,
	contractParameter string,
	window kcandle.AggregatedKCandleFetchWindowVo,
) ([]contractSourceRow, error) {
	rows := make([]contractSourceRow, 0)

	for nextStartTime := window.StartTime; !nextStartTime.After(window.EndTime); {
		page := binanceKLinePageVo{
			address: address, symbolParameter: contractParameter,
			symbol: window.Symbol, interval: window.Interval, startTime: nextStartTime, endTime: window.EndTime,
		}
		kLines, readError := binanceContractMarketDataProxy.source.readKLines(executionContext, page)
		if readError != nil {
			return nil, readError
		}

		pageRows := make([]contractSourceRow, 0, len(kLines))
		for _, kLine := range kLines {
			openTime, openTimeError := kLine.openTime()
			if openTimeError != nil {
				return nil, openTimeError
			}
			if page.holds(openTime) {
				pageRows = append(pageRows, contractSourceRow{openTime: openTime, kLine: kLine})
			}
		}

		if len(pageRows) == 0 {
			break
		}

		rows = append(rows, pageRows...)
		nextStartTime = pageRows[len(pageRows)-1].openTime.Add(window.Step)
	}

	return rows, nil
}
