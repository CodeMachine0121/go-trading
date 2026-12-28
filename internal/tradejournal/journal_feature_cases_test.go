package tradejournal_test

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/tradejournal"
)

// bookCase is a book as it stands and the requests sent to it, each as its method, its path and, after a space, its
// body.
type bookCase struct {
	name     string
	arrange  func(book *tradeBook)
	requests []string
}

// filled is a fill as "kind price quantity fee hours-ago".
type filled struct {
	kind     string
	price    string
	quantity string
	fee      string
	hoursAgo int
}

func ago(hours int) time.Time {
	return bookNow.Add(-time.Duration(hours) * time.Hour)
}

// holdsSpot keeps a spot trade with these fills; it is closed when its last fill is a sale that leaves nothing.
func (t *tradeBook) holdsSpot(id uint, symbol string, fills []filled, change func(record *tradejournal.SpotTradeRecord)) {
	record := tradejournal.SpotTradeRecord{
		ID: id, OwnerID: bookOwnerID, Symbol: symbol, Market: t.spotSymbols[symbol], Status: "open", OpenedAt: ago(fills[0].hoursAgo),
	}
	left := decimal.Zero
	for index, fill := range fills {
		record.Fills = append(record.Fills, tradejournal.SpotTradeFill{
			ID: id*10 + uint(index), SpotTradeRecordID: id, Kind: fill.kind, FilledAt: ago(fill.hoursAgo),
			Price: money(fill.price), Quantity: money(fill.quantity), Fee: money(fill.fee),
		})
		if left = left.Add(money(fill.quantity)); fill.kind == "sell" {
			left = left.Sub(money(fill.quantity).Mul(money("2")))
		}
	}
	if left.IsZero() {
		closedAt := ago(fills[len(fills)-1].hoursAgo)
		record.Status, record.ClosedAt = "closed", &closedAt
	}
	if change != nil {
		change(&record)
	}
	t.spotTrades[id] = record
}

// holdsContract keeps a contract trade the same way, long at five times unless changed.
func (t *tradeBook) holdsContract(id uint, symbol string, fills []filled, change func(record *tradejournal.ContractTradeRecord)) {
	record := tradejournal.ContractTradeRecord{
		ID: id, OwnerID: bookOwnerID, Symbol: symbol, Direction: "long", Leverage: money("5"), Status: "open", OpenedAt: ago(fills[0].hoursAgo),
	}
	left := decimal.Zero
	for index, fill := range fills {
		record.Fills = append(record.Fills, tradejournal.ContractTradeFill{
			ID: id*10 + uint(index), ContractTradeRecordID: id, Kind: fill.kind, FilledAt: ago(fill.hoursAgo),
			Price: money(fill.price), Quantity: money(fill.quantity), Fee: money(fill.fee), Liquidity: "taker",
		})
		if left = left.Add(money(fill.quantity)); fill.kind == "exit" {
			left = left.Sub(money(fill.quantity).Mul(money("2")))
		}
	}
	if left.IsZero() {
		closedAt := ago(fills[len(fills)-1].hoursAgo)
		record.Status, record.ClosedAt = "closed", &closedAt
	}
	if change != nil {
		change(&record)
	}
	t.contractTrades[id] = record
}

// holdsOpenAndClosed is a book with trade 1 still held and trade 2 closed, in both journals.
func holdsOpenAndClosed(book *tradeBook) {
	strategyOfSpot, strategyOfContract := uint(31), uint(32)
	book.holdsSpot(1, "BTCUSDT", []filled{{"buy", "100", "2", "0.1", 30}, {"buy", "110", "1", "0.1", 20}, {"sell", "120", "1.5", "0.2", 10}},
		func(record *tradejournal.SpotTradeRecord) {
			record.PlannedStopLossPrice, record.PlannedTakeProfitPrice = maybe("90"), maybe("130")
			record.TradingStrategyID = &strategyOfSpot
			record.Tags = []tradejournal.TradeTag{book.tags[1], book.tags[3]}
			record.Notes = []tradejournal.SpotTradeNote{{ID: 1, SpotTradeRecordID: 1, Content: "先前的附註", CreatedAt: ago(9)}}
		})
	book.holdsSpot(2, "2330", []filled{{"buy", "1050", "1000", "20", 50}, {"sell", "1100", "1000", "25", 5}},
		func(record *tradejournal.SpotTradeRecord) { record.SourceReferencePrice = maybe("1045") })
	book.holdsContract(1, "BTCUSDT", []filled{{"entry", "100", "2", "0.1", 30}, {"entry", "110", "1", "0.1", 20}, {"exit", "120", "1.5", "0.2", 10}},
		func(record *tradejournal.ContractTradeRecord) {
			record.PlannedStopLossPrice, record.PlannedTakeProfitPrice = maybe("90"), maybe("130")
			record.TradingStrategyID = &strategyOfContract
			record.Tags = []tradejournal.TradeTag{book.tags[1], book.tags[3]}
			record.Notes = []tradejournal.ContractTradeNote{{ID: 1, ContractTradeRecordID: 1, Content: "先前的附註", CreatedAt: ago(9)}}
		})
	book.holdsContract(2, "ETHUSDT", []filled{{"entry", "3000", "2", "3", 50}, {"exit", "2900", "2", "2.9", 5}},
		func(record *tradejournal.ContractTradeRecord) {
			record.Direction, record.SourceReferencePrice = "short", maybe("3010")
		})
	book.settlements = settledEvery8Hours("BTCUSDT", "ETHUSDT")
}

