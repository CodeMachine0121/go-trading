package strategybot_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/autoorder"
	"github.com/CodeMachine0121/go-trading/internal/binancetradingkey"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/telegramdelivery"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/contractkcandletest"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/contractorderflowtest"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/kcandletest"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

const (
	journalBotID    = uint(3)
	journalOwnerID  = uint(7)
	journalRunAfter = 41
)

var (
	journalNow       = at(9, 15)
	errJournalBroken = errors.New("the database went away")
)

// journalSymbols are every symbol the journal's markets know, with the close of each one's newest candle.
var journalSymbols = map[string]string{"BTCUSDT": "85000", "ETHUSDT": "4000", "SOLUSDT": "150.5"}

// strategyBotQuestions is what the features below ask about a bot.
type strategyBotQuestions interface {
	tradingstrategy.IStrategyBotReferenceReader
	strategyscript.IStrategyBotReferenceReader
	pendingmessage.IStrategyBotHalter
	pendingmessage.ISentSignalForgetter
	autoorder.IAutoOrderBotReader
}

type journalTransaction struct{}

// botJournal is the whole feature with everything around it writing down, in order, what it is asked. The stored bot changes as
// the feature writes it, and only when its transaction is kept.
type botJournal struct {
	t      *testing.T
	mutex  sync.Mutex
	lines  []string
	asides map[string][]string
	// sideBySide parts what the symbols of a round ask by symbol, since they ask at the same time.
	sideBySide   bool
	sourceAsides map[string][]string
	clockReads   int

	stored *strategybot.StrategyBot
	others []strategybot.StrategyBot
	// meanwhile changes the stored bot after it was claimed or read, and before it is locked.
	meanwhile func(bot *strategybot.StrategyBot)
	// failures are the steps that fail, by name.
	failures map[string]error

	strategy         tradingstrategy.TradingStrategy
	scripts          map[uint]strategyscript.StrategyScript
	signals          map[string][2]position.SignalVo
	scriptFailures   map[string]error
	hangingScripts   bool
	newestCandles    map[string]time.Time
	contracts        map[string]tradingsymbol.ContractTradingSymbol
	tiers            map[string][]contractmarketdata.ContractMaintenanceMarginTier
	fundingRates     map[string]string
	unsettled        map[string]bool
	entryOutstanding bool
	runningBotCount  int
	hasDelivery      bool
	tradingKey       *binancetradingkey.BinanceTradingKey
	claimedElsewhere bool
	runRecords       []strategybot.StrategyBotRunRecord
	autoOrders       []autoorder.ContractAutoOrder
	maximumRounds    int
	roundTimeout     time.Duration
	runNumber        int

	engine *gin.Engine
	rounds interface {
		RunDueRounds(context.Context) (int, error)
	}
	questions strategyBotQuestions
}

func newBotJournal(t *testing.T) *botJournal {
	strategy := aDueTradingStrategy()
	strategy.OwnerID = journalOwnerID
	journal := &botJournal{
		t: t, asides: map[string][]string{}, sourceAsides: map[string][]string{},
		failures: map[string]error{}, strategy: strategy,
		scripts: map[uint]strategyscript.StrategyScript{}, signals: map[string][2]position.SignalVo{},
		scriptFailures: map[string]error{}, newestCandles: map[string]time.Time{},
		contracts: map[string]tradingsymbol.ContractTradingSymbol{},
		tiers:     map[string][]contractmarketdata.ContractMaintenanceMarginTier{}, fundingRates: map[string]string{},
		unsettled: map[string]bool{}, hasDelivery: true, maximumRounds: 4, roundTimeout: time.Minute, runNumber: journalRunAfter,
	}
	for _, id := range []uint{9, 10} {
		journal.scripts[id] = strategyscript.StrategyScript{
			ID: id, OwnerID: journalOwnerID, Script: scriptOfStrategyScript(id), ResultType: "signal",
		}
	}
	for symbol := range journalSymbols {
		journal.signals[symbol] = [2]position.SignalVo{position.SignalBuy, position.SignalBuy}
		journal.newestCandles[symbol] = at(9, 14)
		contract := aContractSpecification()
		contract.Symbol = symbol
		journal.contracts[symbol] = contract
		journal.tiers[symbol] = []contractmarketdata.ContractMaintenanceMarginTier{{
			Symbol: symbol, Tier: 1, NotionalCap: decimal.NewFromInt(50000), MaximumLeverage: 100,
			MaintenanceMarginRate: decimal.RequireFromString("0.004"),
		}}
		journal.fundingRates[symbol] = "0.0001"
	}

	return journal
}

