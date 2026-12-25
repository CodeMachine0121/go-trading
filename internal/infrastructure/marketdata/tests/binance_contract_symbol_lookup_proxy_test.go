package marketdata_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/marketdata"
)

// wholeContractCatalogue is returned for any query, covering a perpetual, a traditional-finance perpetual, a delisted contract and a dated future.
const wholeContractCatalogue = `{"symbols":[
  {"symbol":"BTCUSDT","status":"TRADING","contractType":"PERPETUAL"},
  {"symbol":"1000PEPEUSDT","status":"TRADING","contractType":"PERPETUAL"},
  {"symbol":"XAUUSDT","status":"TRADING","contractType":"TRADIFI_PERPETUAL"},
  {"symbol":"OMGUSDT","status":"SETTLING","contractType":"PERPETUAL"},
  {"symbol":"BTCUSDT_260925","status":"TRADING","contractType":"CURRENT_QUARTER"}
]}`

// noFundingIntervals names no contract, so every contract uses the venue default.
func noFundingIntervals(t *testing.T) string {
	t.Helper()

	return servedBy(t, "[]")
}

func TestContractSymbolLookupFindsAListedContract(t *testing.T) {
	lookupProxy := marketdata.NewBinanceContractSymbolLookupProxy(
		servedBy(t, wholeContractCatalogue), noFundingIntervals(t), requestTimeout, unpaced(), 0, nil)

	listing, lookupError := lookupProxy.LookUpSymbol(t.Context(), "BTCUSDT")

	require.NoError(t, lookupError)
	assert.True(t, listing.IsListed)
}

func TestContractSymbolLookupFindsAContractThatOnlyThisVenueHas(t *testing.T) {
	lookupProxy := marketdata.NewBinanceContractSymbolLookupProxy(
		servedBy(t, wholeContractCatalogue), noFundingIntervals(t), requestTimeout, unpaced(), 0, nil)

	listing, lookupError := lookupProxy.LookUpSymbol(t.Context(), "1000PEPEUSDT")

	require.NoError(t, lookupError)
	assert.True(t, listing.IsListed)
}

func TestContractSymbolLookupRejectsAnUnlistedContractDespiteASuccessfulAnswer(t *testing.T) {
	lookupProxy := marketdata.NewBinanceContractSymbolLookupProxy(
		servedBy(t, wholeContractCatalogue), noFundingIntervals(t), requestTimeout, unpaced(), 0, nil)

	listing, lookupError := lookupProxy.LookUpSymbol(t.Context(), "NOSUCHPAIR")

	require.NoError(t, lookupError)
	assert.False(t, listing.IsListed)
}

func TestContractSymbolLookupDoesNotTreatALookAlikeNameAsAMatch(t *testing.T) {
	lookupProxy := marketdata.NewBinanceContractSymbolLookupProxy(
		servedBy(t, `{"symbols":[{"symbol":"1000SHIBUSDT","status":"TRADING","contractType":"PERPETUAL"}]}`),
		noFundingIntervals(t), requestTimeout, unpaced(), 0, nil)

	listing, lookupError := lookupProxy.LookUpSymbol(t.Context(), "SHIBUSDT")

	require.NoError(t, lookupError)
	assert.False(t, listing.IsListed)
}

func TestContractSymbolLookupSaysSoWhenTheSourceRefuses(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(writer http.ResponseWriter, _ *http.Request) {
			writer.WriteHeader(http.StatusTooManyRequests)
		}))
	t.Cleanup(server.Close)
	lookupProxy := marketdata.NewBinanceContractSymbolLookupProxy(
		server.URL, noFundingIntervals(t), requestTimeout, unpaced(), 0, nil)

	_, lookupError := lookupProxy.LookUpSymbol(t.Context(), "BTCUSDT")

	assert.ErrorContains(t, lookupError, "429")
}

func TestContractSymbolLookupSaysSoWhenTheAnswerCannotBeRead(t *testing.T) {
	lookupProxy := marketdata.NewBinanceContractSymbolLookupProxy(
		servedBy(t, "not json"), noFundingIntervals(t), requestTimeout, unpaced(), 0, nil)

	_, lookupError := lookupProxy.LookUpSymbol(t.Context(), "BTCUSDT")

	assert.Error(t, lookupError)
}

