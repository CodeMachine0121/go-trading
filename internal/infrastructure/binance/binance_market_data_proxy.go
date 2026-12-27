package binance

import (
	"context"
	"strconv"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/infrastructure/venuehttp"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
)

// kCandleInterval is derived from the domain interval; the "<n>m" spelling only holds for whole minutes under an hour.
var kCandleInterval = strconv.Itoa(kcandle.KCandleIntervalMinutes) + "m"

const pageLimit = 1000

const intervalStep = market.KCandleInterval

// BinanceMarketDataProxy fetches spot K candles, hiding the address, interval spelling, positional wire format and paging.
type BinanceMarketDataProxy struct {
	baseUrl string
	source  binancePublicSource
}

func NewBinanceMarketDataProxy(
	baseUrl string, requestTimeout time.Duration, pacer venuehttp.RequestPacer,
) *BinanceMarketDataProxy {
	return &BinanceMarketDataProxy{
		baseUrl: baseUrl,
		source: binancePublicSource{
			name: "market source", httpClient: venuehttp.NewHttpClient(requestTimeout), pacer: pacer,
		},
	}
}

// FetchKCandles pages until the source stops returning candles inside the window, so out-of-window data cannot loop forever; an empty window is not an error.
func (binanceMarketDataProxy *BinanceMarketDataProxy) FetchKCandles(
	executionContext context.Context, window market.KCandleFetchWindowVo,
) ([]kcandle.MarketKCandleVo, error) {
	marketKCandles := make([]kcandle.MarketKCandleVo, 0)

	for nextStartTime := window.StartTime; !nextStartTime.After(window.EndTime); {
		page := binanceKLinePageVo{
			address: binanceMarketDataProxy.baseUrl, symbolParameter: symbolParameter,
			symbol: window.Symbol, interval: kCandleInterval, startTime: nextStartTime, endTime: window.EndTime,
		}
		kLines, readError := binanceMarketDataProxy.source.readKLines(executionContext, page)
		if readError != nil {
			return nil, readError
		}

		pageKCandles := make([]kcandle.MarketKCandleVo, 0, len(kLines))
		for _, kLine := range kLines {
			marketKCandle, convertError := kLine.toMarketKCandleVo(window.Symbol)
			if convertError != nil {
				return nil, convertError
			}
			if page.holds(marketKCandle.OpenTime) {
				pageKCandles = append(pageKCandles, marketKCandle)
			}
		}

		if len(pageKCandles) == 0 {
			break
		}

		marketKCandles = append(marketKCandles, pageKCandles...)
		nextStartTime = pageKCandles[len(pageKCandles)-1].OpenTime.Add(intervalStep)
	}

	return marketKCandles, nil
}
