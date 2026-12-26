package marketdata_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/infrastructure/marketdata"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/venuehttp"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
)

const requestTimeout = 2 * time.Second

// unpaced is a pacer that never waits, for cases not about pacing.
func unpaced() venuehttp.RequestPacer {
	return venuehttp.NewRequestPacer(0)
}

func at(hour int, minute int) time.Time {
	return time.Date(2026, 8, 30, hour, minute, 0, 0, time.UTC)
}

// kLineJson is a positional array with open time in milliseconds and quoted figures.
func kLineJson(openTime time.Time) string {
	return fmt.Sprintf(
		`[%d,"100","120","90","110","11",%d,"1200",7007,"5","600","0"]`,
		openTime.UnixMilli(), openTime.Add(5*time.Minute).UnixMilli()-1)
}

func servedBy(t *testing.T, body string) string {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		_, _ = writer.Write([]byte(body))
	}))
	t.Cleanup(server.Close)

	return server.URL
}

func TestFetchKCandlesMapsEveryPositionOfTheSourceArray(t *testing.T) {
	baseUrl := servedBy(t, `[[1788019500000,"1","2","0.5","1.5","10",1788019799999,"2000",7007,"4","800","0"]]`)
	proxy := marketdata.NewBinanceMarketDataProxy(baseUrl, requestTimeout, unpaced())

	reportedOpenTime := time.Unix(1788019500, 0).UTC()

	marketKCandles, fetchError := proxy.FetchKCandles(t.Context(),
		market.NewKCandleFetchWindowVo("BTCUSDT", market.MarketCrypto, reportedOpenTime, reportedOpenTime))

	require.NoError(t, fetchError)
	require.Len(t, marketKCandles, 1)
	marketKCandle := marketKCandles[0]
	assert.Equal(t, "BTCUSDT", marketKCandle.Symbol)
	assert.Equal(t, reportedOpenTime, marketKCandle.OpenTime)
	assert.Equal(t, "1", marketKCandle.Open.String())
	assert.Equal(t, "2", marketKCandle.High.String())
	assert.Equal(t, "0.5", marketKCandle.Low.String())
	assert.Equal(t, "1.5", marketKCandle.Close.String())
	assert.Equal(t, "10", marketKCandle.Volume.String())
	assert.Equal(t, "2000", marketKCandle.QuoteVolume.Decimal.String())
	assert.Equal(t, "4", marketKCandle.TakerBuyBaseVolume.Decimal.String())
	assert.Equal(t, "800", marketKCandle.TakerBuyQuoteVolume.Decimal.String())
}

func TestFetchKCandlesAsksTheSourceForTheWindow(t *testing.T) {
	requestedQuery := make(chan map[string]string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requestedQuery <- map[string]string{
			"symbol":    request.URL.Query().Get("symbol"),
			"interval":  request.URL.Query().Get("interval"),
			"startTime": request.URL.Query().Get("startTime"),
			"endTime":   request.URL.Query().Get("endTime"),
		}
		_, _ = writer.Write([]byte(`[]`))
	}))
	t.Cleanup(server.Close)
	proxy := marketdata.NewBinanceMarketDataProxy(server.URL, requestTimeout, unpaced())

	_, fetchError := proxy.FetchKCandles(t.Context(), market.NewKCandleFetchWindowVo("BTCUSDT", market.MarketCrypto, at(8, 40), at(9, 0)))

	require.NoError(t, fetchError)
	query := <-requestedQuery
	assert.Equal(t, "BTCUSDT", query["symbol"])
	assert.Equal(t, "1m", query["interval"])
	assert.Equal(t, strconv.FormatInt(at(8, 40).UnixMilli(), 10), query["startTime"])
	assert.Equal(t, strconv.FormatInt(at(9, 0).UnixMilli(), 10), query["endTime"])
}

func TestFetchKCandlesKeepsAskingUntilTheWindowIsCovered(t *testing.T) {
	available := []time.Time{at(8, 40), at(8, 45), at(8, 50), at(8, 55), at(9, 0)}
	const pageSize = 2

	requestCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requestCount++
		startTimeMilliseconds, _ := strconv.ParseInt(request.URL.Query().Get("startTime"), 10, 64)
		startTime := time.UnixMilli(startTimeMilliseconds).UTC()

		page := make([]string, 0, pageSize)
		for _, openTime := range available {
			if !openTime.Before(startTime) && len(page) < pageSize {
				page = append(page, kLineJson(openTime))
			}
		}
		_, _ = writer.Write([]byte("[" + strings.Join(page, ",") + "]"))
	}))
	t.Cleanup(server.Close)
	proxy := marketdata.NewBinanceMarketDataProxy(server.URL, requestTimeout, unpaced())

	marketKCandles, fetchError := proxy.FetchKCandles(t.Context(),
		market.NewKCandleFetchWindowVo("BTCUSDT", market.MarketCrypto, at(8, 40), at(9, 0)))

	require.NoError(t, fetchError)
	assert.Equal(t, available, openTimesOf(marketKCandles))
	assert.Greater(t, requestCount, 1)
}

