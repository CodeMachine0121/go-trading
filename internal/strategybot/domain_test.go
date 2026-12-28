package strategybot

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// aBotWriteDto passes every rule, so each test changes only the field under test.
func aBotWriteDto() StrategyBotWriteDto {
	return StrategyBotWriteDto{
		OwnerID:                7,
		Name:                   "早盤突破",
		Symbols:                []string{"BTCUSDT"},
		TradingStrategyID:      9,
		TriggerIntervalMinutes: 5,
	}
}

func TestNewStrategyBotDomainAcceptsAWellFormedBot(t *testing.T) {
	strategyBot, buildError := NewStrategyBotDomain(aBotWriteDto())
	require.NoError(t, buildError)

	botEntity := strategyBot.ToEntity()

	assert.Equal(t, uint(7), botEntity.OwnerID)
	assert.Equal(t, "早盤突破", botEntity.Name)
	assert.Equal(t, []string{"BTCUSDT"}, botEntity.Symbols())
	assert.Equal(t, uint(9), botEntity.TradingStrategyID)
	assert.Equal(t, 5, botEntity.TriggerIntervalMinutes)
	assert.Equal(t, string(StrategyBotStopped), botEntity.RunState)
}

func TestNewStrategyBotDomainKeepsNeitherBlanksNorAnIdentifierItWasNotGiven(t *testing.T) {
	writeDto := aBotWriteDto()
	writeDto.Name = "  早盤突破  "
	writeDto.Symbols = []string{"  BTCUSDT  "}

	strategyBot, buildError := NewStrategyBotDomain(writeDto)
	require.NoError(t, buildError)

	botEntity := strategyBot.ToEntity()
	assert.Equal(t, "早盤突破", botEntity.Name)
	assert.Equal(t, []string{"BTCUSDT"}, botEntity.Symbols())
}

func TestNewStrategyBotDomainRefusals(t *testing.T) {
	testCases := []struct {
		name            string
		mutate          func(writeDto *StrategyBotWriteDto)
		expectedMessage string
	}{
		{
			name:            "a bot with nobody behind it",
			mutate:          func(writeDto *StrategyBotWriteDto) { writeDto.OwnerID = 0 },
			expectedMessage: "必須屬於一位使用者",
		},
		{
			name:            "a name of only blanks",
			mutate:          func(writeDto *StrategyBotWriteDto) { writeDto.Name = "   " },
			expectedMessage: "取一個名稱",
		},
		{
			name: "a name one character over the limit",
			mutate: func(writeDto *StrategyBotWriteDto) {
				writeDto.Name = strings.Repeat("名", 129)
			},
			expectedMessage: "長度上限為 128 個字",
		},
		{
			// PostgreSQL cannot store NUL in text, so it is refused as a bad name rather
			// than failing at storage.
			name:            "a name carrying a null character",
			mutate:          func(writeDto *StrategyBotWriteDto) { writeDto.Name = "早盤\x00突破" },
			expectedMessage: "不得包含空字元",
		},
		{
			name:            "no symbol to watch",
			mutate:          func(writeDto *StrategyBotWriteDto) { writeDto.Symbols = nil },
			expectedMessage: "必須指定這台機器人要盯哪些交易標的",
		},
		{
			name: "one more symbol than a bot may watch",
			mutate: func(writeDto *StrategyBotWriteDto) {
				writeDto.Symbols = distinctWatchedSymbols(11)
			},
			expectedMessage: "一台機器人最多盯 10 個交易標的",
		},
		{
			name: "the same symbol twice, written in different cases",
			mutate: func(writeDto *StrategyBotWriteDto) {
				writeDto.Symbols = []string{"BTCUSDT", "btcusdt"}
			},
			expectedMessage: "交易標的 BTCUSDT 重複了",
		},
		{
			name:            "a blank among the symbols",
			mutate:          func(writeDto *StrategyBotWriteDto) { writeDto.Symbols = []string{"BTCUSDT", "  "} },
			expectedMessage: "必須指定交易標的",
		},
		{
			name:            "a trigger interval of nothing",
			mutate:          func(writeDto *StrategyBotWriteDto) { writeDto.TriggerIntervalMinutes = 0 },
			expectedMessage: "觸發間隔必須大於零",
		},
		{
			name:            "a trigger interval one minute over a day",
			mutate:          func(writeDto *StrategyBotWriteDto) { writeDto.TriggerIntervalMinutes = 1441 },
			expectedMessage: "觸發間隔上限是 1440 分鐘",
		},
		{
			name:            "no trading strategy named",
			mutate:          func(writeDto *StrategyBotWriteDto) { writeDto.TradingStrategyID = 0 },
			expectedMessage: "必須指名這台機器人要用哪一份交易策略",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			writeDto := aBotWriteDto()
			testCase.mutate(&writeDto)

			_, buildError := NewStrategyBotDomain(writeDto)

			require.ErrorIs(t, buildError, ErrStrategyBotValidation)
			assert.ErrorContains(t, buildError, testCase.expectedMessage)
		})
	}
}

// A bot only names a trading strategy, so several bots can share one set of rules.
func TestNewStrategyBotDomainCarriesNoRulesOfItsOwn(t *testing.T) {
	strategyBot, buildError := NewStrategyBotDomain(aBotWriteDto())
	require.NoError(t, buildError)

	botEntity := strategyBot.ToEntity()

	assert.Equal(t, uint(9), botEntity.TradingStrategyID)
	assert.Zero(t, botEntity.TradingStrategy.ID)
}

// Lower-case symbols are normalised rather than refused so writes and later reads agree.
func TestNewStrategyBotDomainStoresTheSymbolInOneCase(t *testing.T) {
	testCases := []struct {
		name           string
		writtenSymbol  string
		expectedSymbol string
	}{
		{name: "已經是大寫的原樣存起來", writtenSymbol: "BTCUSDT", expectedSymbol: "BTCUSDT"},
		{name: "小寫的存成大寫", writtenSymbol: "btcusdt", expectedSymbol: "BTCUSDT"},
		{name: "大小寫混著的也存成大寫", writtenSymbol: "BtcUsdt", expectedSymbol: "BTCUSDT"},
		{name: "前後的空白照樣去掉", writtenSymbol: "  ethusdt  ", expectedSymbol: "ETHUSDT"},
		{name: "沒有大小寫之分的台股代號原樣存起來", writtenSymbol: "0050", expectedSymbol: "0050"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			writeDto := aBotWriteDto()
			writeDto.Symbols = []string{testCase.writtenSymbol}

			strategyBot, buildError := NewStrategyBotDomain(writeDto)
			require.NoError(t, buildError)

			assert.Equal(t, []string{testCase.expectedSymbol}, strategyBot.ToEntity().Symbols())
		})
	}
}