func settledEvery8Hours(symbols ...string) []contractmarketdata.ContractFundingRateSettlement {
	settlements := []contractmarketdata.ContractFundingRateSettlement{}
	for _, symbol := range symbols {
		for hours := 64; hours >= 0; hours -= 8 {
			settlement := contractmarketdata.ContractFundingRateSettlement{
				Symbol: symbol, SettlementTime: ago(hours), FundingRate: money("0.0001"), MarkPrice: maybe("101.5"),
			}
			if hours == 24 {
				settlement.FundingRate, settlement.MarkPrice = money("-0.0003"), maybe("")
			}
			settlements = append(settlements, settlement)
		}
	}

	return settlements
}

// failing makes one read or write fail.
func failing(step string) func(book *tradeBook) {
	return func(book *tradeBook) {
		holdsOpenAndClosed(book)
		book.failures[step] = errBookBroken
	}
}

func isLinkedTo(kind string, symbol string, change func(round *strategybot.StrategyBotRunRecord, bot *strategybot.StrategyBot)) func(book *tradeBook) {
	return func(book *tradeBook) {
		book.round = &strategybot.StrategyBotRunRecord{
			ID: 9, StrategyBotID: 3, Symbol: symbol, RunNumber: 412, RanAt: ago(1), Result: "buy", ReferencePrice: maybe("99.5"),
			SuggestedStake: maybe("1000"), SuggestedQuantity: maybe("0.75"), SuggestedStopLossPrice: maybe("95"), SuggestedTakeProfitPrice: maybe("108"),
		}
		if kind == "contractKCandle" {
			book.round.SuggestedDirection, book.round.SuggestedLeverage = "long", maybe("4")
		}
		book.bot = &strategybot.StrategyBot{ID: 3, OwnerID: bookOwnerID, Name: "我的機器人", MarketDataKind: kind, TradingStrategyID: 31}
		if change != nil {
			change(book.round, book.bot)
		}
	}
}

// journalWords are what differs between the two journals in a request.
type journalWords struct {
	path, first, enter, leave, opening, kind string
}

var (
	spotWords     = journalWords{"/spot-trade-records", "firstBuyFill", "buy", "sell", "", "kCandle"}
	contractWords = journalWords{"/contract-trade-records", "firstEntryFill", "entry", "exit", `"direction":"long",`, "contractKCandle"}
)

