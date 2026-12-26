//go:build acceptance

package acceptance

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestStrategyScriptJourney(t *testing.T) {
	t.Parallel()
	visit := newJourney(startService(t))
	visit.SignIn(t, "author", "reader")

	visit.Take(t,
		step{as: "author", method: "GET", path: "/strategy-scripts"},
		step{as: "author", method: "POST", path: "/strategy-scripts", body: `{"parameters":[1]}`},
		step{as: "author", method: "POST", path: "/strategy-scripts", body: `{"name":"","script":"package main"}`},
		step{as: "author", method: "POST", path: "/strategy-scripts", body: belowAverageBody("Below average", "kCandle", "KCandle")},
		step{as: "author", method: "POST", path: "/strategy-scripts", body: belowAverageBody("Below average", "kCandle", "KCandle")},
		step{as: "author", method: "PUT", path: "/strategy-scripts/1", body: belowAverageBody("Under average", "kCandle", "KCandle")},
		step{as: "author", method: "PUT", path: "/strategy-scripts/1",
			body: strings.Replace(belowAverageBody("Under average", "kCandle", "KCandle"), `"usage":"calculation",`, "", 1)},
		step{as: "author", method: "PUT", path: "/strategy-scripts/1/usage", body: `{"usage":"chart"}`},
		step{as: "reader", method: "GET", path: "/strategy-scripts/1"},
		step{as: "author", method: "POST", path: "/strategy-scripts/1/publication"},
		step{as: "reader", method: "GET", path: "/marketplace/strategy-scripts"},
		step{as: "reader", method: "POST", path: "/marketplace/strategy-scripts/1/adoption"},
		step{as: "reader", method: "GET", path: "/strategy-scripts"},
		step{as: "author", method: "DELETE", path: "/strategy-scripts/1/publication"},
		step{as: "reader", method: "GET", path: "/marketplace/strategy-scripts"},
		step{as: "author", method: "DELETE", path: "/strategy-scripts/1"},
		step{as: "author", method: "GET", path: "/strategy-scripts/1"},
	)
	visit.Compare(t, "strategy_script")
}

func TestIndicatorJourney(t *testing.T) {
	t.Parallel()
	visit := newJourney(startService(t))
	visit.SignIn(t, "trader")
	visit.service.Store(t, tradedMarket)
	const (
		asked   = `{"symbol":"BTCUSDT","aggregationInterval":"4h","startTime":"2026-01-01T00:00:00Z","endTime":"2026-01-01T11:59:00Z",`
		opening = `"script":"package main\n\nimport \"indicator\"\n\nfunc Calculate(data []indicator.`
	)

	visit.Take(t,
		step{as: "trader", method: "POST", path: "/indicator-calculations",
			body: asked + `"resultType":"floatList",` + opening + `KCandle) map[string][]float64 {\n\tcloses := []float64{}\n` +
				`\tfor _, candle := range data {\n\t\tcloses = append(closes, candle.Close)\n\t}\n\treturn map[string][]float64{\"close\": closes}\n}\n"}`},
		step{as: "trader", method: "POST", path: "/contract-indicator-calculations",
			body: asked + opening + `ContractKCandle) map[string]float64 {\n\treturn map[string]float64{\"mark\": data[len(data)-1].Mark.Close}\n}\n"}`},
		// What the interpreter says of our types is part of the answer.
		step{as: "trader", method: "POST", path: "/indicator-calculations",
			body: asked + opening + `KCandle) map[string]float64 {\n\treturn map[string]float64{\"close\": data[0]}\n}\n"}`},
		step{as: "trader", method: "POST", path: "/indicator-calculations",
			body: asked + opening + `KCandle) map[string]float64 {\n\treturn map[string]float64{\"close\": data[1000].Close}\n}\n"}`},
		step{as: "trader", method: "POST", path: "/indicator-calculations", body: asked + `"strategyScriptId":99}`},
	)
	visit.Compare(t, "indicator")
}

func TestTradingStrategyJourney(t *testing.T) {
	t.Parallel()
	visit := newJourney(startService(t))
	visit.SignIn(t, "trader")

	visit.Take(t,
		step{as: "trader", method: "POST", path: "/strategy-scripts", body: belowAverageBody("Below average", "kCandle", "KCandle")},
		step{as: "trader", method: "GET", path: "/trading-strategies"},
		step{as: "trader", method: "POST", path: "/trading-strategies", body: `{"name":"Empty","marketDataKind":"kCandle"}`},
		step{as: "trader", method: "POST", path: "/trading-strategies", body: `{"name":"Averages","marketDataKind":"kCandle",` + belowAverageRules + `}`},
		step{as: "trader", method: "PUT", path: "/trading-strategies/1", body: `{"name":"Averages, both","marketDataKind":"kCandle",` +
			`"signalSources":[{` + belowAverageSource + `}],"buyCondition":{"operator":"and","conditions":[{"sourceLabel":"A","signal":"buy"},` +
			`{"operator":"or","conditions":[{"sourceLabel":"A","signal":"buy"},{"sourceLabel":"A","signal":"hold"}]}]},` +
			`"sellCondition":{"sourceLabel":"A","signal":"sell"}}`},
		step{as: "trader", method: "GET", path: "/trading-strategies/1"},
		step{as: "trader", method: "GET", path: "/trading-strategies"},
		step{as: "trader", method: "DELETE", path: "/strategy-scripts/1"},
		step{as: "trader", method: "DELETE", path: "/trading-strategies/1"},
		step{as: "trader", method: "GET", path: "/trading-strategies/1"},
	)
	visit.Compare(t, "trading_strategy")
}

