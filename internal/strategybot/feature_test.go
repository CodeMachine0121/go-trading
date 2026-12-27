package strategybot_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/autoorder"
	"github.com/CodeMachine0121/go-trading/internal/binancetradingkey"
	"github.com/CodeMachine0121/go-trading/internal/contractorderflow"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

const (
	spotKind     = market.MarketDataKindKCandle
	contractKind = market.MarketDataKindContractKCandle
	botPath      = "/strategy-bots/3"
)

type journalCase struct {
	name    string
	arrange func(journal *botJournal)
	act     func(journal *botJournal)
}

// bot holds a bot of this kind, changed by each of the changes in turn.
func bot(kind market.MarketDataKindVo, symbols string, changes ...func(bot *strategybot.StrategyBot)) func(journal *botJournal) {
	return func(journal *botJournal) {
		held := aJournalledBot(kind, strings.Fields(symbols)...)
		for _, change := range changes {
			change(&held)
		}
		journal.holds(held)
	}
}

func arranged(steps ...func(journal *botJournal)) func(journal *botJournal) {
	return func(journal *botJournal) {
		for _, step := range steps {
			step(journal)
		}
	}
}

func signals(symbol string, first position.SignalVo, second position.SignalVo) func(journal *botJournal) {
	return func(journal *botJournal) { journal.signals[symbol] = [2]position.SignalVo{first, second} }
}

func failing(steps ...string) func(journal *botJournal) {
	return func(journal *botJournal) {
		for _, step := range steps {
			journal.failures[step] = errJournalBroken
		}
	}
}

func scriptFailing(symbol string, scriptID uint, failure error) func(journal *botJournal) {
	return func(journal *botJournal) {
		journal.scriptFailures[symbol+" "+scriptOfStrategyScript(scriptID)] = failure
	}
}

func meanwhile(change func(bot *strategybot.StrategyBot)) func(journal *botJournal) {
	return func(journal *botJournal) { journal.meanwhile = change }
}

func stopped(bot *strategybot.StrategyBot) {
	bot.RunState = string(strategybot.StrategyBotStopped)
}

func autoOrderOff(bot *strategybot.StrategyBot) { bot.AutoOrderEnabled = false }

func alwaysNotifying(bot *strategybot.StrategyBot) { bot.SendsHoldNotification = true }

func neverNotifying(bot *strategybot.StrategyBot) {
	bot.MutesBuyNotification, bot.MutesSellNotification = true, true
}

func facingMode(mode position.ContractTradingModeVo) func(bot *strategybot.StrategyBot) {
	return func(bot *strategybot.StrategyBot) { bot.ContractTradingMode = string(mode) }
}

func lastSaid(index int, signal position.SignalVo) func(bot *strategybot.StrategyBot) {
	return func(bot *strategybot.StrategyBot) {
		saidAt := at(7, 0)
		bot.WatchedSymbols[index].LastSentSignal = string(signal)
		bot.WatchedSymbols[index].LastOpinion = string(signal)
		bot.WatchedSymbols[index].LastSentRoundDueAt = &saidAt
	}
}

func haltedSymbol(index int) func(bot *strategybot.StrategyBot) {
	return func(bot *strategybot.StrategyBot) {
		bot.WatchedSymbols[index].HaltReason = string(strategybot.StrategyBotHaltScriptFailed)
	}
}

func holding(index int, direction string) func(bot *strategybot.StrategyBot) {
	return func(bot *strategybot.StrategyBot) {
		bot.WatchedSymbols[index].AutoOrderPositionDirection = direction
		bot.WatchedSymbols[index].AutoOrderPositionQuantity = decimal.RequireFromString("0.5")
		bot.WatchedSymbols[index].AutoOrderStopLossClientID = "gt-ao-1-sl"
	}
}

func conflictingRules(journal *botJournal) {
	journal.strategy.ConditionNodes = []tradingstrategy.TradingStrategyConditionNode{
		{ID: 10, Side: "buy", SourceLabel: "B", ExpectedSignal: string(position.SignalBuy)},
		{ID: 13, Side: "sell", SourceLabel: "A", ExpectedSignal: string(position.SignalSell)},
	}
}

func unreadableRules(side string) func(journal *botJournal) {
	return func(journal *botJournal) {
		for index := range journal.strategy.ConditionNodes {
			if journal.strategy.ConditionNodes[index].Side == side && journal.strategy.ConditionNodes[index].SourceLabel != "" {
				journal.strategy.ConditionNodes[index].SourceLabel = "Z"
			}
		}
	}
}

func scan(journal *botJournal) { journal.scan() }

func runNow(journal *botJournal) { journal.send("POST", botPath+"/runs", "") }

func sending(method string, path string, body string) func(journal *botJournal) {
	return func(journal *botJournal) { journal.send(method, path, body) }
}

func keyFor(spot bool, contract bool) func(journal *botJournal) {
	return func(journal *botJournal) {
		journal.tradingKey = &binancetradingkey.BinanceTradingKey{
			UserID: journalOwnerID, SpotTradingEnabled: spot, ContractTradingEnabled: contract, UpdatedAt: at(2, 0),
		}
	}
}

