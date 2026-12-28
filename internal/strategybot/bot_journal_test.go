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
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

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
func (b *botJournal) holds(bot strategybot.StrategyBot) {
	b.stored = &bot
	b.strategy.MarketDataKind = bot.MarketDataKind
	for id, script := range b.scripts {
		script.MarketDataKind = bot.MarketDataKind
		b.scripts[id] = script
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

func (b *botJournal) now() time.Time {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	b.clockReads++

	// Every read is a moment of its own, so a value read twice instead of once is seen.
	return journalNow.Add(time.Duration(b.clockReads) * time.Millisecond)
}

func (b *botJournal) writeDown(format string, values ...any) {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	b.gatherAsides()
	b.lines = append(b.lines, fmt.Sprintf(format, values...))
}

// writeAside writes down what one symbol of a round asked; outside a round it is written like anything else.
func (b *botJournal) writeAside(symbol string, format string, values ...any) {
	if !b.sideBySide {
		b.writeDown(symbol+": "+format, values...)

		return
	}
	b.mutex.Lock()
	defer b.mutex.Unlock()
	b.gatherSources(symbol)
	b.asides[symbol] = append(b.asides[symbol], fmt.Sprintf(format, values...))
}

// writeSource writes down one source of a symbol, whose sources are asked at the same time too.
func (b *botJournal) writeSource(symbol string, format string, values ...any) {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	b.sourceAsides[symbol] = append(b.sourceAsides[symbol], fmt.Sprintf(format, values...))
}

func (b *botJournal) gatherSources(symbol string) {
	slices.Sort(b.sourceAsides[symbol])
	b.asides[symbol] = append(b.asides[symbol], b.sourceAsides[symbol]...)
	delete(b.sourceAsides, symbol)
}

func (b *botJournal) gatherAsides() {
	for symbol := range journalSymbols {
		b.gatherSources(symbol)
	}
	for _, symbol := range slices.Sorted(maps.Keys(b.asides)) {
		for _, line := range b.asides[symbol] {
			b.lines = append(b.lines, symbol+": "+line)
		}
	}
	b.asides = map[string][]string{}
}

// Write takes the program's log, so each line of it stands where it was written.
func (b *botJournal) Write(logged []byte) (int, error) {
	text := strings.TrimRight(string(logged), "\n")
	for symbol := range journalSymbols {
		if strings.Contains(text, " on "+symbol+":") {
			b.writeAside(symbol, "log: %s", text)

			return len(logged), nil
		}
	}
	b.writeDown("log: %s", text)

	return len(logged), nil
}

// step writes a storage step down, says whether it stands in a transaction, and gives its failure.
func (b *botJournal) step(stepContext context.Context, name string, details string) error {
	inside := "alone"
	if isInside, isMarked := stepContext.Value(journalTransaction{}).(bool); isMarked && isInside {
		inside = "together"
	}
	b.writeDown("%s: %s", inside, strings.TrimSpace(name+" "+details))
	if failure, fails := b.failures[inside+" "+name]; fails {
		return failure
	}

	return b.failures[name]
}

func (b *botJournal) copyOfStored() strategybot.StrategyBot {
	bot := *b.stored
	bot.WatchedSymbols = slices.Clone(bot.WatchedSymbols)

	return bot
}

func (b *botJournal) findBot(id uint) (strategybot.StrategyBot, error) {
	if b.stored == nil || b.stored.ID != id {
		return strategybot.StrategyBot{}, strategybot.StrategyBotNotFound(id)
	}

	return b.copyOfStored(), nil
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

func (b *botJournal) strategyBots() *strategybot.MockStrategyBotRepository {
	repository := strategybot.NewMockStrategyBotRepository(b.t)
	calls := repository.EXPECT()
	calls.Save(mock.Anything, mock.Anything).RunAndReturn(
		func(executionContext context.Context, bot strategybot.StrategyBot) (strategybot.StrategyBot, error) {
			if failure := b.step(executionContext, "save bot", journalJSON(bot)); failure != nil {
				return strategybot.StrategyBot{}, failure
			}
			bot.ID, bot.CreatedAt = journalBotID, at(1, 0)
			bot.TradingStrategy = tradingstrategy.TradingStrategy{ID: bot.TradingStrategyID, Name: b.strategy.Name}
			b.stored = &bot

			return b.copyOfStored(), nil
		}).Maybe()
	calls.FindByID(mock.Anything, mock.Anything).RunAndReturn(
		func(executionContext context.Context, id uint) (strategybot.StrategyBot, error) {
			if failure := b.step(executionContext, "read bot", fmt.Sprint(id)); failure != nil {
				return strategybot.StrategyBot{}, failure
			}

			return b.findBot(id)
		}).Maybe()
	calls.FindByIDLocked(mock.Anything, mock.Anything).RunAndReturn(
		func(executionContext context.Context, id uint) (strategybot.StrategyBot, error) {
			if failure := b.step(executionContext, "lock bot", fmt.Sprint(id)); failure != nil {
				return strategybot.StrategyBot{}, failure
			}
			if b.meanwhile != nil && b.stored != nil {
				changed := b.copyOfStored()
				b.meanwhile(&changed)
				b.stored = &changed
			}

			return b.findBot(id)
		}).Maybe()
	calls.ListByOwner(mock.Anything, mock.Anything).RunAndReturn(
		func(executionContext context.Context, ownerID uint) ([]strategybot.StrategyBot, error) {
			return b.others, b.step(executionContext, "list bots of owner", fmt.Sprint(ownerID))
		}).Maybe()
	calls.ListByTradingStrategy(mock.Anything, mock.Anything).RunAndReturn(
		func(executionContext context.Context, id uint) ([]strategybot.StrategyBot, error) {
			return b.others, b.step(executionContext, "list bots following strategy", fmt.Sprint(id))
		}).Maybe()
	calls.ListByStrategyScript(mock.Anything, mock.Anything).RunAndReturn(
		func(executionContext context.Context, id uint) ([]strategybot.StrategyBot, error) {
			return b.others, b.step(executionContext, "list bots running script", fmt.Sprint(id))
		}).Maybe()
	calls.Delete(mock.Anything, mock.Anything).RunAndReturn(
		func(executionContext context.Context, id uint) error {
			return b.step(executionContext, "delete bot", fmt.Sprint(id))
		}).Maybe()
	calls.UpdateRunState(mock.Anything, mock.Anything).RunAndReturn(
		func(executionContext context.Context, bot strategybot.StrategyBot) error {
			if failure := b.step(executionContext, "write run state", journalJSON(bot)); failure != nil {
				return failure
			}
			b.stored = &bot

			return nil
		}).Maybe()
	calls.CountRunningByOwner(mock.Anything, mock.Anything).RunAndReturn(
		func(executionContext context.Context, ownerID uint) (int, error) {
			return b.runningBotCount, b.step(executionContext, "count running bots of", fmt.Sprint(ownerID))
		}).Maybe()
	calls.EnableAutoOrder(mock.Anything, mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(executionContext context.Context, id uint, ownerID uint, configuredAt time.Time) error {
			return b.step(executionContext, "switch auto order on",
				fmt.Sprintf("bot %d owner %d key of %s", id, ownerID, configuredAt.Format(time.RFC3339)))
		}).Maybe()
	calls.DisableAutoOrder(mock.Anything, mock.Anything).RunAndReturn(
		func(executionContext context.Context, id uint) error {
			return b.step(executionContext, "switch auto order off", fmt.Sprint(id))
		}).Maybe()
	calls.ClaimDue(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(executionContext context.Context, moment time.Time, limit int, claimant string, until time.Time) ([]strategybot.StrategyBot, error) {
			failure := b.step(executionContext, "claim due bots",
				fmt.Sprintf("at %s limit %d by %s until %s", journalTime(moment), limit, claimant, journalTime(until)))
			if failure != nil || b.stored == nil {
				return nil, failure
			}

			return []strategybot.StrategyBot{b.copyOfStored()}, nil
		}).Maybe()
	calls.ClaimOne(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(executionContext context.Context, id uint, claimant string, moment time.Time, until time.Time) (bool, error) {
			return !b.claimedElsewhere, b.step(executionContext, "claim bot",
				fmt.Sprintf("%d by %s at %s until %s", id, claimant, journalTime(moment), journalTime(until)))
		}).Maybe()
	calls.ReleaseRoundClaim(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(executionContext context.Context, id uint, claimant string) error {
			return b.step(executionContext, "free claim", fmt.Sprintf("%d of %s", id, claimant))
		}).Maybe()
	calls.ForgetSentSignal(mock.Anything, mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(executionContext context.Context, id uint, symbol string, roundDueAt time.Time) error {
			return b.step(executionContext, "forget sent signal", fmt.Sprintf("%d %s %s", id, symbol, journalTime(roundDueAt)))
		}).Maybe()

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

func (b *botJournal) transactions() *strategybot.MockTransactionRepository {
	repository := strategybot.NewMockTransactionRepository(b.t)
	repository.EXPECT().Atomically(mock.Anything, mock.Anything).RunAndReturn(
		func(executionContext context.Context, work func(context.Context) error) error {
			b.writeDown("begin, %s, context error %v", timeLeft(executionContext), executionContext.Err())
			before := b.stored
			workError := work(context.WithValue(executionContext, journalTransaction{}, true))
			if workError == nil {
				workError = b.failures["commit"]
			}
			if workError != nil {
				b.stored = before
				b.writeDown("roll back: %v", workError)

				return workError
			}
			b.writeDown("commit")

			return nil
		}).Maybe()

	return repository
}

func (b *botJournal) runRecordBook() *strategybot.MockStrategyBotRunRecordRepository {
	repository := strategybot.NewMockStrategyBotRunRecordRepository(b.t)
	repository.EXPECT().Append(mock.Anything, mock.Anything).RunAndReturn(
		func(executionContext context.Context, record strategybot.StrategyBotRunRecordWriteDto) (int, error) {
			failure := b.step(executionContext, "append run record", journalJSON(record))
			if failure == nil {
				failure = b.failures["append run record of "+record.Symbol]
			}
			if failure != nil {
				return 0, failure
			}
			b.runNumber++

			return b.runNumber, nil
		}).Maybe()
	repository.EXPECT().ListLatestByBot(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(executionContext context.Context, id uint, symbol string) ([]strategybot.StrategyBotRunRecord, error) {
			return b.runRecords, b.step(executionContext, "list run records", fmt.Sprintf("%d %q", id, symbol))
		}).Maybe()

	return repository
}

func (b *botJournal) autoOrderQueue() *autoorder.MockContractAutoOrderRepository {
	repository := autoorder.NewMockContractAutoOrderRepository(b.t)
	repository.EXPECT().Enqueue(mock.Anything, mock.Anything).RunAndReturn(
		func(executionContext context.Context, order autoorder.ContractAutoOrder) error {
			return b.step(executionContext, "queue auto order", journalJSON(order))
		}).Maybe()
	repository.EXPECT().ExistsUnsettled(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(executionContext context.Context, id uint, symbol string) (bool, error) {
			return b.unsettled[symbol], b.step(executionContext, "ask for unsettled orders", fmt.Sprintf("%d %s", id, symbol))
		}).Maybe()
	repository.EXPECT().ExistsOutstandingEntry(mock.Anything, mock.Anything).RunAndReturn(
		func(executionContext context.Context, id uint) (bool, error) {
			return b.entryOutstanding, b.step(executionContext, "ask for an outstanding entry", fmt.Sprint(id))
		}).Maybe()
	repository.EXPECT().ListByBotRunNumbers(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(executionContext context.Context, id uint, runNumbers []int) ([]autoorder.ContractAutoOrder, error) {
			return b.autoOrders, b.step(executionContext, "read auto orders of runs", fmt.Sprintf("%d %v", id, runNumbers))
		}).Maybe()

	return repository
}

func (b *botJournal) messageQueue() *pendingmessage.MockPendingMessageRepository {
	repository := pendingmessage.NewMockPendingMessageRepository(b.t)
	repository.EXPECT().Enqueue(mock.Anything, mock.Anything).RunAndReturn(
		func(executionContext context.Context, message pendingmessage.PendingMessage) error {
			return b.step(executionContext, "queue "+message.Kind+" message", journalJSON(message))
		}).Maybe()

	return repository
}

// answerFor runs one source's script over the candles of one symbol.
func (b *botJournal) answerFor(
	executionContext context.Context, symbol string, script string, candles any,
) (map[string]indicator.IndicatorValueVo, error) {
	b.writeSource(symbol, "run %q over %s, %s", script, journalJSON(candles), timeLeft(executionContext))
	if b.hangingScripts {
		<-executionContext.Done()

		return nil, executionContext.Err()
	}
	if failure, fails := b.scriptFailures[symbol+" "+script]; fails {
		return nil, failure
	}
	signals := b.signals[symbol]
	signal := signals[0]
	if script == scriptOfStrategyScript(10) {
		signal = signals[1]
	}

	return map[string]indicator.IndicatorValueVo{position.SignalIndicatorKey: {Signal: signal}}, nil
}

func (b *botJournal) scriptStorage() *strategyscript.StrategyScriptAccessUseCase {
	scripts := strategyscript.NewMockStrategyScriptRepository(b.t)
	scripts.EXPECT().FindByID(mock.Anything, mock.Anything).RunAndReturn(
		func(executionContext context.Context, id uint) (strategyscript.StrategyScript, error) {
			if failure := b.step(executionContext, "read script", fmt.Sprintf("%d, %s", id, timeLeft(executionContext))); failure != nil {
				return strategyscript.StrategyScript{}, failure
			}
			script, isStored := b.scripts[id]
			if !isStored {
				return strategyscript.StrategyScript{}, strategyscript.StrategyScriptNotFound(id)
			}

			return script, nil
		}).Maybe()

	return strategyscript.NewStrategyScriptAccessUseCase(scripts, strategyscript.NewMockPublishedStrategyScriptRepository(b.t))
}

func (b *botJournal) strategies() *tradingstrategy.TradingStrategyUseCase {
	strategies := tradingstrategy.NewMockTradingStrategyRepository(b.t)
	strategies.EXPECT().FindByID(mock.Anything, mock.Anything).RunAndReturn(
		func(executionContext context.Context, id uint) (tradingstrategy.TradingStrategy, error) {
			if failure := b.step(executionContext, "read strategy", fmt.Sprint(id)); failure != nil {
				return tradingstrategy.TradingStrategy{}, failure
			}

			return b.strategy, nil
		}).Maybe()

	return tradingstrategy.NewTradingStrategyUseCase(strategies, nil, nil)
}

func (b *botJournal) spotMarket(deps *strategybot.Deps) {
	kCandles := kcandle.NewMockKCandleRepository(b.t)
	summaryDays := kcandle.NewMockKCandleSummaryDayRepository(b.t)
	for symbol, closePrice := range journalSymbols {
		earlier, later := kCandleAt(at(8, 10), closePrice), kCandleAt(at(9, 10), closePrice)
		earlier.Symbol, later.Symbol = symbol, symbol
		kcandletest.HoldingCandles(kCandles, summaryDays, symbol, []kcandle.KCandle{earlier, later})
	}
	kCandles.EXPECT().ListLatest(mock.Anything, mock.Anything, 1).RunAndReturn(
		func(_ context.Context, symbol string, _ int) ([]kcandle.KCandle, error) {
			b.writeAside(symbol, "read newest candle")
			if failure := b.failures["read newest candle of "+symbol]; failure != nil {
				return nil, failure
			}
			openTime, hasCandle := b.newestCandles[symbol]
			if !hasCandle {
				return nil, nil
			}
			newest := kCandleAt(openTime, journalSymbols[symbol])
			newest.Symbol = symbol

			return []kcandle.KCandle{newest}, nil
		}).Maybe()
	tradingSymbols := tradingsymbol.NewMockTradingSymbolRepository(b.t)
	tradingSymbols.EXPECT().FindBySymbol(mock.Anything, mock.Anything).
		Return(tradingsymbol.TradingSymbol{Market: string(market.MarketCrypto)}, true, nil).Maybe()
	scripts := indicator.NewMockIndicatorScriptProxy(b.t)
	scripts.EXPECT().Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(executionContext context.Context, script string, _ strategyscript.IndicatorResultTypeDomain,
			candles []kcandle.KCandleVo, _ strategyscript.StrategyScriptParametersDomain,
		) (map[string]indicator.IndicatorValueVo, error) {
			return b.answerFor(executionContext, candles[0].Symbol, script, candles)
		}).Maybe()

	deps.TradingSymbols, deps.KCandles, deps.KCandleSummaryDays, deps.SpotScripts = tradingSymbols, kCandles, summaryDays, scripts
	deps.KCandleUseCase = kcandle.NewKCandleUseCase(
		kCandles, summaryDays, tradingSymbols, tradingSymbols, deps.Now, deps.Markets, queryMaxResults, nil)
}

func (b *botJournal) contractMarket(
	deps *strategybot.Deps, contractSymbols *tradingsymbol.MockContractTradingSymbolRepository,
	fundingRates *contractmarketdata.MockContractFundingRateSettlementRepository,
) {
	kCandles := contractkcandle.NewMockContractKCandleRepository(b.t)
	summaryDays := contractkcandle.NewMockContractKCandleSummaryDayRepository(b.t)
	candleAt := func(symbol string, openTime time.Time) contractkcandle.ContractKCandle {
		candle := contractkcandletest.StoredAt(openTime)[0]
		candle.Symbol, candle.Close = symbol, decimal.RequireFromString(journalSymbols[symbol])

		return candle
	}
	for symbol := range journalSymbols {
		contractkcandletest.HoldingCandles(kCandles, summaryDays, symbol,
			[]contractkcandle.ContractKCandle{candleAt(symbol, at(8, 10)), candleAt(symbol, at(9, 10))})
	}
	kCandles.EXPECT().ListLatest(mock.Anything, mock.Anything, 1).RunAndReturn(
		func(_ context.Context, symbol string, _ int) ([]contractkcandle.ContractKCandle, error) {
			b.writeAside(symbol, "read newest contract candle")
			if failure := b.failures["read newest candle of "+symbol]; failure != nil {
				return nil, failure
			}
			openTime, hasCandle := b.newestCandles[symbol]
			if !hasCandle {
				return nil, nil
			}

			return []contractkcandle.ContractKCandle{candleAt(symbol, openTime)}, nil
		}).Maybe()
	fundingRates.EXPECT().ListInRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Maybe()
	fundingRates.EXPECT().FindLatestBefore(mock.Anything, mock.Anything, mock.Anything).
		Return(contractmarketdata.ContractFundingRateSettlement{}, false, nil).Maybe()
	statistics := contractmarketdata.NewMockContractPositionStatisticRepository(b.t)
	statistics.EXPECT().ListStatisticTimesInRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Maybe()
	statistics.EXPECT().ListAtTimes(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Maybe()
	scripts := indicator.NewMockContractIndicatorScriptProxy(b.t)
	scripts.EXPECT().Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(executionContext context.Context, script string, _ strategyscript.IndicatorResultTypeDomain,
			candles []contractkcandle.ContractKCandleVo, _ strategyscript.StrategyScriptParametersDomain,
		) (map[string]indicator.IndicatorValueVo, error) {
			return b.answerFor(executionContext, candles[0].Symbol, script, candles)
		}).Maybe()

	deps.ContractKCandles, deps.ContractKCandleSummaryDays, deps.ContractScripts = kCandles, summaryDays, scripts
	deps.ContractFundingRateSettlements, deps.ContractPositionStatistics = fundingRates, statistics
	deps.ContractOrderFlow = contractorderflowtest.NoOrderFlow(b.t)
	deps.ContractKCandleUseCase = contractkcandle.NewContractKCandleUseCase(
		kCandles, summaryDays, contractSymbols, deps.Now, deps.Markets, queryMaxResults, nil)
}

// opensTheFeature builds the feature around what the journal holds by now, and registers its routes.
func (b *botJournal) opensTheFeature() {
	contractSymbols := tradingsymbol.NewMockContractTradingSymbolRepository(b.t)
	contractSymbols.EXPECT().FindBySymbol(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, symbol string) (tradingsymbol.ContractTradingSymbol, bool, error) {
			b.writeAside(symbol, "read contract")
			contract, isRegistered := b.contracts[symbol]

			return contract, isRegistered, b.failures["read contract of "+symbol]
		}).Maybe()
	marginTiers := contractmarketdata.NewMockContractMaintenanceMarginTierRepository(b.t)
	marginTiers.EXPECT().ListBySymbol(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, symbol string) ([]contractmarketdata.ContractMaintenanceMarginTier, error) {
			b.writeAside(symbol, "read margin tiers")

			return b.tiers[symbol], b.failures["read margin tiers of "+symbol]
		}).Maybe()
	fundingRates := contractmarketdata.NewMockContractFundingRateSettlementRepository(b.t)
	fundingRates.EXPECT().FindLatest(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, symbol string) (contractmarketdata.ContractFundingRateSettlement, bool, error) {
			b.writeAside(symbol, "read funding rate")
			rate, isSettled := b.fundingRates[symbol]
			if !isSettled {
				return contractmarketdata.ContractFundingRateSettlement{}, false, b.failures["read funding rate of "+symbol]
			}

			return contractmarketdata.ContractFundingRateSettlement{Symbol: symbol, FundingRate: decimal.RequireFromString(rate)},
				true, b.failures["read funding rate of "+symbol]
		}).Maybe()
	deliveries := telegramdelivery.NewMockTelegramDeliveryRepository(b.t)
	deliveries.EXPECT().FindByUser(mock.Anything, mock.Anything).RunAndReturn(
		func(executionContext context.Context, userID uint) (telegramdelivery.TelegramDelivery, error) {
			failure := b.step(executionContext, "read delivery setting", fmt.Sprint(userID))
			if failure == nil && !b.hasDelivery {
				failure = telegramdelivery.ErrTelegramDeliveryNotConfigured
			}

			return telegramdelivery.TelegramDelivery{UserID: userID}, failure
		}).Maybe()
	tradingKeys := binancetradingkey.NewMockBinanceTradingKeyRepository(b.t)
	tradingKeys.EXPECT().FindByUser(mock.Anything, mock.Anything).RunAndReturn(
		func(executionContext context.Context, userID uint) (binancetradingkey.BinanceTradingKey, error) {
			if failure := b.step(executionContext, "read trading key", fmt.Sprint(userID)); failure != nil {
				return binancetradingkey.BinanceTradingKey{}, failure
			}
			if b.tradingKey == nil {
				return binancetradingkey.BinanceTradingKey{}, binancetradingkey.ErrBinanceTradingKeyNotConfigured
			}

			return *b.tradingKey, nil
		}).Maybe()
	journalLinks := strategybot.NewMockJournalLinkOfferer(b.t)
	journalLinks.EXPECT().OfferJournalLink(mock.Anything).RunAndReturn(
		func(round strategybot.StrategyBotRoundDto) strategybot.StrategyBotRoundDto {
			b.writeAside(round.Symbol, "offer journal link for %s", journalJSON(round))
			if b.failures["offer journal link"] == nil {
				round.JournalLinkIdentifier = "link-of-" + round.Symbol
				round.JournalLinkUrl = "https://app.example.com/new?journalLink=link-of-" + round.Symbol
			}

			return round
		}).Maybe()

	messages := b.messageQueue()
	bots, transactions := b.strategyBots(), b.transactions()
	runRecords, autoOrders := b.runRecordBook(), b.autoOrderQueue()
	access := strategybot.NewStrategyBotAccessUseCase(bots, transactions)
	b.questions = access
	deps := strategybot.Deps{
		Access: access,
		Bots:   bots, RunRecords: runRecords, MessageQueue: messages, AutoOrders: autoOrders, Transactions: transactions,
		Scripts: b.scriptStorage(), Strategies: b.strategies(), JournalLinks: journalLinks,
		TelegramDelivery:       telegramdelivery.NewTelegramDeliveryUseCase(deliveries, nil, nil),
		TradingKeys:            binancetradingkey.NewBinanceTradingKeyUseCase(tradingKeys, nil, nil),
		PendingMessages:        pendingmessage.NewPendingMessageUseCase(messages, nil, nil, nil, b.now, thisReplicaName, time.Minute, 8),
		ContractTradingSymbols: contractSymbols, ContractMaintenanceMarginTiers: marginTiers,
		Now:            b.now,
		Markets:        market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}),
		MaxCandleCount: queryMaxResults,
		ReplicaName:    thisReplicaName, MaxConcurrentRounds: b.maximumRounds, RoundTimeout: b.roundTimeout,
		RequiresSignIn: testsupport.DoorOpenFor(b.t, journalOwnerID), RequiresWebSignIn: testsupport.DoorOpenFor(b.t, journalOwnerID),
	}
	b.spotMarket(&deps)
	b.contractMarket(&deps, contractSymbols, fundingRates)

	gin.SetMode(gin.TestMode)
	b.engine = gin.New()
	b.rounds = strategybot.Register(b.engine, deps).Rounds
}

// scan runs one scan for due bots.
func (b *botJournal) scan() {
	b.sideBySide = true
	roundsRun, scanError := b.rounds.RunDueRounds(b.t.Context())
	b.writeDown("scan answers %d, %v", roundsRun, scanError)
	b.sideBySide = false
}

// send sends one request as the bot's owner.
func (b *botJournal) send(method string, path string, body string) {
	b.sideBySide = strings.HasSuffix(path, "/runs") && method == "POST"
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Authorization", testsupport.SignedInProof)
	recorder := httptest.NewRecorder()
	b.engine.ServeHTTP(recorder, request)
	b.writeDown("%s %s answers %d %s", method, path, recorder.Code, strings.TrimSpace(recorder.Body.String()))
	b.sideBySide = false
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