func TestBacktestJourney(t *testing.T) {
	t.Parallel()
	visit := newJourney(startService(t, "BACKGROUND_JOBS_ENABLED=true", "BACKTEST_RUN_POLL_INTERVAL_SECONDS=1"))
	visit.SignIn(t, "trader")
	visit.service.Store(t, tradedMarket)
	const asked = `{"symbol":"BTCUSDT",` + wholeMarket + `,` + tradedMoney
	const script = asked + `,"aggregationInterval":"1h","strategyScriptId":`
	finished := func(run string) step {
		return step{as: "trader", method: "GET", path: "/backtest-runs/" + run, until: `"finishedAt":"`}
	}

	visit.Take(t,
		step{as: "trader", method: "POST", path: "/strategy-scripts", body: belowAverageBody("Below average", "kCandle", "KCandle")},
		step{as: "trader", method: "POST", path: "/strategy-scripts", body: belowAverageBody("Below average, contract", "contractKCandle", "ContractKCandle")},
		step{as: "trader", method: "POST", path: "/trading-strategies", body: `{"name":"Averages","marketDataKind":"kCandle",` + belowAverageRules + `}`},
		step{as: "trader", method: "POST", path: "/backtests", body: script + `1,"initialCapital":"-5"}`},
		step{as: "trader", method: "POST", path: "/backtests", body: script + `1}`}, finished("1"),
		step{as: "trader", method: "POST", path: "/contract-backtests", body: script + `2,"leverage":"3","tradingMode":"longShort"}`}, finished("2"),
		step{as: "trader", method: "POST", path: "/trading-strategies/1/backtests", body: asked + `}`}, finished("3"),
		step{as: "trader", method: "POST", path: "/backtests", body: script + `1,"parameterSweep":{"axes":[` +
			`{"field":"strategyScriptParameter","strategyScriptParameterName":"n","values":["3","5"]}]}}`}, finished("4"),
		step{as: "trader", method: "GET", path: "/backtest-runs?limit=2"},
		step{as: "trader", method: "POST", path: "/backtest-runs/1/cancel"},
		step{as: "trader", method: "GET", path: "/backtest-runs/99"},
	)
	visit.Compare(t, "backtest")
}

func TestStrategyBotJourney(t *testing.T) {
	t.Parallel()
	visit := newJourney(startService(t, "BACKGROUND_JOBS_ENABLED=true", "PENDING_MESSAGE_DISPATCH_INTERVAL_SECONDS=1"))
	visit.SignIn(t, "trader")
	visit.service.Store(t, tradedMarket)
	const bot = `"symbols":["BTCUSDT"],"marketDataKind":"kCandle","tradingStrategyId":1,"triggerIntervalMinutes":60,"positionPlan":` +
		`{"capital":"10000","sizingMode":"percentage","sizingValue":"10","stopLossPercentage":"5","takeProfitPercentage":"10"}}`

	visit.Take(t,
		step{as: "trader", method: "POST", path: "/strategy-scripts", body: belowAverageBody("Below average", "kCandle", "KCandle")},
		step{as: "trader", method: "POST", path: "/trading-strategies", body: `{"name":"Averages","marketDataKind":"kCandle",` + belowAverageRules + `}`},
		step{as: "trader", method: "POST", path: "/strategy-bots", body: `{"name":"Watcher"}`},
		step{as: "trader", method: "POST", path: "/strategy-bots", body: `{"name":"Watcher",` + bot},
		step{as: "trader", method: "POST", path: "/strategy-bots/1/power"},
		step{as: "trader", method: "PUT", path: "/users/me/telegram-delivery", body: `{"botToken":"123456:made-up-token","chatId":"42"}`},
		step{as: "trader", method: "PUT", path: "/strategy-bots/1", body: `{"name":"Watchdog",` + bot},
		step{as: "trader", method: "POST", path: "/strategy-bots/1/power"},
		step{as: "trader", method: "DELETE", path: "/strategy-bots/1/power"},
		step{as: "trader", method: "POST", path: "/strategy-bots/1/auto-order"},
		step{as: "trader", method: "PUT", path: "/users/me/binance-trading-key",
			body: `{"apiKey":"made-up-api-key-made-up-api-key-1234","secretKey":"made-up-secret-key-made-up-secret-5678"}`},
		step{as: "trader", method: "POST", path: "/strategy-bots/1/auto-order"},
		step{as: "trader", method: "DELETE", path: "/strategy-bots/1/auto-order"},
		step{as: "trader", method: "GET", path: "/strategy-bots/1/runs"},
		step{as: "trader", method: "GET", path: "/strategy-bots"},
	)
	require.Eventually(t, func() bool { return len(visit.service.World.Messages()) == 2 }, finishedLimit, 100*time.Millisecond)
	visit.Note("sent over Telegram: %q", visit.service.World.Messages())
	visit.Take(t,
		step{as: "trader", method: "DELETE", path: "/trading-strategies/1"},
		step{as: "trader", method: "DELETE", path: "/strategy-bots/1"},
		step{as: "trader", method: "GET", path: "/strategy-bots/1"},
	)
	visit.Compare(t, "strategy_bot")
}