func roundCases() []journalCase {
	buy, sell, hold := position.SignalBuy, position.SignalSell, position.SignalHold
	cases := []journalCase{
		{name: "nothing is due", act: scan},
		{name: "the scan cannot claim", arrange: arranged(bot(spotKind, "BTCUSDT"), failing("claim due bots")), act: scan},
		{name: "spot buys", arrange: bot(spotKind, "BTCUSDT"), act: scan},
		{name: "spot sells", arrange: arranged(bot(spotKind, "BTCUSDT"), signals("BTCUSDT", sell, buy)), act: scan},
		{name: "spot holds", arrange: arranged(bot(spotKind, "BTCUSDT"), signals("BTCUSDT", hold, buy)), act: scan},
		{name: "spot repeats", arrange: bot(spotKind, "BTCUSDT", lastSaid(0, buy)), act: scan},
		{name: "spot conflicts", arrange: arranged(bot(spotKind, "BTCUSDT", lastSaid(0, buy)), conflictingRules, signals("BTCUSDT", sell, buy)), act: scan},
		{name: "spot of a kind never stored", arrange: bot(spotKind, "BTCUSDT", func(bot *strategybot.StrategyBot) { bot.MarketDataKind = "" }), act: scan},
		{name: "spot with auto order on", arrange: bot(spotKind, "BTCUSDT", func(bot *strategybot.StrategyBot) { bot.AutoOrderEnabled = true }), act: scan},
		{name: "spot without a plan", arrange: bot(spotKind, "BTCUSDT", func(bot *strategybot.StrategyBot) { bot.PositionPlanCapital = decimal.Zero }), act: scan},
		{name: "spot with a plan no one can read", arrange: bot(spotKind, "BTCUSDT", func(bot *strategybot.StrategyBot) { bot.PositionPlanSizingMode = "guess" }), act: scan},
		{name: "spot without a newest candle", arrange: arranged(bot(spotKind, "BTCUSDT"), func(journal *botJournal) { delete(journal.newestCandles, "BTCUSDT") }), act: scan},
		{name: "spot whose newest candle cannot be read", arrange: arranged(bot(spotKind, "BTCUSDT"), failing("read newest candle of BTCUSDT")), act: scan},
		{name: "spot without a journal link", arrange: arranged(bot(spotKind, "BTCUSDT"), failing("offer journal link")), act: scan},
		{name: "a silenced buy", arrange: bot(spotKind, "BTCUSDT", neverNotifying), act: scan},
		{name: "a return to holding", arrange: arranged(bot(spotKind, "BTCUSDT", alwaysNotifying, lastSaid(0, buy)), signals("BTCUSDT", hold, hold)), act: scan},
		{name: "a return to holding nobody wants to hear", arrange: arranged(bot(spotKind, "BTCUSDT", lastSaid(0, buy)), signals("BTCUSDT", hold, hold)), act: scan},
		{name: "a hold after a hold", arrange: arranged(bot(spotKind, "BTCUSDT", alwaysNotifying, func(bot *strategybot.StrategyBot) {
			bot.WatchedSymbols[0].LastOpinion = "hold"
		}), signals("BTCUSDT", hold, hold)), act: scan},
		{name: "contract buys", arrange: bot(contractKind, "BTCUSDT"), act: scan},
		{name: "contract sells", arrange: arranged(bot(contractKind, "BTCUSDT"), signals("BTCUSDT", sell, buy)), act: scan},
		{name: "contract sells facing long only", arrange: arranged(bot(contractKind, "BTCUSDT", facingMode(position.ContractTradingModeLongOnly)), signals("BTCUSDT", sell, buy)), act: scan},
		{name: "contract buys facing short only", arrange: bot(contractKind, "BTCUSDT", facingMode(position.ContractTradingModeShortOnly)), act: scan},
		{name: "contract whose direction was never stored", arrange: bot(contractKind, "BTCUSDT", facingMode("")), act: scan},
		{name: "contract whose direction no one can read", arrange: bot(contractKind, "BTCUSDT", facingMode("sideways")), act: scan},
		{name: "contract silenced still orders", arrange: bot(contractKind, "BTCUSDT", neverNotifying), act: scan},
		{name: "contract repeats and orders nothing", arrange: bot(contractKind, "BTCUSDT", lastSaid(0, buy)), act: scan},
		{name: "contract returns to holding and orders nothing", arrange: arranged(bot(contractKind, "BTCUSDT", alwaysNotifying, lastSaid(0, buy)), signals("BTCUSDT", hold, hold)), act: scan},
		{name: "contract with auto order off", arrange: bot(contractKind, "BTCUSDT", autoOrderOff), act: scan},
		{name: "contract without a plan", arrange: bot(contractKind, "BTCUSDT", func(bot *strategybot.StrategyBot) { bot.PositionPlanCapital = decimal.Zero }), act: scan},
		{name: "contract at no leverage", arrange: bot(contractKind, "BTCUSDT", func(bot *strategybot.StrategyBot) { bot.PositionPlanLeverage = decimal.Zero }), act: scan},
		{name: "contract too small for the venue", arrange: bot(contractKind, "BTCUSDT", func(bot *strategybot.StrategyBot) { bot.PositionPlanCapital = decimal.NewFromInt(10) }), act: scan},
		{name: "contract that cannot afford its stake", arrange: bot(contractKind, "BTCUSDT ETHUSDT", func(bot *strategybot.StrategyBot) {
			bot.PositionPlanSizingMode, bot.PositionPlanSizingValue = "fixedAmount", decimal.NewFromInt(700)
		}), act: scan},
		{name: "contract nobody registered", arrange: arranged(bot(contractKind, "BTCUSDT"), func(journal *botJournal) {
			delete(journal.contracts, "BTCUSDT")
			delete(journal.tiers, "BTCUSDT")
			delete(journal.fundingRates, "BTCUSDT")
		}), act: scan},
		{name: "contract whose venue cannot be read", arrange: arranged(bot(contractKind, "BTCUSDT"),
			failing("read contract of BTCUSDT", "read margin tiers of BTCUSDT", "read funding rate of BTCUSDT")), act: scan},
		{name: "contract whose market stopped", arrange: arranged(bot(contractKind, "BTCUSDT"), func(journal *botJournal) { journal.newestCandles["BTCUSDT"] = at(9, 9) }), act: scan},
		{name: "contract without a candle", arrange: arranged(bot(contractKind, "BTCUSDT"), func(journal *botJournal) { delete(journal.newestCandles, "BTCUSDT") }), act: scan},
		{name: "contract whose newest candle cannot be read", arrange: arranged(bot(contractKind, "BTCUSDT"), failing("read newest candle of BTCUSDT")), act: scan},
		{name: "a rule that cannot be read", arrange: arranged(bot(spotKind, "BTCUSDT"), unreadableRules("buy")), act: scan},
		{name: "a sell rule that cannot be read", arrange: arranged(bot(spotKind, "BTCUSDT"), unreadableRules("sell")), act: scan},
		{name: "the strategy cannot be read", arrange: arranged(bot(spotKind, "BTCUSDT ETHUSDT"), failing("read strategy")), act: scan},
		{name: "the strategy is gone", arrange: arranged(bot(spotKind, "BTCUSDT ETHUSDT"), func(journal *botJournal) {
			journal.failures["read strategy"] = tradingstrategy.ErrTradingStrategyNotFound
		}), act: scan},
		{name: "the first script is gone", arrange: arranged(bot(spotKind, "BTCUSDT ETHUSDT"), func(journal *botJournal) { delete(journal.scripts, 9) }), act: scan},
		{name: "the second script is gone", arrange: arranged(bot(contractKind, "BTCUSDT ETHUSDT"), func(journal *botJournal) { delete(journal.scripts, 10) }), act: scan},
		{name: "a script cannot be read", arrange: arranged(bot(spotKind, "BTCUSDT"), failing("read script")), act: scan},
		{name: "a script will not run", arrange: arranged(bot(spotKind, "BTCUSDT"), scriptFailing("BTCUSDT", 9, strategyscript.ErrIndicatorScriptFailed)), act: scan},
		{name: "both scripts fail and the first is answered", arrange: arranged(bot(spotKind, "BTCUSDT"),
			scriptFailing("BTCUSDT", 9, contractorderflow.ErrContractOrderFlowRefused),
			scriptFailing("BTCUSDT", 10, strategyscript.ErrIndicatorScriptFailed)), act: scan},
		{name: "a failure that may pass", arrange: arranged(bot(spotKind, "BTCUSDT"), scriptFailing("BTCUSDT", 10, errJournalBroken)), act: scan},
		{name: "a script fails on one symbol of three", arrange: arranged(bot(contractKind, "BTCUSDT ETHUSDT SOLUSDT"),
			scriptFailing("ETHUSDT", 9, strategyscript.ErrIndicatorScriptFailed), signals("SOLUSDT", sell, sell)), act: scan},
		{name: "the last watched symbol halts", arrange: arranged(bot(contractKind, "BTCUSDT ETHUSDT", haltedSymbol(0)),
			scriptFailing("ETHUSDT", 9, contractorderflow.ErrContractOrderFlowRefused)), act: scan},
		{name: "every symbol halts at once", arrange: arranged(bot(spotKind, "BTCUSDT ETHUSDT"),
			scriptFailing("BTCUSDT", 9, strategyscript.ErrIndicatorScriptFailed),
			scriptFailing("ETHUSDT", 9, contractorderflow.ErrContractOrderFlowRefused)), act: scan},
		{name: "a halted symbol is passed by", arrange: bot(contractKind, "BTCUSDT ETHUSDT", haltedSymbol(0)), act: scan},
		{name: "every symbol is halted already", arrange: bot(spotKind, "BTCUSDT", haltedSymbol(0)), act: scan},
		{name: "scripts that never end", arrange: arranged(bot(spotKind, "BTCUSDT"), func(journal *botJournal) { journal.hangingScripts = true }), act: scan},
		{name: "scripts that never end within a short interval", arrange: arranged(bot(contractKind, "BTCUSDT"), func(journal *botJournal) {
			journal.hangingScripts, journal.roundTimeout = true, 20*time.Minute
		}), act: scan},
		{name: "a scan as big as its batch", arrange: arranged(bot(spotKind, "BTCUSDT"), func(journal *botJournal) { journal.maximumRounds = 1 }), act: scan},

		{name: "stopped while the round ran", arrange: arranged(bot(contractKind, "BTCUSDT"), meanwhile(stopped)), act: scan},
		{name: "auto order switched off while the round ran", arrange: arranged(bot(contractKind, "BTCUSDT"), meanwhile(autoOrderOff)), act: scan},
		{name: "auto order switched on while the round ran", arrange: arranged(bot(contractKind, "BTCUSDT", autoOrderOff),
			meanwhile(func(bot *strategybot.StrategyBot) { bot.AutoOrderEnabled = true })), act: scan},
		{name: "restarted while the round ran", arrange: arranged(bot(contractKind, "BTCUSDT"),
			meanwhile(func(bot *strategybot.StrategyBot) { bot.NextRunAt = at(9, 15) })), act: scan},
		{name: "the same moment told in another time zone", arrange: arranged(bot(contractKind, "BTCUSDT"),
			meanwhile(func(bot *strategybot.StrategyBot) {
				bot.NextRunAt = bot.NextRunAt.In(time.FixedZone("CST", 8*3600))
			})), act: scan},
		{name: "restarted and its claim cannot be freed", arrange: arranged(bot(contractKind, "BTCUSDT"),
			meanwhile(func(bot *strategybot.StrategyBot) { bot.NextRunAt = at(9, 15) }), failing("free claim")), act: scan},
		{name: "symbols changed while the round ran", arrange: arranged(bot(contractKind, "BTCUSDT ETHUSDT"),
			meanwhile(func(bot *strategybot.StrategyBot) {
				bot.WatchedSymbols[0].Symbol, bot.Name, bot.TriggerIntervalMinutes = "SOLUSDT", "改過的名字", 30
			})), act: scan},
		{name: "deleted while the round ran", arrange: arranged(bot(contractKind, "BTCUSDT"), func(journal *botJournal) {
			journal.failures["lock bot"] = strategybot.StrategyBotNotFound(journalBotID)
		}), act: scan},
		{name: "a symbol halts on a bot stopped while the round ran", arrange: arranged(bot(contractKind, "BTCUSDT ETHUSDT"),
			scriptFailing("ETHUSDT", 9, strategyscript.ErrIndicatorScriptFailed), meanwhile(stopped)), act: scan},

		{name: "by hand", arrange: bot(contractKind, "BTCUSDT"), act: runNow},
		{name: "by hand on a stopped bot tries every symbol", arrange: arranged(bot(contractKind, "BTCUSDT ETHUSDT", stopped, haltedSymbol(0)),
			scriptFailing("ETHUSDT", 9, strategyscript.ErrIndicatorScriptFailed)), act: runNow},
		{name: "by hand and every symbol halts", arrange: arranged(bot(spotKind, "BTCUSDT", stopped),
			scriptFailing("BTCUSDT", 9, strategyscript.ErrIndicatorScriptFailed)), act: runNow},
		{name: "by hand while another round runs", arrange: arranged(bot(spotKind, "BTCUSDT"), func(journal *botJournal) { journal.claimedElsewhere = true }), act: runNow},
		{name: "by hand and the claim cannot be asked", arrange: arranged(bot(spotKind, "BTCUSDT"), failing("claim bot")), act: runNow},
		{name: "by hand on a bot of somebody else", arrange: bot(spotKind, "BTCUSDT", func(bot *strategybot.StrategyBot) { bot.OwnerID = 8 }), act: runNow},
		{name: "by hand on a bot that is not there", act: runNow},
	}
	for _, step := range []string{
		"lock bot", "write run state", "append run record", "queue round message", "queue auto order", "free claim", "commit", "together free claim",
		"append run record of ETHUSDT",
	} {
		cases = append(cases, journalCase{
			name:    "booking fails at " + step,
			arrange: arranged(bot(contractKind, "BTCUSDT ETHUSDT"), failing(step)), act: scan,
		})
	}

	return append(cases,
		journalCase{name: "booking fails at the notice of a halted symbol", arrange: arranged(bot(contractKind, "BTCUSDT ETHUSDT"),
			scriptFailing("ETHUSDT", 9, strategyscript.ErrIndicatorScriptFailed), failing("queue lifecycle message")), act: scan},
		journalCase{name: "booking fails at the notice of a halted bot", arrange: arranged(bot(contractKind, "BTCUSDT"),
			scriptFailing("BTCUSDT", 9, strategyscript.ErrIndicatorScriptFailed), failing("queue lifecycle message")), act: scan},
	)
}

