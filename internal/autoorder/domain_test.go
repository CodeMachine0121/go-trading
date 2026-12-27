package autoorder

import (
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/position"
)

var domainNow = time.Date(2026, 10, 4, 6, 30, 0, 0, time.UTC)

func figure(value string) decimal.Decimal {
	return decimal.RequireFromString(value)
}

func nullableFigure(value string) decimal.NullDecimal {
	return decimal.NewNullDecimal(figure(value))
}

// anOpenableOrder has all it needs to open its target.
func anOpenableOrder(target string) ContractAutoOrder {
	return ContractAutoOrder{
		ID: 41, Symbol: "BTCUSDT", TargetPosition: target, Leverage: decimal.NewFromInt(3), OpenQuantity: nullableFigure("0.002"),
		ReferencePrice: nullableFigure("85000"), EntrySlippageTolerancePercentage: figure("0.1"), ExpiresAt: domainNow.Add(time.Minute),
	}
}

func holding(direction position.TargetPositionVo, quantity string) AutoOrderPositionVo {
	return AutoOrderPositionVo{Direction: direction, Quantity: figure(quantity)}
}

func TestQueueingAnAutoOrderTakesTheRoundsIntentAsItIs(t *testing.T) {
	bot := AutoOrderBotVo{
		ID: 3, OwnerID: 7, Symbol: "BTCUSDT", TriggerIntervalMinutes: 15, EntrySlippageTolerancePercentage: figure("0.1"),
	}
	ranAt := time.Date(2026, 10, 4, 14, 30, 0, 0, time.FixedZone("Taipei", 8*60*60))

	t.Run("an intent that opens something", func(t *testing.T) {
		order := NewQueuedContractAutoOrderDomain(bot, ranAt.Add(-time.Second), 52, ContractAutoOrderIntentDto{
			TargetPosition: "long", OpenQuantity: figure("0.002"), HasOpenQuantity: true, Leverage: figure("3"),
			ReferencePrice: figure("85000"), StopLossPercentage: figure("1.5"), TakeProfitPercentage: figure("3"),
		}, ranAt).ToEntity()

		entryFillDeadline := domainNow.Add(15 * time.Minute)
		assert.Equal(t, ContractAutoOrder{
			StrategyBotID: 3, OwnerUserID: 7, Symbol: "BTCUSDT", RoundDueAt: domainNow.Add(-time.Second), RunNumber: 52,
			TargetPosition: "long", OpenQuantity: nullableFigure("0.002"), Leverage: figure("3"),
			StopLossPercentage: figure("1.5"), TakeProfitPercentage: figure("3"),
			ReferencePrice: nullableFigure("85000"), EntrySlippageTolerancePercentage: figure("0.1"),
			EntryFillDeadline: &entryFillDeadline, Status: "ready", NextAttemptAt: domainNow,
			ExpiresAt: domainNow.Add(2 * time.Minute), CreatedAt: domainNow,
		}, order)
	})
	t.Run("an intent that opens nothing says why and has no figures", func(t *testing.T) {
		order := NewQueuedContractAutoOrderDomain(bot, ranAt, 52, ContractAutoOrderIntentDto{
			TargetPosition: "long", OpenQuantity: figure("9"), NoOpenReason: "沒有部位規劃，不下單",
		}, ranAt).ToEntity()

		assert.False(t, order.OpenQuantity.Valid)
		assert.False(t, order.ReferencePrice.Valid)
		assert.Equal(t, "沒有部位規劃，不下單", order.NoOpenReason)
	})
}

