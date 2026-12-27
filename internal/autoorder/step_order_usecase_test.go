package autoorder

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/binancetradingkey"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

const (
	journalOrderID          = uint(41)
	journalBotID            = uint(3)
	journalOwnerID          = uint(7)
	journalReplica          = "replica-a"
	journalExecutionTimeout = 2 * time.Minute
)

var (
	journalRoundRanAt = time.Date(2026, 10, 4, 6, 30, 0, 0, time.UTC)
	journalCredential = binancetradingkey.TradingKeyCredentialVo{ApiKey: "the-api-key", SecretKey: "the-secret-key"}
	errJournalStorage = errors.New("the database went away")
)

// journalledExecution carries out one order against a venue and a storage that write down everything they are asked, in order.
type journalledExecution struct {
	t       *testing.T
	entries []string
	now     time.Time
	order   ContractAutoOrder
	bot     AutoOrderBotVo
	// answers is how the venue answers a call, by the call's name; a call without one succeeds.
	answers map[string]ContractOrderCallVo
	// found, placed and cancelled are the entry order as each call reports it.
	found        []ContractOrderStateVo
	placed       ContractOrderStateVo
	cancelled    ContractOrderStateVo
	closeFill    ContractOrderFillVo
	held         ContractExchangePositionVo
	isHedgeMode  bool
	verification binancetradingkey.TradingKeyVerificationVo
	laterQueued  bool
	// failures are the storage steps that fail, by name; lostClaim is a write that finds the order held by another replica.
	failures  map[string]error
	lostClaim bool
	// onVenueCall runs inside every call to the venue.
	onVenueCall func(callContext context.Context)
	// onWrite runs inside every write.
	onWrite func(writeContext context.Context)
}

type journalTransaction struct{}

func (journal *journalledExecution) write(format string, values ...any) {
	journal.entries = append(journal.entries, fmt.Sprintf(format, values...))
}

// venue writes a call down and gives its answer.
func (journal *journalledExecution) venue(callContext context.Context, call string, details string) ContractOrderCallVo {
	journal.write("venue: %s", strings.TrimSpace(call+" "+details))
	if journal.onVenueCall != nil {
		journal.onVenueCall(callContext)
	}

	return journal.answers[call]
}

// store writes a storage step down, says so when it stands outside a transaction, and gives its failure.
func (journal *journalledExecution) store(writeContext context.Context, step string, details string) error {
	inside := "alone"
	if marked, isMarked := writeContext.Value(journalTransaction{}).(bool); isMarked && marked {
		inside = "together"
	}
	journal.write("%s: %s", inside, strings.TrimSpace(step+" "+details))
	if journal.onWrite != nil {
		journal.onWrite(writeContext)
	}

	return journal.failures[step]
}

// newJournalledExecution has an order for the target queued by a round at 85000 with a 0.1% tolerance, a bot holding nothing, and a venue that
// has never heard of any order of this one.
func newJournalledExecution(t *testing.T, target string, openQuantity string, stopLoss string, takeProfit string) *journalledExecution {
	entryFillDeadline := journalRoundRanAt.Add(15 * time.Minute)
	order := ContractAutoOrder{
		ID: journalOrderID, StrategyBotID: journalBotID, OwnerUserID: journalOwnerID, Symbol: "BTCUSDT", RunNumber: 52,
		RoundDueAt: journalRoundRanAt, TargetPosition: target, Leverage: decimal.NewFromInt(3),
		StopLossPercentage: decimal.RequireFromString(stopLoss), TakeProfitPercentage: decimal.RequireFromString(takeProfit),
		Status: string(ContractAutoOrderReady), NextAttemptAt: journalRoundRanAt,
		ExpiresAt: journalRoundRanAt.Add(ContractAutoOrderDeadline), CreatedAt: journalRoundRanAt,
		ReferencePrice:                   decimal.NewNullDecimal(decimal.NewFromInt(85000)),
		EntrySlippageTolerancePercentage: decimal.RequireFromString("0.1"), EntryFillDeadline: &entryFillDeadline,
	}
	if openQuantity != "" {
		order.OpenQuantity = decimal.NewNullDecimal(decimal.RequireFromString(openQuantity))
	}

	return &journalledExecution{
		t: t, order: order, now: journalRoundRanAt.Add(10 * time.Second),
		bot: AutoOrderBotVo{ID: journalBotID, OwnerID: journalOwnerID, Name: "合約突破", Symbol: "BTCUSDT", IsRunning: true, AutoOrderEnabled: true},
		answers: map[string]ContractOrderCallVo{
			"find close": {Failure: ContractOrderFailureNotFound},
			"find guard": {Failure: ContractOrderFailureNotFound},
			"find entry": {Failure: ContractOrderFailureNotFound},
		},
		failures: map[string]error{},
	}
}

// botHolds is what the bot opened before, guarded by an earlier order's stop and target.
func (journal *journalledExecution) botHolds(direction position.TargetPositionVo, quantity string) {
	journal.bot.Position = AutoOrderPositionVo{
		Direction: direction, Quantity: decimal.RequireFromString(quantity), StopLossClientID: "gt-ao-30-sl", TakeProfitClientID: "gt-ao-30-tp",
	}
}