func rewriting(changes string) string {
	return `{"name":"早盤突破","symbols":["BTCUSDT","ETHUSDT"],"tradingStrategyId":4,"triggerIntervalMinutes":5` + changes + `}`
}

func pressCases() []journalCase {
	twoStopped := bot(contractKind, "BTCUSDT ETHUSDT", stopped, autoOrderOff)
	cases := []journalCase{
		{name: "create a spot bot", act: sending("POST", "/strategy-bots", rewriting(`,"positionPlan":{"capital":"1000","sizingMode":"percentage","sizingValue":"50"}`))},
		{name: "create a contract bot", arrange: contractRules, act: sending("POST", "/strategy-bots",
			rewriting(`,"marketDataKind":"contractKCandle","tradingDirections":["short"],"notifications":{"hold":true,"buy":false},"positionPlan":{"capital":"1000","sizingMode":"allIn","leverage":"5","capitalAllocations":[{"symbol":"BTCUSDT","allocationPercentage":"60"},{"symbol":"ETHUSDT","allocationPercentage":"30.5"}]}`))},
		{name: "create naming no strategy", act: sending("POST", "/strategy-bots", `{"name":"無","symbols":["BTCUSDT"],"triggerIntervalMinutes":5}`)},
		{name: "create without a name", act: sending("POST", "/strategy-bots", `{"symbols":["BTCUSDT"],"tradingStrategyId":4,"triggerIntervalMinutes":5}`)},
		{name: "create following rules of the other market", act: sending("POST", "/strategy-bots", rewriting(`,"marketDataKind":"contractKCandle"`))},
		{name: "create on a contract nobody follows", arrange: arranged(contractRules, func(journal *botJournal) { delete(journal.contracts, "ETHUSDT") }),
			act: sending("POST", "/strategy-bots", rewriting(`,"marketDataKind":"contractKCandle"`))},
		{name: "create above the leverage of a contract", arrange: contractRules,
			act: sending("POST", "/strategy-bots", rewriting(`,"marketDataKind":"contractKCandle","positionPlan":{"leverage":"101"}`))},
		{name: "create and the contract cannot be read", arrange: arranged(contractRules, failing("read contract of BTCUSDT")),
			act: sending("POST", "/strategy-bots", rewriting(`,"marketDataKind":"contractKCandle"`))},
		{name: "create and the margin tiers cannot be read", arrange: arranged(contractRules, failing("read margin tiers of ETHUSDT")),
			act: sending("POST", "/strategy-bots", rewriting(`,"marketDataKind":"contractKCandle"`))},
		{name: "create and the strategy cannot be read", arrange: failing("read strategy"), act: sending("POST", "/strategy-bots", rewriting(""))},
		{name: "create and it cannot be saved", arrange: failing("save bot"), act: sending("POST", "/strategy-bots", rewriting(""))},

		{name: "rewrite saying nothing keeps what is stored", arrange: bot(contractKind, "BTCUSDT ETHUSDT", stopped, neverNotifying,
			facingMode(position.ContractTradingModeShortOnly), func(bot *strategybot.StrategyBot) {
				bot.WatchedSymbols[0].AllocationPercentage, bot.WatchedSymbols[1].AllocationPercentage = decimal.NewFromInt(70), decimal.NewFromInt(20)
			}), act: sending("PUT", botPath, rewriting(""))},
		{name: "rewrite a bot that never stored its kind", arrange: bot(spotKind, "BTCUSDT", stopped, func(bot *strategybot.StrategyBot) { bot.MarketDataKind = "" }),
			act: sending("PUT", botPath, rewriting(""))},
		{name: "rewrite a bot whose kind no one can read", arrange: arranged(bot(spotKind, "BTCUSDT", stopped, func(bot *strategybot.StrategyBot) { bot.MarketDataKind = "tea" }), spotRules),
			act: sending("PUT", botPath, rewriting(""))},
		{name: "rewrite a bot whose direction no one can read", arrange: bot(contractKind, "BTCUSDT ETHUSDT", stopped, autoOrderOff, facingMode("sideways")), act: func(journal *botJournal) {
			journal.send("PUT", botPath, rewriting(""))
			journal.send("PUT", botPath, rewriting(`,"tradingDirections":["long"]`))
		}},
		{name: "rewrite to the other kind", arrange: twoStopped, act: sending("PUT", botPath, rewriting(`,"marketDataKind":"kCandle"`))},
		{name: "rewrite a running bot", arrange: bot(contractKind, "BTCUSDT ETHUSDT"), act: sending("PUT", botPath, rewriting(""))},
		{name: "rewrite a bot of somebody else", arrange: bot(spotKind, "BTCUSDT", stopped, func(bot *strategybot.StrategyBot) { bot.OwnerID = 8 }), act: sending("PUT", botPath, rewriting(""))},
		{name: "rewrite a bot started meanwhile", arrange: arranged(twoStopped, meanwhile(func(bot *strategybot.StrategyBot) {
			bot.RunState = string(strategybot.StrategyBotRunning)
		})), act: sending("PUT", botPath, rewriting(""))},
		{name: "rewrite with a name that is refused", arrange: twoStopped, act: sending("PUT", botPath, rewriting(`,"triggerIntervalMinutes":0`))},
		{name: "rewrite and turn around", arrange: arranged(twoStopped), act: sending("PUT", botPath, rewriting(`,"tradingDirections":["long"]`))},
		{name: "rewrite and turn around with auto order on", arrange: bot(contractKind, "BTCUSDT ETHUSDT", stopped), act: sending("PUT", botPath, rewriting(`,"tradingDirections":["long"]`))},
		{name: "rewrite with auto order on and the same direction", arrange: bot(contractKind, "BTCUSDT ETHUSDT", stopped), act: sending("PUT", botPath, rewriting(`,"tradingDirections":["long","short"]`))},
		{name: "rewrite and turn around with auto order switched on meanwhile", arrange: arranged(twoStopped, meanwhile(func(bot *strategybot.StrategyBot) {
			bot.AutoOrderEnabled = true
		})), act: sending("PUT", botPath, rewriting(`,"tradingDirections":["long"]`))},
		{name: "rewrite and turn around while a symbol holds", arrange: bot(contractKind, "BTCUSDT ETHUSDT", stopped, autoOrderOff, holding(1, "long")),
			act: sending("PUT", botPath, rewriting(`,"tradingDirections":["long"]`))},
		{name: "rewrite and turn around while an order is not done", arrange: arranged(twoStopped, func(journal *botJournal) { journal.unsettled["BTCUSDT"] = true }),
			act: sending("PUT", botPath, rewriting(`,"tradingDirections":["long"]`))},
		{name: "rewrite and turn around and orders cannot be read", arrange: arranged(twoStopped, failing("ask for unsettled orders")),
			act: sending("PUT", botPath, rewriting(`,"tradingDirections":["long"]`))},
		{name: "rewrite and drop a symbol", arrange: bot(contractKind, "BTCUSDT SOLUSDT", stopped), act: sending("PUT", botPath, rewriting(""))},
		{name: "rewrite and drop a symbol that holds", arrange: bot(contractKind, "SOLUSDT ETHUSDT", stopped, holding(0, "short")), act: sending("PUT", botPath, rewriting(""))},
		{name: "rewrite and drop a symbol that is flat", arrange: bot(contractKind, "SOLUSDT", stopped, holding(0, "flat")), act: sending("PUT", botPath, rewriting(""))},
		{name: "rewrite and drop a symbol whose order is not done", arrange: arranged(bot(contractKind, "SOLUSDT", stopped), func(journal *botJournal) { journal.unsettled["SOLUSDT"] = true }),
			act: sending("PUT", botPath, rewriting(""))},
		{name: "rewrite and drop a symbol and orders cannot be read", arrange: arranged(bot(contractKind, "SOLUSDT", stopped), failing("ask for unsettled orders")), act: sending("PUT", botPath, rewriting(""))},
		{name: "rewrite and it cannot be locked", arrange: arranged(twoStopped, failing("lock bot")), act: sending("PUT", botPath, rewriting(""))},
		{name: "rewrite and it cannot be saved", arrange: arranged(twoStopped, failing("save bot")), act: sending("PUT", botPath, rewriting(""))},

		{name: "start", arrange: bot(contractKind, "BTCUSDT ETHUSDT", stopped, lastSaid(0, position.SignalBuy), haltedSymbol(1), holding(0, "long")), act: sending("POST", botPath+"/power", "")},
		{name: "start one symbol", arrange: bot(spotKind, "BTCUSDT", stopped), act: sending("POST", botPath+"/power", "")},
		{name: "start again", arrange: bot(spotKind, "BTCUSDT"), act: sending("POST", botPath+"/power", "")},
		{name: "start without a delivery setting", arrange: arranged(bot(spotKind, "BTCUSDT", stopped), func(journal *botJournal) {
			journal.hasDelivery, journal.runningBotCount = false, 10
		}), act: sending("POST", botPath+"/power", "")},
		{name: "start at the limit", arrange: arranged(bot(spotKind, "BTCUSDT", stopped), func(journal *botJournal) { journal.runningBotCount = 10 }), act: sending("POST", botPath+"/power", "")},
		{name: "start a bot that is not there", act: sending("POST", botPath+"/power", "")},
		{name: "stop", arrange: bot(contractKind, "BTCUSDT ETHUSDT", haltedSymbol(1)), act: sending("DELETE", botPath+"/power", "")},
		{name: "stop one symbol", arrange: bot(spotKind, "BTCUSDT"), act: sending("DELETE", botPath+"/power", "")},
		{name: "stop a halted bot", arrange: bot(spotKind, "BTCUSDT", stopped, func(bot *strategybot.StrategyBot) { bot.HaltReason = "scriptFailed" }), act: sending("DELETE", botPath+"/power", "")},

		{name: "switch auto order on", arrange: arranged(bot(contractKind, "BTCUSDT", autoOrderOff), keyFor(false, true)), act: sending("POST", botPath+"/auto-order", "")},
		{name: "switch auto order on again", arrange: arranged(bot(contractKind, "BTCUSDT"), keyFor(false, true)), act: sending("POST", botPath+"/auto-order", "")},
		{name: "switch auto order on again without a key", arrange: bot(contractKind, "BTCUSDT"), act: sending("POST", botPath+"/auto-order", "")},
		{name: "switch auto order on without a key", arrange: bot(contractKind, "BTCUSDT", autoOrderOff), act: sending("POST", botPath+"/auto-order", "")},
		{name: "switch auto order on with a key for the other market", arrange: arranged(bot(contractKind, "BTCUSDT", autoOrderOff), keyFor(true, false)), act: sending("POST", botPath+"/auto-order", "")},
		{name: "switch auto order on for a spot bot", arrange: arranged(bot(spotKind, "BTCUSDT"), keyFor(true, false)), act: sending("POST", botPath+"/auto-order", "")},
		{name: "switch auto order on for a bot of somebody else", arrange: arranged(bot(contractKind, "BTCUSDT", func(bot *strategybot.StrategyBot) { bot.OwnerID = 8 }), keyFor(true, true)), act: sending("POST", botPath+"/auto-order", "")},
		{name: "switch auto order on and the key changed", arrange: arranged(bot(contractKind, "BTCUSDT", autoOrderOff), keyFor(true, true), func(journal *botJournal) {
			journal.failures["switch auto order on"] = strategybot.ErrStrategyBotAutoOrderKeyChanged
		}), act: sending("POST", botPath+"/auto-order", "")},
		{name: "switch auto order off", arrange: bot(contractKind, "BTCUSDT", holding(0, "long")), act: sending("DELETE", botPath+"/auto-order", "")},
		{name: "switch auto order off again", arrange: bot(contractKind, "BTCUSDT", autoOrderOff), act: sending("DELETE", botPath+"/auto-order", "")},
		{name: "switch auto order off for a bot of somebody else", arrange: bot(contractKind, "BTCUSDT", func(bot *strategybot.StrategyBot) { bot.OwnerID = 8 }), act: sending("DELETE", botPath+"/auto-order", "")},

		{name: "delete", arrange: bot(contractKind, "BTCUSDT"), act: sending("DELETE", botPath, "")},
		{name: "delete with an entry order at the venue", arrange: arranged(bot(contractKind, "BTCUSDT"), func(journal *botJournal) { journal.entryOutstanding = true }), act: sending("DELETE", botPath, "")},
		{name: "delete a bot of somebody else", arrange: bot(contractKind, "BTCUSDT", func(bot *strategybot.StrategyBot) { bot.OwnerID = 8 }), act: sending("DELETE", botPath, "")},

		{name: "read each kind of bot", arrange: storedBots, act: func(journal *botJournal) {
			journal.send("GET", "/strategy-bots", "")
			journal.send("GET", "/strategy-bots?marketDataKind=kCandle", "")
			journal.send("GET", "/strategy-bots?marketDataKind=contractKCandle", "")
			journal.send("GET", "/strategy-bots?marketDataKind=tea", "")
			journal.send("GET", botPath, "")
			journal.send("GET", "/strategy-bots/4", "")
		}},
		{name: "read the history", arrange: arranged(bot(contractKind, "BTCUSDT"), storedHistory), act: func(journal *botJournal) {
			journal.send("GET", botPath+"/runs", "")
			journal.send("GET", botPath+"/runs?symbol=%20ethusdt%20", "")
			journal.send("GET", botPath+"/runs?symbol=!!", "")
			journal.send("GET", "/strategy-bots/three/runs", "")
			journal.send("POST", "/strategy-bots/three/runs", "")
		}},
		{name: "the features below ask", arrange: arranged(bot(contractKind, "BTCUSDT ETHUSDT", holding(1, "short")), storedBots), act: askEverything},
	}
	for _, press := range []struct{ method, suffix, step string }{
		{"POST", "/power", "read delivery setting"}, {"POST", "/power", "count running bots of"},
		{"POST", "/power", "write run state"}, {"POST", "/power", "queue lifecycle message"},
		{"DELETE", "/power", "write run state"}, {"DELETE", "/power", "queue lifecycle message"},
		{"POST", "/auto-order", "read trading key"}, {"DELETE", "/auto-order", "switch auto order off"},
		{"DELETE", "", "ask for an outstanding entry"}, {"DELETE", "", "delete bot"},
		{"GET", "/runs", "list run records"}, {"GET", "/runs", "read auto orders of runs"}, {"GET", "", "read bot"},
	} {
		changes := []func(bot *strategybot.StrategyBot){}
		if press.method == "POST" {
			changes = append(changes, stopped)
		}
		cases = append(cases, journalCase{
			name:    fmt.Sprintf("%s %s fails at %s", press.method, botPath+press.suffix, press.step),
			arrange: arranged(bot(contractKind, "BTCUSDT", changes...), keyFor(true, true), failing(press.step)),
			act:     sending(press.method, botPath+press.suffix, ""),
		})
	}

	return cases
}