// aPositionPlannedBotWriteDto stakes a tenth of 50000 with 3% and 5% exits.
func aPositionPlannedBotWriteDto() StrategyBotWriteDto {
	writeDto := aBotWriteDto()
	writeDto.PositionPlan = PositionPlanSettingsDto{
		Capital:              decimal.NewFromInt(50000),
		SizingMode:           string(position.PositionSizingModePercentage),
		SizingValue:          decimal.NewFromInt(10),
		StopLossPercentage:   decimal.NewFromInt(3),
		TakeProfitPercentage: decimal.NewFromInt(5),
	}

	return writeDto
}

func TestNewStrategyBotDomainKeepsThePositionPlanItWasGiven(t *testing.T) {
	strategyBot, buildError := NewStrategyBotDomain(aPositionPlannedBotWriteDto())
	require.NoError(t, buildError)

	botEntity := strategyBot.ToEntity()

	assert.Equal(t, "50000", botEntity.PositionPlanCapital.String())
	assert.Equal(t,
		string(position.PositionSizingModePercentage), botEntity.PositionPlanSizingMode)
	assert.Equal(t, "10", botEntity.PositionPlanSizingValue.String())
	assert.Equal(t, "3", botEntity.PositionPlanStopLossPercentage.String())
	assert.Equal(t, "5", botEntity.PositionPlanTakeProfitPercentage.String())
}

// Bots stored before position plans existed read as having none.
func TestNewStrategyBotDomainAcceptsABotWithNoPositionPlan(t *testing.T) {
	strategyBot, buildError := NewStrategyBotDomain(aBotWriteDto())
	require.NoError(t, buildError)

	assert.True(t, strategyBot.ToEntity().PositionPlanCapital.IsZero())
}

func TestNewStrategyBotDomainRefusesAPositionPlanItCannotUse(t *testing.T) {
	testCases := []struct {
		name          string
		adjust        func(settings *PositionPlanSettingsDto)
		expectedWords string
	}{
		{
			// The replay's own wording is reused so bots and replays cannot disagree.
			name: "a percentage above a hundred",
			adjust: func(settings *PositionPlanSettingsDto) {
				settings.SizingValue = decimal.NewFromInt(150)
			},
			expectedWords: "百分比必須大於零且不超過一百",
		},
		{
			name: "a sizing mode nobody offers",
			adjust: func(settings *PositionPlanSettingsDto) {
				settings.SizingMode = "dayTrade"
			},
			expectedWords: "每次開倉押多少只能是",
		},
		{
			name: "a negative stop distance",
			adjust: func(settings *PositionPlanSettingsDto) {
				settings.StopLossPercentage = decimal.NewFromInt(-3)
			},
			expectedWords: "停損距離不得為負",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			writeDto := aPositionPlannedBotWriteDto()
			testCase.adjust(&writeDto.PositionPlan)

			_, buildError := NewStrategyBotDomain(writeDto)

			require.Error(t, buildError)
			assert.ErrorIs(t, buildError, ErrStrategyBotValidation)
			assert.Contains(t, buildError.Error(), testCase.expectedWords)
			assert.NotContains(t, buildError.Error(), "backtest")
		})
	}
}

func TestNewStrategyBotDomainRefusesBorrowing(t *testing.T) {
	testCases := []struct {
		name          string
		leverage      string
		expectsSaving bool
	}{
		{
			name:          "there is nobody here to borrow from",
			leverage:      "1.8",
			expectsSaving: false,
		},
		{
			name:          "suggesting no leverage at all",
			leverage:      "0",
			expectsSaving: true,
		},
		{
			name:          "suggesting one times, which is not a loan",
			leverage:      "1",
			expectsSaving: true,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			writeDto := aPositionPlannedBotWriteDto()
			writeDto.DeclaredLeverage = decimal.RequireFromString(testCase.leverage)

			_, buildError := NewStrategyBotDomain(writeDto)

			if testCase.expectsSaving {
				require.NoError(t, buildError)
				return
			}

			require.Error(t, buildError)
			assert.ErrorIs(t, buildError, ErrStrategyBotValidation)
			// Same wording as the replay, since both use one model.
			assert.Contains(t, buildError.Error(),
				"這個系統只重演現貨，開不了槓桿——現貨是拿現金換東西，沒有人借錢給你")
		})
	}
}

// A negative multiplier is refused, not read as one, now that bots and replays share the
// leverage rule.
func TestNewStrategyBotDomainRefusesANegativeMultiplierRatherThanReadingItAsOne(t *testing.T) {
	writeDto := aPositionPlannedBotWriteDto()
	writeDto.DeclaredLeverage = decimal.RequireFromString("-2")

	_, buildError := NewStrategyBotDomain(writeDto)

	require.Error(t, buildError)
	assert.ErrorIs(t, buildError, ErrStrategyBotValidation)
	assert.Contains(t, buildError.Error(), "槓桿倍數不得小於 1 倍")
}

// distinctWatchedSymbols makes count different symbols.
func distinctWatchedSymbols(count int) []string {
	symbols := make([]string, 0, count)
	for index := range count {
		symbols = append(symbols, fmt.Sprintf("COIN%dUSDT", index))
	}

	return symbols
}

func TestNewStrategyBotDomainWatchesEverySymbolItIsGiven(t *testing.T) {
	testCases := []struct {
		name            string
		writtenSymbols  []string
		expectedSymbols []string
	}{
		{name: "two symbols in the owner's order, in one case",
			writtenSymbols: []string{"btcusdt", "ETHUSDT"}, expectedSymbols: []string{"BTCUSDT", "ETHUSDT"}},
		{name: "exactly one", writtenSymbols: []string{"SOLUSDT"}, expectedSymbols: []string{"SOLUSDT"}},
		{name: "exactly as many as a bot may watch",
			writtenSymbols: distinctWatchedSymbols(10), expectedSymbols: distinctWatchedSymbols(10)},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			writeDto := aBotWriteDto()
			writeDto.Symbols = testCase.writtenSymbols

			strategyBot, buildError := NewStrategyBotDomain(writeDto)
			require.NoError(t, buildError)

			botEntity := strategyBot.ToEntity()
			assert.Equal(t, testCase.expectedSymbols, botEntity.Symbols())
			for _, watchedSymbol := range botEntity.WatchedSymbols {
				assert.Empty(t, watchedSymbol.LastSentSignal)
				assert.Empty(t, watchedSymbol.HaltReason)
			}
		})
	}
}

