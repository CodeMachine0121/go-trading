package strategybot

import (
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

func aBotRound() StrategyBotRoundDto {
	return StrategyBotRoundDto{
		BotName:        "早盤突破",
		Symbol:         "BTCUSDT",
		Verdict:        string(position.SignalSell),
		ReferencePrice: decimal.RequireFromString("64180.50"),
		ReferenceTime:  time.Date(2026, 9, 16, 13, 0, 0, 0, time.UTC),
		HasReference:   true,
		SourceSignals: []StrategyBotSourceSignalDto{
			{Label: "均線黃金交叉", AggregationInterval: "1h", Signal: string(position.SignalSell)},
			{Label: "動能背離", AggregationInterval: "5m", Signal: string(position.SignalSell)},
			{Label: "量能異常", AggregationInterval: "5m", Signal: string(position.SignalHold)},
		},
	}
}

func TestStrategyBotMessageDomain_SaysTheSignalTheBotAndTheSymbolFirst(t *testing.T) {
	message := NewStrategyBotMessageDomain(aBotRound()).Text()

	// Phone notifications show only the first line or two, so the deciding facts go first.
	firstLine := strings.Split(message, "\n")[0]
	assert.Equal(t, "🔴【出場】早盤突破 · BTCUSDT", firstLine)
}

// The direction must be readable from the words alone, not only from the coloured mark.
func TestStrategyBotMessageDomain_MarksTheDirectionWithoutRelyingOnTheMark(t *testing.T) {
	testCases := []struct {
		verdict           string
		expectedFirstLine string
	}{
		{verdict: string(position.SignalBuy), expectedFirstLine: "🟢【買入】早盤突破 · BTCUSDT"},
		{verdict: string(position.SignalSell), expectedFirstLine: "🔴【出場】早盤突破 · BTCUSDT"},
		{verdict: string(position.SignalHold), expectedFirstLine: "⚪【持有】早盤突破 · BTCUSDT"},
		// Unrecognised verdicts get no colour.
		{verdict: "shrug", expectedFirstLine: "⚪【shrug】早盤突破 · BTCUSDT"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.verdict, func(t *testing.T) {
			botRound := aBotRound()
			botRound.Verdict = testCase.verdict

			message := NewStrategyBotMessageDomain(botRound).Text()

			assert.Equal(t, testCase.expectedFirstLine, strings.Split(message, "\n")[0])
		})
	}
}

// A source reading 持有 under a 買入 headline must be labelled as the working so it is not
// mistaken for the answer.
func TestStrategyBotMessageDomain_SaysOutLoudThatTheSourceLinesAreTheWorking(t *testing.T) {
	botRound := aBotRound()
	botRound.Verdict = string(position.SignalBuy)
	botRound.SourceSignals = []StrategyBotSourceSignalDto{
		{Label: "A", AggregationInterval: "1m", Signal: string(position.SignalHold)},
	}

	message := NewStrategyBotMessageDomain(botRound).Text()

	headlineIndex := strings.Index(message, "【買入】")
	labelIndex := strings.Index(message, "各來源怎麼說")
	sourceIndex := strings.Index(message, "A（1m）：持有")

	assert.NotEqual(t, -1, labelIndex, "沒有那句標題的話，底下那行看起來就是答案")
	assert.Less(t, headlineIndex, labelIndex, "結論在最前面")
	assert.Less(t, labelIndex, sourceIndex, "標題要在它說明的那幾行之前")
}

func TestStrategyBotMessageDomain_CarriesEverythingAReaderNeedsToJudgeIt(t *testing.T) {
	message := NewStrategyBotMessageDomain(aBotRound()).Text()

	assert.Contains(t, message, "早盤突破")
	assert.Contains(t, message, "BTCUSDT")
	assert.Contains(t, message, "出場")
	assert.Contains(t, message, "64180.5")
	assert.Contains(t, message, "2026-09-16 13:00 UTC")
	assert.Contains(t, message, "均線黃金交叉（1h）：賣出")
	assert.Contains(t, message, "動能背離（5m）：賣出")
	assert.Contains(t, message, "量能異常（5m）：持有")
}

func TestStrategyBotMessageDomain_NeverCallsTheReferencePriceAFill(t *testing.T) {
	message := NewStrategyBotMessageDomain(aBotRound()).Text()

	// It is labelled a close price, not an entry price, because nothing is traded.
	assert.Contains(t, message, "收盤價")
	assert.NotContains(t, message, "成交價")
	assert.NotContains(t, message, "進場價")
}

func TestStrategyBotMessageDomain_SaysSoWhenThereIsNoPriceToQuote(t *testing.T) {
	botRound := aBotRound()
	botRound.HasReference = false

	message := NewStrategyBotMessageDomain(botRound).Text()

	// An empty slot would read as a price of nothing.
	assert.Contains(t, message, "讀不到這個交易標的的最新 K 線")
	assert.NotContains(t, message, "64180.5")
}

func TestStrategyBotMessageDomain_WritesEachSignalTheWayAPersonReadsIt(t *testing.T) {
	testCases := []struct {
		verdict      string
		expectedWord string
	}{
		{verdict: string(position.SignalBuy), expectedWord: "【買入】"},
		{verdict: string(position.SignalSell), expectedWord: "【出場】"},
		{verdict: string(position.SignalHold), expectedWord: "【持有】"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.verdict, func(t *testing.T) {
			botRound := aBotRound()
			botRound.Verdict = testCase.verdict

			assert.Contains(t,
				NewStrategyBotMessageDomain(botRound).Text(), testCase.expectedWord)
		})
	}
}

// A spot sell headline says 出場 because a flat reader cannot sell; source lines still use 買入／賣出／持有.
func TestStrategyBotMessageDomain_TellsASpotAccountToGetOutRatherThanToSell(t *testing.T) {
	message := NewStrategyBotMessageDomain(aBotRound()).Text()

	assert.Contains(t, message, "【出場】")
	assert.NotContains(t, message, "【賣出】")
	assert.Contains(t, message, "均線黃金交叉（1h）：賣出")
}

func TestStrategyBotMessageDomain_WritesAnUnrecognisedSignalOutAsItStands(t *testing.T) {
	botRound := aBotRound()
	botRound.Verdict = "shrug"

	// Unrecognised verdicts are shown as-is, never mapped onto a known one.
	assert.Contains(t, NewStrategyBotMessageDomain(botRound).Text(), "【shrug】")
}

// aSuggestedPosition stakes 5000 with exits at 62255.085 and 67389.525.
func aSuggestedPosition() PositionPlanDto {
	return PositionPlanDto{
		Stake:           decimal.NewFromInt(5000),
		Affordable:      true,
		StopLossPrice:   decimal.RequireFromString("62255.085"),
		LossAtStop:      decimal.NewFromInt(450),
		HasStopLoss:     true,
		TakeProfitPrice: decimal.RequireFromString("67389.525"),
		GainAtTarget:    decimal.NewFromInt(750),
		HasTakeProfit:   true,
	}
}

func suggestingBotRound() StrategyBotRoundDto {
	botRound := aBotRound()
	botRound.Verdict = string(position.SignalBuy)
	botRound.PositionPlan = aSuggestedPosition()
	botRound.HasPositionPlan = true

	return botRound
}

// Figures are asserted as literal strings so the test does not restate the formula.
func TestStrategyBotMessageDomain_SaysWhatToPutDownAndWhereToGetOut(t *testing.T) {
	message := NewStrategyBotMessageDomain(suggestingBotRound()).Text()

	assert.Contains(t, message, "📐 建議部位")
	assert.Contains(t, message, "開倉金額 5000")
	assert.Contains(t, message, "止損 62255.085（往下，虧 450）")
	assert.Contains(t, message, "止盈 67389.525（往上，賺 750）")
}

// The stop is always below and the target above, since a suggestion only faces one way.
func TestStrategyBotMessageDomain_SaysWhichWayEachExitLies(t *testing.T) {
	message := NewStrategyBotMessageDomain(suggestingBotRound()).Text()

	assert.Contains(t, message, "止損 62255.085（往下，虧 450）")
	assert.Contains(t, message, "止盈 67389.525（往上，賺 750）")
}

// Removed lines about trading mode and borrowing are asserted absent, since deleting their
// assertions alone would not catch them coming back.
func TestStrategyBotMessageDomain_SaysNothingAboutModesOrBorrowing(t *testing.T) {
	message := NewStrategyBotMessageDomain(suggestingBotRound()).Text()

	for _, goneWording := range []string{"交易模式", "槓桿", "名目", "強制平倉", "維持保證金"} {
		assert.NotContains(t, message, goneWording)
	}

	// Guards against the absences passing because the message emptied out.
	assert.Contains(t, message, "📐 建議部位（這個系統不下單）")
	assert.Contains(t, message, "開倉金額 5000")
	assert.Contains(t, message, "📊 各來源怎麼說")
}

// The message must say no order is placed and that report cards were produced without these exits.
func TestStrategyBotMessageDomain_AdmitsWhatTheSuggestionIsNot(t *testing.T) {
	message := NewStrategyBotMessageDomain(suggestingBotRound()).Text()

	assert.Contains(t, message, "這個系統不下單")
	assert.Contains(t, message, "回測要算進止損止盈，重演時把這兩個距離填上")
}

func TestStrategyBotMessageDomain_PrintsOnlyTheFiguresItWasGiven(t *testing.T) {
	testCases := []struct {
		name            string
		adjust          func(positionPlan *PositionPlanDto)
		expectedPresent []string
		expectedAbsent  []string
	}{
		{
			name: "a stop on its own",
			adjust: func(positionPlan *PositionPlanDto) {
				positionPlan.HasTakeProfit = false
			},
			expectedPresent: []string{"・止損 62255.085", "回測要算進止損止盈，重演時把這兩個距離填上"},
			// The bullet, not the word: the warning line names both exits.
			expectedAbsent: []string{"・止盈"},
		},
		{
			name: "a target on its own",
			adjust: func(positionPlan *PositionPlanDto) {
				positionPlan.HasStopLoss = false
			},
			expectedPresent: []string{"・止盈 67389.525", "回測要算進止損止盈，重演時把這兩個距離填上"},
			expectedAbsent:  []string{"・止損"},
		},
		{
			name: "a size with neither exit",
			adjust: func(positionPlan *PositionPlanDto) {
				positionPlan.HasStopLoss = false
				positionPlan.HasTakeProfit = false
			},
			expectedPresent: []string{"開倉金額 5000"},
			expectedAbsent:  []string{"・止損", "・止盈", "回測要算進止損止盈，重演時把這兩個距離填上"},
		},
		{
			name: "a stake the capital cannot cover",
			adjust: func(positionPlan *PositionPlanDto) {
				positionPlan.Affordable = false
				positionPlan.Stake = decimal.NewFromInt(8000)
			},
			// Shown as a shortfall, not a plain figure, so nobody places it.
			expectedPresent: []string{"部位資金不足，押不下 8000"},
			expectedAbsent:  []string{"開倉金額 8000", "・止損", "・止盈"},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			botRound := suggestingBotRound()
			testCase.adjust(&botRound.PositionPlan)

			message := NewStrategyBotMessageDomain(botRound).Text()

			for _, expected := range testCase.expectedPresent {
				assert.Contains(t, message, expected)
			}

			for _, absent := range testCase.expectedAbsent {
				assert.NotContains(t, message, absent)
			}
		})
	}
}