func TestContractSymbolLookupSaysSoWhenTheSourceCannotBeReached(t *testing.T) {
	lookupProxy := marketdata.NewBinanceContractSymbolLookupProxy(
		"http://127.0.0.1:1", noFundingIntervals(t), requestTimeout, unpaced(), 0, nil)

	_, lookupError := lookupProxy.LookUpSymbol(t.Context(), "BTCUSDT")

	assert.Error(t, lookupError)
}

func TestContractSymbolLookupGivesUpWhenTheCallerHasGoneAway(t *testing.T) {
	lookupProxy := marketdata.NewBinanceContractSymbolLookupProxy(
		servedBy(t, wholeContractCatalogue), noFundingIntervals(t), requestTimeout, marketdata.NewRequestPacer(1), 0, nil)
	abandonedContext, abandon := context.WithCancel(t.Context())
	abandon()

	_, lookupError := lookupProxy.LookUpSymbol(abandonedContext, "BTCUSDT")

	assert.ErrorIs(t, lookupError, context.Canceled)
}

func TestContractSymbolLookupSaysSoWhenTheAddressCannotBeTurnedIntoARequest(t *testing.T) {
	lookupProxy := marketdata.NewBinanceContractSymbolLookupProxy(
		"http://\x7f", noFundingIntervals(t), requestTimeout, unpaced(), 0, nil)

	_, lookupError := lookupProxy.LookUpSymbol(t.Context(), "BTCUSDT")

	assert.ErrorContains(t, lookupError, "reach contract market source")
}

func TestContractSymbolLookupAcceptsAPerpetualOnATraditionalFinanceUnderlying(t *testing.T) {
	// Gold, silver and share perpetuals carry the same no-delivery date as crypto ones and are followable.
	lookupProxy := marketdata.NewBinanceContractSymbolLookupProxy(
		servedBy(t, wholeContractCatalogue), noFundingIntervals(t), requestTimeout, unpaced(), 0, nil)

	listing, lookupError := lookupProxy.LookUpSymbol(t.Context(), "XAUUSDT")

	require.NoError(t, lookupError)
	assert.True(t, listing.IsListed)
}

func TestContractSymbolLookupRefusesAContractNobodyCouldFollow(t *testing.T) {
	testCases := []struct {
		name   string
		symbol string
	}{
		{name: "已經停止交易的合約", symbol: "OMGUSDT"},
		{name: "有交割日的季度合約", symbol: "BTCUSDT_260925"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			lookupProxy := marketdata.NewBinanceContractSymbolLookupProxy(
				servedBy(t, wholeContractCatalogue), noFundingIntervals(t), requestTimeout, unpaced(), 0, nil)

			listing, lookupError := lookupProxy.LookUpSymbol(t.Context(), testCase.symbol)

			require.NoError(t, lookupError)
			assert.False(t, listing.IsListed)
		})
	}
}

func TestContractSymbolLookupRefusesAKindItDoesNotRecognise(t *testing.T) {
	lookupProxy := marketdata.NewBinanceContractSymbolLookupProxy(
		servedBy(t, `{"symbols":[{"symbol":"NEWUSDT","status":"TRADING","contractType":"SOMETHING_NEW"}]}`),
		noFundingIntervals(t), requestTimeout, unpaced(), 0, nil)

	listing, lookupError := lookupProxy.LookUpSymbol(t.Context(), "NEWUSDT")

	require.NoError(t, lookupError)
	assert.False(t, listing.IsListed)
}

