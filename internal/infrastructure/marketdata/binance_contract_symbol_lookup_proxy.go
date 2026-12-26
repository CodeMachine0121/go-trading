package marketdata

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/shopspring/decimal"
	"golang.org/x/sync/singleflight"

	domaininterface "github.com/CodeMachine0121/go-trading/internal/domain/interface"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

// tradingStatus is the only status that yields candles; SETTLING and PENDING_TRADING contracts return nothing.
const tradingStatus = "TRADING"

// perpetualContractTypes lists the non-delivering contract types; any unrecognised type, including dated futures, is refused rather than assumed perpetual.
var perpetualContractTypes = map[string]bool{
	"PERPETUAL":         true,
	"TRADIFI_PERPETUAL": true,
}

// maintenanceMarginPercentScale converts the venue's percentage maintenance margin to a proportion; the liquidation fee is already a proportion.
var maintenanceMarginPercentScale = decimal.NewFromInt(100)

type binanceContractFilter struct {
	FilterType string `json:"filterType"`
	TickSize   string `json:"tickSize"`
	StepSize   string `json:"stepSize"`
	MinQty     string `json:"minQty"`
	Notional   string `json:"notional"`
}

type binanceContractListing struct {
	Symbol             string                  `json:"symbol"`
	Status             string                  `json:"status"`
	ContractType       string                  `json:"contractType"`
	MaintMarginPercent string                  `json:"maintMarginPercent"`
	LiquidationFee     string                  `json:"liquidationFee"`
	Filters            []binanceContractFilter `json:"filters"`
}

type binanceContractExchangeInfo struct {
	Symbols []binanceContractListing `json:"symbols"`
}

// binanceFundingInterval lists only contracts with a non-default funding interval.
type binanceFundingInterval struct {
	Symbol               string `json:"symbol"`
	FundingIntervalHours int    `json:"fundingIntervalHours"`
}

type binanceContractCatalogueSnapshot struct {
	symbols   []binanceContractListing
	bySymbol  map[string]binanceContractListing
	expiresAt time.Time
}

type binanceFundingIntervalSnapshot struct {
	intervals map[string]int
	expiresAt time.Time
}

// BinanceContractSymbolLookupProxy caches the venue's full contract catalogue and funding interval list in memory with TTL and singleflight deduplication; errors are never cached.
type BinanceContractSymbolLookupProxy struct {
	baseUrl        string
	fundingInfoUrl string
	httpClient     *http.Client
	// The pacer is shared with every proxy on the contract venue, since the allowance is per venue.
	pacer      RequestPacer
	cacheTTL   time.Duration
	clockProxy domaininterface.IClockProxy

	catalogueMutex    sync.RWMutex
	catalogueSnapshot *binanceContractCatalogueSnapshot
	catalogueFlight   singleflight.Group

	fundingInfoMutex    sync.RWMutex
	fundingInfoSnapshot *binanceFundingIntervalSnapshot
	fundingInfoFlight   singleflight.Group
}

func NewBinanceContractSymbolLookupProxy(
	baseUrl string,
	fundingInfoUrl string,
	requestTimeout time.Duration,
	pacer RequestPacer,
	cacheTTL time.Duration,
	clockProxy domaininterface.IClockProxy,
) *BinanceContractSymbolLookupProxy {
	return &BinanceContractSymbolLookupProxy{
		baseUrl:        baseUrl,
		fundingInfoUrl: fundingInfoUrl,
		httpClient:     newHttpClient(requestTimeout),
		pacer:          pacer,
		cacheTTL:       cacheTTL,
		clockProxy:     clockProxy,
	}
}

// LookUpSymbol accepts only trading perpetuals, since delisted contracts and dated futures stay in the catalogue but stop producing candles; it never sets a display name.
func (binanceContractSymbolLookupProxy *BinanceContractSymbolLookupProxy) LookUpSymbol(
	executionContext context.Context, symbol string,
) (tradingsymbol.ContractSymbolListingVo, error) {
	if contextError := executionContext.Err(); contextError != nil {
		return tradingsymbol.ContractSymbolListingVo{}, contextError
	}

	catalogue, catalogueError := binanceContractSymbolLookupProxy.fetchCatalogue(executionContext, symbol)
	if catalogueError != nil {
		return tradingsymbol.ContractSymbolListingVo{}, catalogueError
	}

	listing, found := catalogue.bySymbol[symbol]
	if !found {
		return tradingsymbol.ContractSymbolListingVo{}, nil
	}

	if !listing.isFollowable() {
		return tradingsymbol.ContractSymbolListingVo{IsKnownToVenue: perpetualContractTypes[listing.ContractType]}, nil
	}

	// If the funding interval list fails the contract is still followable, but no specification is returned rather than guessing the interval.
	fundingIntervals, intervalError := binanceContractSymbolLookupProxy.fetchFundingIntervals(
		executionContext, symbol)
	if intervalError != nil {
		return tradingsymbol.ContractSymbolListingVo{IsListed: true, IsKnownToVenue: true}, nil
	}

	// An unreadable specification is returned empty and the daily refresh retries.
	specification, specificationError := listing.toContractTradingSpecificationVo(fundingIntervals)
	if specificationError != nil {
		return tradingsymbol.ContractSymbolListingVo{IsListed: true, IsKnownToVenue: true}, nil
	}

	return tradingsymbol.ContractSymbolListingVo{IsListed: true, IsKnownToVenue: true, Specification: specification}, nil
}