func TestStrategyBotDomainNamesTheWatchedSymbolsARewriteDrops(t *testing.T) {
	storedBot := StrategyBot{WatchedSymbols: []StrategyBotWatchedSymbol{
		{Symbol: "BTCUSDT"}, {Symbol: "ETHUSDT"}, {Symbol: "SOLUSDT"},
	}}
	writeDto := aBotWriteDto()
	writeDto.Symbols = []string{"SOLUSDT", "BTCUSDT", "XRPUSDT"}

	strategyBot, buildError := NewStrategyBotDomain(writeDto)
	require.NoError(t, buildError)

	droppedSymbols := []string{}
	for _, droppedSymbol := range strategyBot.WatchedSymbolsDroppedFrom(storedBot) {
		droppedSymbols = append(droppedSymbols, droppedSymbol.Symbol())
	}
	assert.Equal(t, []string{"ETHUSDT"}, droppedSymbols)
}

func aStoredBot(runState StrategyBotRunStateVo) StrategyBot {
	return StrategyBot{
		ID:                     3,
		OwnerID:                7,
		Name:                   "早盤突破",
		TriggerIntervalMinutes: 5,
		RunState:               string(runState),
		WatchedSymbols: []StrategyBotWatchedSymbol{
			{StrategyBotID: 3, Symbol: "BTCUSDT"},
			{StrategyBotID: 3, Symbol: "ETHUSDT"},
		},
	}
}

func TestStrategyBotRunStateStartPutsTheBotToWorkImmediatelyAndForgetsWhatItSaid(t *testing.T) {
	roundDueAt := time.Date(2026, 9, 16, 12, 0, 0, 0, time.UTC)
	storedBot := aStoredBot(StrategyBotStopped)
	storedBot.HaltReason = string(StrategyBotHaltScriptFailed)
	storedBot.WatchedSymbols[0].LastSentSignal = string(position.SignalBuy)
	storedBot.WatchedSymbols[0].LastSentRoundDueAt = &roundDueAt
	storedBot.WatchedSymbols[0].AutoOrderPositionDirection = string(position.TargetPositionLong)
	storedBot.WatchedSymbols[0].AutoOrderPositionQuantity = decimal.RequireFromString("0.01")
	storedBot.WatchedSymbols[1].HaltReason = string(StrategyBotHaltScriptFailed)
	storedBot.WatchedSymbols[1].Conflicting = true

	now := time.Date(2026, 9, 16, 13, 0, 0, 0, time.UTC)

	startedBot := NewStrategyBotRunStateDomain(storedBot).Start(now)

	assert.Equal(t, string(StrategyBotRunning), startedBot.RunState)
	// Due immediately so a long interval does not delay the first round after starting.
	assert.Equal(t, now, startedBot.NextRunAt)
	assert.Empty(t, startedBot.HaltReason)
	for _, watchedSymbol := range startedBot.WatchedSymbols {
		// Clearing the last signal makes the first conclusion after a start always go out.
		assert.Empty(t, watchedSymbol.LastSentSignal)
		assert.Nil(t, watchedSymbol.LastSentRoundDueAt)
		assert.False(t, watchedSymbol.Conflicting)
		assert.Empty(t, watchedSymbol.HaltReason)
	}
	// What auto orders opened is not forgotten by a restart.
	assert.Equal(t, string(position.TargetPositionLong), startedBot.WatchedSymbols[0].AutoOrderPositionDirection)
	assert.True(t, decimal.RequireFromString("0.01").Equal(startedBot.WatchedSymbols[0].AutoOrderPositionQuantity))
	// The stored bot it was read from is left as it was.
	assert.Equal(t, string(position.SignalBuy), storedBot.WatchedSymbols[0].LastSentSignal)
}

func TestStrategyBotRunStateStopAndHaltDifferOnlyInWhetherAnybodyHasToFixSomething(t *testing.T) {
	storedBot := aStoredBot(StrategyBotRunning)
	storedBot.HaltReason = string(StrategyBotHaltScriptFailed)

	stoppedBot := NewStrategyBotRunStateDomain(storedBot).Stop()
	assert.Equal(t, string(StrategyBotStopped), stoppedBot.RunState)
	assert.Empty(t, stoppedBot.HaltReason)

	haltedAt := time.Date(2026, 9, 16, 13, 2, 0, 0, time.UTC)
	haltedBot := NewStrategyBotRunStateDomain(aStoredBot(StrategyBotRunning)).Halt(
		StrategyBotHaltCredentialRejected, haltedAt)
	assert.Equal(t, string(StrategyBotStopped), haltedBot.RunState)
	assert.Equal(t, string(StrategyBotHaltCredentialRejected), haltedBot.HaltReason)
	// Moved so a round still in flight for the bot can no longer be booked onto it.
	assert.Equal(t, haltedAt, haltedBot.NextRunAt)
}

func TestStrategyBotRunStateRequireEditable(t *testing.T) {
	assert.NoError(t,
		NewStrategyBotRunStateDomain(aStoredBot(StrategyBotStopped)).CheckEditable())

	editableError := NewStrategyBotRunStateDomain(
		aStoredBot(StrategyBotRunning)).CheckEditable()

	require.ErrorIs(t, editableError, ErrStrategyBotRunning)
	assert.ErrorContains(t, editableError, "要先停止它才改得動")
}