// catalogueWithSpecifications has filters of several kinds and the maintenance margin as a percentage.
const catalogueWithSpecifications = `{"symbols":[
  {"symbol":"BTCUSDT","status":"TRADING","contractType":"PERPETUAL",
   "maintMarginPercent":"2.5000","liquidationFee":"0.012500",
   "filters":[
     {"filterType":"PRICE_FILTER","tickSize":"0.10","minPrice":"556.80","maxPrice":"4529764"},
     {"filterType":"LOT_SIZE","stepSize":"0.001","minQty":"0.001","maxQty":"1000"},
     {"filterType":"MARKET_LOT_SIZE","stepSize":"0.001","minQty":"0.001","maxQty":"120"},
     {"filterType":"MIN_NOTIONAL","notional":"50"}]},
  {"symbol":"LPTUSDT","status":"TRADING","contractType":"PERPETUAL",
   "maintMarginPercent":"1.0000","liquidationFee":"0.015000",
   "filters":[
     {"filterType":"PRICE_FILTER","tickSize":"0.001"},
     {"filterType":"LOT_SIZE","stepSize":"0.1","minQty":"0.3"},
     {"filterType":"MIN_NOTIONAL","notional":"5"}]},
  {"symbol":"ODDUSDT","status":"TRADING","contractType":"PERPETUAL",
   "maintMarginPercent":"","liquidationFee":"0.01","filters":[]},
  {"symbol":"OMGUSDT","status":"SETTLING","contractType":"PERPETUAL",
   "maintMarginPercent":"2.5000","liquidationFee":"0.012500",
   "filters":[
     {"filterType":"PRICE_FILTER","tickSize":"0.0001"},
     {"filterType":"LOT_SIZE","stepSize":"1","minQty":"1"},
     {"filterType":"MIN_NOTIONAL","notional":"5"}]}
]}`

const fundingIntervalList = `[
  {"symbol":"LPTUSDT","adjustedFundingRateCap":"0.02","adjustedFundingRateFloor":"-0.02","fundingIntervalHours":4,"disclaimer":false}
]`

func TestContractSymbolLookupCarriesTheSpecificationOfTheContractItFinds(t *testing.T) {
	lookupProxy := marketdata.NewBinanceContractSymbolLookupProxy(
		servedBy(t, catalogueWithSpecifications), servedBy(t, fundingIntervalList), requestTimeout, unpaced(), 0, nil)

	listing, lookupError := lookupProxy.LookUpSymbol(t.Context(), "BTCUSDT")

	require.NoError(t, lookupError)
	assert.True(t, listing.IsListed)
	specification := listing.Specification
	assert.Equal(t, "BTCUSDT", specification.Symbol)
	assert.True(t, decimal.RequireFromString("0.1").Equal(specification.TickSize))
	assert.True(t, decimal.RequireFromString("0.001").Equal(specification.QuantityStep))
	assert.True(t, decimal.RequireFromString("0.001").Equal(specification.MinimumQuantity))
	assert.True(t, decimal.RequireFromString("50").Equal(specification.MinimumNotional))
	assert.True(t, decimal.RequireFromString("0.025").Equal(specification.MaintenanceMarginRate))
	assert.True(t, decimal.RequireFromString("0.0125").Equal(specification.LiquidationFeeRate))
	assert.Nil(t, specification.FundingIntervalHours)
}

func TestContractSymbolLookupReadsTheFundingIntervalFromTheListOfExceptions(t *testing.T) {
	lookupProxy := marketdata.NewBinanceContractSymbolLookupProxy(
		servedBy(t, catalogueWithSpecifications), servedBy(t, fundingIntervalList), requestTimeout, unpaced(), 0, nil)

	listing, lookupError := lookupProxy.LookUpSymbol(t.Context(), "LPTUSDT")

	require.NoError(t, lookupError)
	require.NotNil(t, listing.Specification.FundingIntervalHours)
	assert.Equal(t, 4, *listing.Specification.FundingIntervalHours)
}

func TestContractSymbolLookupStillFollowsAContractWhoseSpecificationCannotBeRead(t *testing.T) {
	lookupProxy := marketdata.NewBinanceContractSymbolLookupProxy(
		servedBy(t, catalogueWithSpecifications), servedBy(t, fundingIntervalList), requestTimeout, unpaced(), 0, nil)

	listing, lookupError := lookupProxy.LookUpSymbol(t.Context(), "ODDUSDT")

	require.NoError(t, lookupError)
	assert.True(t, listing.IsListed)
	assert.True(t, listing.Specification.TickSize.IsZero())
}