// Rounds with nothing to suggest produce the same message as before suggestions existed.
func TestStrategyBotMessageDomain_StaysSilentWhenThereIsNothingToSuggest(t *testing.T) {
	message := NewStrategyBotMessageDomain(aBotRound()).Text()

	assert.NotContains(t, message, "建議部位")
	assert.NotContains(t, message, "開倉金額")
	assert.NotContains(t, message, "・止損")
	assert.NotContains(t, message, "回測要算進止損止盈，重演時把這兩個距離填上")
}

// The suggestion precedes the working because readers skim to decide whether to act.
func TestStrategyBotMessageDomain_PutsTheSuggestionBeforeTheWorking(t *testing.T) {
	message := NewStrategyBotMessageDomain(suggestingBotRound()).Text()

	assert.Less(t,
		strings.Index(message, "📐 建議部位"), strings.Index(message, "📊 各來源怎麼說"))
	assert.Less(t, strings.Index(message, "💰 參考價"), strings.Index(message, "📐 建議部位"))
}

func TestStrategyBotMessageDomain_EndsWithTheRoundsNumber(t *testing.T) {
	testCases := []struct {
		name         string
		runNumber    int
		expectSuffix bool
	}{
		{name: "a booked round prints its number last", runNumber: 52, expectSuffix: true},
		{name: "a round not yet numbered prints no number", runNumber: 0, expectSuffix: false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			text := NewStrategyBotMessageDomain(StrategyBotRoundDto{
				BotName: "早盤突破", Symbol: "BTCUSDT", Verdict: string(position.SignalBuy), RunNumber: testCase.runNumber,
			}).Text()

			assert.Equal(t, testCase.expectSuffix, strings.HasSuffix(text, "\n\n🔖 Run 52"), text)
			assert.Equal(t, testCase.expectSuffix, strings.Contains(text, "Run "), text)
		})
	}
}

