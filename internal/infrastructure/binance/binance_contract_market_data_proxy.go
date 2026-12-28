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

// BinanceContractMarketDataProxy assembles each contract K candle from four endpoints aligned on open time; the traded
// klines decide which minutes exist, and other readings without one are dropped.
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

// FetchKCandles returns candles oldest first with mark, index and premium readings where available; an empty window is
// not an error, but any failed request fails the whole call.
func (p *BinanceContractMarketDataProxy) FetchKCandles(
	ctx context.Context, window market.KCandleFetchWindowVo,
) ([]contractkcandle.ContractMarketKCandleVo, error) {
	minuteWindow := kcandle.AggregatedKCandleFetchWindowVo{
		Symbol: window.Symbol, Interval: kCandleInterval, Step: intervalStep,
		StartTime: window.StartTime, EndTime: window.EndTime,
	}
	tradedRows, err := p.fetchRows(
		ctx, p.baseUrl, symbolParameter, minuteWindow)
	if err != nil {
		return nil, err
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

	markPrices, err := p.fetchPriceLine(
		ctx, p.markPriceUrl, symbolParameter, minuteWindow)
	if err != nil {
		return nil, err
	}

	indexPrices, err := p.fetchPriceLine(
		ctx, p.indexPriceUrl, pairParameter, minuteWindow)
	if err != nil {
		return nil, err
	}

	premiumIndexes, err := p.fetchPriceLine(
		ctx, p.premiumIndexUrl, symbolParameter, minuteWindow)
	if err != nil {
		return nil, err
	}

	// A missing line is left absent rather than dropping the candle, so the domain can reject it and record which line
	// was missing.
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

// FetchAggregatedKCandles returns the venue's own coarse candles with their mark price, oldest first; index and premium
// lines are left absent.
func (p *BinanceContractMarketDataProxy) FetchAggregatedKCandles(
	ctx context.Context, window kcandle.AggregatedKCandleFetchWindowVo,
) ([]contractkcandle.ContractMarketKCandleVo, error) {
	tradedRows, err := p.fetchRows(
		ctx, p.baseUrl, symbolParameter, window)
	if err != nil {
		return nil, err
	}
	if len(tradedRows) == 0 {
		return []contractkcandle.ContractMarketKCandleVo{}, nil
	}

	markPrices, err := p.fetchPriceLine(
		ctx, p.markPriceUrl, symbolParameter, window)
	if err != nil {
		return nil, err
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
func (p *BinanceContractMarketDataProxy) fetchPriceLine(
	ctx context.Context,
	address string,
	contractParameter string,
	window kcandle.AggregatedKCandleFetchWindowVo,
) (map[int64]priceLineFigures, error) {
	rows, err := p.fetchRows(
		ctx, address, contractParameter, window)
	if err != nil {
		return nil, err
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
func (p *BinanceContractMarketDataProxy) fetchRows(
	ctx context.Context,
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
		kLines, err := p.source.readKLines(ctx, page)
		if err != nil {
			return nil, err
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
