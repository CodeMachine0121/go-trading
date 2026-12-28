package binance

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/infrastructure/venuehttp"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

// binancePublicSource is one of the venue's sources that need no account. Its name is how errors speak of it, and its
// pacer keeps every question within the venue's allowance.
type binancePublicSource struct {
	name       string
	httpClient *http.Client
	pacer      venuehttp.RequestPacer
}

// open waits for its turn, asks, and returns only an answer the source gave willingly, whose body the caller closes;
// subject only labels the errors.
func (b binancePublicSource) open(
	ctx context.Context, requestUrl string, subject string,
) (*http.Response, error) {
	if err := b.pacer.WaitForTurn(ctx); err != nil {
		return nil, err
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, requestUrl, nil)
	if err != nil {
		return nil, fmt.Errorf("reach %s for %s: %w", b.name, subject, err)
	}

	response, err := b.httpClient.Do(request)
	if err != nil {
		return nil, fmt.Errorf("reach %s for %s: %w", b.name, subject, err)
	}

	if response.StatusCode != http.StatusOK {
		_ = response.Body.Close()

		return nil, fmt.Errorf("%s answered %d for %s", b.name, response.StatusCode, subject)
	}

	return response, nil
}

// binanceKLinePageVo asks for one page of a series. The parameter naming the symbol differs from one address to the
// next.
type binanceKLinePageVo struct {
	address         string
	symbolParameter string
	symbol          string
	interval        string
	startTime       time.Time
	endTime         time.Time
}

// holds says whether a candle opening at this moment was asked for; the source may answer with others.
func (b binanceKLinePageVo) holds(openTime time.Time) bool {
	return !openTime.Before(b.startTime) && !openTime.After(b.endTime)
}

// readKLines returns one page as the source reported it, candles nobody asked for included.
func (b binancePublicSource) readKLines(
	ctx context.Context, page binanceKLinePageVo,
) ([]binanceKLine, error) {
	queryValues := url.Values{}
	queryValues.Set(page.symbolParameter, page.symbol)
	queryValues.Set("interval", page.interval)
	queryValues.Set("startTime", strconv.FormatInt(page.startTime.UnixMilli(), 10))
	queryValues.Set("endTime", strconv.FormatInt(page.endTime.UnixMilli(), 10))
	queryValues.Set("limit", strconv.Itoa(pageLimit))

	response, err := b.open(ctx, page.address+"?"+queryValues.Encode(), page.symbol)
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()

	var kLines []binanceKLine

	answer := json.NewDecoder(response.Body)
	if decodeError := answer.Decode(&kLines); decodeError != nil {
		return nil, fmt.Errorf("read %s answer for %s: %w", b.name, page.symbol,
			wiretypename.Keep(decodeError, wiretypename.MarketData))
	}

	// Trailing data after the array (e.g. an appended error page) means an unreadable response, not an empty window.
	if answer.More() {
		return nil, fmt.Errorf(
			"read %s answer for %s: trailing content after the answer", b.name, page.symbol)
	}

	return kLines, nil
}