// holds makes this the stored bot, and its rules those of its market.
func (journal *botJournal) holds(bot strategybot.StrategyBot) {
	journal.stored = &bot
	journal.strategy.MarketDataKind = bot.MarketDataKind
	for id, script := range journal.scripts {
		script.MarketDataKind = bot.MarketDataKind
		journal.scripts[id] = script
	}
}

// aJournalledBot is running, due a minute ago, with a plan and one watched symbol after another.
func aJournalledBot(kind market.MarketDataKindVo, symbols ...string) strategybot.StrategyBot {
	bot := aDueBot("")
	bot.ID, bot.OwnerID, bot.MarketDataKind = journalBotID, journalOwnerID, string(kind)
	bot.PositionPlanCapital = decimal.NewFromInt(1000)
	bot.PositionPlanSizingMode, bot.PositionPlanSizingValue = "percentage", decimal.NewFromInt(50)
	bot.PositionPlanStopLossPercentage = decimal.RequireFromString("1.5")
	bot.PositionPlanTakeProfitPercentage = decimal.NewFromInt(3)
	bot.AutoOrderEntrySlippageTolerancePercentage = decimal.RequireFromString("0.2")
	if kind == market.MarketDataKindContractKCandle {
		bot.PositionPlanLeverage = decimal.NewFromInt(5)
		bot.ContractTradingMode = string(position.ContractTradingModeLongShort)
		bot.AutoOrderEnabled = true
	}
	bot.WatchedSymbols = nil
	for _, symbol := range symbols {
		bot.WatchedSymbols = append(bot.WatchedSymbols, strategybot.StrategyBotWatchedSymbol{
			StrategyBotID: journalBotID, Symbol: symbol,
			AllocationPercentage: decimal.NewFromInt(100).Div(decimal.NewFromInt(int64(len(symbols)))).Truncate(2),
		})
	}

	return bot
}

func (journal *botJournal) now() time.Time {
	journal.mutex.Lock()
	defer journal.mutex.Unlock()
	journal.clockReads++

	// Every read is a moment of its own, so a value read twice instead of once is seen.
	return journalNow.Add(time.Duration(journal.clockReads) * time.Millisecond)
}

func (journal *botJournal) writeDown(format string, values ...any) {
	journal.mutex.Lock()
	defer journal.mutex.Unlock()
	journal.gatherAsides()
	journal.lines = append(journal.lines, fmt.Sprintf(format, values...))
}

// writeAside writes down what one symbol of a round asked; outside a round it is written like anything else.
func (journal *botJournal) writeAside(symbol string, format string, values ...any) {
	if !journal.sideBySide {
		journal.writeDown(symbol+": "+format, values...)

		return
	}
	journal.mutex.Lock()
	defer journal.mutex.Unlock()
	journal.gatherSources(symbol)
	journal.asides[symbol] = append(journal.asides[symbol], fmt.Sprintf(format, values...))
}

// writeSource writes down one source of a symbol, whose sources are asked at the same time too.
func (journal *botJournal) writeSource(symbol string, format string, values ...any) {
	journal.mutex.Lock()
	defer journal.mutex.Unlock()
	journal.sourceAsides[symbol] = append(journal.sourceAsides[symbol], fmt.Sprintf(format, values...))
}

func (journal *botJournal) gatherSources(symbol string) {
	slices.Sort(journal.sourceAsides[symbol])
	journal.asides[symbol] = append(journal.asides[symbol], journal.sourceAsides[symbol]...)
	delete(journal.sourceAsides, symbol)
}

func (journal *botJournal) gatherAsides() {
	for symbol := range journalSymbols {
		journal.gatherSources(symbol)
	}
	for _, symbol := range slices.Sorted(maps.Keys(journal.asides)) {
		for _, line := range journal.asides[symbol] {
			journal.lines = append(journal.lines, symbol+": "+line)
		}
	}
	journal.asides = map[string][]string{}
}

// Write takes the program's log, so each line of it stands where it was written.
func (journal *botJournal) Write(logged []byte) (int, error) {
	text := strings.TrimRight(string(logged), "\n")
	for symbol := range journalSymbols {
		if strings.Contains(text, " on "+symbol+":") {
			journal.writeAside(symbol, "log: %s", text)

			return len(logged), nil
		}
	}
	journal.writeDown("log: %s", text)

	return len(logged), nil
}