func aLifecycleMessage(haltReason StrategyBotHaltReasonVo) StrategyBotLifecycleMessageDomain {
	return NewStrategyBotLifecycleMessageDomain(
		"早盤突破", string(market.MarketDataKindKCandle), []string{"BTCUSDT"}, haltReason)
}

func TestStrategyBotLifecycleMessageDomain_SaysWhichBotAndWhichSymbol(t *testing.T) {
	started := aLifecycleMessage(StrategyBotHaltNone).StartedText()

	assert.Contains(t, started, "早盤突破")
	assert.Contains(t, started, "BTCUSDT")
}

func TestStrategyBotLifecycleMessageDomain_IsToldApartFromARoundInTheFirstCharacters(t *testing.T) {
	// The first three characters must tell a bot's own news from a signal to act on.
	assert.Contains(t, aLifecycleMessage(StrategyBotHaltNone).StartedText(), "【已啟動】")
	assert.Contains(t, aLifecycleMessage(StrategyBotHaltNone).StoppedText(), "【已停止】")
	assert.Contains(t, aLifecycleMessage(StrategyBotHaltScriptFailed).StoppedText(), "【已停擺】")
}

func TestStrategyBotLifecycleMessageDomain_DistinguishesBeingStoppedFromBreaking(t *testing.T) {
	// A stop by the owner's own hand needs nothing done; one by the system does.
	stopped := aLifecycleMessage(StrategyBotHaltNone).StoppedText()
	assert.NotContains(t, stopped, "原因")
	assert.NotContains(t, stopped, "再按一次啟動")

	halted := aLifecycleMessage(StrategyBotHaltScriptFailed).StoppedText()
	assert.Contains(t, halted, "原因")
	assert.Contains(t, halted, "再按一次啟動")
}