func TestStrategyBotRunStateRequireStartable(t *testing.T) {
	testCases := []struct {
		name               string
		hasDeliverySetting bool
		runningBotCount    int
		expectedSentinel   error
		expectedMessage    string
	}{
		{
			name:               "somewhere to speak and room to spare",
			hasDeliverySetting: true,
			runningBotCount:    9,
		},
		{
			name:               "nowhere to be spoken to",
			hasDeliverySetting: false,
			runningBotCount:    0,
			expectedSentinel:   ErrStrategyBotDeliveryNotConfigured,
			expectedMessage:    "要先完成 Telegram 設定",
		},
		{
			name:               "already running as many as allowed",
			hasDeliverySetting: true,
			runningBotCount:    10,
			expectedSentinel:   ErrStrategyBotRunningLimitReached,
			expectedMessage:    "上限是 10 台",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			startableError := NewStrategyBotRunStateDomain(
				aStoredBot(StrategyBotStopped)).CheckStartable(
				testCase.hasDeliverySetting, testCase.runningBotCount)

			if testCase.expectedSentinel == nil {
				assert.NoError(t, startableError)
				return
			}

			require.ErrorIs(t, startableError, testCase.expectedSentinel)
			assert.ErrorContains(t, startableError, testCase.expectedMessage)
		})
	}
}

func TestStrategyBotRunStateIsRunning(t *testing.T) {
	assert.True(t,
		NewStrategyBotRunStateDomain(aStoredBot(StrategyBotRunning)).IsRunning())
	assert.False(t,
		NewStrategyBotRunStateDomain(aStoredBot(StrategyBotStopped)).IsRunning())
}

func TestStrategyBotWatchedSymbolConcluded(t *testing.T) {
	roundDueAt := time.Date(2026, 9, 16, 12, 59, 0, 0, time.UTC)

	testCases := []struct {
		name                   string
		lastSentSignal         string
		sentSignal             position.SignalVo
		conflicting            bool
		expectedLastSentSignal string
	}{
		{
			name:                   "a message that was queued becomes the new last signal",
			lastSentSignal:         "",
			sentSignal:             position.SignalBuy,
			expectedLastSentSignal: string(position.SignalBuy),
		},
		{
			// An unsent conclusion leaves the last signal alone so the next round offers it again.
			name:                   "a round that sent nothing leaves the last signal alone",
			lastSentSignal:         string(position.SignalBuy),
			sentSignal:             "",
			expectedLastSentSignal: string(position.SignalBuy),
		},
		{
			name:                   "a conflicting round leaves the last signal alone and marks the symbol",
			lastSentSignal:         string(position.SignalBuy),
			sentSignal:             "",
			conflicting:            true,
			expectedLastSentSignal: string(position.SignalBuy),
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			concludedSymbol := NewStrategyBotWatchedSymbolDomain(StrategyBotWatchedSymbol{
				Symbol: "ETHUSDT", LastSentSignal: testCase.lastSentSignal,
			}).Concluded(roundDueAt, testCase.sentSignal, "", testCase.conflicting)

			assert.Equal(t, testCase.expectedLastSentSignal, concludedSymbol.LastSentSignal)
			// The round that said the signal is remembered with it, so only that round's message can make the symbol forget it.
			if testCase.sentSignal != "" {
				require.NotNil(t, concludedSymbol.LastSentRoundDueAt)
				assert.Equal(t, roundDueAt, *concludedSymbol.LastSentRoundDueAt)
			} else {
				assert.Nil(t, concludedSymbol.LastSentRoundDueAt)
			}
			assert.Equal(t, testCase.conflicting, concludedSymbol.Conflicting)
		})
	}
}

func TestStrategyBotWatchedSymbolRequireRemovable(t *testing.T) {
	testCases := []struct {
		name                  string
		positionDirection     position.TargetPositionVo
		hasUnsettledAutoOrder bool
		expectedSentinel      error
		expectedMessage       string
	}{
		{name: "flat and with nothing in flight", positionDirection: ""},
		{name: "a position recorded as flat", positionDirection: position.TargetPositionFlat},
		{
			name: "still holding what auto orders opened", positionDirection: position.TargetPositionLong,
			expectedSentinel: ErrStrategyBotWatchedSymbolHoldsPosition,
			expectedMessage:  "ETHUSDT 還有機器人持倉，要先讓它空手才能移除",
		},
		{
			name: "an auto order not yet done", positionDirection: "", hasUnsettledAutoOrder: true,
			expectedSentinel: ErrStrategyBotWatchedSymbolAutoOrderOutstanding,
			expectedMessage:  "ETHUSDT 還有沒做完的自動下單，要等它做完才能移除",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			removableError := NewStrategyBotWatchedSymbolDomain(StrategyBotWatchedSymbol{
				Symbol: "ETHUSDT", AutoOrderPositionDirection: string(testCase.positionDirection),
			}).CheckRemovable(testCase.hasUnsettledAutoOrder)

			if testCase.expectedSentinel == nil {
				assert.NoError(t, removableError)
				return
			}

			require.ErrorIs(t, removableError, testCase.expectedSentinel)
			assert.ErrorContains(t, removableError, testCase.expectedMessage)
		})
	}
}

// aWatchedSymbolOutcome reads one symbol's outcome as the round's DTO would carry it.
func aWatchedSymbolOutcome(
	symbol string, kind string, haltReason StrategyBotHaltReasonVo, verdict tradingstrategy.StrategyBotVerdictVo,
	sentSignal position.SignalVo, conflicting bool,
) StrategyBotWatchedSymbolRoundOutcomeDto {
	return StrategyBotWatchedSymbolRoundOutcomeDto{
		Symbol: symbol, Kind: kind, HaltReason: string(haltReason), Verdict: string(verdict),
		SentSignal: string(sentSignal), Conflicting: conflicting,
	}
}