// entryRestsAtTheVenue is an order whose entry was placed and written down by an earlier look.
func (journal *journalledExecution) entryRestsAtTheVenue(states ...ContractOrderStateVo) {
	placedAt := journalRoundRanAt.Add(5 * time.Second)
	journal.order.EntryPlacedAt = &placedAt
	journal.order.EntryLimitPrice = decimal.NewNullDecimal(decimal.NewFromInt(85085))
	journal.order.EntryStatus = string(ContractEntryWorking)
	journal.found = states
	delete(journal.answers, "find entry")
}

func journalState(progress ContractOrderProgressVo, executed string, averagePrice string) ContractOrderStateVo {
	return ContractOrderStateVo{
		ExchangeOrderID: "9001", Progress: progress,
		ExecutedQuantity: decimal.RequireFromString(executed), AveragePrice: decimal.RequireFromString(averagePrice),
	}
}

func (journal *journalledExecution) useCase() *ContractAutoOrderExecutionApplication {
	controller := gomock.NewController(journal.t)

	orders := NewMockContractAutoOrderRepository(controller)
	orders.EXPECT().FindDispatchCandidates(gomock.Any(), 200).Return([]ContractAutoOrder{journal.order}, nil).AnyTimes()
	orders.EXPECT().Claim(gomock.Any(), journalOrderID, journalReplica, gomock.Any(), gomock.Any()).
		DoAndReturn(func(writeContext context.Context, _ uint, _ string, moment time.Time, until time.Time) (bool, error) {
			claimError := journal.store(writeContext, "claim", moment.Format(time.TimeOnly)+" to "+until.Format(time.TimeOnly))

			return claimError == nil, claimError
		}).AnyTimes()
	orders.EXPECT().SaveProgress(gomock.Any(), gomock.Any(), journalReplica).
		DoAndReturn(func(writeContext context.Context, order ContractAutoOrder, _ string) (bool, error) {
			details := order.Status
			switch {
			case order.Status == string(ContractAutoOrderReady):
				details += " again at " + order.NextAttemptAt.Format(time.TimeOnly)
			case order.Outcome != "":
				details += strings.TrimRight(" "+order.Outcome+" "+order.Reason, " ")
			}
			saveError := journal.store(writeContext, "save order", details)

			return saveError == nil && !journal.lostClaim, saveError
		}).AnyTimes()
	orders.EXPECT().ExistsUnsettledAfter(gomock.Any(), journalBotID, "BTCUSDT", journalOrderID).
		DoAndReturn(func(context.Context, uint, string, uint) (bool, error) {
			journal.write("look for a later order")

			return journal.laterQueued, journal.failures["look for a later order"]
		}).AnyTimes()

	bots := NewMockAutoOrderBotReader(controller)
	bots.EXPECT().ReadAutoOrderBot(gomock.Any(), journalBotID, "BTCUSDT").
		DoAndReturn(func(context.Context, uint, string) (AutoOrderBotVo, error) {
			journal.write("read bot")

			return journal.bot, journal.failures["read bot"]
		}).AnyTimes()
	symbols := tradingsymbol.NewMockContractTradingSymbolRepository(controller)
	symbols.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
		DoAndReturn(func(context.Context, string) (tradingsymbol.ContractTradingSymbol, bool, error) {
			journal.write("read tick size")

			return tradingsymbol.ContractTradingSymbol{TickSize: decimal.NewNullDecimal(decimal.RequireFromString("0.1"))},
				true, journal.failures["read tick size"]
		}).AnyTimes()
	keys := binancetradingkey.NewMockBinanceTradingKeyRepository(controller)
	keys.EXPECT().FindOneByUser(gomock.Any(), journalOwnerID).
		DoAndReturn(func(context.Context, uint) (binancetradingkey.BinanceTradingKey, error) {
			journal.write("read key")

			return binancetradingkey.BinanceTradingKey{
				SealedApiKey: "sealed-api", SealedSecretKey: "sealed-secret", ContractTradingEnabled: true,
			}, journal.failures["read key"]
		}).AnyTimes()
	seals := binancetradingkey.NewMockSecretSealProxy(controller)
	seals.EXPECT().Unseal("sealed-api").Return("the-api-key", nil).AnyTimes()
	seals.EXPECT().Unseal("sealed-secret").DoAndReturn(func(string) (string, error) {
		return "the-secret-key", journal.failures["unseal"]
	}).AnyTimes()

	positions := NewMockStrategyBotPositionRecorder(controller)
	positions.EXPECT().UpdateAutoOrderPosition(gomock.Any(), journalBotID, "BTCUSDT", gomock.Any()).
		DoAndReturn(func(writeContext context.Context, _ uint, _ string, held AutoOrderPositionVo) error {
			return journal.store(writeContext, "save position",
				fmt.Sprintf("%s %s [%s %s]", held.Direction, held.Quantity, held.StopLossClientID, held.TakeProfitClientID))
		}).AnyTimes()
	switches := NewMockStrategyBotAutoOrderDisabler(controller)
	switches.EXPECT().DisableAutoOrderByOwner(gomock.Any(), journalOwnerID, gomock.Any()).
		DoAndReturn(func(writeContext context.Context, _ uint, kinds []string) error {
			return journal.store(writeContext, "switch off", fmt.Sprintf("%q", kinds))
		}).AnyTimes()
	messages := pendingmessage.NewMockPendingMessageRepository(controller)
	messages.EXPECT().Enqueue(gomock.Any(), gomock.Any()).
		DoAndReturn(func(writeContext context.Context, message pendingmessage.PendingMessage) error {
			return journal.store(writeContext, "queue message", "at "+message.CreatedAt.Format(time.TimeOnly))
		}).AnyTimes()
	transactions := NewMockTransactionRepository(controller)
	transactions.EXPECT().Atomically(gomock.Any(), gomock.Any()).
		DoAndReturn(func(writeContext context.Context, work func(context.Context) error) error {
			workError := work(context.WithValue(writeContext, journalTransaction{}, true))
			if workError != nil {
				journal.write("rolled back")
			}

			return workError
		}).AnyTimes()

	keyChecks := binancetradingkey.NewMockTradingKeyVerificationProxy(controller)
	keyChecks.EXPECT().VerifyTradingKey(gomock.Any(), journalCredential).
		DoAndReturn(func(context.Context, binancetradingkey.TradingKeyCredentialVo) (binancetradingkey.TradingKeyVerificationVo, error) {
			journal.write("venue: verify key")

			return journal.verification, nil
		}).AnyTimes()

	return NewContractAutoOrderExecutionApplication(NewContractAutoOrderService(
		orders, bots, positions, switches, keys, symbols, messages, transactions, seals, journal.contractOrderProxy(controller), keyChecks,
		func() time.Time { return journal.now }, journalReplica, journalExecutionTimeout, 4))
}