func TestFetchKCandlesHoldsItselfToTheRateTheSourceAllows(t *testing.T) {
	// One call becomes many requests, so pacing belongs where requests are made.
	available := []time.Time{at(8, 40), at(8, 45), at(8, 50)}
	const pageSize = 1
	const requestsPerMinute = 1200

	requestTimes := make([]time.Time, 0)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requestTimes = append(requestTimes, time.Now())
		startTimeMilliseconds, _ := strconv.ParseInt(request.URL.Query().Get("startTime"), 10, 64)
		startTime := time.UnixMilli(startTimeMilliseconds).UTC()

		page := make([]string, 0, pageSize)
		for _, openTime := range available {
			if !openTime.Before(startTime) && len(page) < pageSize {
				page = append(page, kLineJson(openTime))
			}
		}
		_, _ = writer.Write([]byte("[" + strings.Join(page, ",") + "]"))
	}))
	t.Cleanup(server.Close)
	proxy := marketdata.NewBinanceMarketDataProxy(
		server.URL, requestTimeout, venuehttp.NewRequestPacer(requestsPerMinute))

	_, fetchError := proxy.FetchKCandles(t.Context(),
		market.NewKCandleFetchWindowVo("BTCUSDT", market.MarketCrypto, at(8, 40), at(8, 50)))

	require.NoError(t, fetchError)
	require.Greater(t, len(requestTimes), 2)
	// Timestamps are taken in the handler, so gaps include round-trip jitter; the slack is far below the wait being tested.
	const timerSlack = 15 * time.Millisecond
	shortestGapAllowed := time.Minute/requestsPerMinute - timerSlack
	for index := 1; index < len(requestTimes); index++ {
		assert.GreaterOrEqual(t,
			requestTimes[index].Sub(requestTimes[index-1]), shortestGapAllowed,
			"兩次請求之間不可以比來源允許的節奏還快")
	}
}

func TestEveryProxyReachingOneVenueSharesItsPace(t *testing.T) {
	// The allowance is per venue, so both proxies must share one pacer.
	const requestsPerMinute = 1200
	venuePacer := venuehttp.NewRequestPacer(requestsPerMinute)

	requestTimes := make([]time.Time, 0)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requestTimes = append(requestTimes, time.Now())
		if request.URL.Query().Get("interval") == "" {
			_, _ = writer.Write([]byte(`{"symbols":[{"symbol":"BTCUSDT","status":"TRADING"}]}`))

			return
		}
		_, _ = writer.Write([]byte(`[]`))
	}))
	t.Cleanup(server.Close)

	_, lookupError := marketdata.NewBinanceSymbolLookupProxy(
		server.URL, requestTimeout, venuePacer).
		LookUpSymbol(t.Context(), market.MarketCrypto, "BTCUSDT")
	require.NoError(t, lookupError)

	_, fetchError := marketdata.NewBinanceMarketDataProxy(server.URL, requestTimeout, venuePacer).
		FetchKCandles(t.Context(),
			market.NewKCandleFetchWindowVo("BTCUSDT", market.MarketCrypto, at(9, 0), at(9, 0)))
	require.NoError(t, fetchError)

	require.Len(t, requestTimes, 2)
	// See the timer slack note above.
	const timerSlack = 15 * time.Millisecond
	assert.GreaterOrEqual(t, requestTimes[1].Sub(requestTimes[0]),
		time.Minute/requestsPerMinute-timerSlack,
		"同一個來源的兩支 proxy 要共用同一份節奏")
}

func TestFetchKCandlesAcceptsFewerCandlesThanTheWindowCovers(t *testing.T) {
	answered := false
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if answered {
			_, _ = writer.Write([]byte(`[]`))
			return
		}
		answered = true
		_, _ = writer.Write([]byte("[" + kLineJson(at(8, 40)) + "," + kLineJson(at(8, 45)) + "]"))
	}))
	t.Cleanup(server.Close)
	proxy := marketdata.NewBinanceMarketDataProxy(server.URL, requestTimeout, unpaced())

	marketKCandles, fetchError := proxy.FetchKCandles(t.Context(),
		market.NewKCandleFetchWindowVo("BTCUSDT", market.MarketCrypto, at(8, 40), at(9, 0)))

	require.NoError(t, fetchError)
	assert.Equal(t, []time.Time{at(8, 40), at(8, 45)}, openTimesOf(marketKCandles))
}

func TestFetchKCandlesTreatsNothingAvailableAsAnEmptyResult(t *testing.T) {
	proxy := marketdata.NewBinanceMarketDataProxy(servedBy(t, `[]`), requestTimeout, unpaced())

	marketKCandles, fetchError := proxy.FetchKCandles(t.Context(),
		market.NewKCandleFetchWindowVo("BTCUSDT", market.MarketCrypto, at(8, 40), at(9, 0)))

	require.NoError(t, fetchError)
	assert.Empty(t, marketKCandles)
}