// FetchTradingSpecifications returns specifications for trading perpetuals; unreadable or no-longer-listed contracts are absent.
func (binanceContractSymbolLookupProxy *BinanceContractSymbolLookupProxy) FetchTradingSpecifications(
	executionContext context.Context,
) ([]tradingsymbol.ContractTradingSpecificationVo, error) {
	if contextError := executionContext.Err(); contextError != nil {
		return nil, contextError
	}

	const everyContract = "every contract"

	catalogue, catalogueError := binanceContractSymbolLookupProxy.fetchCatalogue(
		executionContext, everyContract)
	if catalogueError != nil {
		return nil, catalogueError
	}

	fundingIntervals, intervalError := binanceContractSymbolLookupProxy.fetchFundingIntervals(
		executionContext, everyContract)
	if intervalError != nil {
		return nil, intervalError
	}

	specifications := make([]tradingsymbol.ContractTradingSpecificationVo, 0, len(catalogue.symbols))
	for _, listing := range catalogue.symbols {
		if !listing.isFollowable() {
			continue
		}

		// Skip one unreadable listing rather than failing all; absent means keep the last confirmed specification.
		specification, specificationError := listing.toContractTradingSpecificationVo(fundingIntervals)
		if specificationError != nil {
			continue
		}
		specifications = append(specifications, specification)
	}

	return specifications, nil
}

// fetchCatalogue serves an unexpired catalogue snapshot or coalesces concurrent misses; subject only labels the error.
func (binanceContractSymbolLookupProxy *BinanceContractSymbolLookupProxy) fetchCatalogue(
	executionContext context.Context, subject string,
) (binanceContractCatalogueSnapshot, error) {
	if cached, isFresh := binanceContractSymbolLookupProxy.cachedCatalogue(); isFresh {
		return cached, nil
	}

	resultChannel := binanceContractSymbolLookupProxy.catalogueFlight.DoChan("catalogue", func() (any, error) {
		if cached, isFresh := binanceContractSymbolLookupProxy.cachedCatalogue(); isFresh {
			return cached, nil
		}

		workContext, cancelWork := binanceContractSymbolLookupProxy.detachedWorkContext(executionContext)
		defer cancelWork()

		answer, askError := binanceContractSymbolLookupProxy.ask(
			workContext, binanceContractSymbolLookupProxy.baseUrl, subject)
		if askError != nil {
			return nil, askError
		}

		var exchangeInfo binanceContractExchangeInfo
		if decodeError := json.Unmarshal(answer, &exchangeInfo); decodeError != nil {
			return nil, fmt.Errorf("read contract market source answer for %s: %w", subject,
				wiretypename.Keep(decodeError, wiretypename.MarketData))
		}

		bySymbol := make(map[string]binanceContractListing, len(exchangeInfo.Symbols))
		for _, listing := range exchangeInfo.Symbols {
			if _, alreadyIndexed := bySymbol[listing.Symbol]; !alreadyIndexed {
				bySymbol[listing.Symbol] = listing
			}
		}

		snapshot := binanceContractCatalogueSnapshot{
			symbols:  exchangeInfo.Symbols,
			bySymbol: bySymbol,
		}
		if binanceContractSymbolLookupProxy.cacheTTL > 0 && binanceContractSymbolLookupProxy.clockProxy != nil {
			snapshot.expiresAt = binanceContractSymbolLookupProxy.clockProxy.Now().Add(
				binanceContractSymbolLookupProxy.cacheTTL)
			binanceContractSymbolLookupProxy.storeCatalogue(snapshot)
		}

		return snapshot, nil
	})

	select {
	case <-executionContext.Done():
		return binanceContractCatalogueSnapshot{}, executionContext.Err()
	case result := <-resultChannel:
		if result.Err != nil {
			return binanceContractCatalogueSnapshot{}, result.Err
		}

		return result.Val.(binanceContractCatalogueSnapshot), nil
	}
}