func TestSymbolScreeningJourney(t *testing.T) {
	t.Parallel()
	visit := newJourney(startService(t))
	visit.SignIn(t, "administrator")
	visit.service.Store(t, `UPDATE "Users" SET is_admin = true`)
	visit.service.Store(t, tradedMarket)

	visit.Take(t,
		step{as: "administrator", method: "POST", path: "/strategy-scripts", body: belowAverageBody("Below average", "contractKCandle", "ContractKCandle")},
		step{as: "administrator", method: "POST", path: "/symbol-screening-profiles", body: `{"name":""}`},
		step{as: "administrator", method: "POST", path: "/symbol-screening-profiles", body: `{"name":"Long only","strategyScriptId":1,` +
			`"aggregationInterval":"4h","parameterValues":[{"name":"n","value":5}],"baselineSymbols":["BTCUSDT"]}`},
		step{as: "administrator", method: "GET", path: "/symbol-screening-profiles"},
		step{as: "administrator", method: "PUT", path: "/symbol-screening-profiles/1", body: `{"name":"Long only, 1d","strategyScriptId":1,` +
			`"aggregationInterval":"1d","parameterValues":[{"name":"n","value":7}],"leverage":"2"}`},
		step{as: "administrator", method: "GET", path: "/symbol-screening-profiles/1"},
		step{as: "administrator", method: "POST", path: "/symbol-screening-runs", body: `{"profileId":1,"symbols":"ETHUSDT, SOLUSDT"}`},
		step{as: "administrator", method: "GET", path: "/symbol-screening-runs/1"},
		step{as: "administrator", method: "POST", path: "/symbol-screening-runs/1/cancel"},
		step{as: "administrator", method: "GET", path: "/symbol-screening-runs?status=cancelled&limit=5"},
		step{as: "administrator", method: "DELETE", path: "/symbol-screening-profiles/1"},
		step{as: "administrator", method: "GET", path: "/symbol-screening-profiles/1"},
	)
	visit.Compare(t, "symbol_screening")
}

func TestAssistantJourney(t *testing.T) {
	t.Parallel()
	visit := newJourney(startService(t))
	visit.SignIn(t, "trader")
	visit.service.Store(t, tradedMarket)
	visit.service.World.WillReply(
		`[{"type":"tool_use","id":"call_1","name":"get_k_candle_series","input":{"symbol":"BTCUSDT","interval":"4h",`+
			`"startTime":"2026-01-01T00:00:00Z","endTime":"2026-01-01T11:59:00Z"}}]`,
		`[{"type":"text","text":"It closed at 110."}]`,
	)

	visit.Take(t,
		step{as: "trader", method: "GET", path: "/chat/conversations"},
		step{as: "trader", method: "POST", path: "/chat", body: `{"question":""}`},
		step{as: "trader", method: "POST", path: "/chat", body: `{"question":"Where did it close?"}`},
		step{as: "trader", method: "GET", path: "/chat/conversations/1", until: `"status":"answered"`},
		step{as: "trader", method: "GET", path: "/chat/conversations"},
		// The language model has nothing left to say and refuses.
		step{as: "trader", method: "POST", path: "/chat", body: `{"conversationId":1,"question":"And now?"}`},
		step{as: "trader", method: "GET", path: "/chat/conversations/1", until: `"status":"failed"`},
		step{as: "trader", method: "GET", path: "/chat/conversations/99"},
		step{as: "trader", method: "POST", path: "/chat/pending-revisions/99/confirm"},
		step{as: "trader", method: "POST", path: "/chat/pending-revisions/99/reject"},
	)
	require.Empty(t, visit.service.World.Messages())
	visit.Compare(t, "assistant")
}