// step writes a storage step down, says whether it stands in a transaction, and gives its failure.
func (journal *botJournal) step(stepContext context.Context, name string, details string) error {
	inside := "alone"
	if isInside, isMarked := stepContext.Value(journalTransaction{}).(bool); isMarked && isInside {
		inside = "together"
	}
	journal.writeDown("%s: %s", inside, strings.TrimSpace(name+" "+details))
	if failure, fails := journal.failures[inside+" "+name]; fails {
		return failure
	}

	return journal.failures[name]
}

func (journal *botJournal) copyOfStored() strategybot.StrategyBot {
	bot := *journal.stored
	bot.WatchedSymbols = slices.Clone(bot.WatchedSymbols)

	return bot
}

func (journal *botJournal) findBot(id uint) (strategybot.StrategyBot, error) {
	if journal.stored == nil || journal.stored.ID != id {
		return strategybot.StrategyBot{}, strategybot.StrategyBotNotFound(id)
	}

	return journal.copyOfStored(), nil
}

// journalJSON is a value without its empty fields, so a line shows what is there.
func journalJSON(value any) string {
	encoded, encodeError := json.Marshal(value)
	if encodeError != nil {
		return encodeError.Error()
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.UseNumber()
	opened := any(nil)
	if decodeError := decoder.Decode(&opened); decodeError != nil {
		return decodeError.Error()
	}
	pruned, _ := withoutEmptyFields(opened)
	written := bytes.Buffer{}
	encoder := json.NewEncoder(&written)
	encoder.SetEscapeHTML(false)
	if writeError := encoder.Encode(pruned); writeError != nil {
		return writeError.Error()
	}

	return strings.TrimSpace(written.String())
}

func withoutEmptyFields(value any) (any, bool) {
	switch typed := value.(type) {
	case map[string]any:
		kept := map[string]any{}
		for key, field := range typed {
			if prunedField, isFilled := withoutEmptyFields(field); isFilled {
				kept[key] = prunedField
			}
		}

		return kept, len(kept) > 0
	case []any:
		kept := make([]any, 0, len(typed))
		for _, element := range typed {
			prunedElement, _ := withoutEmptyFields(element)
			kept = append(kept, prunedElement)
		}

		return kept, len(kept) > 0
	case json.Number:
		return typed, typed.String() != "0"
	case string:
		return typed, typed != "" && typed != "0" && typed != "0001-01-01T00:00:00Z"
	case bool:
		return typed, typed
	default:
		return typed, typed != nil
	}
}

func (journal *botJournal) strategyBots(controller *gomock.Controller) *strategybot.MockStrategyBotRepository {
	repository := strategybot.NewMockStrategyBotRepository(controller)
	calls := repository.EXPECT()
	calls.Save(gomock.Any(), gomock.Any()).DoAndReturn(
		func(executionContext context.Context, bot strategybot.StrategyBot) (strategybot.StrategyBot, error) {
			if failure := journal.step(executionContext, "save bot", journalJSON(bot)); failure != nil {
				return strategybot.StrategyBot{}, failure
			}
			bot.ID, bot.CreatedAt = journalBotID, at(1, 0)
			bot.TradingStrategy = tradingstrategy.TradingStrategy{ID: bot.TradingStrategyID, Name: journal.strategy.Name}
			journal.stored = &bot

			return journal.copyOfStored(), nil
		}).AnyTimes()
	calls.FindOne(gomock.Any(), gomock.Any()).DoAndReturn(
		func(executionContext context.Context, id uint) (strategybot.StrategyBot, error) {
			if failure := journal.step(executionContext, "read bot", fmt.Sprint(id)); failure != nil {
				return strategybot.StrategyBot{}, failure
			}

			return journal.findBot(id)
		}).AnyTimes()
	calls.FindOneLocked(gomock.Any(), gomock.Any()).DoAndReturn(
		func(executionContext context.Context, id uint) (strategybot.StrategyBot, error) {
			if failure := journal.step(executionContext, "lock bot", fmt.Sprint(id)); failure != nil {
				return strategybot.StrategyBot{}, failure
			}
			if journal.meanwhile != nil && journal.stored != nil {
				changed := journal.copyOfStored()
				journal.meanwhile(&changed)
				journal.stored = &changed
			}

			return journal.findBot(id)
		}).AnyTimes()
	calls.FindAllByOwner(gomock.Any(), gomock.Any()).DoAndReturn(
		func(executionContext context.Context, ownerID uint) ([]strategybot.StrategyBot, error) {
			return journal.others, journal.step(executionContext, "list bots of owner", fmt.Sprint(ownerID))
		}).AnyTimes()
	calls.FindAllByTradingStrategy(gomock.Any(), gomock.Any()).DoAndReturn(
		func(executionContext context.Context, id uint) ([]strategybot.StrategyBot, error) {
			return journal.others, journal.step(executionContext, "list bots following strategy", fmt.Sprint(id))
		}).AnyTimes()
	calls.FindAllByStrategyScript(gomock.Any(), gomock.Any()).DoAndReturn(
		func(executionContext context.Context, id uint) ([]strategybot.StrategyBot, error) {
			return journal.others, journal.step(executionContext, "list bots running script", fmt.Sprint(id))
		}).AnyTimes()
	calls.Delete(gomock.Any(), gomock.Any()).DoAndReturn(
		func(executionContext context.Context, id uint) error {
			return journal.step(executionContext, "delete bot", fmt.Sprint(id))
		}).AnyTimes()
	calls.UpdateRunState(gomock.Any(), gomock.Any()).DoAndReturn(
		func(executionContext context.Context, bot strategybot.StrategyBot) error {
			if failure := journal.step(executionContext, "write run state", journalJSON(bot)); failure != nil {
				return failure
			}
			journal.stored = &bot

			return nil
		}).AnyTimes()
	calls.CountRunningByOwner(gomock.Any(), gomock.Any()).DoAndReturn(
		func(executionContext context.Context, ownerID uint) (int, error) {
			return journal.runningBotCount, journal.step(executionContext, "count running bots of", fmt.Sprint(ownerID))
		}).AnyTimes()
	calls.EnableAutoOrder(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(executionContext context.Context, id uint, ownerID uint, configuredAt time.Time) error {
			return journal.step(executionContext, "switch auto order on",
				fmt.Sprintf("bot %d owner %d key of %s", id, ownerID, configuredAt.Format(time.RFC3339)))
		}).AnyTimes()
	calls.DisableAutoOrder(gomock.Any(), gomock.Any()).DoAndReturn(
		func(executionContext context.Context, id uint) error {
			return journal.step(executionContext, "switch auto order off", fmt.Sprint(id))
		}).AnyTimes()
	calls.ClaimDue(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(executionContext context.Context, moment time.Time, limit int, claimant string, until time.Time) ([]strategybot.StrategyBot, error) {
			failure := journal.step(executionContext, "claim due bots",
				fmt.Sprintf("at %s limit %d by %s until %s", journalTime(moment), limit, claimant, journalTime(until)))
			if failure != nil || journal.stored == nil {
				return nil, failure
			}

			return []strategybot.StrategyBot{journal.copyOfStored()}, nil
		}).AnyTimes()
	calls.ClaimOne(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(executionContext context.Context, id uint, claimant string, moment time.Time, until time.Time) (bool, error) {
			return !journal.claimedElsewhere, journal.step(executionContext, "claim bot",
				fmt.Sprintf("%d by %s at %s until %s", id, claimant, journalTime(moment), journalTime(until)))
		}).AnyTimes()
	calls.ReleaseRoundClaim(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(executionContext context.Context, id uint, claimant string) error {
			return journal.step(executionContext, "free claim", fmt.Sprintf("%d of %s", id, claimant))
		}).AnyTimes()
	calls.ForgetSentSignal(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(executionContext context.Context, id uint, symbol string, roundDueAt time.Time) error {
			return journal.step(executionContext, "forget sent signal", fmt.Sprintf("%d %s %s", id, symbol, journalTime(roundDueAt)))
		}).AnyTimes()

	return repository
}

func journalTime(moment time.Time) string {
	return moment.Format("15:04:05.000")
}

// timeLeft is how long a step may still take, exact because the journal is kept in a bubble with a clock of its own.
func timeLeft(executionContext context.Context) string {
	deadline, hasDeadline := executionContext.Deadline()
	if !hasDeadline {
		return "no deadline"
	}

	return time.Until(deadline).String() + " left"
}

func (journal *botJournal) transactions(controller *gomock.Controller) *strategybot.MockTransactionRepository {
	repository := strategybot.NewMockTransactionRepository(controller)
	repository.EXPECT().Atomically(gomock.Any(), gomock.Any()).DoAndReturn(
		func(executionContext context.Context, work func(context.Context) error) error {
			journal.writeDown("begin, %s, context error %v", timeLeft(executionContext), executionContext.Err())
			before := journal.stored
			workError := work(context.WithValue(executionContext, journalTransaction{}, true))
			if workError == nil {
				workError = journal.failures["commit"]
			}
			if workError != nil {
				journal.stored = before
				journal.writeDown("roll back: %v", workError)

				return workError
			}
			journal.writeDown("commit")

			return nil
		}).AnyTimes()

	return repository
}

func (journal *botJournal) runRecordBook(controller *gomock.Controller) *strategybot.MockStrategyBotRunRecordRepository {
	repository := strategybot.NewMockStrategyBotRunRecordRepository(controller)
	repository.EXPECT().Append(gomock.Any(), gomock.Any()).DoAndReturn(
		func(executionContext context.Context, record strategybot.StrategyBotRunRecordWriteDto) (int, error) {
			failure := journal.step(executionContext, "append run record", journalJSON(record))
			if failure == nil {
				failure = journal.failures["append run record of "+record.Symbol]
			}
			if failure != nil {
				return 0, failure
			}
			journal.runNumber++

			return journal.runNumber, nil
		}).AnyTimes()
	repository.EXPECT().FindLatestByBot(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(executionContext context.Context, id uint, symbol string) ([]strategybot.StrategyBotRunRecord, error) {
			return journal.runRecords, journal.step(executionContext, "list run records", fmt.Sprintf("%d %q", id, symbol))
		}).AnyTimes()

	return repository
}

func (journal *botJournal) autoOrderQueue(controller *gomock.Controller) *autoorder.MockContractAutoOrderRepository {
	repository := autoorder.NewMockContractAutoOrderRepository(controller)
	repository.EXPECT().Enqueue(gomock.Any(), gomock.Any()).DoAndReturn(
		func(executionContext context.Context, order autoorder.ContractAutoOrder) error {
			return journal.step(executionContext, "queue auto order", journalJSON(order))
		}).AnyTimes()
	repository.EXPECT().ExistsUnsettled(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(executionContext context.Context, id uint, symbol string) (bool, error) {
			return journal.unsettled[symbol], journal.step(executionContext, "ask for unsettled orders", fmt.Sprintf("%d %s", id, symbol))
		}).AnyTimes()
	repository.EXPECT().ExistsOutstandingEntry(gomock.Any(), gomock.Any()).DoAndReturn(
		func(executionContext context.Context, id uint) (bool, error) {
			return journal.entryOutstanding, journal.step(executionContext, "ask for an outstanding entry", fmt.Sprint(id))
		}).AnyTimes()
	repository.EXPECT().FindByBotRunNumbers(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(executionContext context.Context, id uint, runNumbers []int) ([]autoorder.ContractAutoOrder, error) {
			return journal.autoOrders, journal.step(executionContext, "read auto orders of runs", fmt.Sprintf("%d %v", id, runNumbers))
		}).AnyTimes()

	return repository
}

func (journal *botJournal) messageQueue(controller *gomock.Controller) *pendingmessage.MockPendingMessageRepository {
	repository := pendingmessage.NewMockPendingMessageRepository(controller)
	repository.EXPECT().Enqueue(gomock.Any(), gomock.Any()).DoAndReturn(
		func(executionContext context.Context, message pendingmessage.PendingMessage) error {
			return journal.step(executionContext, "queue "+message.Kind+" message", journalJSON(message))
		}).AnyTimes()

	return repository
}

// answerFor runs one source's script over the candles of one symbol.
func (journal *botJournal) answerFor(
	executionContext context.Context, symbol string, script string, candles any,
) (map[string]indicator.IndicatorValueVo, error) {
	journal.writeSource(symbol, "run %q over %s, %s", script, journalJSON(candles), timeLeft(executionContext))
	if journal.hangingScripts {
		<-executionContext.Done()

		return nil, executionContext.Err()
	}
	if failure, fails := journal.scriptFailures[symbol+" "+script]; fails {
		return nil, failure
	}
	signals := journal.signals[symbol]
	signal := signals[0]
	if script == scriptOfStrategyScript(10) {
		signal = signals[1]
	}

	return map[string]indicator.IndicatorValueVo{position.SignalIndicatorKey: {Signal: signal}}, nil
}

func (journal *botJournal) scriptStorage(controller *gomock.Controller) *strategyscript.StrategyScriptAccessUseCase {
	scripts := strategyscript.NewMockStrategyScriptRepository(controller)
	scripts.EXPECT().FindOne(gomock.Any(), gomock.Any()).DoAndReturn(
		func(executionContext context.Context, id uint) (strategyscript.StrategyScript, error) {
			if failure := journal.step(executionContext, "read script", fmt.Sprintf("%d, %s", id, timeLeft(executionContext))); failure != nil {
				return strategyscript.StrategyScript{}, failure
			}
			script, isStored := journal.scripts[id]
			if !isStored {
				return strategyscript.StrategyScript{}, strategyscript.StrategyScriptNotFound(id)
			}

			return script, nil
		}).AnyTimes()

	return strategyscript.NewStrategyScriptAccessUseCase(scripts, strategyscript.NewMockPublishedStrategyScriptRepository(controller))
}

func (journal *botJournal) strategies(controller *gomock.Controller) *tradingstrategy.TradingStrategyUseCase {
	strategies := tradingstrategy.NewMockTradingStrategyRepository(controller)
	strategies.EXPECT().FindOne(gomock.Any(), gomock.Any()).DoAndReturn(
		func(executionContext context.Context, id uint) (tradingstrategy.TradingStrategy, error) {
			if failure := journal.step(executionContext, "read strategy", fmt.Sprint(id)); failure != nil {
				return tradingstrategy.TradingStrategy{}, failure
			}

			return journal.strategy, nil
		}).AnyTimes()

	return tradingstrategy.NewTradingStrategyUseCase(strategies, nil, nil)
}

func (journal *botJournal) spotMarket(controller *gomock.Controller, deps *strategybot.Deps) {
	kCandles := kcandle.NewMockKCandleRepository(controller)
	summaryDays := kcandle.NewMockKCandleSummaryDayRepository(controller)
	for symbol, closePrice := range journalSymbols {
		earlier, later := kCandleAt(at(8, 10), closePrice), kCandleAt(at(9, 10), closePrice)
		earlier.Symbol, later.Symbol = symbol, symbol
		kcandletest.HoldingCandles(kCandles, summaryDays, symbol, []kcandle.KCandle{earlier, later})
	}
	kCandles.EXPECT().FindLatest(gomock.Any(), gomock.Any(), 1).DoAndReturn(
		func(_ context.Context, symbol string, _ int) ([]kcandle.KCandle, error) {
			journal.writeAside(symbol, "read newest candle")
			if failure := journal.failures["read newest candle of "+symbol]; failure != nil {
				return nil, failure
			}
			openTime, hasCandle := journal.newestCandles[symbol]
			if !hasCandle {
				return nil, nil
			}
			newest := kCandleAt(openTime, journalSymbols[symbol])
			newest.Symbol = symbol

			return []kcandle.KCandle{newest}, nil
		}).AnyTimes()
	tradingSymbols := tradingsymbol.NewMockTradingSymbolRepository(controller)
	tradingSymbols.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).
		Return(tradingsymbol.TradingSymbol{Market: string(market.MarketCrypto)}, true, nil).AnyTimes()
	scripts := indicator.NewMockIndicatorScriptProxy(controller)
	scripts.EXPECT().Execute(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(executionContext context.Context, script string, _ strategyscript.IndicatorResultTypeDomain,
			candles []kcandle.KCandleVo, _ strategyscript.StrategyScriptParametersDomain,
		) (map[string]indicator.IndicatorValueVo, error) {
			return journal.answerFor(executionContext, candles[0].Symbol, script, candles)
		}).AnyTimes()

	deps.TradingSymbols, deps.KCandles, deps.KCandleSummaryDays, deps.SpotScripts = tradingSymbols, kCandles, summaryDays, scripts
	deps.KCandleUseCase = kcandle.NewKCandleUseCase(
		kCandles, summaryDays, tradingSymbols, tradingSymbols, deps.Now, deps.Markets, queryMaxResults, nil)
}

