//go:build acceptance

package acceptance

import "testing"

func TestTradeJournalJourney(t *testing.T) {
	t.Parallel()
	visit := newJourney(startService(t))
	visit.SignIn(t, "trader")
	visit.service.Store(t, tradedMarket)

	visit.Take(t,
		step{as: "trader", method: "GET", path: "/users/me/trade-journal-settings"},
		step{as: "trader", method: "PUT", path: "/users/me/trade-journal-settings", body: `{"makerFeeRate":"0.0002","takerFeeRate":"0.0005"}`},
		step{as: "trader", method: "POST", path: "/users/me/trade-tags", body: `{"kind":"setup","name":"Breakout"}`},
		step{as: "trader", method: "POST", path: "/users/me/trade-tags", body: `{"kind":"mistake","name":"Too early"}`},
		step{as: "trader", method: "POST", path: "/users/me/trade-tags", body: `{"kind":"mood","name":"Happy"}`},
		step{as: "trader", method: "PUT", path: "/users/me/trade-tags/1", body: `{"name":"Break-out"}`},
		step{as: "trader", method: "GET", path: "/users/me/trade-tags"},
	)
	for _, market := range []struct{ path, trade, more string }{
		{path: "/spot-trade-records",
			trade: `{"symbol":"BTCUSDT","firstBuyFill":{"filledAt":"2026-01-01T01:00:00Z","price":"108","quantity":"2"},`,
			more:  `{"kind":"sell","filledAt":"2026-01-01T05:00:00Z","price":"112","quantity":"2","fee":"0.2"}`},
		{path: "/contract-trade-records",
			trade: `{"symbol":"BTCUSDT","direction":"long","leverage":"3","firstEntryFill":` +
				`{"filledAt":"2026-01-01T01:00:00Z","price":"108","quantity":"2","liquidity":"taker"},`,
			more: `{"kind":"exit","filledAt":"2026-01-01T09:00:00Z","price":"112","quantity":"2","liquidity":"maker"}`},
	} {
		visit.Take(t,
			step{as: "trader", method: "POST", path: market.path, body: `{"symbol":"BTCUSDT"}`},
			step{as: "trader", method: "POST", path: market.path, body: market.trade +
				`"plan":{"plannedStopLossPrice":"100","plannedTakeProfitPrice":"120","entryReason":"It broke out","confidence":4},"setupTagIds":[1]}`},
			step{as: "trader", method: "POST", path: market.path + "/1/fills", body: market.more},
			step{as: "trader", method: "POST", path: market.path + "/1/notes", body: `{"content":"Went well"}`},
			step{as: "trader", method: "PUT", path: market.path + "/1/plan", body: `{"plannedStopLossPrice":"101","entryReason":"Said later"}`},
			step{as: "trader", method: "PUT", path: market.path + "/1/review",
				body: `{"wentWell":"Exit","wentWrong":"Entry","nextTime":"Wait","executionScore":3,"mistakeTagIds":[2]}`},
			step{as: "trader", method: "PUT", path: market.path + "/1/setup-tags", body: `{"setupTagIds":[]}`},
			step{as: "trader", method: "GET", path: market.path + "/1"},
			step{as: "trader", method: "GET", path: market.path + "?status=reviewed"},
			step{as: "trader", method: "GET", path: market.path + "/statistics?period=all"},
			step{as: "trader", method: "DELETE", path: market.path + "/1/fills/2"},
			step{as: "trader", method: "GET", path: market.path + "/journal-links/no-such-link"},
			step{as: "trader", method: "DELETE", path: market.path + "/1"},
			step{as: "trader", method: "GET", path: market.path + "/1"},
		)
	}
	visit.Take(t,
		step{as: "trader", method: "DELETE", path: "/users/me/trade-tags/1"},
		step{as: "trader", method: "GET", path: "/trading-strategies/1/spot-trade-comparison"},
		step{as: "trader", method: "POST", path: "/strategy-scripts", body: belowAverageBody("Below average", "kCandle", "KCandle")},
		step{as: "trader", method: "POST", path: "/trading-strategies", body: `{"name":"Averages","marketDataKind":"kCandle",` + belowAverageRules + `}`},
		step{as: "trader", method: "GET", path: "/trading-strategies/1/spot-trade-comparison"},
		step{as: "trader", method: "GET", path: "/trading-strategies/1/contract-trade-comparison"},
	)
	visit.Compare(t, "trade_journal")
}