func (journal *journalledExecution) contractOrderProxy(controller *gomock.Controller) *MockContractOrderProxy {
	venue := NewMockContractOrderProxy(controller)
	venue.EXPECT().ReadPositionMode(gomock.Any(), journalCredential).
		DoAndReturn(func(callContext context.Context, _ binancetradingkey.TradingKeyCredentialVo) (bool, ContractOrderCallVo) {
			return journal.isHedgeMode, journal.venue(callContext, "read position mode", "")
		}).AnyTimes()
	venue.EXPECT().ReadPosition(gomock.Any(), journalCredential, "BTCUSDT").
		DoAndReturn(func(callContext context.Context, _ binancetradingkey.TradingKeyCredentialVo, _ string) (ContractExchangePositionVo, ContractOrderCallVo) {
			return journal.held, journal.venue(callContext, "read position", "")
		}).AnyTimes()
	venue.EXPECT().PrepareIsolatedLeverage(gomock.Any(), journalCredential, "BTCUSDT", gomock.Any()).
		DoAndReturn(func(callContext context.Context, _ binancetradingkey.TradingKeyCredentialVo, _ string, leverage int) ContractOrderCallVo {
			return journal.venue(callContext, "set leverage", fmt.Sprint(leverage))
		}).AnyTimes()
	venue.EXPECT().FindMarketOrder(gomock.Any(), journalCredential, "BTCUSDT", gomock.Any()).
		DoAndReturn(func(callContext context.Context, _ binancetradingkey.TradingKeyCredentialVo, _ string, clientID string) (ContractOrderFillVo, ContractOrderCallVo) {
			return journal.closeFill, journal.venue(callContext, "find close", clientID)
		}).AnyTimes()
	venue.EXPECT().PlaceMarketOrder(gomock.Any(), journalCredential, gomock.Any()).
		DoAndReturn(func(callContext context.Context, _ binancetradingkey.TradingKeyCredentialVo, order ContractMarketOrderVo) (ContractOrderFillVo, ContractOrderCallVo) {
			return journal.closeFill, journal.venue(callContext, "place close",
				fmt.Sprintf("%s %s %s reduceOnly=%t %s", order.Symbol, order.Side, order.Quantity, order.ReduceOnly, order.ClientOrderID))
		}).AnyTimes()
	venue.EXPECT().FindOrder(gomock.Any(), journalCredential, "BTCUSDT", gomock.Any()).
		DoAndReturn(func(callContext context.Context, _ binancetradingkey.TradingKeyCredentialVo, _ string, clientID string) (ContractOrderStateVo, ContractOrderCallVo) {
			call := journal.venue(callContext, "find entry", clientID)
			if len(journal.found) == 0 {
				return ContractOrderStateVo{}, call
			}
			state := journal.found[0]
			journal.found = journal.found[1:]

			return state, call
		}).AnyTimes()
	venue.EXPECT().PlaceLimitOrder(gomock.Any(), journalCredential, gomock.Any()).
		DoAndReturn(func(callContext context.Context, _ binancetradingkey.TradingKeyCredentialVo, order ContractLimitOrderVo) (ContractOrderStateVo, ContractOrderCallVo) {
			return journal.placed, journal.venue(callContext, "place entry",
				fmt.Sprintf("%s %s %s at %s %s", order.Symbol, order.Side, order.Quantity, order.Price, order.ClientOrderID))
		}).AnyTimes()
	venue.EXPECT().CancelOrder(gomock.Any(), journalCredential, "BTCUSDT", gomock.Any()).
		DoAndReturn(func(callContext context.Context, _ binancetradingkey.TradingKeyCredentialVo, _ string, clientID string) (ContractOrderStateVo, ContractOrderCallVo) {
			return journal.cancelled, journal.venue(callContext, "cancel entry", clientID)
		}).AnyTimes()
	venue.EXPECT().FindProtectiveOrder(gomock.Any(), journalCredential, "BTCUSDT", gomock.Any()).
		DoAndReturn(func(callContext context.Context, _ binancetradingkey.TradingKeyCredentialVo, _ string, clientID string) ContractOrderCallVo {
			return journal.venue(callContext, "find guard", clientID)
		}).AnyTimes()
	venue.EXPECT().PlaceProtectiveOrder(gomock.Any(), journalCredential, gomock.Any()).
		DoAndReturn(func(callContext context.Context, _ binancetradingkey.TradingKeyCredentialVo, order ContractProtectiveOrderVo) ContractOrderCallVo {
			return journal.venue(callContext, "place guard",
				fmt.Sprintf("%s %s %s %s at %s %s", order.Symbol, order.Kind, order.Side, order.Quantity, order.TriggerPrice, order.ClientOrderID))
		}).AnyTimes()
	venue.EXPECT().CancelProtectiveOrder(gomock.Any(), journalCredential, "BTCUSDT", gomock.Any()).
		DoAndReturn(func(callContext context.Context, _ binancetradingkey.TradingKeyCredentialVo, _ string, clientID string) ContractOrderCallVo {
			return journal.venue(callContext, "cancel guard", clientID)
		}).AnyTimes()

	return venue
}

