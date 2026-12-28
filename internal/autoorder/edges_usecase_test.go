package autoorder_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/autoorder"
	"github.com/CodeMachine0121/go-trading/internal/binancetradingkey"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
)

var errStorageWentAway = errors.New("the database went away")

func TestContractAutoOrderUseCase_AnAutoOrderWaitingForItsRetryIsNotTakenEarly(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	waiting := anAutoOrder("long", "0.002", "0", "0")
	waiting.NextAttemptAt = autoOrderRoundRanAt.Add(15 * time.Second)
	underTest.queues(waiting)

	settledCount, err := underTest.executionUseCase.ExecuteDue(t.Context())

	require.NoError(t, err)
	assert.Zero(t, settledCount)
	assert.Zero(t, *underTest.claims)
}

func TestContractAutoOrderUseCase_AnAutoOrderAnotherReplicaStillHoldsIsLeftUntilItsClaimRunsOut(t *testing.T) {
	held := anAutoOrder("long", "", "0", "0")
	held.NoOpenReason = "沒有部位規劃，不下單"
	held.Status = string(autoorder.ContractAutoOrderExecuting)

	stillHeldUntil := autoOrderRoundRanAt.Add(time.Minute)
	underTest := newAutoOrderExecutionUnderTest(t)
	held.ClaimedUntil = &stillHeldUntil
	underTest.queues(held)
	underTest.execute(t)
	assert.Zero(t, *underTest.claims)

	ranOutAt := autoOrderRoundRanAt.Add(5 * time.Second)
	resumed := newAutoOrderExecutionUnderTest(t)
	held.ClaimedUntil = &ranOutAt
	resumed.queues(held)
	resumed.execute(t)
	assert.Equal(t, string(autoorder.ContractAutoOrderNotPlaced), resumed.lastSaved(t).Outcome)
}

func TestContractAutoOrderUseCase_ASettledAutoOrderIsNeverTakenAgain(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	settled := anAutoOrder("long", "0.002", "0", "0")
	settled.Status = string(autoorder.ContractAutoOrderSettled)
	underTest.queues(settled)

	underTest.execute(t)

	assert.Zero(t, *underTest.claims)
}

func TestContractAutoOrderUseCase_AnAutoOrderWithoutAContractTradingKeySendsNothing(t *testing.T) {
	testCases := []struct {
		name     string
		withdraw func(underTest autoOrderExecutionUnderTest)
	}{
		{name: "沒有金鑰", withdraw: func(underTest autoOrderExecutionUnderTest) {
			underTest.failures.findKey = binancetradingkey.ErrBinanceTradingKeyNotConfigured
		}},
		{name: "金鑰沒有合約權限", withdraw: func(underTest autoOrderExecutionUnderTest) {
			underTest.key.ContractTradingEnabled = false
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newAutoOrderExecutionUnderTest(t)
			underTest.queues(anAutoOrder("long", "0.002", "0", "0"))
			testCase.withdraw(underTest)

			underTest.execute(t)

			settled := underTest.lastSaved(t)
			assert.Equal(t, string(autoorder.ContractAutoOrderAbandoned), settled.Outcome)
			assert.Equal(t, "沒有可交易合約的幣安交易金鑰，沒有下單", settled.Reason)
		})
	}
}

func TestContractAutoOrderUseCase_AnAutoOrderWhoseKeyCannotBeOpenedSendsNothing(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	underTest.queues(anAutoOrder("long", "0.002", "0", "0"))
	*underTest.unsealFailure = errors.New("the seal key changed")

	underTest.execute(t)

	settled := underTest.lastSaved(t)
	assert.Equal(t, string(autoorder.ContractAutoOrderNotPlaced), settled.Outcome)
	assert.Equal(t, "系統目前無法開啟你的幣安交易金鑰", settled.Reason)
}

func TestContractAutoOrderUseCase_AnAutoOrderPassesTheVenuesOwnWordsOn(t *testing.T) {
	testCases := []struct {
		name           string
		call           autoorder.ContractOrderCallVo
		expectedReason string
	}{
		{name: "交易所不收", call: autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureVenueRefused, ExchangeMessage: "X"},
			expectedReason: "交易所不收這一筆：X"},
		{name: "認不得", call: autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureOtherRefusal, ExchangeMessage: "Y"},
			expectedReason: "幣安拒絕：Y"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newAutoOrderExecutionUnderTest(t)
			underTest.queues(anAutoOrder("long", "0.002", "0", "0"))
			underTest.entryIsNotAtTheVenue()
			underTest.accountIsOneWay()
			underTest.leverageIsSet()
			underTest.entryOrderAnswers(testCase.call)

			underTest.execute(t)

			assert.Equal(t, testCase.expectedReason, underTest.lastSaved(t).Reason)
		})
	}
}