func TestNextStepOfAnAutoOrder(t *testing.T) {
	placedAt := domainNow
	testCases := []struct {
		name     string
		target   string
		held     AutoOrderPositionVo
		change   func(order *ContractAutoOrder)
		expected ContractAutoOrderStepVo
	}{
		{name: "flat wants long", target: "long", expected: ContractAutoOrderStepOpen},
		{name: "long wants long", target: "long", held: holding("long", "0.002"), expected: ContractAutoOrderStepSettle},
		{name: "long wants flat", target: "flat", held: holding("long", "0.002"), expected: ContractAutoOrderStepClose},
		{name: "flat wants flat", target: "flat", expected: ContractAutoOrderStepSettle},
		{name: "a reverse closes first", target: "short", held: holding("long", "0.002"), expected: ContractAutoOrderStepClose},
		{name: "a reverse that cannot open still closes first", target: "short", held: holding("long", "0.002"),
			change:   func(order *ContractAutoOrder) { order.OpenQuantity = decimal.NullDecimal{} },
			expected: ContractAutoOrderStepClose},
		{name: "a reverse opens once closed", target: "short",
			change: func(order *ContractAutoOrder) { order.CloseDone = true }, expected: ContractAutoOrderStepOpen},
		{name: "a close that is done", target: "flat",
			change: func(order *ContractAutoOrder) { order.CloseDone = true }, expected: ContractAutoOrderStepSettle},
		{name: "a direction without a quantity is nothing held", target: "short", held: holding("long", "0"), expected: ContractAutoOrderStepOpen},
		{name: "a quantity without a direction is nothing held", target: "short", held: holding("", "1"), expected: ContractAutoOrderStepOpen},
		{name: "an entry at the venue is followed", target: "long",
			change: func(order *ContractAutoOrder) { order.EntryPlacedAt = &placedAt }, expected: ContractAutoOrderStepFollowEntry},
		{name: "an entry at the venue is followed even when it could not be opened now", target: "long",
			change: func(order *ContractAutoOrder) {
				order.EntryPlacedAt = &placedAt
				order.ReferencePrice = decimal.NullDecimal{}
			}, expected: ContractAutoOrderStepFollowEntry},
		{name: "no quantity to open", target: "long",
			change: func(order *ContractAutoOrder) { order.OpenQuantity = decimal.NullDecimal{} }, expected: ContractAutoOrderStepSettle},
		{name: "no reference price", target: "long",
			change: func(order *ContractAutoOrder) { order.ReferencePrice = decimal.NullDecimal{} }, expected: ContractAutoOrderStepSettle},
		{name: "a fractional leverage", target: "long",
			change: func(order *ContractAutoOrder) { order.Leverage = figure("2.5") }, expected: ContractAutoOrderStepSettle},
		{name: "opened with a stop to place", target: "long", held: holding("long", "0.002"),
			change: func(order *ContractAutoOrder) {
				order.OpenDone = true
				order.StopLossPrice = nullableFigure("83725")
			}, expected: ContractAutoOrderStepProtect},
		{name: "opened with a target to place", target: "long", held: holding("long", "0.002"),
			change: func(order *ContractAutoOrder) {
				order.OpenDone = true
				order.TakeProfitPrice = nullableFigure("87550")
			}, expected: ContractAutoOrderStepProtect},
		{name: "opened with nothing to place", target: "long", held: holding("long", "0.002"),
			change: func(order *ContractAutoOrder) { order.OpenDone = true }, expected: ContractAutoOrderStepSettle},
		{name: "opened and guarded", target: "long", held: holding("long", "0.002"),
			change: func(order *ContractAutoOrder) {
				order.OpenDone, order.ProtectionDone = true, true
				order.StopLossPrice = nullableFigure("83725")
			}, expected: ContractAutoOrderStepSettle},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			order := anOpenableOrder(testCase.target)
			if testCase.change != nil {
				testCase.change(&order)
			}

			assert.Equal(t, testCase.expected, NewContractAutoOrderDomain(order).NextStep(testCase.held))
		})
	}
}

// The first brake in this order gives the reason, and the deadline itself is too late.
func TestRefusalToSendNamesTheFirstReason(t *testing.T) {
	expired := domainNow.Add(time.Minute)
	testCases := []struct {
		name           string
		now            time.Time
		botRunning     bool
		autoOrder      bool
		hasKey         bool
		expectedReason string
	}{
		{name: "everything is wrong", now: expired, expectedReason: "自動下單已關閉，沒有下單"},
		{name: "stopped, without a key and late", now: expired, autoOrder: true, expectedReason: "機器人已停止，沒有下單"},
		{name: "without a key and late", now: expired, autoOrder: true, botRunning: true,
			expectedReason: "沒有可交易合約的幣安交易金鑰，沒有下單"},
		{name: "at its deadline", now: expired, autoOrder: true, botRunning: true, hasKey: true, expectedReason: "訊號已經過時，沒有下單"},
		{name: "a moment before its deadline", now: expired.Add(-time.Nanosecond), autoOrder: true, botRunning: true, hasKey: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			refused, isRefused := NewContractAutoOrderDomain(anOpenableOrder("long")).
				RefusalToSend(testCase.now, testCase.botRunning, testCase.autoOrder, testCase.hasKey)

			assert.Equal(t, testCase.expectedReason != "", isRefused)
			assert.Equal(t, testCase.expectedReason, refused.ToEntity().Reason)
		})
	}
}