// execute carries the order out and reports how many settled and what was logged, without the time in front.
func (journal *journalledExecution) execute() (int, string) {
	recorded := &bytes.Buffer{}
	previousWriter, previousFlags := log.Writer(), log.Flags()
	log.SetOutput(recorded)
	log.SetFlags(0)
	defer func() {
		log.SetOutput(previousWriter)
		log.SetFlags(previousFlags)
	}()

	settledCount, executeError := journal.useCase().ExecuteDueAutoOrders(journal.t.Context())
	require.NoError(journal.t, executeError)

	return settledCount, recorded.String()
}

// readsFirst are the entries every order that was claimed starts with.
var readsFirst = []string{"alone: claim 06:30:10 to 06:32:10", "read bot", "read tick size", "read key"}

func TestEveryStepOfAnAutoOrderActsAndWritesInItsOrder(t *testing.T) {
	testCases := []struct {
		name     string
		prepare  func(t *testing.T) *journalledExecution
		expected []string
	}{
		{
			name: "a long is opened, written down, recorded, guarded and settled",
			prepare: func(t *testing.T) *journalledExecution {
				journal := newJournalledExecution(t, "long", "0.002", "1.5", "3")
				journal.placed = journalState(ContractOrderFilled, "0.002", "85000")

				return journal
			},
			expected: []string{
				"venue: find entry gt-ao-41-open", "venue: read position mode", "venue: set leverage 3",
				"venue: place entry BTCUSDT BUY 0.002 at 85085 gt-ao-41-open",
				"alone: save order executing",
				"together: save order executing", "together: save position long 0.002 [ ]",
				"venue: find guard gt-ao-41-sl", "venue: place guard BTCUSDT stopLoss SELL 0.002 at 83725 gt-ao-41-sl",
				"venue: find guard gt-ao-41-tp", "venue: place guard BTCUSDT takeProfit SELL 0.002 at 87550 gt-ao-41-tp",
				"together: save order executing", "together: save position long 0.002 [gt-ao-41-sl gt-ao-41-tp]",
				"together: save order settled filled", "together: queue message at 06:30:10",
			},
		},
		{
			name: "a close is sent before its guards come down",
			prepare: func(t *testing.T) *journalledExecution {
				journal := newJournalledExecution(t, "flat", "", "0", "0")
				journal.botHolds(position.TargetPositionLong, "0.002")
				journal.held.LongQuantity = decimal.RequireFromString("0.012")
				journal.closeFill = ContractOrderFillVo{ExecutedQuantity: decimal.RequireFromString("0.002"), AveragePrice: decimal.NewFromInt(84000)}

				return journal
			},
			expected: []string{
				"venue: find close gt-ao-41-close", "venue: read position mode", "venue: read position",
				"venue: place close BTCUSDT SELL 0.002 reduceOnly=true gt-ao-41-close",
				"venue: cancel guard gt-ao-30-sl", "venue: cancel guard gt-ao-30-tp",
				"together: save order executing", "together: save position  0 [ ]",
				"together: save order settled filled", "together: queue message at 06:30:10",
			},
		},
		{
			name: "a close the venue already filled only takes its guards down",
			prepare: func(t *testing.T) *journalledExecution {
				journal := newJournalledExecution(t, "flat", "", "0", "0")
				journal.botHolds(position.TargetPositionShort, "0.002")
				delete(journal.answers, "find close")
				// Neither the brake nor the deadline is asked about: the order is already sent.
				journal.bot.AutoOrderEnabled = false

				return journal
			},
			expected: []string{
				"venue: find close gt-ao-41-close", "venue: cancel guard gt-ao-30-sl", "venue: cancel guard gt-ao-30-tp",
				"together: save order executing", "together: save position  0 [ ]",
				"together: save order settled filled", "together: queue message at 06:30:10",
			},
		},
		{
			name: "a reverse closes and records it before it opens, and asks about the account once",
			prepare: func(t *testing.T) *journalledExecution {
				journal := newJournalledExecution(t, "short", "0.003", "0", "0")
				journal.botHolds(position.TargetPositionLong, "0.002")
				journal.held.LongQuantity = decimal.RequireFromString("0.002")
				journal.placed = journalState(ContractOrderFilled, "0.003", "84000")

				return journal
			},
			expected: []string{
				"venue: find close gt-ao-41-close", "venue: read position mode", "venue: read position",
				"venue: place close BTCUSDT SELL 0.002 reduceOnly=true gt-ao-41-close",
				"venue: cancel guard gt-ao-30-sl", "venue: cancel guard gt-ao-30-tp",
				"together: save order executing", "together: save position  0 [ ]",
				"venue: find entry gt-ao-41-open", "venue: set leverage 3",
				"venue: place entry BTCUSDT SELL 0.003 at 84915 gt-ao-41-open",
				"alone: save order executing",
				"together: save order executing", "together: save position short 0.003 [ ]",
				"together: save order settled filled", "together: queue message at 06:30:10",
			},
		},
		{
			name: "an entry past its window is withdrawn, and what it filled is guarded",
			prepare: func(t *testing.T) *journalledExecution {
				journal := newJournalledExecution(t, "long", "0.002", "1.5", "0")
				journal.entryRestsAtTheVenue(journalState(ContractOrderWorking, "0.001", "85000"))
				journal.now = journalRoundRanAt.Add(15 * time.Minute)
				journal.cancelled = journalState(ContractOrderEnded, "0.001", "85000")

				return journal
			},
			expected: []string{
				"venue: find entry gt-ao-41-open", "look for a later order", "venue: cancel entry gt-ao-41-open",
				"together: save order executing", "together: save position long 0.001 [ ]",
				"venue: find guard gt-ao-41-sl", "venue: place guard BTCUSDT stopLoss SELL 0.001 at 83725 gt-ao-41-sl",
				"together: save order executing", "together: save position long 0.001 [gt-ao-41-sl ]",
				"together: save order settled filled", "together: queue message at 06:45:00",
			},
		},
		{
			name: "an entry within its window waits five seconds",
			prepare: func(t *testing.T) *journalledExecution {
				journal := newJournalledExecution(t, "long", "0.002", "1.5", "0")
				journal.entryRestsAtTheVenue(journalState(ContractOrderWorking, "0", "0"))

				return journal
			},
			expected: []string{
				"venue: find entry gt-ao-41-open", "look for a later order", "alone: save order ready again at 06:30:15",
			},
		},
		{
			name: "an entry gone when it is withdrawn is looked up once more",
			prepare: func(t *testing.T) *journalledExecution {
				journal := newJournalledExecution(t, "long", "0.002", "0", "0")
				journal.entryRestsAtTheVenue(
					journalState(ContractOrderWorking, "0", "0"), journalState(ContractOrderFilled, "0.002", "85000"))
				journal.laterQueued = true
				journal.answers["cancel entry"] = ContractOrderCallVo{Failure: ContractOrderFailureNotFound}

				return journal
			},
			expected: []string{
				"venue: find entry gt-ao-41-open", "look for a later order", "venue: cancel entry gt-ao-41-open",
				"venue: find entry gt-ao-41-open",
				"together: save order executing", "together: save position long 0.002 [ ]",
				"together: save order settled filled", "together: queue message at 06:30:10",
			},
		},
		{
			name: "an account holding both sides is settled before anything is sent",
			prepare: func(t *testing.T) *journalledExecution {
				journal := newJournalledExecution(t, "long", "0.002", "0", "0")
				journal.isHedgeMode = true

				return journal
			},
			expected: []string{
				"venue: find entry gt-ao-41-open", "venue: read position mode",
				"together: save order settled notPlaced 請先在幣安把持倉模式改成單向持倉", "together: queue message at 06:30:10",
			},
		},
		{
			name: "nothing to do is settled without a word to the venue",
			prepare: func(t *testing.T) *journalledExecution {
				return newJournalledExecution(t, "flat", "", "0", "0")
			},
			expected: []string{
				"together: save order settled notPlaced 沒有自動開出的倉位，不需要平倉", "together: queue message at 06:30:10",
			},
		},
		{
			name: "a dead key is asked about once and switches everything off between the order and the message",
			prepare: func(t *testing.T) *journalledExecution {
				journal := newJournalledExecution(t, "long", "0.002", "0", "0")
				journal.answers["place entry"] = ContractOrderCallVo{Failure: ContractOrderFailureKeyRejected}
				journal.verification.FailureReason = binancetradingkey.TradingKeyVerificationFailureKeyRejected

				return journal
			},
			expected: []string{
				"venue: find entry gt-ao-41-open", "venue: read position mode", "venue: set leverage 3",
				"venue: place entry BTCUSDT BUY 0.002 at 85085 gt-ao-41-open", "venue: verify key",
				"together: save order settled notPlaced 幣安不接受你的交易金鑰，已關掉你所有機器人的自動下單，請重存金鑰",
				"together: switch off []", "together: queue message at 06:30:10",
			},
		},
		{
			name: "a key without contract trading switches only the contract bots off",
			prepare: func(t *testing.T) *journalledExecution {
				journal := newJournalledExecution(t, "long", "0.002", "0", "0")
				journal.answers["read position mode"] = ContractOrderCallVo{Failure: ContractOrderFailureKeyRejected}

				return journal
			},
			expected: []string{
				"venue: find entry gt-ao-41-open", "venue: read position mode", "venue: verify key",
				"together: save order settled notPlaced 你的幣安交易金鑰沒有合約交易權限，已關掉你所有合約機器人的自動下單，請到幣安開權限後重存金鑰",
				`together: switch off ["contractKCandle"]`, "together: queue message at 06:30:10",
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			journal := testCase.prepare(t)

			journal.execute()

			claimed := append([]string{}, readsFirst...)
			claimed[0] = fmt.Sprintf("alone: claim %s to %s",
				journal.now.Format(time.TimeOnly), journal.now.Add(journalExecutionTimeout).Format(time.TimeOnly))
			assert.Equal(t, append(claimed, testCase.expected...), journal.entries)
		})
	}
}