func TestContractAutoOrderUseCase_ATargetTheVenueRefusesIsNamedLoudly(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	underTest.queues(anAutoOrder("long", "0.002", "1.5", "3"))
	underTest.entryIsNotAtTheVenue()
	underTest.accountIsOneWay()
	underTest.leverageIsSet()
	underTest.entryOrderFills(t, autoorder.ContractOrderSideBuy, "0.002", "0.002", "85000")
	underTest.protectiveOrderAnswers(t, autoorder.ContractProtectiveOrderStopLoss, autoorder.ContractOrderSideSell,
		"83725.0", "0.002", stopLossClientID, autoorder.ContractOrderCallVo{})
	underTest.protectiveOrderAnswers(t, autoorder.ContractProtectiveOrderTakeProfit, autoorder.ContractOrderSideSell,
		"87550.0", "0.002", takeProfitClientID,
		autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureVenueRefused, ExchangeMessage: "no"})

	underTest.execute(t)

	assert.True(t, strings.HasPrefix(underTest.onlyMessage(t).Text, "⚠️ 止盈沒有掛上，請立刻到幣安自己處理"),
		underTest.onlyMessage(t).Text)
	assert.Equal(t, stopLossClientID, underTest.lastPosition(t).StopLossClientID)
	assert.Empty(t, underTest.lastPosition(t).TakeProfitClientID)
}

func TestContractAutoOrderUseCase_AnOpenedOrderWithNoOpeningTimeIsNotRetriedForever(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	opened := anOpenedOrder()
	opened.OpenedAt = nil
	underTest.queues(opened)
	underTest.botHolds("long", "0.002", "", "")
	underTest.protectiveOrderAnswers(t, autoorder.ContractProtectiveOrderStopLoss, autoorder.ContractOrderSideSell,
		"83725", "0.002", stopLossClientID, autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureUncertain})

	underTest.execute(t)

	settled := underTest.lastSaved(t)
	assert.Equal(t, string(autoorder.ContractAutoOrderFilled), settled.Outcome)
	assert.True(t, settled.ProtectionMissing)
}

func TestContractAutoOrderUseCase_AProtectiveOrderAlreadyAtTheVenueIsNotPlacedAgain(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	underTest.queues(anOpenedOrder())
	underTest.botHolds("long", "0.002", "", "")
	underTest.contractOrderProxy.EXPECT().FindProtectiveOrder(mock.Anything, theCredential, "BTCUSDT", stopLossClientID).
		Return(autoorder.ContractOrderCallVo{}).Once()
	// No PlaceProtectiveOrder expectation: placing it again fails the test.

	underTest.execute(t)

	assert.False(t, underTest.lastSaved(t).ProtectionMissing)
	assert.Equal(t, stopLossClientID, underTest.lastPosition(t).StopLossClientID)
}

func TestContractAutoOrderUseCase_ACloseTheVenueAlreadyFilledIsNotSentAgain(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	underTest.queues(anAutoOrder("flat", "", "0", "0"))
	underTest.botHolds("long", "0.002", earlierStopLossID, earlierTakeProfitID)
	underTest.contractOrderProxy.EXPECT().FindMarketOrder(mock.Anything, theCredential, "BTCUSDT", closeClientOrderID).
		Return(autoorder.ContractOrderFillVo{
			ExecutedQuantity: decimal.RequireFromString("0.002"), AveragePrice: decimal.NewFromInt(84000),
		}, autoorder.ContractOrderCallVo{}).Once()

	underTest.protectiveOrdersAreTakenDown(earlierStopLossID, earlierTakeProfitID)

	underTest.execute(t)

	assert.Empty(t, underTest.lastPosition(t).Direction)
	assert.Equal(t, string(autoorder.ContractAutoOrderFilled), underTest.lastSaved(t).Outcome)
}

