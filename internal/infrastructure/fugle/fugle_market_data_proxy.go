package fugle

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/infrastructure/venuehttp"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
)

// fugleTimeframe is derived from the domain interval.
var fugleTimeframe = strconv.Itoa(kcandle.KCandleIntervalMinutes)

// FugleMarketDataProxy fetches Taiwan stock K candles one Taipei-local day at a time (intraday address for today, historical for earlier days); it asks the market domain which days trade so non-trading days cost no request.
type FugleMarketDataProxy struct {
	intradayBaseUrl   string
	historicalBaseUrl string
	source            fugleCandleSource
	marketDomain      market.MarketDomain
	now               func() time.Time
}

func NewFugleMarketDataProxy(
	intradayBaseUrl string,
	historicalBaseUrl string,
	apiKey string,
	marketDomain market.MarketDomain,
	now func() time.Time,
	requestTimeout time.Duration,
	pacer venuehttp.RequestPacer,
) *FugleMarketDataProxy {
	return &FugleMarketDataProxy{
		intradayBaseUrl:   intradayBaseUrl,
		historicalBaseUrl: historicalBaseUrl,
		source:            fugleCandleSource{apiKey: apiKey, httpClient: venuehttp.NewHttpClient(requestTimeout), pacer: pacer},
		marketDomain:      marketDomain,
		now:               now,
	}
}

// FetchKCandles returns candles oldest first; an empty window is not an error.
func (fugleMarketDataProxy *FugleMarketDataProxy) FetchKCandles(
	executionContext context.Context, window market.KCandleFetchWindowVo,
) ([]kcandle.MarketKCandleVo, error) {
	marketKCandles := make([]kcandle.MarketKCandleVo, 0)

	today := fugleMarketDataProxy.localDayOf(fugleMarketDataProxy.now())
	lastLocalDay := fugleMarketDataProxy.localDayOf(window.EndTime)

	for localDay := fugleMarketDataProxy.localDayOf(window.StartTime); !localDay.After(lastLocalDay); localDay = localDay.AddDate(0, 0, 1) {
		// Skip days with no trading, since each empty answer still costs a request.
		if !fugleMarketDataProxy.marketDomain.HoldsTrading(localDay, localDay.AddDate(0, 0, 1)) {
			continue
		}

		queryValues := url.Values{}
		queryValues.Set("timeframe", fugleTimeframe)
		// The historical address defaults to newest first.
		queryValues.Set("sort", "asc")
		requestedDate := localDay.Format(time.DateOnly)
		baseUrl := fugleMarketDataProxy.historicalBaseUrl
		if fugleMarketDataProxy.localDayOf(localDay).Equal(today) {
			// Today must use the intraday address; the historical one can return empty for today long after trading.
			baseUrl = fugleMarketDataProxy.intradayBaseUrl
		} else {
			queryValues.Set("from", requestedDate)
			queryValues.Set("to", requestedDate)
		}

		reportedCandles, readError := fugleMarketDataProxy.source.readCandles(
			executionContext, baseUrl, queryValues, window.Symbol)
		// The source answers a day it holds nothing for (a holiday the calendar does not know) with not found; only that answer is marked, so every other failure stays a refusal. The day is named, since a run of them is read day by day.
		if refusal, isRefused := errors.AsType[fugleRefusalError](readError); isRefused &&
			refusal.statusCode == http.StatusNotFound {
			return nil, fmt.Errorf("%w: %w on %s", kcandle.ErrMarketDataNotHeld, refusal, requestedDate)
		}
		if readError != nil {
			return nil, readError
		}

		for _, reportedCandle := range reportedCandles {
			marketKCandle, convertError := reportedCandle.toMarketKCandleVo(window.Symbol)
			if convertError != nil {
				return nil, convertError
			}
			if marketKCandle.OpenTime.Before(window.StartTime) || marketKCandle.OpenTime.After(window.EndTime) {
				continue
			}
			marketKCandles = append(marketKCandles, marketKCandle)
		}
	}

	return marketKCandles, nil
}

func (fugleMarketDataProxy *FugleMarketDataProxy) localDayOf(moment time.Time) time.Time {
	localMoment := moment.In(fugleMarketDataProxy.marketDomain.Zone())

	return time.Date(
		localMoment.Year(), localMoment.Month(), localMoment.Day(),
		0, 0, 0, 0, fugleMarketDataProxy.marketDomain.Zone())
}