// Whatever the venue call that fails, nothing more is sent: no answer waits under the same id, and a refusal ends the order.
func TestAVenueCallThatFailsIsTheLastOneOfItsLook(t *testing.T) {
	opening := func(t *testing.T) *journalledExecution {
		return newJournalledExecution(t, "long", "0.002", "0", "0")
	}
	closing := func(t *testing.T) *journalledExecution {
		journal := newJournalledExecution(t, "flat", "", "0", "0")
		journal.botHolds(position.TargetPositionLong, "0.002")
		journal.held.LongQuantity = decimal.RequireFromString("0.002")

		return journal
	}
	withdrawing := func(t *testing.T) *journalledExecution {
		journal := newJournalledExecution(t, "long", "0.002", "0", "0")
		journal.entryRestsAtTheVenue(journalState(ContractOrderWorking, "0", "0"))
		journal.bot.IsRunning = false

		return journal
	}
	testCases := []struct {
		name    string
		prepare func(t *testing.T) *journalledExecution
		call    string
	}{
		{name: "opening: looking for the entry", prepare: opening, call: "find entry"},
		{name: "opening: the position mode", prepare: opening, call: "read position mode"},
		{name: "opening: the leverage", prepare: opening, call: "set leverage"},
		{name: "opening: the entry order", prepare: opening, call: "place entry"},
		{name: "closing: looking for the close", prepare: closing, call: "find close"},
		{name: "closing: the position mode", prepare: closing, call: "read position mode"},
		{name: "closing: the position", prepare: closing, call: "read position"},
		{name: "closing: the close order", prepare: closing, call: "place close"},
		{name: "following: looking at the entry", prepare: withdrawing, call: "find entry"},
		{name: "following: withdrawing the entry", prepare: withdrawing, call: "cancel entry"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name+" gets no clear answer", func(t *testing.T) {
			journal := testCase.prepare(t)
			journal.answers[testCase.call] = ContractOrderCallVo{Failure: ContractOrderFailureUncertain}

			settledCount, _ := journal.execute()

			require.Greater(t, len(journal.entries), 2)
			ending := journal.entries[len(journal.entries)-2:]
			assert.True(t, strings.HasPrefix(ending[0], "venue: "+testCase.call), ending[0])
			assert.Equal(t, "alone: save order ready again at 06:30:15", ending[1])
			assert.Zero(t, settledCount)
		})
		t.Run(testCase.name+" is refused", func(t *testing.T) {
			journal := testCase.prepare(t)
			journal.answers[testCase.call] = ContractOrderCallVo{Failure: ContractOrderFailureVenueRefused, ExchangeMessage: "X"}

			settledCount, _ := journal.execute()

			require.Greater(t, len(journal.entries), 3)
			ending := journal.entries[len(journal.entries)-3:]
			assert.True(t, strings.HasPrefix(ending[0], "venue: "+testCase.call), ending[0])
			assert.True(t, strings.HasPrefix(ending[1], "together: save order settled notPlaced 交易所不收這一筆：X"), ending[1])
			assert.Equal(t, "together: queue message at 06:30:10", ending[2])
			assert.Equal(t, 1, settledCount)
		})
	}
}