func TestContractAutoOrderUseCase_AnAutoOrderWaitsWhenAnyStepOfACloseGetsNoClearAnswer(t *testing.T) {
	uncertain := autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureUncertain}
	testCases := []struct {
		name   string
		answer func(underTest autoOrderExecutionUnderTest)
	}{
		{name: "查平倉單", answer: func(underTest autoOrderExecutionUnderTest) {
			underTest.contractOrderProxy.EXPECT().FindMarketOrder(mock.Anything, theCredential, "BTCUSDT", closeClientOrderID).
				Return(autoorder.ContractOrderFillVo{}, uncertain).Once()
		}},
		{name: "撤保護單", answer: func(underTest autoOrderExecutionUnderTest) {
			underTest.venueHasNo(closeClientOrderID)
			underTest.accountIsOneWay()
			underTest.venueHolds("0.002", "0")
			underTest.contractOrderProxy.EXPECT().PlaceMarketOrder(mock.Anything, theCredential, mock.Anything).
				Return(autoorder.ContractOrderFillVo{
					ExecutedQuantity: decimal.RequireFromString("0.002"), AveragePrice: decimal.NewFromInt(84000),
				}, autoorder.ContractOrderCallVo{}).Once()
			underTest.contractOrderProxy.EXPECT().CancelProtectiveOrder(mock.Anything, theCredential, "BTCUSDT", earlierStopLossID).
				Return(uncertain).Once()
		}},
		{name: "讀倉位", answer: func(underTest autoOrderExecutionUnderTest) {
			underTest.venueHasNo(closeClientOrderID)
			underTest.accountIsOneWay()
			underTest.contractOrderProxy.EXPECT().ReadPosition(mock.Anything, theCredential, "BTCUSDT").
				Return(autoorder.ContractExchangePositionVo{}, uncertain).Once()
		}},
		{name: "讀持倉模式", answer: func(underTest autoOrderExecutionUnderTest) {
			underTest.venueHasNo(closeClientOrderID)
			underTest.contractOrderProxy.EXPECT().ReadPositionMode(mock.Anything, theCredential).Return(false, uncertain).Once()
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newAutoOrderExecutionUnderTest(t)
			underTest.queues(anAutoOrder("flat", "", "0", "0"))
			underTest.botHolds("long", "0.002", earlierStopLossID, earlierTakeProfitID)
			testCase.answer(underTest)

			underTest.execute(t)

			assert.Equal(t, string(autoorder.ContractAutoOrderReady), underTest.lastSaved(t).Status)
			assert.Empty(t, *underTest.messages)
		})
	}
}

func TestContractAutoOrderUseCase_ACloseTheVenueRefusesIsReported(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	underTest.queues(anAutoOrder("flat", "", "0", "0"))
	underTest.botHolds("long", "0.002", "", "")
	underTest.venueHasNo(closeClientOrderID)
	underTest.accountIsOneWay()
	underTest.venueHolds("0.002", "0")
	underTest.marketOrderAnswers(autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureVenueRefused, ExchangeMessage: "X"})

	underTest.execute(t)

	settled := underTest.lastSaved(t)
	assert.Equal(t, string(autoorder.ContractAutoOrderNotPlaced), settled.Outcome)
	assert.Equal(t, "交易所不收這一筆：X", settled.Reason)
}

func TestContractAutoOrderUseCase_ARejectedKeyThatCannotBeAskedAboutAgainWaits(t *testing.T) {
	testCases := []struct {
		name         string
		verification binancetradingkey.TradingKeyVerificationVo
		verifyError  error
	}{
		{name: "連不上", verification: binancetradingkey.TradingKeyVerificationVo{FailureReason: binancetradingkey.TradingKeyVerificationFailureUnreachable}},
		{name: "等太久", verification: binancetradingkey.TradingKeyVerificationVo{FailureReason: binancetradingkey.TradingKeyVerificationFailureTimedOut}},
		{name: "本地失敗", verifyError: errors.New("could not build the request")},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newAutoOrderExecutionUnderTest(t)
			underTest.queues(anAutoOrder("long", "0.002", "0", "0"))
			underTest.entryIsNotAtTheVenue()
			underTest.accountIsOneWay()
			underTest.leverageIsSet()
			underTest.entryOrderAnswers(autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureKeyRejected})
			underTest.verificationProxy.EXPECT().VerifyTradingKey(mock.Anything, theCredential).
				Return(testCase.verification, testCase.verifyError).Once()

			underTest.execute(t)

			assert.Equal(t, string(autoorder.ContractAutoOrderReady), underTest.lastSaved(t).Status)
			assert.Empty(t, *underTest.switchedOff)
		})
	}
}