func TestStrategyBotRoundOutcomeApplyTo(t *testing.T) {
	now := time.Date(2026, 9, 16, 13, 0, 0, 0, time.UTC)
	dueAt := now.Add(-time.Minute)

	testCases := []struct {
		name                     string
		alreadyHaltedSymbols     []string
		watchedSymbolOutcomes    []StrategyBotWatchedSymbolRoundOutcomeDto
		expectedRunState         StrategyBotRunStateVo
		expectedBotHaltReason    StrategyBotHaltReasonVo
		expectedLastSentSignals  []string
		expectedConflicting      []bool
		expectedSymbolHalts      []string
		expectsTheClockScheduled bool
	}{
		{
			name: "each symbol keeps its own conclusion",
			watchedSymbolOutcomes: []StrategyBotWatchedSymbolRoundOutcomeDto{
				aWatchedSymbolOutcome("BTCUSDT", "concluded", "", tradingstrategy.StrategyBotVerdictConflict, "", true),
				aWatchedSymbolOutcome("ETHUSDT", "concluded", "", tradingstrategy.StrategyBotVerdictSell, position.SignalSell, false),
			},
			expectedRunState:         StrategyBotRunning,
			expectedLastSentSignals:  []string{string(position.SignalBuy), string(position.SignalSell)},
			expectedConflicting:      []bool{true, false},
			expectedSymbolHalts:      []string{"", ""},
			expectsTheClockScheduled: true,
		},
		{
			name: "a skipped symbol moves nothing of its own",
			watchedSymbolOutcomes: []StrategyBotWatchedSymbolRoundOutcomeDto{
				aWatchedSymbolOutcome("BTCUSDT", "skipped", "", "", "", false),
				aWatchedSymbolOutcome("ETHUSDT", "concluded", "", tradingstrategy.StrategyBotVerdictBuy, "", false),
			},
			expectedRunState:         StrategyBotRunning,
			expectedLastSentSignals:  []string{string(position.SignalBuy), string(position.SignalBuy)},
			expectedConflicting:      []bool{true, false},
			expectedSymbolHalts:      []string{"", ""},
			expectsTheClockScheduled: true,
		},
		{
			name: "a symbol halting on its own leaves the bot running",
			watchedSymbolOutcomes: []StrategyBotWatchedSymbolRoundOutcomeDto{
				aWatchedSymbolOutcome("BTCUSDT", "concluded", "", tradingstrategy.StrategyBotVerdictBuy, "", false),
				aWatchedSymbolOutcome("ETHUSDT", "watchedSymbolHalted", StrategyBotHaltScriptFailed, "", "", false),
			},
			expectedRunState:         StrategyBotRunning,
			expectedLastSentSignals:  []string{string(position.SignalBuy), string(position.SignalBuy)},
			expectedConflicting:      []bool{false, true},
			expectedSymbolHalts:      []string{"", string(StrategyBotHaltScriptFailed)},
			expectsTheClockScheduled: true,
		},
		{
			name:                 "the last symbol halting stops the bot for its reason",
			alreadyHaltedSymbols: []string{"ETHUSDT"},
			watchedSymbolOutcomes: []StrategyBotWatchedSymbolRoundOutcomeDto{
				aWatchedSymbolOutcome("BTCUSDT", "watchedSymbolHalted", StrategyBotHaltOrderFlowRefused, "", "", false),
			},
			expectedRunState:        StrategyBotStopped,
			expectedBotHaltReason:   StrategyBotHaltOrderFlowRefused,
			expectedLastSentSignals: []string{string(position.SignalBuy), string(position.SignalBuy)},
			expectedConflicting:     []bool{true, true},
			expectedSymbolHalts:     []string{string(StrategyBotHaltOrderFlowRefused), string(StrategyBotHaltScriptFailed)},
		},
		{
			name: "every symbol halting in one round stops the bot for the last one's reason",
			watchedSymbolOutcomes: []StrategyBotWatchedSymbolRoundOutcomeDto{
				aWatchedSymbolOutcome("BTCUSDT", "watchedSymbolHalted", StrategyBotHaltOrderFlowRefused, "", "", false),
				aWatchedSymbolOutcome("ETHUSDT", "watchedSymbolHalted", StrategyBotHaltScriptFailed, "", "", false),
			},
			expectedRunState:        StrategyBotStopped,
			expectedBotHaltReason:   StrategyBotHaltScriptFailed,
			expectedLastSentSignals: []string{string(position.SignalBuy), string(position.SignalBuy)},
			expectedConflicting:     []bool{true, true},
			expectedSymbolHalts:     []string{string(StrategyBotHaltOrderFlowRefused), string(StrategyBotHaltScriptFailed)},
		},
		{
			name: "a failure every symbol meets stops the whole bot",
			watchedSymbolOutcomes: []StrategyBotWatchedSymbolRoundOutcomeDto{
				aWatchedSymbolOutcome("BTCUSDT", "halted", StrategyBotHaltTradingStrategyUnavailable, "", "", false),
				aWatchedSymbolOutcome("ETHUSDT", "halted", StrategyBotHaltTradingStrategyUnavailable, "", "", false),
			},
			expectedRunState:        StrategyBotStopped,
			expectedBotHaltReason:   StrategyBotHaltTradingStrategyUnavailable,
			expectedLastSentSignals: []string{string(position.SignalBuy), string(position.SignalBuy)},
			expectedConflicting:     []bool{true, true},
			expectedSymbolHalts:     []string{"", ""},
		},
		{
			name: "a halt without a reason reads as a skip",
			watchedSymbolOutcomes: []StrategyBotWatchedSymbolRoundOutcomeDto{
				aWatchedSymbolOutcome("BTCUSDT", "halted", "", "", "", false),
				aWatchedSymbolOutcome("ETHUSDT", "watchedSymbolHalted", "", "", "", false),
			},
			expectedRunState:         StrategyBotRunning,
			expectedLastSentSignals:  []string{string(position.SignalBuy), string(position.SignalBuy)},
			expectedConflicting:      []bool{true, true},
			expectedSymbolHalts:      []string{"", ""},
			expectsTheClockScheduled: true,
		},
		{
			name: "a symbol dropped while the round ran changes nothing",
			watchedSymbolOutcomes: []StrategyBotWatchedSymbolRoundOutcomeDto{
				aWatchedSymbolOutcome("SOLUSDT", "watchedSymbolHalted", StrategyBotHaltScriptFailed, "", "", false),
			},
			expectedRunState:         StrategyBotRunning,
			expectedLastSentSignals:  []string{string(position.SignalBuy), string(position.SignalBuy)},
			expectedConflicting:      []bool{true, true},
			expectedSymbolHalts:      []string{"", ""},
			expectsTheClockScheduled: true,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			storedBot := aStoredBot(StrategyBotRunning)
			for index := range storedBot.WatchedSymbols {
				storedBot.WatchedSymbols[index].LastSentSignal = string(position.SignalBuy)
				storedBot.WatchedSymbols[index].Conflicting = true
				if slices.Contains(testCase.alreadyHaltedSymbols, storedBot.WatchedSymbols[index].Symbol) {
					storedBot.WatchedSymbols[index].HaltReason = string(StrategyBotHaltScriptFailed)
				}
			}

			endedBot, botHaltReason := NewStrategyBotRoundOutcomeDomain(StrategyBotRoundOutcomeDto{
				WatchedSymbolOutcomes: testCase.watchedSymbolOutcomes,
			}).ApplyTo(NewStrategyBotRunStateDomain(storedBot), dueAt, now)

			assert.Equal(t, string(testCase.expectedRunState), endedBot.RunState)
			assert.Equal(t, testCase.expectedBotHaltReason, botHaltReason)
			assert.Equal(t, string(testCase.expectedBotHaltReason), endedBot.HaltReason)
			for index, watchedSymbol := range endedBot.WatchedSymbols {
				assert.Equal(t, testCase.expectedLastSentSignals[index], watchedSymbol.LastSentSignal, watchedSymbol.Symbol)
				assert.Equal(t, testCase.expectedConflicting[index], watchedSymbol.Conflicting, watchedSymbol.Symbol)
				assert.Equal(t, testCase.expectedSymbolHalts[index], watchedSymbol.HaltReason, watchedSymbol.Symbol)
			}
			if testCase.expectsTheClockScheduled {
				// Measured from the round that ran, so missed rounds are never made up.
				assert.Equal(t, now.Add(5*time.Minute), endedBot.NextRunAt)
			} else {
				// Moved so a round still in flight can no longer be booked onto the halted bot.
				assert.Equal(t, now, endedBot.NextRunAt)
			}
		})
	}
}