func TestContractSymbolLookupStillFollowsAContractWhenTheFundingIntervalsCannotBeRead(t *testing.T) {
	// Without the interval list no specification is returned rather than guessing eight hours, but the add still succeeds.
	for _, fundingIntervalsUrl := range []string{servedBy(t, "not json"), "http://127.0.0.1:1"} {
		lookupProxy := marketdata.NewBinanceContractSymbolLookupProxy(
			servedBy(t, catalogueWithSpecifications), fundingIntervalsUrl, requestTimeout, unpaced(), 0, nil)

		listing, lookupError := lookupProxy.LookUpSymbol(t.Context(), "BTCUSDT")

		require.NoError(t, lookupError)
		assert.True(t, listing.IsListed)
		assert.True(t, listing.Specification.TickSize.IsZero())
		assert.Nil(t, listing.Specification.FundingIntervalHours)
	}
}

func TestContractSymbolLookupRefreshesNothingWhenTheFundingIntervalsCannotBeRead(t *testing.T) {
	// A refresh that cannot finish changes nothing.
	for _, fundingIntervalsUrl := range []string{servedBy(t, "not json"), "http://127.0.0.1:1"} {
		lookupProxy := marketdata.NewBinanceContractSymbolLookupProxy(
			servedBy(t, catalogueWithSpecifications), fundingIntervalsUrl, requestTimeout, unpaced(), 0, nil)

		specifications, fetchError := lookupProxy.FetchTradingSpecifications(t.Context())

		assert.Error(t, fetchError)
		assert.Nil(t, specifications)
	}
}

func TestContractSymbolLookupReportsTheSpecificationOfEveryFollowableContract(t *testing.T) {
	lookupProxy := marketdata.NewBinanceContractSymbolLookupProxy(
		servedBy(t, catalogueWithSpecifications), servedBy(t, fundingIntervalList), requestTimeout, unpaced(), 0, nil)

	specifications, fetchError := lookupProxy.FetchTradingSpecifications(t.Context())

	require.NoError(t, fetchError)
	// ODDUSDT is unreadable and OMGUSDT is no longer trading, so neither is reported.
	require.Len(t, specifications, 2)
	assert.Equal(t, "BTCUSDT", specifications[0].Symbol)
	assert.Nil(t, specifications[0].FundingIntervalHours)
	assert.Equal(t, "LPTUSDT", specifications[1].Symbol)
	assert.True(t, decimal.RequireFromString("0.01").Equal(specifications[1].MaintenanceMarginRate))
	assert.True(t, decimal.RequireFromString("0.1").Equal(specifications[1].QuantityStep))
	assert.True(t, decimal.RequireFromString("0.3").Equal(specifications[1].MinimumQuantity))
	require.NotNil(t, specifications[1].FundingIntervalHours)
	assert.Equal(t, 4, *specifications[1].FundingIntervalHours)
}

func TestContractSymbolLookupSaysSoWhenTheWholeCatalogueCannotBeFetched(t *testing.T) {
	for _, catalogueUrl := range []string{servedBy(t, "not json"), "http://127.0.0.1:1"} {
		lookupProxy := marketdata.NewBinanceContractSymbolLookupProxy(
			catalogueUrl, servedBy(t, fundingIntervalList), requestTimeout, unpaced(), 0, nil)

		specifications, fetchError := lookupProxy.FetchTradingSpecifications(t.Context())

		assert.Error(t, fetchError)
		assert.Nil(t, specifications)
	}
}

func TestContractSymbolLookupSaysSoWhenTheCatalogueIsCutOff(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Length", "100")
		_, _ = writer.Write([]byte("{"))
	}))
	t.Cleanup(server.Close)
	lookupProxy := marketdata.NewBinanceContractSymbolLookupProxy(
		server.URL, noFundingIntervals(t), requestTimeout, unpaced(), 0, nil)

	_, lookupError := lookupProxy.LookUpSymbol(t.Context(), "BTCUSDT")

	assert.ErrorContains(t, lookupError, "read contract market source answer")
}