func TestCloseOrderForTakesTheSmallerQuantityOfItsOwnSide(t *testing.T) {
	testCases := []struct {
		name             string
		held             AutoOrderPositionVo
		long             string
		short            string
		expectedSide     ContractOrderSideVo
		expectedQuantity string
	}{
		{name: "the bot's own part of a larger long", held: holding("long", "0.002"), long: "5", short: "0", expectedSide: "SELL", expectedQuantity: "0.002"},
		{name: "what is left of a long", held: holding("long", "0.002"), long: "0.0015", short: "9", expectedSide: "SELL", expectedQuantity: "0.0015"},
		{name: "a short is bought back", held: holding("short", "0.002"), long: "9", short: "0.002", expectedSide: "BUY", expectedQuantity: "0.002"},
		{name: "only the other side is held", held: holding("short", "0.002"), long: "9", short: "0"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			closeOrder, hasSomethingToClose := NewContractAutoOrderDomain(anOpenableOrder("flat")).CloseOrderFor(testCase.held,
				ContractExchangePositionVo{LongQuantity: figure(testCase.long), ShortQuantity: figure(testCase.short)})

			require.Equal(t, testCase.expectedQuantity != "", hasSomethingToClose)
			if !hasSomethingToClose {
				return
			}
			assert.Equal(t, testCase.expectedSide, closeOrder.Side)
			assert.Equal(t, testCase.expectedQuantity, closeOrder.Quantity.String())
			assert.True(t, closeOrder.ReduceOnly)
			assert.Equal(t, "gt-ao-41-close", closeOrder.ClientOrderID)
		})
	}
}

func TestAnEntryComesDownFromTheFirstReasonOn(t *testing.T) {
	deadline := domainNow.Add(time.Minute)
	testCases := []struct {
		name       string
		deadline   *time.Time
		now        time.Time
		laterOrder bool
		running    bool
		autoOrder  bool
		expected   bool
	}{
		{name: "nothing against it", deadline: &deadline, now: domainNow, running: true, autoOrder: true, expected: false},
		{name: "a moment before its deadline", deadline: &deadline, now: deadline.Add(-time.Nanosecond), running: true, autoOrder: true, expected: false},
		{name: "at its deadline", deadline: &deadline, now: deadline, running: true, autoOrder: true, expected: true},
		{name: "no deadline at all", now: domainNow, running: true, autoOrder: true, expected: true},
		{name: "a later order waits", deadline: &deadline, now: domainNow, laterOrder: true, running: true, autoOrder: true, expected: true},
		{name: "the bot stopped", deadline: &deadline, now: domainNow, autoOrder: true, expected: true},
		{name: "auto order is off", deadline: &deadline, now: domainNow, running: true, expected: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			order := anOpenableOrder("long")
			order.EntryFillDeadline = testCase.deadline

			assert.Equal(t, testCase.expected, NewContractAutoOrderDomain(order).
				ShouldWithdrawEntryAt(testCase.now, testCase.laterOrder, testCase.running, testCase.autoOrder))
		})
	}
}

// Each exit is measured from the fill and rounded to the nearest tick; without a tick it stays as calculated.
func TestExitsAreWorkedOutFromTheFill(t *testing.T) {
	testCases := []struct {
		name               string
		target             string
		tickSize           string
		expectedStopLoss   string
		expectedTakeProfit string
	}{
		{name: "long", target: "long", tickSize: "0.1", expectedStopLoss: "82917.3", expectedTakeProfit: "86705.4"},
		{name: "short", target: "short", tickSize: "0.1", expectedStopLoss: "85442.7", expectedTakeProfit: "81654.6"},
		{name: "a coarse tick", target: "long", tickSize: "5", expectedStopLoss: "82915", expectedTakeProfit: "86705"},
		{name: "no tick", target: "short", tickSize: "0", expectedStopLoss: "85442.7", expectedTakeProfit: "81654.6"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			order := anOpenableOrder(testCase.target)
			order.StopLossPercentage, order.TakeProfitPercentage = figure("1.5"), figure("3")

			opened, held := NewContractAutoOrderDomain(order).AfterOpen(AutoOrderPositionVo{},
				ContractOrderFillVo{ExecutedQuantity: figure("0.001"), AveragePrice: figure("84180")}, figure(testCase.tickSize), domainNow)

			assert.Equal(t, testCase.expectedStopLoss, opened.ToEntity().StopLossPrice.Decimal.String())
			assert.Equal(t, testCase.expectedTakeProfit, opened.ToEntity().TakeProfitPrice.Decimal.String())
			assert.Equal(t, "0.001", held.Quantity.String())
			assert.Equal(t, position.TargetPositionVo(testCase.target), held.Direction)
		})
	}
}