// A guard whose answer is unclear is not followed by the next one: the whole step is taken again, in the same order.
func TestAGuardWithoutAClearAnswerHoldsBackTheNextOne(t *testing.T) {
	journal := newJournalledExecution(t, "long", "0.002", "1.5", "3")
	journal.placed = journalState(ContractOrderFilled, "0.002", "85000")
	journal.answers["place guard"] = ContractOrderCallVo{Failure: ContractOrderFailureUncertain}

	settledCount, recorded := journal.execute()

	assert.Equal(t, []string{
		"venue: find guard gt-ao-41-sl", "venue: place guard BTCUSDT stopLoss SELL 0.002 at 83725 gt-ao-41-sl",
		"alone: save order ready again at 06:30:15",
	}, journal.entries[len(journal.entries)-3:])
	assert.Zero(t, settledCount)
	assert.Empty(t, recorded)
}

// Every write that fails undoes what stands with it, ends the look and is logged, so the claim runs out and the order is resumed.
func TestAnAutoOrderThatCannotBeWrittenStopsThereAndSaysWhy(t *testing.T) {
	testCases := []struct {
		name           string
		fail           func(journal *journalledExecution)
		expectedEnding []string
		expectedLog    string
	}{
		{name: "the claim", fail: func(journal *journalledExecution) { journal.failures["claim"] = errJournalStorage },
			expectedEnding: []string{"alone: claim 06:30:10 to 06:32:10"},
			expectedLog:    "contract auto order 41 stopped for now: the database went away\n"},
		{name: "the entry just placed", fail: func(journal *journalledExecution) { journal.failures["save order"] = errJournalStorage },
			expectedEnding: []string{"venue: place entry BTCUSDT BUY 0.002 at 85085 gt-ao-41-open", "alone: save order executing"},
			expectedLog:    "contract auto order 41 stopped for now: the database went away\n"},
		{name: "the entry just placed, by a replica that no longer holds the order",
			fail:           func(journal *journalledExecution) { journal.lostClaim = true },
			expectedEnding: []string{"venue: place entry BTCUSDT BUY 0.002 at 85085 gt-ao-41-open", "alone: save order executing"},
			expectedLog:    "contract auto order 41 stopped for now: contract auto order is no longer held by this replica\n"},
		{name: "the position a step left", fail: func(journal *journalledExecution) { journal.failures["save position"] = errJournalStorage },
			expectedEnding: []string{"together: save order executing", "together: save position long 0.002 [ ]", "rolled back"},
			expectedLog:    "contract auto order 41 stopped for now: the database went away\n"},
		{name: "the message at the end", fail: func(journal *journalledExecution) { journal.failures["queue message"] = errJournalStorage },
			expectedEnding: []string{"together: save order settled filled", "together: queue message at 06:30:10", "rolled back"},
			expectedLog:    "contract auto order 41 stopped for now: the database went away\n"},
		{name: "the switches", fail: func(journal *journalledExecution) {
			journal.answers["set leverage"] = ContractOrderCallVo{Failure: ContractOrderFailureKeyRejected}
			journal.verification.FailureReason = binancetradingkey.TradingKeyVerificationFailureKeyRejected
			journal.failures["switch off"] = errJournalStorage
		},
			expectedEnding: []string{"together: switch off []", "rolled back"},
			expectedLog:    "contract auto order 41 stopped for now: the database went away\n"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			journal := newJournalledExecution(t, "long", "0.002", "0", "0")
			journal.placed = journalState(ContractOrderFilled, "0.002", "85000")
			testCase.fail(journal)

			settledCount, recorded := journal.execute()

			require.GreaterOrEqual(t, len(journal.entries), len(testCase.expectedEnding))
			assert.Equal(t, testCase.expectedEnding, journal.entries[len(journal.entries)-len(testCase.expectedEnding):])
			assert.Equal(t, testCase.expectedLog, recorded)
			assert.Zero(t, settledCount)
		})
	}
}