// casesOfBoth are the requests both journals take, each in its own words.
func casesOfBoth(words journalWords) []bookCase {
	name := strings.Trim(strings.Split(words.path, "-")[0], "/")
	filledBefore := `"filledAt":"2026-09-27T08:00:00+02:00"`
	recording := func(rest string) string {
		return fmt.Sprintf(`POST %s {"symbol":"BTCUSDT",%s"%s":{"price":"100","quantity":"2",%s}%s}`, words.path, words.opening, words.first, filledBefore, rest)
	}
	first := func(fill string) string {
		return fmt.Sprintf(`POST %s {"symbol":"BTCUSDT",%s"%s":%s}`, words.path, words.opening, words.first, fill)
	}
	on := func(method string, rest string) string { return method + " " + words.path + rest }
	fill := func(kind string, rest string) string { return fmt.Sprintf(`{"kind":"%s",%s}`, kind, rest) }
	link := `,"journalLinkIdentifier":"round-9"`
	tooMany := strings.TrimSuffix(strings.Repeat(fill(words.enter, `"price":"100","quantity":"1"`)+",", 101), ",")

	cases := []bookCase{
		{"a trade is recorded with everything", holdsNothingBut("ETHUSDT"), []string{recording(
			`,"plan":{"plannedStopLossPrice":"95","plannedTakeProfitPrice":"120","entryReason":" 突破 ","confidence":4},"setupTagIds":[2,1],` +
				`"additionalFills":[` + fill(words.enter, `"price":"101","quantity":"1","fee":"0.3","filledAt":"2026-09-27T07:00:00Z"`) + `,` +
				fill(words.leave, `"price":"103","quantity":"3"`) + `]`)}},
		{"a trade is recorded with nothing but a first fill", nil, []string{first(`{"price":"100","quantity":"2"}`)}},
		{"what cannot be a first fill", nil, []string{
			first(fill(words.leave, `"price":"100","quantity":"2"`)), first(fill(" "+words.enter+" ", `"price":"100","quantity":"2"`)),
			first(`{"price":"0","quantity":"2"}`), first(`{"price":"100","quantity":"0"}`), first(`{"price":"100","quantity":"2","fee":"-1"}`),
			first(`{"price":"100","quantity":"2","filledAt":"2026-09-27T11:00:00Z"}`), first(`{"price":"x"}`), first(`5`),
		}},
		{"what symbol cannot be recorded", nil, []string{
			"POST " + words.path + ` {"symbol":"  "}`,
			"POST " + words.path + ` {"symbol":"NOPEUSDT"}`, "POST " + words.path + ` {"symbol":5}`, "POST " + words.path + " {",
		}},
		{"a plan that does not fit", nil, []string{
			recording(`,"plan":{"plannedStopLossPrice":"-1"}`), recording(`,"plan":{"plannedStopLossPrice":"100"}`),
			recording(`,"plan":{"plannedTakeProfitPrice":"-1"}`), recording(`,"plan":{"plannedTakeProfitPrice":"100"}`),
			recording(`,"plan":{"confidence":0,"plannedStopLossPrice":"-1"}`), recording(`,"plan":{"confidence":6}`),
		}},
		{"tags that cannot be put on", nil, []string{
			recording(`,"setupTagIds":[1,3]`), recording(`,"setupTagIds":[5]`), recording(`,"setupTagIds":[99]`),
		}},
		{"a strategy is followed", nil, []string{recording(`,"tradingStrategyId":31`), recording(`,"tradingStrategyId":32`), recording(`,"tradingStrategyId":33`)}},
		{"further fills that do not follow", nil, []string{
			recording(`,"additionalFills":[` + fill(words.leave, `"price":"103","quantity":"9"`) + `]`),
			recording(`,"additionalFills":[` + fill(words.leave, `"price":"103","quantity":"2"`) + `,` + fill(words.enter, `"price":"103","quantity":"2"`) + `]`),
			recording(`,"additionalFills":[` + tooMany + `]`),
		}},
		{"a second open trade", holdsOpenAndClosed, []string{recording("")}},
		{"a link's round comes along", isLinkedTo(words.kind, "BTCUSDT", nil), []string{recording(link), on("GET", "/50")}},
		{"a round about another symbol", isLinkedTo(words.kind, "ETHUSDT", nil), []string{recording(link)}},
		{"a round of the other journal", isLinkedTo("kCandle"+strings.Repeat("x", len(words.opening)), "BTCUSDT", func(_ *strategybot.StrategyBotRunRecord, bot *strategybot.StrategyBot) {
			bot.MarketDataKind = map[string]string{"kCandle": "contractKCandle", "contractKCandle": "kCandle"}[words.kind]
		}), []string{recording(link), on("GET", "/journal-links/round-9")}},
		{"a forgotten round", nil, []string{recording(link), on("GET", "/journal-links/round-9")}},
		{"a link fills in a form", isLinkedTo(words.kind, "BTCUSDT", nil), []string{on("GET", "/journal-links/round-9")}},
		{"a link to what is already held", func(book *tradeBook) {
			holdsOpenAndClosed(book)
			isLinkedTo(words.kind, "BTCUSDT", nil)(book)
		}, []string{on("GET", "/journal-links/round-9")}},
		{"a link without a reference price", isLinkedTo(words.kind, "BTCUSDT", func(round *strategybot.StrategyBotRunRecord, _ *strategybot.StrategyBot) {
			round.ReferencePrice = maybe("")
		}), []string{on("GET", "/journal-links/round-9"), recording(link)}},
		{"a link to somebody else's bot", isLinkedTo(words.kind, "BTCUSDT", func(_ *strategybot.StrategyBotRunRecord, bot *strategybot.StrategyBot) {
			bot.OwnerID = bookStrangerID
		}), []string{on("GET", "/journal-links/round-9")}},
		{"trades are read", holdsOpenAndClosed, []string{on("GET", "/1"), on("GET", "/2"), on("GET", "/3"), on("GET", "/0"), on("GET", "/x")}},
		{"somebody else's trade is nobody's", func(book *tradeBook) {
			holdsOpenAndClosed(book)
			spotTrade, contractTrade := book.spotTrades[1], book.contractTrades[1]
			spotTrade.OwnerID, contractTrade.OwnerID = bookStrangerID, bookStrangerID
			book.spotTrades[1], book.contractTrades[1] = spotTrade, contractTrade
		}, []string{on("GET", "/1"), on("DELETE", "/1"), on("PUT", `/1/plan {}`), on("POST", `/1/notes {"content":"x"}`)}},
		{"the market says nothing", func(book *tradeBook) {
			holdsOpenAndClosed(book)
			book.latestPrices, book.settlements, book.tiers, book.extremes = nil, nil, nil, kcandle.PriceExtremesVo{}
			clear(book.contracts)
		}, []string{on("GET", "/1"), on("GET", "/2"), on("GET", "")}},
		{"trades are listed", holdsOpenAndClosed, []string{
			on("GET", ""), on("GET", "?status=open&symbol=%20BTCUSDT%20&period=7d&limit=5"), on("GET", "?status=reviewed&period=all&limit=999"),
			on("GET", "?limit=-3&period=90d"), on("GET", "?status=wrong"), on("GET", "?symbol=a%00b"), on("GET", "?period=2d"), on("GET", "?limit=x&market=nowhere"),
			on("GET", "?market=taiwanStock"),
		}},
		{"nothing is listed", nil, []string{on("GET", ""), on("GET", "/statistics"), on("GET", "/statistics?period=all"), on("GET", "/statistics?period=1d")}},
		{"a trade is deleted", holdsOpenAndClosed, []string{on("DELETE", "/1"), on("DELETE", "/3"), on("DELETE", "/0")}},
		{"a fill is added", holdsOpenAndClosed, []string{
			on("POST", "/1/fills "+fill(words.enter, `"price":"90.5","quantity":"1"`)), on("POST", "/1/fills "+fill(words.leave, `"price":"125","quantity":"2.5","fee":"0"`)),
			on("POST", "/1/fills "+fill(words.leave, `"price":"125","quantity":"2.5"`)), on("POST", "/2/fills "+fill(words.enter, `"price":"1","quantity":"1"`)),
		}},
		{"a fill that does not fit", holdsOpenAndClosed, []string{
			on("POST", "/1/fills "+fill("wrong", `"price":"90.5","quantity":"1"`)), on("POST", "/1/fills "+fill(words.leave, `"price":"90.5","quantity":"1.6"`)),
			on("POST", "/1/fills "+fill(words.leave, `"price":"90.5","quantity":"1","filledAt":"2026-09-20T00:00:00Z"`)),
			on("POST", "/1/fills "+fill(words.enter, `"price":"80","quantity":"1","filledAt":"2026-09-20T00:00:00Z"`)),
			on("POST", "/1/fills "+fill(words.enter, `"price":"140","quantity":"1","filledAt":"2026-09-20T00:00:00Z"`)),
			on("POST", `/1/fills {"price":[]}`), on("POST", "/x/fills {}"),
		}},
		{"several fills are added", holdsOpenAndClosed, []string{
			on("POST", "/1/fills/batch {\"fills\":["+fill(words.enter, `"price":"100","quantity":"1"`)+","+fill(words.leave, `"price":"100","quantity":"9"`)+"]}"),
			on("POST", "/1/fills/batch {\"fills\":["+fill(words.enter, `"price":"100","quantity":"1"`)+","+fill(words.leave, `"price":"100","quantity":"2.5"`)+"]}"),
			on("POST", "/1/fills/batch {\"fills\":["+fill(words.enter, `"price":"100","quantity":"1"`)+"]}"),
			on("POST", `/1/fills/batch {}`), on("POST", `/1/fills/batch {"fills":5}`), on("POST", "/0/fills/batch {}"),
		}},
		{"too many fills are added", holdsOpenAndClosed, []string{on("POST", "/1/fills/batch {\"fills\":["+tooMany+"]}")}},
		{"a fill is amended", holdsOpenAndClosed, []string{
			on("PUT", "/1/fills/19 "+fill(words.enter, `"price":"1","quantity":"1"`)),
			on("PUT", "/1/fills/12 "+fill(words.leave, `"price":"120","quantity":"2","filledAt":"2026-09-26T09:00:00Z"`)),
			on("PUT", "/1/fills/11 "+fill(words.enter, `"price":"111","quantity":"1.5","filledAt":"2026-09-26T14:00:00Z"`)),
			on("PUT", "/1/fills/12 "+fill(words.leave, `"price":"120","quantity":"3.5"`)),
			on("PUT", "/1/fills/12 "+fill(words.leave, `"price":"121","quantity":"3.6"`)), on("PUT", "/2/fills/20 "+fill(words.enter, `"price":"1","quantity":"1"`)),
			on("PUT", "/1/fills/0 {}"), on("PUT", "/x/fills/0 {}"), on("PUT", "/1/fills/11 []"),
		}},
		{"a fill is removed", holdsOpenAndClosed, []string{
			on("DELETE", "/1/fills/19"), on("DELETE", "/1/fills/12"), on("DELETE", "/1/fills/10"), on("DELETE", "/1/fills/11"),
			on("DELETE", "/2/fills/20"), on("DELETE", "/1/fills/x"), on("DELETE", "/0/fills/1"),
		}},
		{"a plan is amended", holdsOpenAndClosed, []string{
			on("PUT", `/1/plan {"plannedStopLossPrice":"85","entryReason":"  想清楚了 ","confidence":5}`), on("PUT", `/1/plan {}`),
			on("PUT", `/1/plan {"confidence":9,"plannedStopLossPrice":"200"}`), on("PUT", `/1/plan {"plannedStopLossPrice":"200"}`),
			on("PUT", `/1/plan {"plannedTakeProfitPrice":"50"}`), on("PUT", `/2/plan {"confidence":9}`), on("PUT", `/1/plan {"confidence":"x"}`), on("PUT", "/0/plan {}"),
		}},
		{"a note is added", holdsOpenAndClosed, []string{
			on("POST", `/1/notes {"content":" 守住了 "}`), on("POST", `/2/notes {"content":"平倉後"}`), on("POST", `/1/notes {"content":"  "}`),
			on("POST", `/1/notes {"content":5}`), on("POST", "/0/notes {}"),
		}},
		{"a review is written", holdsOpenAndClosed, []string{
			on("PUT", `/2/review {"wentWell":" 耐心 ","wentWrong":" 太早 ","nextTime":" 等 ","executionScore":4,"mistakeTagIds":[4,3]}`),
			on("PUT", `/2/review {"executionScore":1}`), on("PUT", `/2/review {"executionScore":0,"mistakeTagIds":[1]}`),
			on("PUT", `/2/review {"executionScore":6}`), on("PUT", `/2/review {"executionScore":3,"mistakeTagIds":[1]}`),
			on("PUT", `/2/review {"executionScore":3,"mistakeTagIds":[99]}`), on("PUT", `/1/review {"executionScore":0}`),
			on("PUT", `/2/review {"executionScore":"x"}`), on("PUT", "/0/review {}"),
		}},
		{"setup tags are assigned", holdsOpenAndClosed, []string{
			on("PUT", `/1/setup-tags {"setupTagIds":[2,1]}`), on("PUT", `/1/setup-tags {}`), on("PUT", `/2/setup-tags {"setupTagIds":[1]}`),
			on("PUT", `/1/setup-tags {"setupTagIds":[3]}`), on("PUT", `/1/setup-tags {"setupTagIds":[5]}`), on("PUT", `/1/setup-tags {"setupTagIds":"x"}`),
			on("PUT", "/0/setup-tags {}"),
		}},
	}
	another := strings.Replace(recording(`,"tradingStrategyId":`+map[string]string{"kCandle": "31", "contractKCandle": "32"}[words.kind]), "BTC", "ETH", 1)
	symbolStep := map[string]string{"spot": "read spot symbol", "contract": "read contract"}[name]
	for _, broken := range []struct {
		step     string
		requests []string
	}{
		{"read " + name + " trade", []string{on("GET", "/1"), on("PUT", "/1/plan {}"), on("DELETE", "/1")}},
		{"read a page of " + name + " trades", []string{on("GET", "")}},
		{"read closed " + name + " trades", []string{on("GET", "/statistics")}},
		{"read open " + name + " trade", []string{another, on("GET", "/journal-links/round-9")}},
		{"create " + name + " trade", []string{another}},
		{"save " + name + " trade", []string{on("PUT", "/1/plan {}")}},
		{"delete " + name + " trade", []string{on("DELETE", "/1")}},
		{"read tags", []string{another, on("PUT", `/2/review {"executionScore":3}`), on("PUT", "/1/setup-tags {}")}},
		{"read strategy names", []string{another, on("GET", "/1"), on("GET", "")}},
		{"read " + name + " extremes", []string{on("GET", "/2")}},
		{"read latest " + name + " prices", []string{on("GET", "/1"), on("GET", "")}},
		{symbolStep, []string{another, on("GET", "/journal-links/round-9")}},
		{"read round of link", []string{recordingAnotherFrom(another), on("GET", "/journal-links/round-9")}},
		{"read bot", []string{recordingAnotherFrom(another), on("GET", "/journal-links/round-9")}},
	} {
		cases = append(cases, bookCase{"it breaks when it wants to " + broken.step, func(book *tradeBook) {
			failing(broken.step)(book)
			isLinkedTo(words.kind, "ETHUSDT", nil)(book)
		}, broken.requests})
	}
	for index := range cases {
		cases[index].name = name + ": " + cases[index].name
	}

	return cases
}