func (binanceContractSymbolLookupProxy *BinanceContractSymbolLookupProxy) fetchFundingIntervals(
	executionContext context.Context, subject string,
) (map[string]int, error) {
	if cached, isFresh := binanceContractSymbolLookupProxy.cachedFundingIntervals(); isFresh {
		return cached, nil
	}

	resultChannel := binanceContractSymbolLookupProxy.fundingInfoFlight.DoChan("fundingInfo", func() (any, error) {
		if cached, isFresh := binanceContractSymbolLookupProxy.cachedFundingIntervals(); isFresh {
			return cached, nil
		}

		workContext, cancelWork := binanceContractSymbolLookupProxy.detachedWorkContext(executionContext)
		defer cancelWork()

		answer, askError := binanceContractSymbolLookupProxy.ask(
			workContext, binanceContractSymbolLookupProxy.fundingInfoUrl, subject)
		if askError != nil {
			return nil, askError
		}

		var fundingIntervals []binanceFundingInterval
		if decodeError := json.Unmarshal(answer, &fundingIntervals); decodeError != nil {
			return nil, fmt.Errorf("read contract funding interval answer for %s: %w", subject,
				wiretypename.Keep(decodeError, wiretypename.MarketData))
		}

		intervalsBySymbol := make(map[string]int, len(fundingIntervals))
		for _, fundingInterval := range fundingIntervals {
			intervalsBySymbol[fundingInterval.Symbol] = fundingInterval.FundingIntervalHours
		}

		if binanceContractSymbolLookupProxy.cacheTTL > 0 && binanceContractSymbolLookupProxy.clockProxy != nil {
			binanceContractSymbolLookupProxy.storeFundingIntervals(binanceFundingIntervalSnapshot{
				intervals: intervalsBySymbol,
				expiresAt: binanceContractSymbolLookupProxy.clockProxy.Now().Add(
					binanceContractSymbolLookupProxy.cacheTTL),
			})
		}

		return intervalsBySymbol, nil
	})

	select {
	case <-executionContext.Done():
		return nil, executionContext.Err()
	case result := <-resultChannel:
		if result.Err != nil {
			return nil, result.Err
		}

		return result.Val.(map[string]int), nil
	}
}

// cachedCatalogue scopes the read lock so callers never hold catalogueMutex across network I/O.
func (binanceContractSymbolLookupProxy *BinanceContractSymbolLookupProxy) cachedCatalogue() (
	binanceContractCatalogueSnapshot, bool,
) {
	if binanceContractSymbolLookupProxy.cacheTTL <= 0 || binanceContractSymbolLookupProxy.clockProxy == nil {
		return binanceContractCatalogueSnapshot{}, false
	}

	binanceContractSymbolLookupProxy.catalogueMutex.RLock()
	defer binanceContractSymbolLookupProxy.catalogueMutex.RUnlock()

	if binanceContractSymbolLookupProxy.catalogueSnapshot == nil ||
		!binanceContractSymbolLookupProxy.clockProxy.Now().Before(binanceContractSymbolLookupProxy.catalogueSnapshot.expiresAt) {
		return binanceContractCatalogueSnapshot{}, false
	}

	return *binanceContractSymbolLookupProxy.catalogueSnapshot, true
}

// storeCatalogue scopes the write lock for publishing an immutable catalogue snapshot.
func (binanceContractSymbolLookupProxy *BinanceContractSymbolLookupProxy) storeCatalogue(
	snapshot binanceContractCatalogueSnapshot,
) {
	binanceContractSymbolLookupProxy.catalogueMutex.Lock()
	defer binanceContractSymbolLookupProxy.catalogueMutex.Unlock()
	binanceContractSymbolLookupProxy.catalogueSnapshot = &snapshot
}

// cachedFundingIntervals scopes the read lock so callers never hold fundingInfoMutex across network I/O.
func (binanceContractSymbolLookupProxy *BinanceContractSymbolLookupProxy) cachedFundingIntervals() (
	map[string]int, bool,
) {
	if binanceContractSymbolLookupProxy.cacheTTL <= 0 || binanceContractSymbolLookupProxy.clockProxy == nil {
		return nil, false
	}

	binanceContractSymbolLookupProxy.fundingInfoMutex.RLock()
	defer binanceContractSymbolLookupProxy.fundingInfoMutex.RUnlock()

	if binanceContractSymbolLookupProxy.fundingInfoSnapshot == nil ||
		!binanceContractSymbolLookupProxy.clockProxy.Now().Before(binanceContractSymbolLookupProxy.fundingInfoSnapshot.expiresAt) {
		return nil, false
	}

	return binanceContractSymbolLookupProxy.fundingInfoSnapshot.intervals, true
}

