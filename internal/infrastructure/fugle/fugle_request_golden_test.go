package fugle

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/infrastructure/venuehttp"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

const fugleRequestsGolden = "testdata/requests.golden.txt"

// TestFugleIntradayLiveMarketDataProxy_FugleIsAskedAndReadAsItAlwaysHas holds each request to the byte, and what is
// made of every answer.
func TestFugleIntradayLiveMarketDataProxy_FugleIsAskedAndReadAsItAlwaysHas(t *testing.T) {
	const candles = `{"date":"2026-07-01T09:00:00+08:00","open":1,"high":2.50,"low":0.5,"close":1.5,"volume":10},` +
		`{"date":"2026-07-01T09:01:00+08:00","open":1,"high":2,"low":0.5,"close":1.7,"volume":11}`
	answers := []struct {
		name       string
		statusCode int
		body       string
	}{
		{"nothing", 200, `{"symbol":"x","data":[]}`},
		{"two candles", 200, `{"data":[` + candles + `]}`},
		{"candles followed by more", 200, `{"data":[` + candles + `]} {"more":1}`},
		{"candles cut short", 200, `{"data":[` + candles + `]}`},
		{"half a candle cut short", 200, `{"data":[{"date"`},
		{"a candle with an unreadable date", 200, `{"data":[{"date":"yesterday","open":1}]}`},
		{"not json", 200, `<html>`},
		{"empty", 200, ``},
		{"created", 201, `{"data":[]}`},
		{"key refused", 401, ``},
		{"not found", 404, `{"statusCode":404}`},
		{"too many requests", 429, ``},
		{"broken", 500, `oops`},
		{"hangs up", 0, ``},
	}
	askedAt := taipeiAt(t, "2026-07-01T13:00:00+08:00")
	pacer := venuehttp.NewRequestPacer(0)
	calls := []struct {
		name string
		ask  func(address string) string
	}{
		{"yesterday and today", func(address string) string {
			kCandles, err := NewFugleMarketDataProxy(address+"/intraday", address+"/historical", "the-key",
				taipeiMarket(), func() time.Time { return askedAt }, 5*time.Second, pacer).
				FetchKCandles(t.Context(), fugleWindow(t, "2026-06-30T09:00:00+08:00", "2026-07-01T09:00:00+08:00"))
			return fmt.Sprintf("%+v | %v", kCandles, err)
		}},
		{"live follow", func(address string) string {
			ctx, stopFollowing := contextWithCancel(t)
			defer stopFollowing()
			liveKCandles, err := NewFugleIntradayLiveMarketDataProxy(address+"/candles", "the-key",
				time.Hour, 0, 0, 5*time.Second, pacer).
				FollowKCandles(ctx, tradingsymbol.LiveFollowChannelVo{Key: "k", Symbols: []string{"23/30", "0050"}})
			if err != nil {
				return fmt.Sprintf("%v", err)
			}

			return fmt.Sprintf("following, room for %d", cap(liveKCandles))
		}},
	}

	recorded := strings.Builder{}
	for _, call := range calls {
		fmt.Fprintf(&recorded, "=== %s\n", call.name)
		seenRequests := ""
		for _, answer := range answers {
			requests := strings.Builder{}
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				dumped, err := httputil.DumpRequest(request, true)
				assert.NoError(t, err)
				requests.WriteString(strings.ReplaceAll(string(dumped), request.Host, "venue"))
				if answer.statusCode == 0 {
					panic(http.ErrAbortHandler)
				}
				if strings.HasSuffix(answer.name, "cut short") {
					writer.Header().Set("Content-Length", "100000")
				}
				writer.WriteHeader(answer.statusCode)
				_, _ = writer.Write([]byte(answer.body))
			}))

			outcome := strings.ReplaceAll(call.ask(server.URL), server.Listener.Addr().String(), "venue")
			server.Close()

			// The requests are written out once, and again only when an answer led to others.
			if requests.String() != seenRequests {
				seenRequests = requests.String()
				recorded.WriteString(strings.ReplaceAll(seenRequests, "\r\n", "\n"))
			}
			fmt.Fprintf(&recorded, "%s %d %s\n    -> %s\n", answer.name, answer.statusCode, answer.body, outcome)
		}
	}

	if os.Getenv("UPDATE_GOLDEN") == "1" {
		require.NoError(t, os.MkdirAll("testdata", 0o755))
		require.NoError(t, os.WriteFile(fugleRequestsGolden, []byte(recorded.String()), 0o600))
	}
	golden, err := os.ReadFile(fugleRequestsGolden)
	require.NoError(t, err)
	assert.Equal(t, string(golden), recorded.String())
}