func TestStrategyBotWatchedSymbolRoundOutcomeRecordedResult(t *testing.T) {
	testCases := []struct {
		name           string
		outcome        StrategyBotWatchedSymbolRoundOutcomeDto
		expectedResult StrategyBotRoundResultVo
	}{
		{
			name:           "買入就記買入",
			outcome:        aWatchedSymbolOutcome("BTCUSDT", "concluded", "", tradingstrategy.StrategyBotVerdictBuy, position.SignalBuy, false),
			expectedResult: StrategyBotRoundResultBuy,
		},
		{
			// 記的是這一輪想的判斷，而非送出的訊號。
			name:           "想了買入但沒送出去，還是記買入",
			outcome:        aWatchedSymbolOutcome("BTCUSDT", "concluded", "", tradingstrategy.StrategyBotVerdictBuy, "", false),
			expectedResult: StrategyBotRoundResultBuy,
		},
		{
			name:           "賣出就記賣出",
			outcome:        aWatchedSymbolOutcome("BTCUSDT", "concluded", "", tradingstrategy.StrategyBotVerdictSell, position.SignalSell, false),
			expectedResult: StrategyBotRoundResultSell,
		},
		{
			name:           "沒有結論記成持有",
			outcome:        aWatchedSymbolOutcome("BTCUSDT", "concluded", "", tradingstrategy.StrategyBotVerdictNone, "", false),
			expectedResult: StrategyBotRoundResultHold,
		},
		{
			// 打架與持有分開記：持有在等市場，打架在等主人改條件。
			name:           "打架就記打架",
			outcome:        aWatchedSymbolOutcome("BTCUSDT", "concluded", "", tradingstrategy.StrategyBotVerdictConflict, "", true),
			expectedResult: StrategyBotRoundResultConflict,
		},
		{
			name:           "跳過記成持有",
			outcome:        aWatchedSymbolOutcome("BTCUSDT", "skipped", "", "", "", false),
			expectedResult: StrategyBotRoundResultHold,
		},
		{
			name:           "標的停擺記成持有",
			outcome:        aWatchedSymbolOutcome("BTCUSDT", "watchedSymbolHalted", StrategyBotHaltScriptFailed, "", "", false),
			expectedResult: StrategyBotRoundResultHold,
		},
		{
			name:           "整台停擺記成持有",
			outcome:        aWatchedSymbolOutcome("BTCUSDT", "halted", StrategyBotHaltTradingStrategyUnavailable, "", "", false),
			expectedResult: StrategyBotRoundResultHold,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			assert.Equal(t, testCase.expectedResult,
				NewStrategyBotWatchedSymbolRoundOutcomeDomain(testCase.outcome).RecordedResult())
		})
	}
}

func TestARefusedMessageHaltsTheBotForTheReasonItsOwnerCanFix(t *testing.T) {
	haltedAt := time.Date(2026, 10, 2, 8, 0, 0, 0, time.UTC)
	testCases := []struct {
		name               string
		refusal            pendingmessage.PendingMessageAbandonReasonVo
		expectedHaltReason StrategyBotHaltReasonVo
	}{
		{"a rejected token", pendingmessage.PendingMessageAbandonedCredentialRejected, StrategyBotHaltCredentialRejected},
		{"an unknown chat", pendingmessage.PendingMessageAbandonedDestinationNotFound, StrategyBotHaltDestinationNotFound},
		{"a removed delivery setting", pendingmessage.PendingMessageAbandonedDeliveryNotConfigured, StrategyBotHaltDeliveryNotConfigured},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			halted, haltError := NewStrategyBotRunStateDomain(StrategyBot{RunState: string(StrategyBotRunning)}).
				HaltForRefusedMessage(testCase.refusal, haltedAt)

			require.NoError(t, haltError)
			assert.Equal(t, string(StrategyBotStopped), halted.RunState)
			assert.Equal(t, string(testCase.expectedHaltReason), halted.HaltReason)
			assert.Equal(t, haltedAt, halted.NextRunAt)
		})
	}
}

func declaring(directions ...string) *[]string {
	return &directions
}

func TestStrategyBotTradingDirectionSettlesWhatAContractBotFaces(t *testing.T) {
	testCases := []struct {
		name         string
		declared     *[]string
		expectedMode string
	}{
		{name: "long alone is long only", declared: declaring("long"), expectedMode: "longOnly"},
		{name: "short alone is short only", declared: declaring("short"), expectedMode: "shortOnly"},
		{name: "both is long-short", declared: declaring("long", "short"), expectedMode: "longShort"},
		{name: "nothing said is long-short", declared: nil, expectedMode: "longShort"},
		{name: "letter case and blanks are forgiven", declared: declaring(" Short "), expectedMode: "shortOnly"},
	}

	contractKind, kindError := market.NewMarketDataKindDomain("contractKCandle")
	require.NoError(t, kindError)
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			tradingDirection, settleError := NewStrategyBotTradingDirectionDomain(contractKind, testCase.declared, "")

			require.NoError(t, settleError)
			assert.Equal(t, testCase.expectedMode, tradingDirection.ContractTradingMode())
		})
	}
}