// An unconfirmed guard counts as missing, yet the bot remembers its id: the venue may hold it.
func TestAfterProtectionRemembersWhatTheVenueMayHold(t *testing.T) {
	order := anOpenableOrder("long")
	order.StopLossPrice, order.TakeProfitPrice = nullableFigure("83725"), nullableFigure("87550")
	stop, target := ContractProtectiveOrderStopLoss, ContractProtectiveOrderTakeProfit
	type kinds = map[ContractProtectiveOrderKindVo]bool
	testCases := []struct {
		name             string
		placed           kinds
		unconfirmed      kinds
		expectedMissing  string
		expectedStopID   string
		expectedTargetID string
	}{
		{name: "both placed", placed: kinds{stop: true, target: true}, expectedStopID: "gt-ao-41-sl", expectedTargetID: "gt-ao-41-tp"},
		{name: "the stop refused", placed: kinds{target: true}, unconfirmed: kinds{stop: false}, expectedMissing: "止損", expectedTargetID: "gt-ao-41-tp"},
		{name: "the target unconfirmed", placed: kinds{stop: true}, unconfirmed: kinds{target: true}, expectedMissing: "止盈",
			expectedStopID: "gt-ao-41-sl", expectedTargetID: "gt-ao-41-tp"},
		{name: "neither", placed: kinds{}, unconfirmed: kinds{}, expectedMissing: "止損與止盈"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			guarded, held := NewContractAutoOrderDomain(order).AfterProtection(
				AutoOrderPositionVo{StopLossClientID: "old", TakeProfitClientID: "old"}, testCase.placed, testCase.unconfirmed)

			assert.Equal(t, testCase.expectedMissing, guarded.MissingProtectionInWords())
			assert.Equal(t, testCase.expectedMissing != "", guarded.ToEntity().ProtectionMissing)
			assert.True(t, guarded.ToEntity().ProtectionDone)
			assert.Equal(t, testCase.expectedStopID, held.StopLossClientID)
			assert.Equal(t, testCase.expectedTargetID, held.TakeProfitClientID)
		})
	}
}

// The owner reads exactly these words.
func TestTheMessageOfAnAutoOrder(t *testing.T) {
	testCases := []struct {
		name     string
		target   string
		change   func(order *ContractAutoOrder)
		expected []string
	}{
		{
			name: "a reverse partly filled, its stop missing", target: "short",
			change: func(order *ContractAutoOrder) {
				order.Outcome = string(ContractAutoOrderFilled)
				order.CloseDone, order.ClosedDirection = true, "long"
				order.ClosedQuantity, order.CloseAveragePrice = nullableFigure("0.003"), nullableFigure("84000")
				order.OpenDone, order.OpenedQuantity, order.OpenAveragePrice = true, nullableFigure("0.001"), nullableFigure("84980")
				order.EntryLimitPrice, order.EntryStatus = nullableFigure("84915"), string(ContractEntryPartiallyFilled)
				order.StopLossPrice, order.TakeProfitPrice = nullableFigure("86254.7"), nullableFigure("82430.6")
				order.TakeProfitPlaced = true
			},
			expected: []string{
				"⚠️ 止損沒有掛上，請立刻到幣安自己處理", "🤖【自動下單】合約突破", "BTCUSDT 永續合約｜反手做空", "✅ 平倉 0.003 @ 84000",
				"✅ 成交 0.001 @ 84980", "📌 參考價 85000｜限價 84915｜滑價 +0.024%", "🛡 止損 86254.7｜止盈 82430.6",
				"⚠️ 部分成交 0.001／0.002，其餘已撤單",
			},
		},
		{
			name: "a close whose open failed", target: "short",
			change: func(order *ContractAutoOrder) {
				order.Outcome, order.Reason = string(ContractAutoOrderPartiallyDone), "已平倉，但做空沒開成：餘額不足"
				order.CloseDone, order.ClosedDirection = true, "long"
				order.ClosedQuantity, order.CloseAveragePrice = nullableFigure("0.003"), nullableFigure("84000")
			},
			expected: []string{"🤖【自動下單】合約突破", "BTCUSDT 永續合約｜平多", "✅ 平倉 0.003 @ 84000", "⚠️ 已平倉，但做空沒開成：餘額不足"},
		},
		{
			name: "nothing placed", target: "long",
			change: func(order *ContractAutoOrder) {
				order.Outcome, order.Reason = string(ContractAutoOrderNotPlaced), "餘額不足"
			},
			expected: []string{"🤖【自動下單】合約突破", "BTCUSDT 永續合約｜做多", "❌ 餘額不足"},
		},
		{
			name: "a close that found nothing", target: "flat",
			change: func(order *ContractAutoOrder) {
				order.Outcome, order.Reason = string(ContractAutoOrderFilled), "幣安上已沒有這筆倉位（可能已觸發止損或止盈）"
				order.CloseDone, order.ClosePositionVanished = true, true
			},
			expected: []string{"🤖【自動下單】合約突破", "BTCUSDT 永續合約｜平倉", "ℹ️ 幣安上已沒有這筆倉位（可能已觸發止損或止盈）"},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			order := anOpenableOrder(testCase.target)
			testCase.change(&order)

			text := NewContractAutoOrderMessageDomain("合約突破", "BTCUSDT", NewContractAutoOrderDomain(order)).Text()

			assert.Equal(t, strings.Join(testCase.expected, "\n"), text)
		})
	}
}