// recordingAnotherFrom is the same trade, started from a link.
func recordingAnotherFrom(request string) string {
	return strings.TrimSuffix(request, "}") + `,"journalLinkIdentifier":"round-9"}`
}

// holdsNothingBut keeps one open trade on another symbol.
func holdsNothingBut(symbol string) func(book *tradeBook) {
	return func(book *tradeBook) {
		book.holdsSpot(1, symbol, []filled{{"buy", "100", "2", "0.1", 30}}, nil)
		book.holdsContract(1, symbol, []filled{{"entry", "100", "2", "0.1", 30}}, nil)
	}
}

func spotOnlyCases() []bookCase {
	return []bookCase{
		{"spot: a trade that borrows or picks a side", nil, []string{
			`POST /spot-trade-records {"symbol":"BTCUSDT","leverage":"1","firstBuyFill":{"price":"1","quantity":"1"}}`,
			`POST /spot-trade-records {"symbol":"BTCUSDT","direction":"long","firstBuyFill":{"price":"1","quantity":"1"}}`,
			`POST /spot-trade-records {"symbol":"BTCUSDT","direction":" ","firstBuyFill":{"price":"1","quantity":"1"}}`,
		}},
		{"spot: shares are whole", func(book *tradeBook) { book.holdsSpot(1, "0050", []filled{{"buy", "100", "2", "0.1", 30}}, nil) }, []string{
			`POST /spot-trade-records {"symbol":"2330","firstBuyFill":{"price":"1050","quantity":"0.5"}}`,
			`POST /spot-trade-records {"symbol":"2330","firstBuyFill":{"price":"1050","quantity":"1000"}}`,
			`POST /spot-trade-records/1/fills {"kind":"sell","price":"-1","quantity":"0.5"}`,
		}},
		{"spot: a link to a sale", isLinkedTo("kCandle", "BTCUSDT", func(round *strategybot.StrategyBotRunRecord, _ *strategybot.StrategyBot) {
			round.Result = "sell"
		}), []string{"GET /spot-trade-records/journal-links/round-9"}},
		{"spot: a link to a sale of what is held", func(book *tradeBook) {
			holdsOpenAndClosed(book)
			isLinkedTo("kCandle", "BTCUSDT", func(round *strategybot.StrategyBotRunRecord, _ *strategybot.StrategyBot) { round.Result = "sell" })(book)
		}, []string{"GET /spot-trade-records/journal-links/round-9"}},
		{"spot: a link to shares", isLinkedTo("kCandle", "2330", func(round *strategybot.StrategyBotRunRecord, _ *strategybot.StrategyBot) {
			round.ReferencePrice, round.SuggestedStake = maybe("37"), maybe("10000")
		}), []string{"GET /spot-trade-records/journal-links/round-9"}},
		{"spot: statistics", manyClosedTrades, []string{"GET /spot-trade-records/statistics", "GET /spot-trade-records/statistics?period=all"}},
		{"spot: live beside a replay", repliesWithAReplay, []string{
			"GET /trading-strategies/31/spot-trade-comparison", "GET /trading-strategies/33/spot-trade-comparison", "GET /trading-strategies/x/spot-trade-comparison",
		}},
		{"spot: a comparison with nothing closed", nil, []string{
			"GET /trading-strategies/31/spot-trade-comparison", "GET /trading-strategies/33/spot-trade-comparison",
		}},
		{"spot: a comparison whose script cannot be read", comparisonFailing("read script"), []string{"GET /trading-strategies/31/spot-trade-comparison"}},
		{"spot: a comparison whose candles cannot be read", comparisonFailing("read spot candles"), []string{"GET /trading-strategies/31/spot-trade-comparison"}},
		{"spot: a comparison whose strategy cannot be read", comparisonFailing("read strategy"), []string{"GET /trading-strategies/31/spot-trade-comparison"}},
		{"spot: a comparison whose trades cannot be read", comparisonFailing("read closed spot trades following"), []string{"GET /trading-strategies/31/spot-trade-comparison"}},
	}
}