func TestContractAutoOrderUseCase_AnAutoOrderReportsAQueueThatCannotBeRead(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	underTest.failures.candidates = errStorageWentAway

	_, err := underTest.executionUseCase.ExecuteDue(t.Context())

	require.ErrorIs(t, err, errStorageWentAway)
}

func TestContractAutoOrderUseCase_AnAutoOrderThatCannotReadWhatItDecidesOnWritesNothing(t *testing.T) {
	testCases := []struct {
		name string
		fail func(failures *autoOrderStorageFailures)
	}{
		{name: "讀機器人", fail: func(failures *autoOrderStorageFailures) { failures.findBot = errStorageWentAway }},
		{name: "讀金鑰", fail: func(failures *autoOrderStorageFailures) { failures.findKey = errStorageWentAway }},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newAutoOrderExecutionUnderTest(t)
			underTest.queues(anAutoOrder("long", "0.002", "0", "0"))
			testCase.fail(underTest.failures)

			settledCount, err := underTest.executionUseCase.ExecuteDue(t.Context())

			require.NoError(t, err)
			assert.Zero(t, settledCount)
			assert.Empty(t, *underTest.saved)
			assert.Empty(t, *underTest.messages)
		})
	}
}

func TestContractAutoOrderUseCase_AnAutoOrderTakenOverMidWayLeavesEverythingToItsNewHolder(t *testing.T) {
	// The first three settle at once on an order that opens nothing; the rest reach the venue first.
	testCases := []struct {
		name           string
		opensSomething bool
		fail           func(failures *autoOrderStorageFailures)
		setUp          func(underTest autoOrderExecutionUnderTest)
	}{
		{name: "結束時 claim 已被接手", fail: func(failures *autoOrderStorageFailures) { failures.claimLost = true },
			setUp: func(autoOrderExecutionUnderTest) {}},
		{name: "結束時寫不進去", fail: func(failures *autoOrderStorageFailures) { failures.saveError = errStorageWentAway },
			setUp: func(autoOrderExecutionUnderTest) {}},
		{name: "排通知失敗", fail: func(failures *autoOrderStorageFailures) { failures.enqueue = errStorageWentAway },
			setUp: func(autoOrderExecutionUnderTest) {}},
		{name: "重試時 claim 已被接手", opensSomething: true, fail: func(failures *autoOrderStorageFailures) { failures.claimLost = true },
			setUp: func(underTest autoOrderExecutionUnderTest) {
				underTest.contractOrderProxy.EXPECT().FindOrder(mock.Anything, theCredential, "BTCUSDT", openClientOrderID).
					Return(autoorder.ContractOrderStateVo{}, autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureUncertain}).Once()
			}},
		{name: "重試時寫不進去", opensSomething: true, fail: func(failures *autoOrderStorageFailures) { failures.saveError = errStorageWentAway },
			setUp: func(underTest autoOrderExecutionUnderTest) {
				underTest.contractOrderProxy.EXPECT().FindOrder(mock.Anything, theCredential, "BTCUSDT", openClientOrderID).
					Return(autoorder.ContractOrderStateVo{}, autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureUncertain}).Once()
			}},
		{name: "記步驟時 claim 已被接手", opensSomething: true, fail: func(failures *autoOrderStorageFailures) { failures.claimLost = true },
			setUp: func(underTest autoOrderExecutionUnderTest) { underTest.openIsAlreadyFilled() }},
		{name: "記步驟時寫不進去", opensSomething: true, fail: func(failures *autoOrderStorageFailures) { failures.saveError = errStorageWentAway },
			setUp: func(underTest autoOrderExecutionUnderTest) { underTest.openIsAlreadyFilled() }},
		{name: "記持倉時寫不進去", opensSomething: true, fail: func(failures *autoOrderStorageFailures) { failures.position = errStorageWentAway },
			setUp: func(underTest autoOrderExecutionUnderTest) { underTest.openIsAlreadyFilled() }},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newAutoOrderExecutionUnderTest(t)
			order := anAutoOrder("long", "", "0", "0")
			order.NoOpenReason = "沒有部位規劃，不下單"
			if testCase.opensSomething {
				order = anAutoOrder("long", "0.002", "0", "0")
			}
			underTest.queues(order)
			testCase.setUp(underTest)
			testCase.fail(underTest.failures)

			settledCount, err := underTest.executionUseCase.ExecuteDue(t.Context())

			require.NoError(t, err)
			assert.Zero(t, settledCount)
		})
	}
}