func TestStrategyBotTradingDirectionRefusals(t *testing.T) {
	testCases := []struct {
		name            string
		marketDataKind  string
		declared        *[]string
		expectedMessage string
	}{
		{name: "a contract bot facing nothing", marketDataKind: "contractKCandle", declared: declaring(),
			expectedMessage: "至少要選一個交易方向"},
		{name: "a direction that is not one", marketDataKind: "contractKCandle", declared: declaring("long", "up"),
			expectedMessage: `不認得 "up"`},
		{name: "a spot bot given a direction", marketDataKind: "kCandle", declared: declaring("long"),
			expectedMessage: "現貨機器人沒有交易方向"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			kind, kindError := market.NewMarketDataKindDomain(testCase.marketDataKind)
			require.NoError(t, kindError)

			_, settleError := NewStrategyBotTradingDirectionDomain(kind, testCase.declared, "")

			require.ErrorIs(t, settleError, ErrStrategyBotValidation)
			assert.Contains(t, settleError.Error(), testCase.expectedMessage)
		})
	}
}

func TestStrategyBotTradingDirectionOfASpotBotIsNone(t *testing.T) {
	spotKind, kindError := market.NewMarketDataKindDomain("kCandle")
	require.NoError(t, kindError)

	for _, declared := range []*[]string{nil, declaring()} {
		tradingDirection, settleError := NewStrategyBotTradingDirectionDomain(spotKind, declared, "")

		require.NoError(t, settleError)
		assert.Empty(t, tradingDirection.ContractTradingMode())
		assert.False(t, tradingDirection.DiffersFrom("longOnly"), "a spot bot never turns around")
	}
}

func TestStrategyBotTradingDirectionTellsAChange(t *testing.T) {
	testCases := []struct {
		name         string
		declared     *[]string
		storedMode   string
		expectChange bool
	}{
		{name: "the same direction", declared: declaring("long"), storedMode: "longOnly", expectChange: false},
		{name: "turned around", declared: declaring("short"), storedMode: "longOnly", expectChange: true},
		{name: "both against a bot not yet upgraded", declared: declaring("long", "short"), storedMode: "", expectChange: false},
		{name: "long against a bot not yet upgraded", declared: declaring("long"), storedMode: "", expectChange: true},
	}

	contractKind, kindError := market.NewMarketDataKindDomain("contractKCandle")
	require.NoError(t, kindError)
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			tradingDirection, settleError := NewStrategyBotTradingDirectionDomain(contractKind, testCase.declared, "")
			require.NoError(t, settleError)

			assert.Equal(t, testCase.expectChange, tradingDirection.DiffersFrom(testCase.storedMode))
		})
	}
}

func TestContractTradingModeFacingTranslatesDirectionsOnce(t *testing.T) {
	testCases := []struct {
		facesLong    bool
		facesShort   bool
		expectedMode position.ContractTradingModeVo
	}{
		{facesLong: true, facesShort: false, expectedMode: position.ContractTradingModeLongOnly},
		{facesLong: false, facesShort: true, expectedMode: position.ContractTradingModeShortOnly},
		{facesLong: true, facesShort: true, expectedMode: position.ContractTradingModeLongShort},
		{facesLong: false, facesShort: false, expectedMode: position.ContractTradingModeLongShort},
	}

	for _, testCase := range testCases {
		tradingMode := position.NewContractTradingModeDomainFacing(testCase.facesLong, testCase.facesShort)

		assert.Equal(t, testCase.expectedMode, tradingMode.Value())
	}
}

func TestStrategyBotNotificationsSettleOverTheDefaults(t *testing.T) {
	off, on := false, true
	testCases := []struct {
		name     string
		declared StrategyBotNotificationsWriteDto
		expected StrategyBotNotificationsDto
	}{
		{name: "nothing said: buy and sell on, hold off",
			declared: StrategyBotNotificationsWriteDto{},
			expected: StrategyBotNotificationsDto{NotifiesBuy: true, NotifiesSell: true, NotifiesHold: false}},
		{name: "each said overrides its own",
			declared: StrategyBotNotificationsWriteDto{Buy: &off, Hold: &on},
			expected: StrategyBotNotificationsDto{NotifiesBuy: false, NotifiesSell: true, NotifiesHold: true}},
		{name: "all off",
			declared: StrategyBotNotificationsWriteDto{Buy: &off, Sell: &off, Hold: &off},
			expected: StrategyBotNotificationsDto{}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			notifications := NewStrategyBotNotificationDomainSettling(testCase.declared, nil)

			assert.Equal(t, testCase.expected, notifications.ToDto())
			assert.Equal(t, testCase.expected.NotifiesBuy, notifications.NotifiesSignal(position.SignalBuy))
			assert.Equal(t, testCase.expected.NotifiesSell, notifications.NotifiesSignal(position.SignalSell))
			assert.Equal(t, testCase.expected.NotifiesHold, notifications.NotifiesHold())
			assert.False(t, notifications.NotifiesSignal(position.SignalHold), "hold is never a signal to send")
		})
	}
}

func TestStrategyBotVerdictTellsAReturnToHolding(t *testing.T) {
	testCases := []struct {
		name            string
		buyHolds        bool
		sellHolds       bool
		lastOpinion     string
		expectedOpinion position.SignalVo
		expectReturn    bool
	}{
		{name: "a hold after a buy", lastOpinion: "buy", expectedOpinion: position.SignalHold, expectReturn: true},
		{name: "a hold after a sell", lastOpinion: "sell", expectedOpinion: position.SignalHold, expectReturn: true},
		{name: "a hold after a hold", lastOpinion: "hold", expectedOpinion: position.SignalHold, expectReturn: false},
		{name: "a hold just after a start", lastOpinion: "", expectedOpinion: position.SignalHold, expectReturn: true},
		{name: "a buy is no return to holding", buyHolds: true, lastOpinion: "hold", expectedOpinion: position.SignalBuy},
		{name: "a conflict has no opinion", buyHolds: true, sellHolds: true, lastOpinion: "buy", expectedOpinion: ""},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			verdict := tradingstrategy.NewStrategyBotVerdictDomain(testCase.buyHolds, testCase.sellHolds, "")

			assert.Equal(t, testCase.expectedOpinion, verdict.Opinion())
			assert.Equal(t, testCase.expectReturn, verdict.ReturnsToHoldFrom(testCase.lastOpinion))
		})
	}
}