func TestFetchKCandlesReportsAnUnusableAnswer(t *testing.T) {
	testCases := []struct {
		name           string
		body           string
		expectedReason string
	}{
		{
			name:           "not readable at all",
			body:           "not json",
			expectedReason: "read market source answer for BTCUSDT",
		},
		{
			name:           "a candle with fewer fields than the layout has",
			body:           `[[1788019500000,"1","2","0.5","1.5"]]`,
			expectedReason: "expected at least 11",
		},
		{
			name:           "an open time that is not a number of milliseconds",
			body:           `[["abc","1","2","0.5","1.5","10",1788019799999,"2000",7007,"4","800","0"]]`,
			expectedReason: "read open time from market source",
		},
		{
			name:           "a figure the source left unquoted",
			body:           `[[1788019500000,1,"2","0.5","1.5","10",1788019799999,"2000",7007,"4","800","0"]]`,
			expectedReason: "read figure at position 1",
		},
		{
			name:           "a figure that is not a number",
			body:           `[[1788019500000,"abc","2","0.5","1.5","10",1788019799999,"2000",7007,"4","800","0"]]`,
			expectedReason: "read figure at position 1",
		},
		{
			// Trailing junk after a good answer.
			name:           "candles with something appended after them",
			body:           `[[1788019500000,"1","2","0.5","1.5","10",1788019799999,"2000",7007,"4","800","0"]]<html>oops</html>`,
			expectedReason: "trailing content after the answer",
		},
		{
			// Trailing junk after an empty answer, which would otherwise record a window as having no candles.
			name:           "nothing, with something appended after it",
			body:           `[]{"error":"rate limited"}`,
			expectedReason: "trailing content after the answer",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			proxy := marketdata.NewBinanceMarketDataProxy(servedBy(t, testCase.body), requestTimeout, unpaced())

			marketKCandles, fetchError := proxy.FetchKCandles(t.Context(),
				market.NewKCandleFetchWindowVo("BTCUSDT", market.MarketCrypto, at(9, 0), at(9, 0)))

			require.Error(t, fetchError)
			assert.Contains(t, fetchError.Error(), testCase.expectedReason)
			assert.Nil(t, marketKCandles)
		})
	}
}

func TestFetchKCandlesReportsASourceThatWillNotServe(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(server.Close)
	proxy := marketdata.NewBinanceMarketDataProxy(server.URL, requestTimeout, unpaced())

	marketKCandles, fetchError := proxy.FetchKCandles(t.Context(),
		market.NewKCandleFetchWindowVo("BTCUSDT", market.MarketCrypto, at(9, 0), at(9, 0)))

	require.Error(t, fetchError)
	assert.Contains(t, fetchError.Error(), "market source answered 500 for BTCUSDT")
	assert.Nil(t, marketKCandles)
}

func TestFetchKCandlesReportsASourceItCannotReach(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {}))
	unreachableUrl := server.URL
	server.Close()
	proxy := marketdata.NewBinanceMarketDataProxy(unreachableUrl, requestTimeout, unpaced())

	marketKCandles, fetchError := proxy.FetchKCandles(t.Context(),
		market.NewKCandleFetchWindowVo("BTCUSDT", market.MarketCrypto, at(9, 0), at(9, 0)))

	require.Error(t, fetchError)
	assert.Contains(t, fetchError.Error(), "reach market source for BTCUSDT")
	assert.Nil(t, marketKCandles)
}

func TestFetchKCandlesReportsAnAnswerItCannotFinishReading(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Length", "512")
		_, _ = writer.Write([]byte(`[`))
	}))
	t.Cleanup(server.Close)
	proxy := marketdata.NewBinanceMarketDataProxy(server.URL, requestTimeout, unpaced())

	marketKCandles, fetchError := proxy.FetchKCandles(t.Context(),
		market.NewKCandleFetchWindowVo("BTCUSDT", market.MarketCrypto, at(9, 0), at(9, 0)))

	require.Error(t, fetchError)
	assert.Contains(t, fetchError.Error(), "read market source answer for BTCUSDT")
	assert.Nil(t, marketKCandles)
}

func openTimesOf(marketKCandles []kcandle.MarketKCandleVo) []time.Time {
	openTimes := make([]time.Time, 0, len(marketKCandles))
	for _, marketKCandle := range marketKCandles {
		openTimes = append(openTimes, marketKCandle.OpenTime)
	}

	return openTimes
}

func TestFetchKCandlesDiscardsCandlesOutsideTheWindowAndStopsAsking(t *testing.T) {
	requestCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requestCount++
		_, _ = writer.Write([]byte("[" + kLineJson(at(9, 30)) + "]"))
	}))
	t.Cleanup(server.Close)
	proxy := marketdata.NewBinanceMarketDataProxy(server.URL, requestTimeout, unpaced())

	marketKCandles, fetchError := proxy.FetchKCandles(t.Context(),
		market.NewKCandleFetchWindowVo("BTCUSDT", market.MarketCrypto, at(8, 40), at(9, 0)))

	require.NoError(t, fetchError)
	assert.Empty(t, marketKCandles)
	assert.Equal(t, 1, requestCount)
}