func contractRules(journal *botJournal) { journal.strategy.MarketDataKind = string(contractKind) }

func spotRules(journal *botJournal) { journal.strategy.MarketDataKind = string(spotKind) }

func storedBots(journal *botJournal) {
	neverStored := aJournalledBot(spotKind, "BTCUSDT")
	neverStored.ID, neverStored.MarketDataKind, neverStored.ContractTradingMode = 4, "", "longOnly"
	upgraded := aJournalledBot(contractKind, "BTCUSDT", "ETHUSDT")
	upgraded.ID, upgraded.ContractTradingMode, upgraded.Name = 5, "", "還沒升級"
	holding(0, "long")(&upgraded)
	unreadable := aJournalledBot(contractKind, "SOLUSDT")
	unreadable.ID, unreadable.ContractTradingMode, unreadable.OwnerID = 6, "sideways", 8
	resting := aJournalledBot(contractKind, "SOLUSDT")
	resting.ID, resting.ContractTradingMode, resting.Name = 9, "shortOnly", "停著"
	stopped(&resting)
	journal.others = []strategybot.StrategyBot{neverStored, upgraded, unreadable, resting}
	if journal.stored == nil {
		journal.stored = &upgraded
		journal.stored.ID = journalBotID
	}
}

func storedHistory(journal *botJournal) {
	journal.runRecords = []strategybot.StrategyBotRunRecord{
		{RunNumber: 9, Symbol: "BTCUSDT", RanAt: at(8, 0), Result: "buy", SuggestedDirection: "long",
			SuggestedStake: decimal.NewNullDecimal(decimal.NewFromInt(500)), SuggestedStopLossPrice: decimal.NewNullDecimal(decimal.Zero)},
		{RunNumber: 8, Symbol: "ETHUSDT", RanAt: at(7, 0), Result: "conflict"},
	}
	journal.autoOrders = []autoorder.ContractAutoOrder{{
		RunNumber: 9, Symbol: "BTCUSDT", TargetPosition: "long", Status: string(autoorder.ContractAutoOrderReady),
	}}
}