func TestStrategyBotWatchedSymbolRemembersItsLastOpinion(t *testing.T) {
	roundDueAt := time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC)
	testCases := []struct {
		name                string
		lastOpinion         string
		opinion             position.SignalVo
		expectedLastOpinion string
	}{
		{name: "a hold is remembered", lastOpinion: "buy", opinion: position.SignalHold, expectedLastOpinion: "hold"},
		{name: "a conflict leaves a run of holds alone", lastOpinion: "hold", opinion: "", expectedLastOpinion: "hold"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			concluded := NewStrategyBotWatchedSymbolDomain(StrategyBotWatchedSymbol{
				Symbol: "BTCUSDT", LastOpinion: testCase.lastOpinion, LastSentSignal: "buy",
			}).Concluded(roundDueAt, "", testCase.opinion, testCase.opinion == "")

			assert.Equal(t, testCase.expectedLastOpinion, concluded.LastOpinion)
			assert.Equal(t, "buy", concluded.LastSentSignal, "an opinion never moves the last sent signal")
		})
	}

	t.Run("a start forgets it", func(t *testing.T) {
		cleared := NewStrategyBotWatchedSymbolDomain(StrategyBotWatchedSymbol{
			Symbol: "BTCUSDT", LastOpinion: "hold",
		}).ClearedForStart()

		assert.Empty(t, cleared.LastOpinion)
	})
}

func TestStrategyBotWatchedSymbolMustBeFlatForADirectionChange(t *testing.T) {
	testCases := []struct {
		name                  string
		positionDirection     string
		hasUnsettledAutoOrder bool
		expectedError         error
		expectedMessage       string
	}{
		{name: "flat and settled", positionDirection: "", expectedError: nil},
		{name: "flat after a close", positionDirection: "flat", expectedError: nil},
		{name: "holding a long", positionDirection: "long",
			expectedError: ErrStrategyBotWatchedSymbolHoldsPosition, expectedMessage: "BTCUSDT 還有機器人持倉，要先讓它空手才能改交易方向"},
		{name: "an auto order not yet done", positionDirection: "", hasUnsettledAutoOrder: true,
			expectedError: ErrStrategyBotWatchedSymbolAutoOrderOutstanding, expectedMessage: "BTCUSDT 還有沒做完的自動下單，要等它做完才能改交易方向"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			flatError := NewStrategyBotWatchedSymbolDomain(StrategyBotWatchedSymbol{
				Symbol: "BTCUSDT", AutoOrderPositionDirection: testCase.positionDirection,
			}).CheckFlatForDirectionChange(testCase.hasUnsettledAutoOrder)

			if testCase.expectedError == nil {
				assert.NoError(t, flatError)
				return
			}
			require.ErrorIs(t, flatError, testCase.expectedError)
			assert.Contains(t, flatError.Error(), testCase.expectedMessage)
		})
	}
}

func TestStrategyBotMessageSaysAReturnToHolding(t *testing.T) {
	message := NewStrategyBotMessageDomain(StrategyBotRoundDto{
		BotName: "突破", Symbol: "BTCUSDT", MarketDataKind: "contractKCandle", ContractTradingMode: "longOnly",
		ReturnsToHold: true, RunNumber: 7,
		SourceSignals: []StrategyBotSourceSignalDto{{Label: "A", AggregationInterval: "1h", Signal: "hold"}},
		PositionPlan:  PositionPlanDto{}, HasPositionPlan: true, JournalLinkUrl: "https://example.com/journal",
	}).Text()

	assert.Contains(t, message, "⚪【回到持有】突破 · BTCUSDT 永續合約")
	assert.Contains(t, message, "買入條件與賣出條件都不成立")
	assert.Contains(t, message, "　・A（1h）：持有")
	assert.Contains(t, message, "🔖 Run 7")
	assert.NotContains(t, message, "參考價")
	assert.NotContains(t, message, "建議部位")
	assert.NotContains(t, message, "記到交易日誌")
}

func TestStrategyBotRoundOutcomeQueuesItsMessageUnderTheSignalItSpeaksOf(t *testing.T) {
	testCases := []struct {
		name           string
		sentSignal     string
		opinion        string
		expectedSignal position.SignalVo
	}{
		{name: "a decided buy", sentSignal: "buy", opinion: "buy", expectedSignal: position.SignalBuy},
		{name: "a return to holding", sentSignal: "", opinion: "hold", expectedSignal: position.SignalHold},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			outcome := NewStrategyBotWatchedSymbolRoundOutcomeDomain(StrategyBotWatchedSymbolRoundOutcomeDto{
				Symbol: "BTCUSDT", Kind: "concluded", SentSignal: testCase.sentSignal, Opinion: testCase.opinion,
			})

			assert.Equal(t, testCase.expectedSignal, outcome.MessageSignal())
		})
	}
}

func TestStrategyBotTradingDirectionKeepsTheRetainedOneWhenNothingIsSaid(t *testing.T) {
	testCases := []struct {
		name         string
		declared     *[]string
		retainedMode string
		expectedMode string
	}{
		{name: "nothing said keeps short only", declared: nil, retainedMode: "shortOnly", expectedMode: "shortOnly"},
		{name: "what is said wins over what is retained", declared: declaring("long"), retainedMode: "shortOnly", expectedMode: "longOnly"},
		{name: "a bot not yet upgraded reads as both", declared: nil, retainedMode: "", expectedMode: "longShort"},
		{name: "an unreadable retained mode reads as both", declared: nil, retainedMode: "sideways", expectedMode: "longShort"},
	}

	contractKind, kindError := market.NewMarketDataKindDomain("contractKCandle")
	require.NoError(t, kindError)
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			tradingDirection, settleError := NewStrategyBotTradingDirectionDomain(
				contractKind, testCase.declared, testCase.retainedMode)

			require.NoError(t, settleError)
			assert.Equal(t, testCase.expectedMode, tradingDirection.ContractTradingMode())
		})
	}
}

func TestStrategyBotNotificationsKeepTheRetainedOnesWhenNothingIsSaid(t *testing.T) {
	on := true
	retained := StrategyBotNotificationsDto{NotifiesBuy: false, NotifiesSell: false, NotifiesHold: false}

	notifications := NewStrategyBotNotificationDomainSettling(
		StrategyBotNotificationsWriteDto{Hold: &on}, &retained)

	assert.Equal(t, StrategyBotNotificationsDto{NotifiesBuy: false, NotifiesSell: false, NotifiesHold: true}, notifications.ToDto())
}
