//go:build acceptance

package acceptance

import (
	"bufio"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWatchlistJourney(t *testing.T) {
	t.Parallel()
	visit := newJourney(startService(t))
	visit.SignIn(t, "trader")

	visit.Take(t,
		step{method: "GET", path: "/trading-symbols"},
		step{as: "trader", method: "GET", path: "/trading-symbols"},
		step{as: "trader", method: "POST", path: "/watchlist", body: `{"symbol":"btcusdt","market":"crypto"}`},
		step{as: "trader", method: "POST", path: "/watchlist", body: `{"symbol":"NOSUCHUSDT","market":"crypto"}`},
		step{as: "trader", method: "POST", path: "/watchlist", body: `{"symbol":"BTCUSDT","market":"moon"}`},
		step{as: "trader", method: "GET", path: "/trading-symbols"},
		step{as: "trader", method: "DELETE", path: "/watchlist/BTCUSDT"},
		step{as: "trader", method: "DELETE", path: "/watchlist/NOSUCHUSDT"},
		// Not listed: whether its market is open depends on when the test runs.
		step{as: "trader", method: "POST", path: "/watchlist", body: `{"symbol":"2330","market":"taiwanStock"}`},
		step{as: "trader", method: "GET", path: "/contract-trading-symbols"},
		step{as: "trader", method: "POST", path: "/contract-watchlist", body: `{"symbol":"BTCUSDT"}`},
		step{as: "trader", method: "POST", path: "/contract-watchlist", body: `{"symbol":"NOSUCHUSDT"}`},
		step{as: "trader", method: "GET", path: "/contract-trading-symbols"},
		step{as: "trader", method: "DELETE", path: "/contract-watchlist/BTCUSDT"},
		step{as: "trader", method: "GET", path: "/contract-trading-symbols"},
	)
	visit.Compare(t, "watchlist")
}

func TestKCandleJourney(t *testing.T) {
	t.Parallel()
	visit := newJourney(startService(t))
	visit.SignIn(t, "trader")
	visit.service.Store(t, tradedMarket)
	const candle = `"open":"100","high":"110","low":"90","close":"105","volume":"12.5"`

	visit.Take(t,
		step{as: "trader", method: "POST", path: "/k-candles", body: `{"symbol":"BTCUSDT","openTime":"2026-01-05T00:00:00Z",` + candle + `}`},
		step{as: "trader", method: "POST", path: "/k-candles", body: `{"symbol":"BTCUSDT","openTime":"2026-01-05T00:00:00Z",` + candle + `}`},
		step{as: "trader", method: "POST", path: "/k-candles", body: `{"symbol":"BTCUSDT","openTime":"2026-01-05T00:01:00Z","open":"1e100000000"}`},
		step{as: "trader", method: "POST", path: "/k-candles", body: `{"symbol":"BTCUSDT","openTime":"2026-01-05T00:01:00Z","high":"1"}`},
		step{as: "trader", method: "GET", path: "/k-candles/BTCUSDT/2026-01-05T00:00:00Z"},
		step{as: "trader", method: "PUT", path: "/k-candles/BTCUSDT/2026-01-05T00:00:00Z", body: `{` + candle + `,"quoteVolume":"1300"}`},
		step{as: "trader", method: "DELETE", path: "/k-candles/BTCUSDT/2026-01-05T00:00:00Z"},
		step{as: "trader", method: "GET", path: "/k-candles/BTCUSDT/2026-01-05T00:00:00Z"},
		step{as: "trader", method: "GET", path: "/k-candles?symbol=BTCUSDT&startTime=2026-01-01T00:00:00Z&endTime=2026-01-01T00:02:00Z"},
		step{as: "trader", method: "GET", path: "/k-candles/series?symbol=BTCUSDT&startTime=2026-01-01T00:00:00Z&endTime=2026-01-01T11:59:00Z&interval=4h"},
		step{as: "trader", method: "GET", path: "/k-candles/series?symbol=BTCUSDT&startTime=2026-01-01T00:00:00Z&endTime=2026-01-01T11:59:00Z&interval=7h"},
		step{as: "trader", method: "POST", path: "/k-candles/backfill", body: `{"symbol":"NOSUCHUSDT"}`},
		step{as: "trader", method: "POST", path: "/k-candles/history", body: `{"symbol":"BTCUSDT","lookbackDays":0}`},
		step{as: "trader", method: "GET", path: "/k-candles/history/99"},
	)
	visit.Compare(t, "k_candle")
}

func TestContractKCandleJourney(t *testing.T) {
	t.Parallel()
	visit := newJourney(startService(t))
	visit.SignIn(t, "trader")
	visit.service.Store(t, tradedMarket)
	const candle = `"open":"100","high":"110","low":"90","close":"105","volume":"12.5","quoteVolume":"1300",` +
		`"takerBuyBaseVolume":"6","takerBuyQuoteVolume":"624","tradeCount":3,` +
		`"markOpen":"100","markHigh":"109","markLow":"91","markClose":"104"`

	visit.Take(t,
		step{as: "trader", method: "POST", path: "/contract-k-candles", body: `{"symbol":"BTCUSDT","openTime":"2026-01-05T00:00:00Z",` + candle + `}`},
		step{as: "trader", method: "GET", path: "/contract-k-candles/BTCUSDT/2026-01-05T00:00:00Z"},
		step{as: "trader", method: "PUT", path: "/contract-k-candles/BTCUSDT/2026-01-05T00:00:00Z", body: `{` + candle + `,"indexOpen":"100"}`},
		step{as: "trader", method: "DELETE", path: "/contract-k-candles/BTCUSDT/2026-01-05T00:00:00Z"},
		step{as: "trader", method: "DELETE", path: "/contract-k-candles/BTCUSDT/2026-01-05T00:00:00Z"},
		step{as: "trader", method: "GET", path: "/contract-k-candles?symbol=BTCUSDT&startTime=2026-01-01T00:00:00Z&endTime=2026-01-01T00:02:00Z"},
		step{as: "trader", method: "GET",
			path: "/contract-k-candles/series?symbol=BTCUSDT&startTime=2026-01-01T00:00:00Z&endTime=2026-01-01T11:59:00Z&interval=4h"},
		step{as: "trader", method: "POST", path: "/contract-k-candles/backfill", body: `{"symbol":"NOSUCHUSDT"}`},
		step{as: "trader", method: "POST", path: "/contract-k-candles/history", body: `{"symbol":"NOSUCHUSDT","lookbackDays":1}`},
		step{as: "trader", method: "GET", path: "/contract-k-candles/history/99"},
	)
	visit.Compare(t, "contract_k_candle")
}

func TestContractMarketDataJourney(t *testing.T) {
	t.Parallel()
	visit := newJourney(startService(t))
	visit.SignIn(t, "trader")
	visit.service.Store(t, tradedMarket)
	const period = "?symbol=BTCUSDT&startTime=2026-01-01T00:00:00Z&endTime=2026-01-02T00:00:00Z"

	visit.Take(t,
		step{as: "trader", method: "GET", path: "/contract-funding-rate-settlements" + period},
		step{as: "trader", method: "GET", path: "/contract-funding-rate-settlements?symbol=BTCUSDT&startTime=yesterday"},
		step{as: "trader", method: "GET", path: "/contract-position-statistics" + period},
		step{as: "trader", method: "GET", path: "/contract-maintenance-margin-tiers?symbol=BTCUSDT"},
		step{as: "trader", method: "GET", path: "/contract-maintenance-margin-tiers"},
	)
	visit.Compare(t, "contract_market_data")
}

func TestLiveFollowJourney(t *testing.T) {
	t.Parallel()
	visit := newJourney(startService(t))
	visit.SignIn(t, "trader")
	visit.Take(t,
		step{as: "trader", method: "GET", path: "/k-candles/live"},
		step{as: "trader", method: "GET", path: "/k-candles/live?symbol=NOSUCHUSDT"},
		step{as: "trader", method: "GET", path: "/contract-k-candles/live?symbol=BTCUSDT"},
		step{as: "trader", method: "POST", path: "/contract-watchlist", body: `{"symbol":"BTCUSDT"}`},
	)

	viewers := []*bufio.Reader{}
	for _, path := range []string{"/k-candles/live?symbol=BTCUSDT", "/contract-k-candles/live?symbol=BTCUSDT"} {
		request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, visit.service.URL+path, nil)
		require.NoError(t, err)
		request.Header.Set("Authorization", "Bearer "+visit.valuesOf["trader"])
		response, err := http.DefaultClient.Do(request)
		require.NoError(t, err)
		defer func() { _ = response.Body.Close() }()
		lines := bufio.NewReader(response.Body)
		for {
			event, err := lines.ReadString('\n')
			require.NoError(t, err)
			// The candle can come after a word on how the feed is doing.
			if strings.Contains(event, "101.25") {
				visit.Note("GET %s streams\n%d %s\n%s", path, response.StatusCode, response.Header.Get("Content-Type"), strings.TrimSpace(event))
				break
			}
		}
		viewers = append(viewers, lines)
	}

	// Two viewers are still watching: the service has to end their streams, or it would wait for them.
	visit.service.Stop(t)
	for _, viewer := range viewers {
		_, err := io.Copy(io.Discard, viewer)
		require.NoError(t, err, "a stream was cut off instead of ended")
	}
	visit.Compare(t, "live_follow")
}