// A step a lost claim or a failed write cannot record is undone as a whole, a second replica's order untouched.
func TestAStepOrAnEndingThatLostItsClaimIsRolledBackAlone(t *testing.T) {
	testCases := []struct {
		name     string
		prepare  func(t *testing.T) *journalledExecution
		expected []string
	}{
		{name: "a step", prepare: func(t *testing.T) *journalledExecution {
			journal := newJournalledExecution(t, "flat", "", "0", "0")
			journal.botHolds(position.TargetPositionLong, "0.002")

			return journal
		}, expected: []string{"venue: cancel guard gt-ao-30-tp", "together: save order executing", "rolled back"}},
		{name: "an ending", prepare: func(t *testing.T) *journalledExecution {
			return newJournalledExecution(t, "flat", "", "0", "0")
		}, expected: []string{"read key", "together: save order settled notPlaced 沒有自動開出的倉位，不需要平倉", "rolled back"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			journal := testCase.prepare(t)
			journal.lostClaim = true

			settledCount, recorded := journal.execute()

			assert.Equal(t, testCase.expected, journal.entries[len(journal.entries)-len(testCase.expected):])
			assert.Equal(t, "contract auto order 41 stopped for now: contract auto order is no longer held by this replica\n", recorded)
			assert.Zero(t, settledCount)
		})
	}
}

func TestAnAutoOrderLogsWhatTheVenueRefusedWithoutStopping(t *testing.T) {
	t.Run("a guard that is not taken down", func(t *testing.T) {
		journal := newJournalledExecution(t, "flat", "", "0", "0")
		journal.botHolds(position.TargetPositionLong, "0.002")
		journal.held.LongQuantity = decimal.RequireFromString("0.002")
		journal.answers["cancel guard"] = ContractOrderCallVo{Failure: ContractOrderFailureVenueRefused, ExchangeMessage: "X"}

		settledCount, recorded := journal.execute()

		assert.Equal(t, 1, settledCount)
		assert.Equal(t, "contract auto order 41: a guard of the closed position was not taken down: gt-ao-30-sl venueRefused X\n"+
			"contract auto order 41: a guard of the closed position was not taken down: gt-ao-30-tp venueRefused X\n", recorded)
	})
	t.Run("a guard that is not placed", func(t *testing.T) {
		journal := newJournalledExecution(t, "long", "0.002", "1.5", "3")
		journal.placed = journalState(ContractOrderFilled, "0.002", "85000")
		journal.answers["place guard"] = ContractOrderCallVo{Failure: ContractOrderFailureVenueRefused, ExchangeMessage: "X"}

		settledCount, recorded := journal.execute()

		assert.Equal(t, 1, settledCount)
		assert.Equal(t, "contract auto order 41: a protective order was not placed: venueRefused X\n"+
			"contract auto order 41: a protective order was not placed: venueRefused X\n", recorded)
		assert.Contains(t, journal.entries, "together: save position long 0.002 [ ]")
	})
	t.Run("a key that cannot be opened", func(t *testing.T) {
		journal := newJournalledExecution(t, "long", "0.002", "0", "0")
		journal.failures["unseal"] = errors.New("the seal key changed")

		settledCount, recorded := journal.execute()

		assert.Equal(t, 1, settledCount)
		assert.Equal(t, "contract auto order 41: the trading key could not be opened: the seal key changed\n", recorded)
	})
}