// openIsAlreadyFilled is a venue that already filled this order's open, so the next write is the open's step.
func (a autoOrderExecutionUnderTest) openIsAlreadyFilled() {
	a.contractOrderProxy.EXPECT().FindOrder(mock.Anything, theCredential, "BTCUSDT", openClientOrderID).
		Return(autoorder.ContractOrderStateVo{
			Progress: autoorder.ContractOrderFilled, ExecutedQuantity: decimal.RequireFromString("0.002"),
			AveragePrice: decimal.NewFromInt(85000),
		}, autoorder.ContractOrderCallVo{}).Once()
}

func TestContractAutoOrderUseCase_AReverseFindingItsOldSideGoneStillOpensTheNewOne(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	underTest.queues(anAutoOrder("short", "0.003", "0", "0"))
	underTest.botHolds("long", "0.002", "", "")
	underTest.venueHasNo(closeClientOrderID)
	underTest.accountIsOneWay()
	underTest.venueHolds("0", "0")
	underTest.entryIsNotAtTheVenue()
	underTest.leverageIsSet()
	underTest.entryOrderFills(t, autoorder.ContractOrderSideSell, "0.003", "0.003", "84000")

	underTest.execute(t)

	settled := underTest.lastSaved(t)
	assert.Equal(t, string(autoorder.ContractAutoOrderFilled), settled.Outcome)
	assert.Contains(t, settled.Reason, "幣安上已沒有這筆倉位")
	assert.Contains(t, underTest.onlyMessage(t).Text, "做空")
	assert.Contains(t, underTest.onlyMessage(t).Text, "ℹ️ 幣安上已沒有這筆倉位")
}

func TestContractAutoOrderUseCase_AnOpenedPositionWhoseKeyIsGoneIsHandedToTheOwner(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	underTest.queues(anOpenedOrder())
	underTest.botHolds("long", "0.002", "", "")
	underTest.failures.findKey = binancetradingkey.ErrBinanceTradingKeyNotConfigured

	underTest.execute(t)

	settled := underTest.lastSaved(t)
	assert.Equal(t, string(autoorder.ContractAutoOrderFilled), settled.Outcome)
	assert.True(t, settled.ProtectionMissing)
}

func TestContractAutoOrderUseCase_AnAutoOrderWhoseSwitchesCannotBeTurnedOffIsNotSettled(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	underTest.queues(anAutoOrder("long", "0.002", "0", "0"))
	underTest.entryIsNotAtTheVenue()
	underTest.accountIsOneWay()
	underTest.leverageIsSet()
	underTest.entryOrderAnswers(autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureKeyRejected})
	underTest.verificationProxy.EXPECT().VerifyTradingKey(mock.Anything, theCredential).
		Return(binancetradingkey.TradingKeyVerificationVo{FailureReason: binancetradingkey.TradingKeyVerificationFailureKeyRejected}, nil).Once()
	underTest.failures.switchOff = errStorageWentAway

	settledCount, err := underTest.executionUseCase.ExecuteDue(t.Context())

	require.NoError(t, err)
	assert.Zero(t, settledCount)
	assert.Empty(t, *underTest.messages)
}

// A close that does not go through leaves the old guards standing: the position is still open and still needs them.
func TestContractAutoOrderUseCase_ACloseThatDoesNotGoThroughLeavesTheGuardsStanding(t *testing.T) {
	testCases := []struct {
		name   string
		answer func(underTest autoOrderExecutionUnderTest)
	}{
		{name: "平倉單被拒", answer: func(underTest autoOrderExecutionUnderTest) {
			underTest.venueHasNo(closeClientOrderID)
			underTest.accountIsOneWay()
			underTest.venueHolds("0.002", "0")
			underTest.marketOrderAnswers(autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureInsufficientBalance})
		}},
		{name: "讀倉位被拒", answer: func(underTest autoOrderExecutionUnderTest) {
			underTest.venueHasNo(closeClientOrderID)
			underTest.accountIsOneWay()
			underTest.contractOrderProxy.EXPECT().ReadPosition(mock.Anything, theCredential, "BTCUSDT").
				Return(autoorder.ContractExchangePositionVo{}, autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureVenueRefused}).Once()
		}},
		{name: "過了下單時限", answer: func(underTest autoOrderExecutionUnderTest) {
			*underTest.now = autoOrderRoundRanAt.Add(2 * time.Minute)
			underTest.venueHasNo(closeClientOrderID)
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newAutoOrderExecutionUnderTest(t)
			underTest.queues(anAutoOrder("flat", "", "0", "0"))
			underTest.botHolds("long", "0.002", earlierStopLossID, earlierTakeProfitID)
			testCase.answer(underTest)

			// No cancel is expected: the strict mock fails the test on any.
			underTest.execute(t)

			assert.Equal(t, string(autoorder.ContractAutoOrderSettled), underTest.lastSaved(t).Status)
			assert.Empty(t, *underTest.positions)
		})
	}
}