func fiftySymbolCatalogue() string {
	entries := make([]string, 0, 50)
	for index := range 50 {
		entries = append(entries, fmt.Sprintf(
			`{"symbol":"SYM%02dUSDT","status":"TRADING","contractType":"PERPETUAL","maintMarginPercent":"2.5000","liquidationFee":"0.012500","filters":[{"filterType":"PRICE_FILTER","tickSize":"0.10"},{"filterType":"LOT_SIZE","stepSize":"0.001","minQty":"0.001"},{"filterType":"MIN_NOTIONAL","notional":"50"}]}`,
			index))
	}

	return `{"symbols":[` + strings.Join(entries, ",") + `]}`
}

func newMutableClockProxy(t *testing.T, initial time.Time) (*mocks.MockIClockProxy, func(time.Duration)) {
	t.Helper()
	var mutex sync.Mutex
	now := initial
	clockProxy := mocks.NewMockIClockProxy(gomock.NewController(t))
	clockProxy.EXPECT().Now().DoAndReturn(func() time.Time {
		mutex.Lock()
		defer mutex.Unlock()
		return now
	}).AnyTimes()

	return clockProxy, func(step time.Duration) {
		mutex.Lock()
		defer mutex.Unlock()
		now = now.Add(step)
	}
}

func TestContractSymbolLookupCachesCatalogueAndFundingInfoAcrossFiftySymbols(t *testing.T) {
	catalogueHits := atomic.Int32{}
	catalogueServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		catalogueHits.Add(1)
		_, _ = writer.Write([]byte(fiftySymbolCatalogue()))
	}))
	t.Cleanup(catalogueServer.Close)

	fundingHits := atomic.Int32{}
	fundingServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		fundingHits.Add(1)
		_, _ = writer.Write([]byte(`[{"symbol":"SYM05USDT","fundingIntervalHours":4}]`))
	}))
	t.Cleanup(fundingServer.Close)

	clockProxy, _ := newMutableClockProxy(t, time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC))
	lookupProxy := marketdata.NewBinanceContractSymbolLookupProxy(
		catalogueServer.URL, fundingServer.URL, requestTimeout, unpaced(), 5*time.Minute, clockProxy)

	for index := range 50 {
		symbol := fmt.Sprintf("SYM%02dUSDT", index)
		listing, err := lookupProxy.LookUpSymbol(t.Context(), symbol)
		require.NoError(t, err)
		assert.True(t, listing.IsListed)
		if index == 5 {
			require.NotNil(t, listing.Specification.FundingIntervalHours)
			assert.Equal(t, 4, *listing.Specification.FundingIntervalHours)
		}
	}

	// FetchTradingSpecifications must also reuse the same cached snapshots and preserve catalogue order.
	specifications, fetchError := lookupProxy.FetchTradingSpecifications(t.Context())
	require.NoError(t, fetchError)
	require.Len(t, specifications, 50)
	assert.Equal(t, "SYM00USDT", specifications[0].Symbol)
	assert.Equal(t, "SYM49USDT", specifications[49].Symbol)

	assert.Equal(t, int32(1), catalogueHits.Load())
	assert.Equal(t, int32(1), fundingHits.Load())
}

func TestContractSymbolLookupCoalescesConcurrentMissesViaSingleflight(t *testing.T) {
	catalogueHits := atomic.Int32{}
	catalogueEntered := make(chan struct{})
	releaseCatalogue := make(chan struct{})
	catalogueServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		if catalogueHits.Add(1) == 1 {
			close(catalogueEntered)
			<-releaseCatalogue
		}
		_, _ = writer.Write([]byte(catalogueWithSpecifications))
	}))
	t.Cleanup(catalogueServer.Close)

	fundingHits := atomic.Int32{}
	fundingServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		fundingHits.Add(1)
		_, _ = writer.Write([]byte(fundingIntervalList))
	}))
	t.Cleanup(fundingServer.Close)

	clockProxy, _ := newMutableClockProxy(t, time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC))
	lookupProxy := marketdata.NewBinanceContractSymbolLookupProxy(
		catalogueServer.URL, fundingServer.URL, requestTimeout, unpaced(), 5*time.Minute, clockProxy)

	const callers = 8
	errorsCh := make(chan error, callers)
	var waitGroup sync.WaitGroup
	waitGroup.Add(callers)

	go func() {
		defer waitGroup.Done()
		_, err := lookupProxy.LookUpSymbol(t.Context(), "BTCUSDT")
		errorsCh <- err
	}()
	select {
	case <-catalogueEntered:
	case err := <-errorsCh:
		t.Fatalf("first caller returned before reaching upstream server: %v", err)
	}

	for range callers - 1 {
		go func() {
			defer waitGroup.Done()
			_, err := lookupProxy.LookUpSymbol(t.Context(), "LPTUSDT")
			errorsCh <- err
		}()
	}
	time.Sleep(30 * time.Millisecond)
	close(releaseCatalogue)

	waitGroup.Wait()
	close(errorsCh)
	for err := range errorsCh {
		require.NoError(t, err)
	}
	assert.Equal(t, int32(1), catalogueHits.Load())
	assert.Equal(t, int32(1), fundingHits.Load())
}