func contractOnlyCases() []bookCase {
	short := func(rest string) string {
		return `POST /contract-trade-records {"symbol":"BTCUSDT","direction":"short","leverage":"20","firstEntryFill":{"price":"100","quantity":"2","liquidity":"maker"}` + rest + `}`
	}

	return []bookCase{
		{"contract: which side and how much borrowed", nil, []string{
			`POST /contract-trade-records {"symbol":"BTCUSDT","firstEntryFill":{"price":"1","quantity":"1"}}`,
			`POST /contract-trade-records {"symbol":"BTCUSDT","direction":"up","leverage":"0.5","firstEntryFill":{"kind":"exit"}}`,
			`POST /contract-trade-records {"symbol":"BTCUSDT","direction":" long ","leverage":"0.5","firstEntryFill":{"kind":"exit"}}`,
			`POST /contract-trade-records {"symbol":"BTCUSDT","direction":" long ","leverage":"2","firstEntryFill":{"price":"1","quantity":"1","liquidity":"other"}}`,
		}},
		{"contract: a short is recorded", nil, []string{short(`,"plan":{"plannedStopLossPrice":"105","plannedTakeProfitPrice":"80"}`)}},
		{"contract: a short's plan is the other way round", nil, []string{
			short(`,"plan":{"plannedStopLossPrice":"99"}`), short(`,"plan":{"plannedStopLossPrice":"100"}`), short(`,"plan":{"plannedTakeProfitPrice":"100"}`),
			short(`,"plan":{"plannedTakeProfitPrice":"-5"}`),
		}},
		{"contract: a second short", func(book *tradeBook) {
			book.holdsContract(4, "BTCUSDT", []filled{{"entry", "100", "2", "0.1", 30}}, func(record *tradejournal.ContractTradeRecord) { record.Direction = "short" })
		}, []string{short("")}},
		{"contract: no fee rate is set", func(book *tradeBook) { book.setting.MakerFeeRate, book.setting.TakerFeeRate = maybe(""), maybe("") }, []string{short("")}},
		{"contract: a round that suggests the other side", isLinkedTo("contractKCandle", "BTCUSDT", nil), []string{short(`,"journalLinkIdentifier":"round-9"`)}},
		{"contract: a short held against its source", func(book *tradeBook) {
			book.holdsContract(4, "BTCUSDT", []filled{{"entry", "100", "2", "0.1", 30}, {"exit", "93", "0.5", "9", 3}}, func(record *tradejournal.ContractTradeRecord) {
				record.Direction, record.SourceReferencePrice, record.PlannedStopLossPrice = "short", maybe("101"), maybe("107")
			})
			book.settlements = settledEvery8Hours("BTCUSDT")
		}, []string{"GET /contract-trade-records/4", "GET /contract-trade-records"}},
		{"contract: nothing borrowed", func(book *tradeBook) {
			book.holdsContract(4, "BTCUSDT", []filled{{"entry", "100", "2", "0.1", 9}, {"exit", "130", "2", "0.1", 1}}, func(record *tradejournal.ContractTradeRecord) { record.Leverage = decimal.Zero })
			book.holdsContract(5, "BTCUSDT", []filled{{"entry", "100", "2", "0.1", 1}}, func(record *tradejournal.ContractTradeRecord) { record.Leverage = money("1") })
		}, []string{"GET /contract-trade-records/4", "GET /contract-trade-records/5"}},
		{"contract: several trades on one symbol", func(book *tradeBook) {
			book.holdsContract(4, "BTCUSDT", []filled{{"entry", "100", "2", "0.1", 40}}, nil)
			book.holdsContract(5, "BTCUSDT", []filled{{"entry", "100", "2", "0.1", 60}, {"exit", "90", "2", "0.1", 41}}, nil)
			book.holdsContract(6, "ETHUSDT", []filled{{"entry", "100", "2", "0.1", 50}, {"exit", "90", "2", "0.1", 45}}, nil)
			book.holdsContract(7, "BTCUSDT", []filled{{"entry", "100", "2", "0.1", 55}, {"exit", "90", "2", "0.1", 20}}, nil)
			book.settlements = settledEvery8Hours("BTCUSDT", "ETHUSDT")
		}, []string{"GET /contract-trade-records?period=30d"}},
		{"contract: the setting cannot be read", failing("read journal setting"), []string{
			short(""), `PUT /contract-trade-records/1/plan {}`, "GET /trading-strategies/32/contract-trade-comparison", "GET /contract-trade-records/statistics",
		}},
		{"contract: the contracts cannot be read", failing("read contracts"), []string{"GET /contract-trade-records/1", "GET /contract-trade-records"}},
		{"contract: the tiers cannot be read", failing("read margin tiers"), []string{"GET /contract-trade-records/1", "GET /contract-trade-records/2"}},
		{"contract: the settlements cannot be read", failing("read settlements"), []string{"GET /contract-trade-records/1", "GET /contract-trade-records/statistics"}},
		{"contract: statistics", manyClosedTrades, []string{"GET /contract-trade-records/statistics", "GET /contract-trade-records/statistics?period=all"}},
		{"contract: live beside a replay", repliesWithAReplay, []string{
			"GET /trading-strategies/32/contract-trade-comparison", "GET /trading-strategies/33/contract-trade-comparison", "GET /trading-strategies/0/contract-trade-comparison",
		}},
		{"contract: a comparison with nothing closed", nil, []string{
			"GET /trading-strategies/32/contract-trade-comparison", "GET /trading-strategies/33/contract-trade-comparison",
		}},
		{"contract: a comparison whose script cannot be read", comparisonFailing("read script"), []string{"GET /trading-strategies/32/contract-trade-comparison"}},
		{"contract: a comparison whose candles cannot be read", comparisonFailing("read contract candles"), []string{"GET /trading-strategies/32/contract-trade-comparison"}},
		{"contract: a comparison whose strategy cannot be read", comparisonFailing("read strategy"), []string{"GET /trading-strategies/32/contract-trade-comparison"}},
		{"contract: a comparison whose trades cannot be read", comparisonFailing("read closed contract trades following"),
			[]string{"GET /trading-strategies/32/contract-trade-comparison"}},
	}
}