// storeFundingIntervals scopes the write lock for publishing an immutable funding interval snapshot.
func (binanceContractSymbolLookupProxy *BinanceContractSymbolLookupProxy) storeFundingIntervals(
	snapshot binanceFundingIntervalSnapshot,
) {
	binanceContractSymbolLookupProxy.fundingInfoMutex.Lock()
	defer binanceContractSymbolLookupProxy.fundingInfoMutex.Unlock()
	binanceContractSymbolLookupProxy.fundingInfoSnapshot = &snapshot
}

// detachedWorkContext keeps a coalesced upstream fetch alive if one waiter cancels while still bounding it by the HTTP client timeout.
func (binanceContractSymbolLookupProxy *BinanceContractSymbolLookupProxy) detachedWorkContext(
	executionContext context.Context,
) (context.Context, context.CancelFunc) {
	detached := context.WithoutCancel(executionContext)
	if binanceContractSymbolLookupProxy.httpClient.Timeout > 0 {
		return context.WithTimeout(detached, binanceContractSymbolLookupProxy.httpClient.Timeout)
	}

	return detached, func() {}
}

// ask is separate so each response body (the catalogue is about a megabyte) is closed promptly.
func (binanceContractSymbolLookupProxy *BinanceContractSymbolLookupProxy) ask(
	executionContext context.Context, address string, subject string,
) ([]byte, error) {
	if waitError := binanceContractSymbolLookupProxy.pacer.WaitForTurn(executionContext); waitError != nil {
		return nil, waitError
	}

	request, buildError := http.NewRequestWithContext(executionContext, http.MethodGet, address, nil)
	if buildError != nil {
		return nil, fmt.Errorf("reach contract market source for %s: %w", subject, buildError)
	}

	response, requestError := binanceContractSymbolLookupProxy.httpClient.Do(request)
	if requestError != nil {
		return nil, fmt.Errorf("reach contract market source for %s: %w", subject, requestError)
	}
	defer func() { _ = response.Body.Close() }()

	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf(
			"contract market source answered %d for %s", response.StatusCode, subject)
	}

	answer, readError := io.ReadAll(response.Body)
	if readError != nil {
		return nil, fmt.Errorf("read contract market source answer for %s: %w", subject, readError)
	}

	return answer, nil
}

func (listing binanceContractListing) isFollowable() bool {
	return listing.Status == tradingStatus && perpetualContractTypes[listing.ContractType]
}

// toContractTradingSpecificationVo leaves the interval absent for contracts not in the funding interval list; the domain decides what that means.
func (listing binanceContractListing) toContractTradingSpecificationVo(
	fundingIntervals map[string]int,
) (tradingsymbol.ContractTradingSpecificationVo, error) {
	// A missing filter leaves its figures empty so parsing fails rather than reading as zero.
	quotedTickSize, quotedStepSize, quotedMinimumQuantity, quotedMinimumNotional := "", "", "", ""
	for _, filter := range listing.Filters {
		switch filter.FilterType {
		case "PRICE_FILTER":
			quotedTickSize = filter.TickSize
		case "LOT_SIZE":
			quotedStepSize, quotedMinimumQuantity = filter.StepSize, filter.MinQty
		case "MIN_NOTIONAL":
			quotedMinimumNotional = filter.Notional
		}
	}

	specification := tradingsymbol.ContractTradingSpecificationVo{Symbol: listing.Symbol}
	maintenanceMarginPercent := decimal.Zero
	for _, quotedFigure := range []struct {
		name   string
		quoted string
		target *decimal.Decimal
	}{
		{"tickSize", quotedTickSize, &specification.TickSize},
		{"stepSize", quotedStepSize, &specification.QuantityStep},
		{"minQty", quotedMinimumQuantity, &specification.MinimumQuantity},
		{"notional", quotedMinimumNotional, &specification.MinimumNotional},
		{"maintMarginPercent", listing.MaintMarginPercent, &maintenanceMarginPercent},
		{"liquidationFee", listing.LiquidationFee, &specification.LiquidationFeeRate},
	} {
		figure, parseError := decimal.NewFromString(quotedFigure.quoted)
		if parseError != nil {
			return tradingsymbol.ContractTradingSpecificationVo{}, fmt.Errorf(
				"read %s of %s from contract market source: %w", quotedFigure.name, listing.Symbol, parseError)
		}
		*quotedFigure.target = figure
	}
	specification.MaintenanceMarginRate = maintenanceMarginPercent.Div(maintenanceMarginPercentScale)

	if fundingIntervalHours, isListed := fundingIntervals[listing.Symbol]; isListed {
		specification.FundingIntervalHours = &fundingIntervalHours
	}

	return specification, nil
}