func TestStrategyBotLifecycleMessageDomain_SaysWhichHaltItWas(t *testing.T) {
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

func TestStrategyBotLifecycleMessageDomain_DoesNotRepeatTheConditionBackAtItsOwner(t *testing.T) {
	// The condition is not repeated: it is too long, and out of date after the next edit.
	started := aLifecycleMessage(StrategyBotHaltNone).StartedText()

	assert.NotContains(t, started, "買入")
	assert.NotContains(t, started, "賣出")
}

func TestStrategyBotLifecycleMessageDomain_NamesEverySymbolTheBotWatches(t *testing.T) {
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

func TestStrategyBotLifecycleMessageDomain_TellsOfOneSymbolHaltingWhileTheRestCarryOn(t *testing.T) {
	notice := NewStrategyBotLifecycleMessageDomain(
		"早盤突破", string(market.MarketDataKindContractKCandle), []string{"ETHUSDT"}, StrategyBotHaltScriptFailed).
		WatchedSymbolHaltedText()

	assert.True(t, strings.HasPrefix(notice, "【標的停擺】"))
	assert.Contains(t, notice, "ETHUSDT 永續合約")
	assert.Contains(t, notice, "原因：它用到的某一支策略腳本算不出來。")
	assert.Contains(t, notice, "其他標的照常")
}