func TestChartDrawingJourney(t *testing.T) {
	t.Parallel()
	visit := newJourney(startService(t))
	visit.SignIn(t, "trader")
	visit.service.Store(t, tradedMarket)
	const board = "/users/me/chart-drawings/spot/BTCUSDT"
	const line = `"kind":"trendLine","color":"blue","lineWidth":2,"lineStyle":"solid",` +
		`"anchors":[{"openTime":"2026-01-01T00:00:00Z","price":"110"},{"openTime":"2026-01-01T06:00:00Z","price":"100"}]`

	visit.Take(t,
		step{as: "trader", method: "GET", path: board},
		step{as: "trader", method: "PUT", path: board, body: `{"drawings":[]}`},
		step{as: "trader", method: "PUT", path: board, body: `{"revision":0,"drawings":[{"id":1,` + line + `,"locked":false,"visible":true}]}`},
		step{as: "trader", method: "PUT", path: board, body: `{"revision":0,"drawings":[]}`},
		step{as: "trader", method: "POST", path: board + "/assistant-drawings", body: `{"interval":"1h","drawings":[{` + line + `}]}`},
		step{as: "trader", method: "POST", path: board + "/assistant-drawings",
			body: `{"interval":"1h","drawings":[{"kind":"horizontalLine","anchors":[{"openTime":"2026-01-01T06:00:00Z","snapTo":"low"}]}]}`},
		step{as: "trader", method: "GET", path: board},
		step{as: "trader", method: "DELETE", path: board + "/assistant-drawings?ids=2"},
		step{as: "trader", method: "GET", path: board},
		step{as: "trader", method: "GET", path: "/users/me/chart-drawings/moon/BTCUSDT"},
	)
	visit.Compare(t, "chart_drawing")
}
