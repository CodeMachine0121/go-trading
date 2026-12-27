package fugle

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"github.com/CodeMachine0121/go-trading/internal/infrastructure/venuehttp"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

const fugleApiKeyHeader = "X-API-KEY"

// fugleCandleSource asks the venue for candles as the holder of the key. The pacer is shared with every proxy on the venue, since the allowance is per venue.
type fugleCandleSource struct {
	apiKey     string
	httpClient *http.Client
	pacer      venuehttp.RequestPacer
}

// fugleRefusalError keeps the status, since what a refusal means depends on what was asked.
type fugleRefusalError struct {
	statusCode int
	symbol     string
}

func (refusalError fugleRefusalError) Error() string {
	return fmt.Sprintf("market source answered %d for %s", refusalError.statusCode, refusalError.symbol)
}

// readCandles waits for its turn and returns the candles as the venue reported them; any answer but a plain yes is a fugleRefusalError.
func (source fugleCandleSource) readCandles(
	executionContext context.Context, baseUrl string, queryValues url.Values, symbol string,
) ([]fugleCandle, error) {
	if waitError := source.pacer.WaitForTurn(executionContext); waitError != nil {
		return nil, waitError
	}

	request, buildError := http.NewRequestWithContext(executionContext, http.MethodGet,
		baseUrl+"/"+url.PathEscape(symbol)+"?"+queryValues.Encode(), nil)
	if buildError != nil {
		return nil, fmt.Errorf("reach market source for %s: %w", symbol, buildError)
	}
	request.Header.Set(fugleApiKeyHeader, source.apiKey)

	response, requestError := source.httpClient.Do(request)
	if requestError != nil {
		return nil, fmt.Errorf("reach market source for %s: %w", symbol, requestError)
	}
	defer func() { _ = response.Body.Close() }()

	if response.StatusCode != http.StatusOK {
		return nil, fugleRefusalError{statusCode: response.StatusCode, symbol: symbol}
	}

	var candlesAnswer fugleCandlesAnswer

	answer := json.NewDecoder(response.Body)
	if decodeError := answer.Decode(&candlesAnswer); decodeError != nil {
		return nil, fmt.Errorf("read market source answer for %s: %w", symbol,
			wiretypename.Keep(decodeError, wiretypename.MarketData))
	}

	// Trailing data after the value means an unreadable response, not an empty one.
	if answer.More() {
		return nil, fmt.Errorf(
			"read market source answer for %s: trailing content after the answer", symbol)
	}

	return candlesAnswer.Data, nil
}