func settingCases() []bookCase {
	everything := []string{
		"GET /users/me/trade-journal-settings", `PUT /users/me/trade-journal-settings {"makerFeeRate":"0.01"}`, "GET /users/me/trade-tags",
		`POST /users/me/trade-tags {"kind":"setup","name":"缺口"}`, `PUT /users/me/trade-tags/1 {"name":"新名字"}`, "DELETE /users/me/trade-tags/1",
	}
	cases := []bookCase{
		{"setting: rates are saved", nil, []string{
			everything[0], everything[1], `PUT /users/me/trade-journal-settings {"makerFeeRate":"-0.01","takerFeeRate":"0.04"}`,
			`PUT /users/me/trade-journal-settings {"takerFeeRate":"-0.04"}`, `PUT /users/me/trade-journal-settings {"takerFeeRate":"x"}`, "PUT /users/me/trade-journal-settings {}",
		}},
		{"setting: tags are listed", nil, []string{everything[2]}},
		{"setting: tags are listed once more", func(book *tradeBook) { book.setting.DefaultMistakeTagsSeededAt = &bookNow }, []string{everything[2]}},
		{"setting: a tag is written", nil, []string{
			everything[3], `POST /users/me/trade-tags {"kind":"other","name":""}`, `POST /users/me/trade-tags {"kind":" mistake ","name":"  "}`,
			`POST /users/me/trade-tags {"kind":"setup","name":"` + strings.Repeat("長", 65) + `"}`, "POST /users/me/trade-tags []",
			everything[4], `PUT /users/me/trade-tags/1 {"name":""}`, `PUT /users/me/trade-tags/5 {"name":"x"}`, `PUT /users/me/trade-tags/99 {"name":"x"}`,
			`PUT /users/me/trade-tags/0 {"name":"x"}`, "PUT /users/me/trade-tags/1 []", everything[5], "DELETE /users/me/trade-tags/5", "DELETE /users/me/trade-tags/x",
		}},
		{"setting: a tag still in use", func(book *tradeBook) { book.carriedBySpot, book.carriedByContract = 2, 3 }, []string{everything[5]}},
	}
	for _, step := range []string{
		"read journal setting", "save fee rates", "list tags", "read tag", "create tag", "create tags if absent", "rename tag", "delete tag",
		"mark default tags handed out", "count spot trades with tag", "count contract trades with tag",
	} {
		cases = append(cases, bookCase{"setting: it breaks when it wants to " + step, failing(step), everything})
	}

	return cases
}