func TestContractSymbolLookupRefetchesAfterCacheTTLExpires(t *testing.T) {
	catalogueHits := atomic.Int32{}
	catalogueServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		if catalogueHits.Add(1) == 1 {
			_, _ = writer.Write([]byte(`{"symbols":[{"symbol":"BTCUSDT","status":"TRADING","contractType":"PERPETUAL","maintMarginPercent":"2.5000","liquidationFee":"0.012500","filters":[{"filterType":"PRICE_FILTER","tickSize":"0.10"},{"filterType":"LOT_SIZE","stepSize":"0.001","minQty":"0.001"},{"filterType":"MIN_NOTIONAL","notional":"50"}]}]}`))
			return
		}
		_, _ = writer.Write([]byte(`{"symbols":[{"symbol":"BTCUSDT","status":"TRADING","contractType":"PERPETUAL","maintMarginPercent":"2.5000","liquidationFee":"0.012500","filters":[{"filterType":"PRICE_FILTER","tickSize":"0.01"},{"filterType":"LOT_SIZE","stepSize":"0.001","minQty":"0.001"},{"filterType":"MIN_NOTIONAL","notional":"50"}]}]}`))
	}))
	t.Cleanup(catalogueServer.Close)

	fundingHits := atomic.Int32{}
	fundingServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		if fundingHits.Add(1) == 1 {
			_, _ = writer.Write([]byte(`[{"symbol":"BTCUSDT","fundingIntervalHours":8}]`))
			return
		}
		_, _ = writer.Write([]byte(`[{"symbol":"BTCUSDT","fundingIntervalHours":4}]`))
	}))
	t.Cleanup(fundingServer.Close)

	clockProxy, advance := newMutableClockProxy(t, time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC))
	lookupProxy := marketdata.NewBinanceContractSymbolLookupProxy(
		catalogueServer.URL, fundingServer.URL, requestTimeout, unpaced(), 5*time.Minute, clockProxy)

	firstListing, err := lookupProxy.LookUpSymbol(t.Context(), "BTCUSDT")
	require.NoError(t, err)
	assert.True(t, decimal.RequireFromString("0.1").Equal(firstListing.Specification.TickSize))
	require.NotNil(t, firstListing.Specification.FundingIntervalHours)
	assert.Equal(t, 8, *firstListing.Specification.FundingIntervalHours)

	// Still inside TTL: no refetch.
	advance(4 * time.Minute)
	cachedListing, err := lookupProxy.LookUpSymbol(t.Context(), "BTCUSDT")
	require.NoError(t, err)
	assert.True(t, decimal.RequireFromString("0.1").Equal(cachedListing.Specification.TickSize))
	assert.Equal(t, int32(1), catalogueHits.Load())
	assert.Equal(t, int32(1), fundingHits.Load())

	// At/past TTL boundary: refetches both snapshots.
	advance(time.Minute)
	refreshedListing, err := lookupProxy.LookUpSymbol(t.Context(), "BTCUSDT")
	require.NoError(t, err)
	assert.True(t, decimal.RequireFromString("0.01").Equal(refreshedListing.Specification.TickSize))
	require.NotNil(t, refreshedListing.Specification.FundingIntervalHours)
	assert.Equal(t, 4, *refreshedListing.Specification.FundingIntervalHours)
	assert.Equal(t, int32(2), catalogueHits.Load())
	assert.Equal(t, int32(2), fundingHits.Load())
}