// A tick size that cannot be read counts as none, so nothing is sent; only the bot and the key are needed to go on at all.
func TestATickSizeThatCannotBeReadSendsNothing(t *testing.T) {
	journal := newJournalledExecution(t, "long", "0.002", "0", "0")
	journal.failures["read tick size"] = errJournalStorage

	settledCount, _ := journal.execute()

	assert.Equal(t, 1, settledCount)
	assert.Equal(t, []string{
		"venue: read position mode",
		"together: save order settled notPlaced 這個合約標的還沒有價格跳動單位，無法掛限價進場單，不下單", "together: queue message at 06:30:10",
	}, journal.entries[len(readsFirst):])
}

// The venue is asked under a deadline a second short of the claim; what it did is written down even after the caller has gone.
func TestWhatTheVenueDidIsWrittenDownAfterTheCallerHasGone(t *testing.T) {
	claimedAt := time.Now().Add(time.Hour)
	journal := newJournalledExecution(t, "long", "0.002", "1.5", "0")
	journal.now = claimedAt
	journal.order.ExpiresAt = claimedAt.Add(time.Minute)
	journal.placed = journalState(ContractOrderFilled, "0.002", "85000")
	executionContext, leave := context.WithCancel(t.Context())
	defer leave()
	journal.onVenueCall = func(callContext context.Context) {
		deadline, hasDeadline := callContext.Deadline()
		assert.True(t, hasDeadline)
		assert.True(t, deadline.Equal(claimedAt.Add(journalExecutionTimeout-time.Second)), "the calls end at %s", deadline)
		leave()
	}
	claimed := false
	journal.onWrite = func(writeContext context.Context) {
		if !claimed {
			claimed = true

			return
		}
		assert.NoError(t, writeContext.Err())
		deadline, hasDeadline := writeContext.Deadline()
		assert.True(t, hasDeadline)
		assert.WithinDuration(t, time.Now().Add(journalExecutionTimeout), deadline, time.Minute)
	}

	settledCount, executeError := journal.useCase().ExecuteDueAutoOrders(executionContext)

	require.NoError(t, executeError)
	assert.Equal(t, 1, settledCount)
	assert.Error(t, executionContext.Err())
}

// As many orders as allowed are carried out at once, the next one starts when a place is free, and one that fails takes nothing from the others.
func TestAutoOrdersAreCarriedOutSideBySideUpToTheLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		controller := gomock.NewController(t)
		orders := NewMockContractAutoOrderRepository(controller)
		candidates := []ContractAutoOrder{}
		for id := range uint(5) {
			candidates = append(candidates, ContractAutoOrder{
				ID: id + 1, StrategyBotID: id + 1, Symbol: "BTCUSDT", TargetPosition: "flat", Status: string(ContractAutoOrderReady),
			})
		}
		orders.EXPECT().FindDispatchCandidates(gomock.Any(), 200).Return(candidates, nil)
		inHand := atomic.Int32{}
		mayGoOn := make(chan struct{})
		orders.EXPECT().Claim(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, id uint, _ string, _ time.Time, _ time.Time) (bool, error) {
				inHand.Add(1)
				<-mayGoOn
				inHand.Add(-1)
				if id == 2 {
					return false, errJournalStorage
				}

				return id != 3, nil
			}).Times(5)
		orders.EXPECT().SaveProgress(gomock.Any(), gomock.Any(), gomock.Any()).Return(true, nil).Times(3)
		bots := NewMockAutoOrderBotReader(controller)
		bots.EXPECT().ReadAutoOrderBot(gomock.Any(), gomock.Any(), gomock.Any()).Return(AutoOrderBotVo{}, nil).Times(3)
		symbols := tradingsymbol.NewMockContractTradingSymbolRepository(controller)
		symbols.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).Return(tradingsymbol.ContractTradingSymbol{}, false, nil).Times(3)
		keys := binancetradingkey.NewMockBinanceTradingKeyRepository(controller)
		keys.EXPECT().FindOneByUser(gomock.Any(), gomock.Any()).
			Return(binancetradingkey.BinanceTradingKey{}, binancetradingkey.ErrBinanceTradingKeyNotConfigured).Times(3)
		messages := pendingmessage.NewMockPendingMessageRepository(controller)
		messages.EXPECT().Enqueue(gomock.Any(), gomock.Any()).Return(nil).Times(3)
		transactions := NewMockTransactionRepository(controller)
		transactions.EXPECT().Atomically(gomock.Any(), gomock.Any()).
			DoAndReturn(func(writeContext context.Context, work func(context.Context) error) error { return work(writeContext) }).Times(3)
		useCase := NewContractAutoOrderExecutionApplication(NewContractAutoOrderService(
			orders, bots, nil, nil, keys, symbols, messages, transactions, nil, nil, nil, time.Now, journalReplica, journalExecutionTimeout, 2))

		settled := make(chan int, 1)
		go func() {
			settledCount, _ := useCase.ExecuteDueAutoOrders(t.Context())
			settled <- settledCount
		}()

		synctest.Wait()
		assert.Equal(t, int32(2), inHand.Load())
		mayGoOn <- struct{}{}
		synctest.Wait()
		assert.Equal(t, int32(2), inHand.Load(), "the third starts once a place is free")
		close(mayGoOn)
		assert.Equal(t, 3, <-settled)
	})
}