// manyClosedTrades is a book of trades drawn from a fixed seed, so every sum has enough terms for their order to
// matter.
func manyClosedTrades(book *tradeBook) {
	drawn := rand.New(rand.NewPCG(25, 26))
	upTo := func(limit int) int { return drawn.IntN(limit) }
	priced := func(around int) string { return fmt.Sprintf("%d.%02d", around+upTo(around/5+1)-around/10, upTo(100)) }
	strategyID := uint(31)
	for id := uint(1); id <= 40; id++ {
		symbol, around := []string{"BTCUSDT", "ETHUSDT", "2330", "0050"}[upTo(4)], []int{100, 3000}[upTo(2)]
		entered, opened := 1+upTo(9), 300+upTo(400)
		enter, leave := priced(around), priced(around)
		mark := func(tags *[]tradejournal.TradeTag, stop *decimal.NullDecimal, reference *decimal.NullDecimal, follows **uint) {
			for _, tag := range []uint{1, 3, 4} {
				if upTo(3) == 0 {
					*tags = append(*tags, book.tags[tag])
				}
			}
			if upTo(4) > 0 {
				*stop = maybe(fmt.Sprintf("%d", around*(70+upTo(25))/100))
			}
			if upTo(3) == 0 {
				*reference = maybe(priced(around))
			}
			if upTo(2) == 0 {
				*follows = &strategyID
			}
		}
		book.holdsSpot(id, symbol, []filled{
			{"buy", enter, fmt.Sprint(entered), "0.31", opened}, {"buy", priced(around), "3", "0.17", opened - 10},
			{"sell", priced(around), "2", "0.29", opened - 20}, {"sell", leave, fmt.Sprint(entered + 1), "0.37", opened - 30 - upTo(200)},
		}, func(record *tradejournal.SpotTradeRecord) {
			mark(&record.Tags, &record.PlannedStopLossPrice, &record.SourceReferencePrice, &record.TradingStrategyID)
		})
		book.holdsContract(id, symbol, []filled{
			{"entry", enter, fmt.Sprint(entered), "0.31", opened}, {"entry", priced(around), "3", "0.17", opened - 10},
			{"exit", priced(around), "2", "0.29", opened - 20}, {"exit", leave, fmt.Sprint(entered + 1), "0.37", opened - 30 - upTo(200)},
		}, func(record *tradejournal.ContractTradeRecord) {
			record.Direction = []string{"long", "short"}[upTo(2)]
			mark(&record.Tags, &record.PlannedStopLossPrice, &record.SourceReferencePrice, &record.TradingStrategyID)
		})
	}
	for hours := 720; hours >= 0; hours -= 8 {
		book.settlements = append(book.settlements, contractmarketdata.ContractFundingRateSettlement{
			Symbol: []string{"BTCUSDT", "ETHUSDT"}[upTo(2)], SettlementTime: ago(hours), FundingRate: decimal.New(int64(upTo(21)-10), -4), MarkPrice: maybe(priced(100)),
		})
	}
}

