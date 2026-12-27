package binance

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/infrastructure/venuehttp"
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
	symbols  []binanceContractListing
	bySymbol map[string]binanceContractListing
}

// BinanceContractSymbolLookupProxy caches the venue's full contract catalogue and funding interval list in memory so that asking about many contracts costs the venue one request each.
type BinanceContractSymbolLookupProxy struct {
	baseUrl        string
	fundingInfoUrl string
	source         binancePublicSource

	catalogue        *binanceCoalescedSnapshot[binanceContractCatalogueSnapshot]
	fundingIntervals *binanceCoalescedSnapshot[map[string]int]
}

// NewBinanceContractSymbolLookupProxy takes the pacer shared with every proxy on the contract venue, since the allowance is per venue.
func NewBinanceContractSymbolLookupProxy(
	baseUrl string,
	fundingInfoUrl string,
	requestTimeout time.Duration,
	pacer venuehttp.RequestPacer,
	cacheTTL time.Duration,
	now func() time.Time,
) *BinanceContractSymbolLookupProxy {
	return &BinanceContractSymbolLookupProxy{
		baseUrl:        baseUrl,
		fundingInfoUrl: fundingInfoUrl,
		source: binancePublicSource{
			name: "contract market source", httpClient: venuehttp.NewHttpClient(requestTimeout), pacer: pacer,
		},
		catalogue: &binanceCoalescedSnapshot[binanceContractCatalogueSnapshot]{
			keptFor: cacheTTL, now: now, fetchTimeout: requestTimeout,
		},
		fundingIntervals: &binanceCoalescedSnapshot[map[string]int]{
			keptFor: cacheTTL, now: now, fetchTimeout: requestTimeout,
		},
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

// fetchCatalogue returns every contract the venue knows; subject only labels the error.
func (binanceContractSymbolLookupProxy *BinanceContractSymbolLookupProxy) fetchCatalogue(
	executionContext context.Context, subject string,
) (binanceContractCatalogueSnapshot, error) {
	return binanceContractSymbolLookupProxy.catalogue.read(executionContext, func(fetchContext context.Context) (
		binanceContractCatalogueSnapshot, error,
	) {
		answer, askError := binanceContractSymbolLookupProxy.ask(
			fetchContext, binanceContractSymbolLookupProxy.baseUrl, subject)
		if askError != nil {
			return binanceContractCatalogueSnapshot{}, askError
		}

		var exchangeInfo binanceContractExchangeInfo
		if decodeError := json.Unmarshal(answer, &exchangeInfo); decodeError != nil {
			return binanceContractCatalogueSnapshot{}, fmt.Errorf("read contract market source answer for %s: %w", subject,
				wiretypename.Keep(decodeError, wiretypename.MarketData))
		}

		bySymbol := make(map[string]binanceContractListing, len(exchangeInfo.Symbols))
		for _, listing := range exchangeInfo.Symbols {
			if _, alreadyIndexed := bySymbol[listing.Symbol]; !alreadyIndexed {
				bySymbol[listing.Symbol] = listing
			}
		}

		return binanceContractCatalogueSnapshot{symbols: exchangeInfo.Symbols, bySymbol: bySymbol}, nil
	})
}

// fetchFundingIntervals returns the hours between settlements of each contract that departs from the default; subject only labels the error.
func (binanceContractSymbolLookupProxy *BinanceContractSymbolLookupProxy) fetchFundingIntervals(
	executionContext context.Context, subject string,
) (map[string]int, error) {
	return binanceContractSymbolLookupProxy.fundingIntervals.read(executionContext, func(fetchContext context.Context) (
		map[string]int, error,
	) {
		answer, askError := binanceContractSymbolLookupProxy.ask(
			fetchContext, binanceContractSymbolLookupProxy.fundingInfoUrl, subject)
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

		return intervalsBySymbol, nil
	})
}

// ask reads the whole answer, which for the catalogue is about a megabyte, and closes it promptly.
func (binanceContractSymbolLookupProxy *BinanceContractSymbolLookupProxy) ask(
	executionContext context.Context, address string, subject string,
) ([]byte, error) {
	response, openError := binanceContractSymbolLookupProxy.source.open(executionContext, address, subject)
	if openError != nil {
		return nil, openError
	}
	defer func() { _ = response.Body.Close() }()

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