func TestContractAutoOrderUseCase_AGuardTheVenueRefusesToTakeDownStillLetsTheCloseBeRecorded(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	underTest.queues(anAutoOrder("flat", "", "0", "0"))
	underTest.botHolds("long", "0.002", earlierStopLossID, "")
	underTest.venueHasNo(closeClientOrderID)
	underTest.accountIsOneWay()
	underTest.venueHolds("0.002", "0")
	underTest.marketOrderFills(t, autoorder.ContractOrderSideSell, "0.002", true, closeClientOrderID, "0.002", "84000")
	underTest.contractOrderProxy.EXPECT().CancelProtectiveOrder(mock.Anything, theCredential, "BTCUSDT", earlierStopLossID).
		Return(autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureVenueRefused, ExchangeMessage: "X"}).Once()

	underTest.execute(t)

	assert.Equal(t, string(autoorder.ContractAutoOrderFilled), underTest.lastSaved(t).Outcome)
	assert.Empty(t, underTest.lastPosition(t).Direction)
}

// A reverse whose close went through and whose open came too late, or was stopped, did something real and says so.
func TestContractAutoOrderUseCase_AReverseWhoseOpenIsHeldBackAfterItsCloseSaysItClosed(t *testing.T) {
	testCases := []struct {
		name           string
		holdBack       func(underTest autoOrderExecutionUnderTest)
		expectedReason string
	}{
		{name: "過了下單時限", holdBack: func(underTest autoOrderExecutionUnderTest) {
			*underTest.now = autoOrderRoundRanAt.Add(2 * time.Minute)
		}, expectedReason: "已平倉，但做空沒開成：訊號已經過時，沒有下單"},
		{name: "機器人已停止", holdBack: func(underTest autoOrderExecutionUnderTest) {
			underTest.bot.RunState = string(strategybot.StrategyBotStopped)
		}, expectedReason: "已平倉，但做空沒開成：機器人已停止，沒有下單"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newAutoOrderExecutionUnderTest(t)
			closed := anAutoOrder("short", "0.003", "0", "0")
			closed.CloseDone = true
			closed.ClosedDirection = "long"
			closed.ClosedQuantity = decimal.NewNullDecimal(decimal.RequireFromString("0.002"))
			closed.CloseAveragePrice = decimal.NewNullDecimal(decimal.NewFromInt(84000))
			underTest.queues(closed)
			testCase.holdBack(underTest)
			underTest.entryIsNotAtTheVenue()

			underTest.execute(t)

			settled := underTest.lastSaved(t)
			assert.Equal(t, string(autoorder.ContractAutoOrderPartiallyDone), settled.Outcome)
			assert.Equal(t, testCase.expectedReason, settled.Reason)
		})
	}
}

// A reverse that found its old side already gone did nothing itself, so an open held back after it is simply given up.
func TestContractAutoOrderUseCase_AReverseThatFoundNothingToCloseIsGivenUpWhenItsOpenIsTooLate(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	vanished := anAutoOrder("short", "0.003", "0", "0")
	vanished.CloseDone = true
	vanished.ClosedDirection = "long"
	vanished.ClosePositionVanished = true
	underTest.queues(vanished)
	*underTest.now = autoOrderRoundRanAt.Add(2 * time.Minute)
	underTest.entryIsNotAtTheVenue()

	underTest.execute(t)

	settled := underTest.lastSaved(t)
	assert.Equal(t, string(autoorder.ContractAutoOrderAbandoned), settled.Outcome)
	assert.Equal(t, "訊號已經過時，沒有下單", settled.Reason)
}