// repliesWithAReplay has closed trades on two symbols, of which only the first can be replayed.
func repliesWithAReplay(book *tradeBook) {
	day := bookNow.AddDate(0, 0, -5).Truncate(24 * time.Hour)
	hoursAgo := int(bookNow.Sub(day).Hours())
	for index, symbol := range []string{"ETHUSDT", "BTCUSDT", "BTCUSDT"} {
		id := uint(index) + 1
		opened, closed := hoursAgo-2+index, hoursAgo-20-index
		book.holdsSpot(id, symbol, []filled{{"buy", "100", "1", "0.1", opened}, {"sell", fmt.Sprint(95 + index*4), "1", "0.1", closed}},
			func(record *tradejournal.SpotTradeRecord) {
				record.SourceReferencePrice = maybe(fmt.Sprint(98 + index))
			})
		book.holdsContract(id, symbol, []filled{{"entry", "100", "1", "0.1", opened}, {"exit", fmt.Sprint(95 + index*4), "1", "0.1", closed}},
			func(record *tradejournal.ContractTradeRecord) {
				record.Direction, record.SourceReferencePrice = []string{"long", "short", "long"}[index], maybe(fmt.Sprint(98+index))
				record.Leverage = decimal.NewFromInt(int64(index) + 2)
			})
	}
	delete(book.contracts, "ETHUSDT")
	for hour, price := range []string{"100", "104", "99", "101"} {
		openTime, at := day.Add(time.Duration(hour+2)*time.Hour), money(price)
		book.spotCandles = append(book.spotCandles, kcandle.KCandle{
			Symbol: "BTCUSDT", OpenTime: openTime, Open: at, High: at, Low: at, Close: at, Volume: money("1"),
		})
		book.contractCandles = append(book.contractCandles, contractkcandle.ContractKCandle{
			Symbol: "BTCUSDT", OpenTime: openTime, Open: at, High: at, Low: at, Close: at, MarkOpen: at, MarkHigh: at, MarkLow: at, MarkClose: at,
		})
	}
	book.scriptSignals = []position.SignalVo{position.SignalBuy, position.SignalSell, position.SignalBuy, position.SignalSell}
}

func comparisonFailing(step string) func(book *tradeBook) {
	return func(book *tradeBook) {
		repliesWithAReplay(book)
		book.failures[step] = errBookBroken
	}
}

// Everything both journals read, write and answer, in order.
func TestTradeJournalLinkUseCase_TheJournalsReadWriteAndAnswerTheSameWay(t *testing.T) {
	testCases := append(casesOfBoth(spotWords), casesOfBoth(contractWords)...)
	testCases = append(append(append(testCases, spotOnlyCases()...), contractOnlyCases()...), settingCases()...)

	goldenPath := filepath.Join("testdata", "journal_feature.golden.txt")
	// Rewriting is only for a new case, never to make a changed answer pass.
	rewritesGolden := os.Getenv("UPDATE_GOLDEN") == "1"
	recorded := map[string]string{}
	if !rewritesGolden {
		golden, err := os.ReadFile(goldenPath)
		require.NoError(t, err)
		for _, section := range strings.Split(string(golden), "=== ")[1:] {
			name, seen, _ := strings.Cut(section, "\n")
			recorded[name] = strings.TrimRight(seen, "\n")
		}
		require.Len(t, recorded, len(testCases))
	}
	rewritten := strings.Builder{}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			book := newTradeBook(t)
			if testCase.arrange != nil {
				testCase.arrange(book)
			}
			book.opens()
			for _, request := range testCase.requests {
				method, rest, _ := strings.Cut(request, " ")
				path, body, _ := strings.Cut(rest, " ")
				book.send(method, path, body)
			}
			seen := strings.Join(append(book.lines, fmt.Sprintf("the clock was read %d times", book.clockReads)), "\n")

			if rewritesGolden {
				rewritten.WriteString("=== " + testCase.name + "\n" + seen + "\n\n")

				return
			}
			assert.Equal(t, recorded[testCase.name], seen)
		})
	}
	if rewritesGolden {
		require.NoError(t, os.MkdirAll(filepath.Dir(goldenPath), 0o750))
		require.NoError(t, os.WriteFile(goldenPath, []byte(rewritten.String()), 0o600))
	}
}
