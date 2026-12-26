package strategybot

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

func aLifecycleMessage(haltReason StrategyBotHaltReasonVo) StrategyBotLifecycleMessageDomain {
	return NewStrategyBotLifecycleMessageDomain(
		"早盤突破", string(market.MarketDataKindKCandle), []string{"BTCUSDT"}, haltReason)
}

func TestStrategyBotLifecycleMessageSaysWhichBotAndWhichSymbol(t *testing.T) {
	started := aLifecycleMessage(StrategyBotHaltNone).StartedText()

	assert.Contains(t, started, "早盤突破")
	assert.Contains(t, started, "BTCUSDT")
}

func TestStrategyBotLifecycleMessageIsToldApartFromARoundInTheFirstCharacters(t *testing.T) {
	// 開頭三個字就要分得出是機器人自己的動靜還是該處理的訊號。
	assert.Contains(t, aLifecycleMessage(StrategyBotHaltNone).StartedText(), "【已啟動】")
	assert.Contains(t, aLifecycleMessage(StrategyBotHaltNone).StoppedText(), "【已停止】")
	assert.Contains(t, aLifecycleMessage(StrategyBotHaltScriptFailed).StoppedText(), "【已停擺】")
}

func TestStrategyBotLifecycleMessageDistinguishesBeingStoppedFromBreaking(t *testing.T) {
	// 擁有者手動停止無需處理；系統停下的才需要。
	stopped := aLifecycleMessage(StrategyBotHaltNone).StoppedText()
	assert.NotContains(t, stopped, "原因")
	assert.NotContains(t, stopped, "再按一次啟動")

	halted := aLifecycleMessage(StrategyBotHaltScriptFailed).StoppedText()
	assert.Contains(t, halted, "原因")
	assert.Contains(t, halted, "再按一次啟動")
}

func TestStrategyBotLifecycleMessageSaysWhichHaltItWas(t *testing.T) {
	testCases := []struct {
		haltReason   StrategyBotHaltReasonVo
		expectedWord string
	}{
		{StrategyBotHaltStrategyScriptUnavailable, "找不到了"},
		{StrategyBotHaltScriptFailed, "算不出來"},
		{StrategyBotHaltOrderFlowRefused, "原因：它用到的某一支策略腳本要的訂單流超過一次能給的範圍（天數或價位數）。"},
		{StrategyBotHaltCredentialRejected, "金鑰不被接受"},
		{StrategyBotHaltDestinationNotFound, "找不到這個聊天室"},
		{StrategyBotHaltDeliveryNotConfigured, "投遞設定被移除"},
	}

	for _, testCase := range testCases {
		t.Run(string(testCase.haltReason), func(t *testing.T) {
			assert.Contains(t,
				aLifecycleMessage(testCase.haltReason).StoppedText(), testCase.expectedWord)
		})
	}
}

func TestStrategyBotLifecycleMessageDoesNotRepeatTheConditionBackAtItsOwner(t *testing.T) {
	// 不重述條件：太長，且下次編輯後就過時。
	started := aLifecycleMessage(StrategyBotHaltNone).StartedText()

	assert.NotContains(t, started, "買入")
	assert.NotContains(t, started, "賣出")
}

func TestStrategyBotLifecycleMessageNamesEverySymbolTheBotWatches(t *testing.T) {
	testCases := []struct {
		name           string
		marketDataKind market.MarketDataKindVo
		expectedWords  []string
	}{
		{name: "a spot bot lists its symbols", marketDataKind: market.MarketDataKindKCandle,
			expectedWords: []string{"BTCUSDT、ETHUSDT", "這 2 檔"}},
		{name: "a contract bot marks them perpetual once", marketDataKind: market.MarketDataKindContractKCandle,
			expectedWords: []string{"BTCUSDT、ETHUSDT 永續合約", "這 2 檔"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			message := NewStrategyBotLifecycleMessageDomain(
				"早盤突破", string(testCase.marketDataKind), []string{"BTCUSDT", "ETHUSDT"}, StrategyBotHaltNone)

			for _, expectedWord := range testCase.expectedWords {
				assert.Contains(t, message.StartedText(), expectedWord)
				assert.Contains(t, message.StoppedText(), expectedWord)
			}
		})
	}
}

func TestStrategyBotLifecycleMessageTellsOfOneSymbolHaltingWhileTheRestCarryOn(t *testing.T) {
	notice := NewStrategyBotLifecycleMessageDomain(
		"早盤突破", string(market.MarketDataKindContractKCandle), []string{"ETHUSDT"}, StrategyBotHaltScriptFailed).
		WatchedSymbolHaltedText()

	assert.True(t, strings.HasPrefix(notice, "【標的停擺】"))
	assert.Contains(t, notice, "ETHUSDT 永續合約")
	assert.Contains(t, notice, "原因：它用到的某一支策略腳本算不出來。")
	assert.Contains(t, notice, "其他標的照常")
}