func (journal *botJournal) contractMarket(
	controller *gomock.Controller, deps *strategybot.Deps, contractSymbols *tradingsymbol.MockContractTradingSymbolRepository,
	fundingRates *contractmarketdata.MockContractFundingRateSettlementRepository,
) {
	kCandles := contractkcandle.NewMockKCandleContractRepository(controller)
	summaryDays := contractkcandle.NewMockKCandleContractSummaryDayRepository(controller)
	candleAt := func(symbol string, openTime time.Time) contractkcandle.KCandleContract {
		candle := contractkcandletest.StoredAt(openTime)[0]
		candle.Symbol, candle.Close = symbol, decimal.RequireFromString(journalSymbols[symbol])

		return candle
	}
	for symbol := range journalSymbols {
		contractkcandletest.HoldingCandles(kCandles, summaryDays, symbol,
			[]contractkcandle.KCandleContract{candleAt(symbol, at(8, 10)), candleAt(symbol, at(9, 10))})
	}
	kCandles.EXPECT().FindLatest(gomock.Any(), gomock.Any(), 1).DoAndReturn(
		func(_ context.Context, symbol string, _ int) ([]contractkcandle.KCandleContract, error) {
			journal.writeAside(symbol, "read newest contract candle")
			if failure := journal.failures["read newest candle of "+symbol]; failure != nil {
				return nil, failure
			}
			openTime, hasCandle := journal.newestCandles[symbol]
			if !hasCandle {
				return nil, nil
			}

			return []contractkcandle.KCandleContract{candleAt(symbol, openTime)}, nil
		}).AnyTimes()
	fundingRates.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	fundingRates.EXPECT().FindLatestBefore(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(contractmarketdata.ContractFundingRateSettlement{}, false, nil).AnyTimes()
	statistics := contractmarketdata.NewMockContractPositionStatisticRepository(controller)
	statistics.EXPECT().FindStatisticTimesInRange(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	statistics.EXPECT().FindAtTimes(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	scripts := indicator.NewMockContractIndicatorScriptProxy(controller)
	scripts.EXPECT().Execute(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(executionContext context.Context, script string, _ strategyscript.IndicatorResultTypeDomain,
			candles []contractkcandle.ContractKCandleVo, _ strategyscript.StrategyScriptParametersDomain,
		) (map[string]indicator.IndicatorValueVo, error) {
			return journal.answerFor(executionContext, candles[0].Symbol, script, candles)
		}).AnyTimes()

	deps.ContractKCandles, deps.ContractKCandleSummaryDays, deps.ContractScripts = kCandles, summaryDays, scripts
	deps.ContractFundingRateSettlements, deps.ContractPositionStatistics = fundingRates, statistics
	deps.ContractOrderFlow = contractorderflowtest.NoOrderFlow(journal.t)
	deps.ContractKCandleUseCase = contractkcandle.NewKCandleContractUseCase(
		kCandles, summaryDays, contractSymbols, deps.Now, deps.Markets, queryMaxResults, nil)
}

// opensTheFeature builds the feature around what the journal holds by now, and registers its routes.
func (journal *botJournal) opensTheFeature() {
	controller := gomock.NewController(journal.t)
	contractSymbols := tradingsymbol.NewMockContractTradingSymbolRepository(controller)
	contractSymbols.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, symbol string) (tradingsymbol.ContractTradingSymbol, bool, error) {
			journal.writeAside(symbol, "read contract")
			contract, isRegistered := journal.contracts[symbol]

			return contract, isRegistered, journal.failures["read contract of "+symbol]
		}).AnyTimes()
	marginTiers := contractmarketdata.NewMockContractMaintenanceMarginTierRepository(controller)
	marginTiers.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, symbol string) ([]contractmarketdata.ContractMaintenanceMarginTier, error) {
			journal.writeAside(symbol, "read margin tiers")

			return journal.tiers[symbol], journal.failures["read margin tiers of "+symbol]
		}).AnyTimes()
	fundingRates := contractmarketdata.NewMockContractFundingRateSettlementRepository(controller)
	fundingRates.EXPECT().FindLatest(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, symbol string) (contractmarketdata.ContractFundingRateSettlement, bool, error) {
			journal.writeAside(symbol, "read funding rate")
			rate, isSettled := journal.fundingRates[symbol]
			if !isSettled {
				return contractmarketdata.ContractFundingRateSettlement{}, false, journal.failures["read funding rate of "+symbol]
			}

			return contractmarketdata.ContractFundingRateSettlement{Symbol: symbol, FundingRate: decimal.RequireFromString(rate)},
				true, journal.failures["read funding rate of "+symbol]
		}).AnyTimes()
	deliveries := telegramdelivery.NewMockTelegramDeliveryRepository(controller)
	deliveries.EXPECT().FindOneByUser(gomock.Any(), gomock.Any()).DoAndReturn(
		func(executionContext context.Context, userID uint) (telegramdelivery.TelegramDelivery, error) {
			failure := journal.step(executionContext, "read delivery setting", fmt.Sprint(userID))
			if failure == nil && !journal.hasDelivery {
				failure = telegramdelivery.ErrTelegramDeliveryNotConfigured
			}

			return telegramdelivery.TelegramDelivery{UserID: userID}, failure
		}).AnyTimes()
	tradingKeys := binancetradingkey.NewMockBinanceTradingKeyRepository(controller)
	tradingKeys.EXPECT().FindOneByUser(gomock.Any(), gomock.Any()).DoAndReturn(
		func(executionContext context.Context, userID uint) (binancetradingkey.BinanceTradingKey, error) {
			if failure := journal.step(executionContext, "read trading key", fmt.Sprint(userID)); failure != nil {
				return binancetradingkey.BinanceTradingKey{}, failure
			}
			if journal.tradingKey == nil {
				return binancetradingkey.BinanceTradingKey{}, binancetradingkey.ErrBinanceTradingKeyNotConfigured
			}

			return *journal.tradingKey, nil
		}).AnyTimes()
	journalLinks := strategybot.NewMockJournalLinkOfferer(controller)
	journalLinks.EXPECT().OfferJournalLink(gomock.Any()).DoAndReturn(
		func(round strategybot.StrategyBotRoundDto) strategybot.StrategyBotRoundDto {
			journal.writeAside(round.Symbol, "offer journal link for %s", journalJSON(round))
			if journal.failures["offer journal link"] == nil {
				round.JournalLinkIdentifier = "link-of-" + round.Symbol
				round.JournalLinkUrl = "https://app.example.com/new?journalLink=link-of-" + round.Symbol
			}

			return round
		}).AnyTimes()

	messages := journal.messageQueue(controller)
	bots, transactions := journal.strategyBots(controller), journal.transactions(controller)
	runRecords, autoOrders := journal.runRecordBook(controller), journal.autoOrderQueue(controller)
	access := strategybot.NewStrategyBotAccessUseCase(bots, transactions)
	journal.questions = access
	service := strategybot.NewStrategyBotService(
		access,
		bots,
		runRecords,
		contractSymbols,
		marginTiers,
		autoOrders,
		transactions,
		journal.now)

	deps := strategybot.Deps{
		Access: access, Service: service,
		Bots: bots, RunRecords: runRecords, MessageQueue: messages, AutoOrders: autoOrders, Transactions: transactions,
		Scripts: journal.scriptStorage(controller), Strategies: journal.strategies(controller), JournalLinks: journalLinks,
		TelegramDelivery:       telegramdelivery.NewTelegramDeliveryUseCase(deliveries, nil, nil),
		TradingKeys:            binancetradingkey.NewBinanceTradingKeyUseCase(tradingKeys, nil, nil),
		PendingMessages:        pendingmessage.NewPendingMessageUseCase(messages, nil, nil, nil, journal.now, thisReplicaName, time.Minute, 8),
		ContractTradingSymbols: contractSymbols, ContractMaintenanceMarginTiers: marginTiers,
		Now:            journal.now,
		Markets:        market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}),
		MaxCandleCount: queryMaxResults,
		ReplicaName:    thisReplicaName, MaxConcurrentRounds: journal.maximumRounds, RoundTimeout: journal.roundTimeout,
		RequiresSignIn: testsupport.DoorOpenFor(journal.t, journalOwnerID), RequiresWebSignIn: testsupport.DoorOpenFor(journal.t, journalOwnerID),
	}
	journal.spotMarket(controller, &deps)
	journal.contractMarket(controller, &deps, contractSymbols, fundingRates)

	gin.SetMode(gin.TestMode)
	journal.engine = gin.New()
	journal.rounds = strategybot.Register(journal.engine, deps).Rounds
}

