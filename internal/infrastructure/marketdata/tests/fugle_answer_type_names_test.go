package marketdata_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/CodeMachine0121/go-trading/internal/infrastructure/marketdata"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/venuehttp"
)

// The sentences reach the caller of the API and are frozen: moving one of these types must not reach them.
func TestAnUnreadableFugleAnswerIsReportedWithTheSameTypeNames(t *testing.T) {
	tests := []struct {
		name     string
		answer   string
		expected string
	}{
		{"Taiwan stock candles: not an object", `[]`,
			"read market source answer for 2330: json: cannot unmarshal array into Go value of type marketdata.fugleCandlesAnswer"},
		{"Taiwan stock candles: no list of them", `{"data":1}`,
			"read market source answer for 2330: json: cannot unmarshal number into Go struct field fugleCandlesAnswer.data of type []marketdata.fugleCandle"},
		{"Taiwan stock candles: a row that is no object", `{"data":[1]}`,
			"read market source answer for 2330: json: cannot unmarshal number into fugleCandlesAnswer.data.0 of type marketdata.fugleCandle"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
				_, _ = writer.Write([]byte(tt.answer))
			}))
			t.Cleanup(server.Close)
			askedAt := taipeiAt(t, "2026-07-01T13:00:00+08:00")
			fugleMarketDataProxy := marketdata.NewFugleMarketDataProxy(
				server.URL, server.URL, "key", taipeiMarket(), func() time.Time { return askedAt },
				time.Second, venuehttp.NewRequestPacer(0))

			_, err := fugleMarketDataProxy.FetchKCandles(
				t.Context(), fugleWindow(t, "2026-07-01T09:00:00+08:00", "2026-07-01T09:05:00+08:00"))

			assert.EqualError(t, err, tt.expected)
		})
	}
}