func TestContractSymbolLookupNeverCachesUpstreamErrors(t *testing.T) {
	catalogueHits := atomic.Int32{}
	catalogueServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		if catalogueHits.Add(1) == 1 {
			writer.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = writer.Write([]byte(catalogueWithSpecifications))
	}))
	t.Cleanup(catalogueServer.Close)

	fundingHits := atomic.Int32{}
	fundingServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		if fundingHits.Add(1) == 1 {
			writer.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = writer.Write([]byte(fundingIntervalList))
	}))
	t.Cleanup(fundingServer.Close)

	clockProxy, _ := newMutableClockProxy(t, time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC))
	lookupProxy := marketdata.NewBinanceContractSymbolLookupProxy(
		catalogueServer.URL, fundingServer.URL, requestTimeout, unpaced(), 5*time.Minute, clockProxy)

	// First call fails on exchangeInfo 500 -> error must not be cached.
	_, err := lookupProxy.LookUpSymbol(t.Context(), "LPTUSDT")
	require.Error(t, err)

	// Second call succeeds on exchangeInfo (cached now), fails on fundingInfo 429 -> fundingInfo error must not be cached.
	listingWithoutSpec, err := lookupProxy.LookUpSymbol(t.Context(), "LPTUSDT")
	require.NoError(t, err)
	assert.True(t, listingWithoutSpec.IsListed)
	assert.Nil(t, listingWithoutSpec.Specification.FundingIntervalHours)

	// Third call reuses cached exchangeInfo and retries fundingInfo successfully.
	listingWithSpec, err := lookupProxy.LookUpSymbol(t.Context(), "LPTUSDT")
	require.NoError(t, err)
	require.NotNil(t, listingWithSpec.Specification.FundingIntervalHours)
	assert.Equal(t, 4, *listingWithSpec.Specification.FundingIntervalHours)

	assert.Equal(t, int32(2), catalogueHits.Load())
	assert.Equal(t, int32(2), fundingHits.Load())
}

func TestContractSymbolLookupCanceledCallerAbortsWithoutBreakingConcurrentSibling(t *testing.T) {
	catalogueHits := atomic.Int32{}
	catalogueEntered := make(chan struct{})
	releaseCatalogue := make(chan struct{})
	catalogueServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		if catalogueHits.Add(1) == 1 {
			close(catalogueEntered)
			<-releaseCatalogue
		}
		_, _ = writer.Write([]byte(catalogueWithSpecifications))
	}))
	t.Cleanup(catalogueServer.Close)

	clockProxy, _ := newMutableClockProxy(t, time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC))
	lookupProxy := marketdata.NewBinanceContractSymbolLookupProxy(
		catalogueServer.URL, servedBy(t, fundingIntervalList), requestTimeout, unpaced(), 5*time.Minute, clockProxy)

	canceledContext, cancelLeader := context.WithCancel(t.Context())
	leaderErrCh := make(chan error, 1)
	go func() {
		_, err := lookupProxy.LookUpSymbol(canceledContext, "BTCUSDT")
		leaderErrCh <- err
	}()
	select {
	case <-catalogueEntered:
	case err := <-leaderErrCh:
		t.Fatalf("leader returned before reaching upstream server: %v", err)
	}

	siblingErrCh := make(chan error, 1)
	go func() {
		listing, err := lookupProxy.LookUpSymbol(t.Context(), "LPTUSDT")
		if err == nil && !listing.IsListed {
			err = fmt.Errorf("expected LPTUSDT to be listed")
		}
		siblingErrCh <- err
	}()
	time.Sleep(30 * time.Millisecond)

	cancelLeader()
	require.ErrorIs(t, <-leaderErrCh, context.Canceled)

	close(releaseCatalogue)
	require.NoError(t, <-siblingErrCh)
	assert.Equal(t, int32(1), catalogueHits.Load())
}