func askEverything(journal *botJournal) {
	askContext := journal.t.Context()
	ask := func(question string, answer any, askError error) {
		journal.writeDown("%s answers %s, %v", question, journalJSON(answer), askError)
	}
	following, followingError := journal.questions.ReadReferencesTo(askContext, 4)
	ask("who follows", following, followingError)
	running, runningError := journal.questions.ReadReferencesToStrategyScript(askContext, journalOwnerID, 9)
	ask("who runs", running, runningError)
	for _, symbol := range []string{"ETHUSDT", "SOLUSDT"} {
		orderBot, orderBotError := journal.questions.ReadAutoOrderBot(askContext, journalBotID, symbol)
		ask("whose order on "+symbol, orderBot, orderBotError)
	}
	missingBot, missingError := journal.questions.ReadAutoOrderBot(askContext, 99, "BTCUSDT")
	ask("whose order is missing", missingBot, missingError)
	ask("forget", nil, journal.questions.ForgetSentSignal(askContext, journalBotID, "BTCUSDT", at(9, 0)))
	for _, refusal := range []pendingmessage.PendingMessageAbandonReasonVo{
		pendingmessage.PendingMessageAbandonedExpired, pendingmessage.PendingMessageAbandonedDestinationNotFound, pendingmessage.PendingMessageAbandonedCredentialRejected,
	} {
		ask("halt for "+string(refusal), nil, journal.questions.HaltForRefusedMessage(askContext, journalBotID, refusal, at(9, 20)))
	}
	ask("halt a missing bot", nil, journal.questions.HaltForRefusedMessage(askContext, 99, pendingmessage.PendingMessageAbandonedCredentialRejected, at(9, 20)))
	for _, step := range []string{"list bots following strategy", "list bots running script", "lock bot"} {
		journal.failures[step] = errJournalBroken
	}
	following, followingError = journal.questions.ReadReferencesTo(askContext, 4)
	ask("who follows", following, followingError)
	running, runningError = journal.questions.ReadReferencesToStrategyScript(askContext, journalOwnerID, 9)
	ask("who runs", running, runningError)
	ask("halt", nil, journal.questions.HaltForRefusedMessage(askContext, journalBotID, pendingmessage.PendingMessageAbandonedCredentialRejected, at(9, 20)))
}

// Everything a round and a press of a button read, write, queue, log and answer, in order.
func TestABotReadsWritesQueuesAndAnswersTheSameWay(t *testing.T) {
	testCases := append(roundCases(), pressCases()...)

	goldenPath := filepath.Join("testdata", "bot_journal.golden.txt")
	// Rewriting is only for a new case, never to make a changed answer pass.
	rewritesGolden := os.Getenv("UPDATE_GOLDEN") == "1"
	recorded := map[string]string{}
	if !rewritesGolden {
		golden, readError := os.ReadFile(goldenPath)
		require.NoError(t, readError)
		for _, section := range strings.Split(string(golden), "=== ")[1:] {
			name, seen, _ := strings.Cut(section, "\n")
			recorded[name] = strings.TrimRight(seen, "\n")
		}
		require.Len(t, recorded, len(testCases))
	}
	rewritten := strings.Builder{}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			arrange := testCase.arrange
			if arrange == nil {
				arrange = func(*botJournal) {}
			}
			seen := keptJournal(t, arrange, testCase.act)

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