// scan runs one scan for due bots.
func (journal *botJournal) scan() {
	journal.sideBySide = true
	roundsRun, scanError := journal.rounds.RunDueRounds(journal.t.Context())
	journal.writeDown("scan answers %d, %v", roundsRun, scanError)
	journal.sideBySide = false
}

// send sends one request as the bot's owner.
func (journal *botJournal) send(method string, path string, body string) {
	journal.sideBySide = strings.HasSuffix(path, "/runs") && method == "POST"
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Authorization", testsupport.SignedInProof)
	recorder := httptest.NewRecorder()
	journal.engine.ServeHTTP(recorder, request)
	journal.writeDown("%s %s answers %d %s", method, path, recorder.Code, strings.TrimSpace(recorder.Body.String()))
	journal.sideBySide = false
}

// keptJournal plays one case in a bubble whose clock moves only when everything waits, and gives everything written down.
func keptJournal(t *testing.T, arrange func(journal *botJournal), act func(journal *botJournal)) string {
	t.Helper()
	written := ""
	synctest.Test(t, func(t *testing.T) {
		journal := newBotJournal(t)
		arrange(journal)
		journal.opensTheFeature()

		flags, writer := log.Flags(), log.Writer()
		log.SetFlags(0)
		log.SetOutput(journal)
		defer func() {
			log.SetFlags(flags)
			log.SetOutput(writer)
		}()
		act(journal)

		require.Empty(t, journal.asides)
		journal.writeDown("the clock was read %d times", journal.clockReads)
		written = strings.Join(journal.lines, "\n")
	})

	return written
}
