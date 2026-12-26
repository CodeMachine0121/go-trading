package domains_test

import (
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

func aContractBotWrite() dto.StrategyBotWriteDto {
	return dto.StrategyBotWriteDto{
		OwnerID:                1,
		Name:                   "合約突破",
		Symbols:                []string{"BTCUSDT"},
		MarketDataKind:         string(market.MarketDataKindContractKCandle),
		TradingStrategyID:      9,
		TriggerIntervalMinutes: 5,
	}
}

func TestStrategyBotDomainReadsWhichKindOfMarketABotEats(t *testing.T) {
	t.Run("saying nothing is a spot bot", func(t *testing.T) {
		writeDto := aContractBotWrite()
		writeDto.MarketDataKind = ""

		bot, buildError := domains.NewStrategyBotDomain(writeDto)

		require.NoError(t, buildError)
		assert.False(t, bot.WatchesContracts())
		assert.Equal(t, string(market.MarketDataKindKCandle), bot.ToEntity().MarketDataKind)
	})

	t.Run("a contract bot is stored as one", func(t *testing.T) {
		bot, buildError := domains.NewStrategyBotDomain(aContractBotWrite())

		require.NoError(t, buildError)
		assert.True(t, bot.WatchesContracts())
		assert.Equal(t, string(market.MarketDataKindContractKCandle), bot.ToEntity().MarketDataKind)
	})

	t.Run("a kind nobody recognises is refused, naming the two there are", func(t *testing.T) {
		writeDto := aContractBotWrite()
		writeDto.MarketDataKind = "期貨"

		_, buildError := domains.NewStrategyBotDomain(writeDto)

		require.ErrorIs(t, buildError, domains.ErrStrategyBotValidation)
		assert.ErrorContains(t, buildError, "行情種類只能是 kCandle、contractKCandle 其中之一")
	})
}

func TestStrategyBotDomainReadsAContractBotsLeverage(t *testing.T) {
	testCases := []struct {
		name             string
		declared         string
		expectedLeverage string
		expectedRefusal  string
	}{
		{name: "left blank is one times", declared: "0", expectedLeverage: "1"},
		{name: "five times is five times", declared: "5", expectedLeverage: "5"},
		{name: "exactly one is allowed", declared: "1", expectedLeverage: "1"},
		{name: "under one is refused", declared: "0.5", expectedRefusal: "槓桿倍數不得小於 1 倍"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			writeDto := aContractBotWrite()
			writeDto.DeclaredLeverage = decimal.RequireFromString(testCase.declared)

			bot, buildError := domains.NewStrategyBotDomain(writeDto)

			if testCase.expectedRefusal != "" {
				require.ErrorIs(t, buildError, domains.ErrStrategyBotValidation)
				assert.ErrorContains(t, buildError, testCase.expectedRefusal)

				return
			}

			require.NoError(t, buildError)
			assert.Equal(t, testCase.expectedLeverage, bot.Leverage().String())
			assert.Equal(t, testCase.expectedLeverage, bot.ToEntity().PositionPlanLeverage.String())
		})
	}
}

func TestStrategyBotDomainStillRefusesASpotBotLeverage(t *testing.T) {
	writeDto := aContractBotWrite()
	writeDto.MarketDataKind = ""
	writeDto.DeclaredLeverage = decimal.NewFromInt(3)

	_, buildError := domains.NewStrategyBotDomain(writeDto)

	require.ErrorIs(t, buildError, domains.ErrStrategyBotValidation)
	assert.ErrorContains(t, buildError, "現貨是拿現金換東西，沒有人借錢給你")
}

func TestStrategyBotDomainFollowsOnlyRulesOfItsOwnKind(t *testing.T) {
	contractBot, contractBuildError := domains.NewStrategyBotDomain(aContractBotWrite())
	require.NoError(t, contractBuildError)

	spotWrite := aContractBotWrite()
	spotWrite.MarketDataKind = ""
	spotBot, spotBuildError := domains.NewStrategyBotDomain(spotWrite)
	require.NoError(t, spotBuildError)

	assert.NoError(t, contractBot.RequireFollowing(string(market.MarketDataKindContractKCandle)))
	assert.NoError(t, spotBot.RequireFollowing(string(market.MarketDataKindKCandle)))

	spotFollowingContract := spotBot.RequireFollowing(string(market.MarketDataKindContractKCandle))
	require.ErrorIs(t, spotFollowingContract, domains.ErrStrategyBotValidation)
	assert.ErrorContains(t, spotFollowingContract, "這台機器人吃的是 K 線，那份交易策略吃的是合約行情")

	contractFollowingSpot := contractBot.RequireFollowing(string(market.MarketDataKindKCandle))
	require.ErrorIs(t, contractFollowingSpot, domains.ErrStrategyBotValidation)
	assert.ErrorContains(t, contractFollowingSpot, "這台機器人吃的是合約行情，那份交易策略吃的是 K 線")
}

func TestMarketDataKindDomainKeepsABotsKindOnARewrite(t *testing.T) {
	spotKind, _ := market.NewMarketDataKindDomain("kCandle")
	contractKind, _ := market.NewMarketDataKindDomain("contractKCandle")

	t.Run("saying nothing keeps it", func(t *testing.T) {
		retained, retainError := domains.NewStrategyBotMarketDataKindDomain(contractKind).Retaining("")

		require.NoError(t, retainError)
		assert.Equal(t, market.MarketDataKindContractKCandle, retained.Value())
	})

	t.Run("restating it changes nothing", func(t *testing.T) {
		retained, retainError := domains.NewStrategyBotMarketDataKindDomain(spotKind).Retaining("kCandle")

		require.NoError(t, retainError)
		assert.Equal(t, market.MarketDataKindKCandle, retained.Value())
	})

	t.Run("naming the other kind is refused", func(t *testing.T) {
		_, retainError := domains.NewStrategyBotMarketDataKindDomain(spotKind).Retaining("contractKCandle")

		require.ErrorIs(t, retainError, domains.ErrStrategyBotValidation)
		assert.ErrorContains(t, retainError, "行情種類建立後不得更換——這台機器人吃的是 K 線；要吃合約行情請另建一台")
	})

	t.Run("naming a kind nobody recognises is refused", func(t *testing.T) {
		_, retainError := domains.NewStrategyBotMarketDataKindDomain(spotKind).Retaining("期貨")

		require.ErrorIs(t, retainError, domains.ErrStrategyBotValidation)
	})
}

// aLadderToppingAt is a ladder whose smallest tier allows that leverage and whose next tier allows less.
func aLadderToppingAt(maximumLeverage int) []contractmarketdata.ContractMaintenanceMarginTier {
	return []contractmarketdata.ContractMaintenanceMarginTier{
		{Symbol: "BTCUSDT", Tier: 1, MaximumLeverage: maximumLeverage},
		{Symbol: "BTCUSDT", Tier: 2, MaximumLeverage: maximumLeverage / 2},
	}
}

func TestContractStrategyBotMarketDomainAdmitsOnlyAFollowedContract(t *testing.T) {
	testCases := []struct {
		name            string
		symbol          tradingsymbol.ContractTradingSymbol
		isRegistered    bool
		tiers           []contractmarketdata.ContractMaintenanceMarginTier
		leverage        string
		expectedRefusal string
	}{
		{name: "a watched contract is admitted", symbol: tradingsymbol.ContractTradingSymbol{IsWatched: true},
			isRegistered: true, leverage: "1"},
		{name: "a registered contract nobody watches is refused", symbol: tradingsymbol.ContractTradingSymbol{},
			isRegistered: true, leverage: "1", expectedRefusal: "BTCUSDT 不在合約追蹤名單上"},
		{name: "a contract the system has never heard of is refused", isRegistered: false,
			leverage: "1", expectedRefusal: "請先把它加進合約追蹤名單"},
		{name: "more leverage than the smallest tier allows is refused, naming the ceiling",
			symbol: tradingsymbol.ContractTradingSymbol{IsWatched: true}, isRegistered: true,
			tiers: aLadderToppingAt(125), leverage: "150", expectedRefusal: "BTCUSDT 最高只能開 125 倍槓桿"},
		{name: "exactly the ceiling is admitted", symbol: tradingsymbol.ContractTradingSymbol{IsWatched: true},
			isRegistered: true, tiers: aLadderToppingAt(125), leverage: "125"},
		{name: "with no ladder there is no ceiling to refuse by",
			symbol: tradingsymbol.ContractTradingSymbol{IsWatched: true}, isRegistered: true, leverage: "150"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			admitError := domains.NewContractStrategyBotMarketDomain(
				"BTCUSDT", testCase.symbol, testCase.isRegistered, testCase.tiers,
			).Admit(decimal.RequireFromString(testCase.leverage))

			if testCase.expectedRefusal == "" {
				assert.NoError(t, admitError)

				return
			}

			require.ErrorIs(t, admitError, domains.ErrStrategyBotValidation)
			assert.ErrorContains(t, admitError, testCase.expectedRefusal)
		})
	}
}

func TestStrategyBotMarketDomainNamesTheActOnAContractAccount(t *testing.T) {
	testCases := []struct {
		tradingMode    position.ContractTradingModeVo
		verdict        position.SignalVo
		expectedVerb   string
		expectedMark   string
		expectedTarget position.TargetPositionVo
	}{
		{position.ContractTradingModeLongShort, position.SignalSell, "做空", "🔴", position.TargetPositionShort},
		{position.ContractTradingModeLongShort, position.SignalBuy, "做多", "🟢", position.TargetPositionLong},
		{position.ContractTradingModeLongOnly, position.SignalSell, "平多", "⚪", position.TargetPositionFlat},
		{position.ContractTradingModeLongOnly, position.SignalBuy, "做多", "🟢", position.TargetPositionLong},
		{position.ContractTradingModeShortOnly, position.SignalBuy, "平空", "⚪", position.TargetPositionFlat},
		{position.ContractTradingModeShortOnly, position.SignalSell, "做空", "🔴", position.TargetPositionShort},
	}

	for _, testCase := range testCases {
		t.Run(string(testCase.tradingMode)+" "+string(testCase.verdict), func(t *testing.T) {
			market := domains.NewStrategyBotMarketDomain("contractKCandle", string(testCase.tradingMode))
			signal := position.NewSignalDomain(testCase.verdict)

			assert.Equal(t, testCase.expectedVerb, market.HeadlineVerb(signal))
			assert.Equal(t, testCase.expectedMark, market.HeadlineMark(signal))
			assert.Equal(t, testCase.expectedTarget, market.TargetFor(signal))
		})
	}
}

func TestStrategyBotMarketDomainLeavesASpotAccountAsItWas(t *testing.T) {
	market := domains.NewStrategyBotMarketDomain("kCandle", "")

	assert.Equal(t, "出場", market.HeadlineVerb(position.NewSignalDomain(position.SignalSell)))
	assert.Equal(t, "買入", market.HeadlineVerb(position.NewSignalDomain(position.SignalBuy)))
	assert.Equal(t, position.TargetPositionFlat, market.TargetFor(position.NewSignalDomain(position.SignalSell)))
	assert.Equal(t, "BTCUSDT", market.SymbolLabel("BTCUSDT"))
	assert.Equal(t, " K 線", market.ReferenceCandleWords())
	assert.Empty(t, market.TradingModeInWords())
}

func TestStrategyBotMarketDomainLabelsAContract(t *testing.T) {
	testCases := []struct {
		tradingMode   string
		expectedWords string
	}{
		{tradingMode: "longShort", expectedWords: "多空反手"},
		{tradingMode: "", expectedWords: "多空反手"},
		{tradingMode: "longOnly", expectedWords: "只做多"},
		{tradingMode: "shortOnly", expectedWords: "只做空"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.expectedWords, func(t *testing.T) {
			market := domains.NewStrategyBotMarketDomain("contractKCandle", testCase.tradingMode)

			assert.Equal(t, "BTCUSDT 永續合約", market.SymbolLabel("BTCUSDT"))
			assert.Equal(t, "合約 K 線", market.ReferenceCandleWords())
			assert.Equal(t, testCase.expectedWords, market.TradingModeInWords())
		})
	}
}

func TestStrategyBotMarketDomainGuessesNothingForAModeItCannotRead(t *testing.T) {
	market := domains.NewStrategyBotMarketDomain("contractKCandle", "spot")
	signal := position.NewSignalDomain(position.SignalSell)

	assert.Equal(t, position.TargetPositionUnchanged, market.TargetFor(signal))
	assert.Equal(t, "賣出", market.HeadlineVerb(signal))
	assert.Equal(t, "⚪", market.HeadlineMark(signal))
	assert.Empty(t, market.TradingModeInWords())
}

// aContractPositionPlanSettings is 1,000 staked whole at 5x, stop 2% and target 4%.
func aContractPositionPlanSettings() dto.PositionPlanSettingsDto {
	return dto.PositionPlanSettingsDto{
		Capital:              decimal.NewFromInt(1000),
		StopLossPercentage:   decimal.NewFromInt(2),
		TakeProfitPercentage: decimal.NewFromInt(4),
		Leverage:             decimal.NewFromInt(5),
	}
}

func contractPlanAt100(
	t *testing.T, settings dto.PositionPlanSettingsDto, target position.TargetPositionVo,
) (dto.PositionPlanDto, bool) {
	t.Helper()

	positionPlan, buildError := domains.NewPositionPlanDomain(settings)
	require.NoError(t, buildError)

	return positionPlan.PlanFor(target, decimal.NewFromInt(100), true)
}

func TestPositionPlanDomainSizesALongContractPosition(t *testing.T) {
	positionPlanDto, suggests := contractPlanAt100(t, aContractPositionPlanSettings(), position.TargetPositionLong)

	require.True(t, suggests)
	assert.Equal(t, "1000", positionPlanDto.Stake.String())
	assert.Equal(t, "5", positionPlanDto.Leverage.String())
	assert.Equal(t, "5000", positionPlanDto.Notional.String())
	assert.Equal(t, "long", positionPlanDto.Direction)
	assert.Equal(t, "98", positionPlanDto.StopLossPrice.String())
	assert.Equal(t, "100", positionPlanDto.LossAtStop.String())
	assert.Equal(t, "104", positionPlanDto.TakeProfitPrice.String())
	assert.Equal(t, "200", positionPlanDto.GainAtTarget.String())
	assert.False(t, positionPlanDto.LiquidatesBeforeStop)
}

func TestPositionPlanDomainTurnsBothExitsRoundForAShortContractPosition(t *testing.T) {
	positionPlanDto, suggests := contractPlanAt100(t, aContractPositionPlanSettings(), position.TargetPositionShort)

	require.True(t, suggests)
	assert.Equal(t, "short", positionPlanDto.Direction)
	assert.Equal(t, "5000", positionPlanDto.Notional.String())
	assert.Equal(t, "102", positionPlanDto.StopLossPrice.String())
	assert.Equal(t, "100", positionPlanDto.LossAtStop.String())
	assert.Equal(t, "96", positionPlanDto.TakeProfitPrice.String())
	assert.Equal(t, "200", positionPlanDto.GainAtTarget.String())
}

func TestPositionPlanDomainWarnsOfAStopTheMarginCannotReach(t *testing.T) {
	testCases := []struct {
		name          string
		leverage      int64
		stopLoss      int64
		expectedWarns bool
	}{
		{name: "ten times at ten percent eats the whole margin", leverage: 10, stopLoss: 10, expectedWarns: true},
		{name: "ten times at nine percent does not", leverage: 10, stopLoss: 9, expectedWarns: false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			settings := aContractPositionPlanSettings()
			settings.Leverage = decimal.NewFromInt(testCase.leverage)
			settings.StopLossPercentage = decimal.NewFromInt(testCase.stopLoss)

			positionPlanDto, suggests := contractPlanAt100(t, settings, position.TargetPositionLong)

			require.True(t, suggests)
			assert.Equal(t, testCase.expectedWarns, positionPlanDto.LiquidatesBeforeStop)
		})
	}
}

// A spot plan borrows nothing, so even a 100% stop is never a close-out.
func TestPositionPlanDomainNeverWarnsASpotPlanOfAClose(t *testing.T) {
	settings := aContractPositionPlanSettings()
	settings.Leverage = decimal.Zero
	settings.StopLossPercentage = decimal.NewFromInt(100)

	positionPlanDto, suggests := contractPlanAt100(t, settings, position.TargetPositionLong)

	require.True(t, suggests)
	assert.Equal(t, "1000", positionPlanDto.Notional.String())
	assert.False(t, positionPlanDto.LiquidatesBeforeStop)
}

func TestPositionPlanDomainSuggestsNothingWhenAContractRoundCloses(t *testing.T) {
	_, suggests := contractPlanAt100(t, aContractPositionPlanSettings(), position.TargetPositionFlat)

	assert.False(t, suggests)
}

func TestPositionPlanDomainSaysAContractMarginCannotBePutDown(t *testing.T) {
	settings := aContractPositionPlanSettings()
	settings.SizingMode = string(position.PositionSizingModeFixedAmount)
	settings.SizingValue = decimal.NewFromInt(2000)

	positionPlanDto, suggests := contractPlanAt100(t, settings, position.TargetPositionLong)

	require.True(t, suggests)
	assert.False(t, positionPlanDto.Affordable)
	assert.Equal(t, "2000", positionPlanDto.Stake.String())
}

// aContractRound is a long-and-short contract bot round that concluded sell with a 5x plan.
func aContractRound() dto.StrategyBotRoundDto {
	round := dto.StrategyBotRoundDto{
		BotName:             "合約突破",
		Symbol:              "BTCUSDT",
		MarketDataKind:      "contractKCandle",
		ContractTradingMode: "longShort",
		Verdict:             string(position.SignalSell),
		ReferencePrice:      decimal.NewFromInt(100),
		ReferenceTime:       time.Date(2026, 9, 24, 8, 0, 0, 0, time.UTC),
		HasReference:        true,
		SourceSignals: []dto.StrategyBotSourceSignalDto{
			{Label: "A", AggregationInterval: "1h", Signal: string(position.SignalSell)},
		},
	}

	positionPlan, _ := domains.NewPositionPlanDomain(aContractPositionPlanSettings())
	round.PositionPlan, round.HasPositionPlan = positionPlan.PlanFor(
		position.TargetPositionShort, round.ReferencePrice, true)

	return round
}

func TestStrategyBotMessageSpeaksOfAContractAccount(t *testing.T) {
	message := domains.NewStrategyBotMessageDomain(aContractRound()).Text()
	lines := strings.Split(message, "\n")

	assert.Equal(t, "🔴【做空】合約突破 · BTCUSDT 永續合約", lines[0])
	assert.Contains(t, message, "⚙️ 交易模式 多空反手")
	assert.Contains(t, message, "💰 參考價 100")
	assert.Contains(t, message, "2026-09-24 08:00 UTC 那一根一分鐘合約 K 線的收盤價")
	assert.Contains(t, message, "　・保證金 1000（5 倍槓桿，名目 5000）")
	assert.Contains(t, message, "　・止損 102（往上，虧 100）")
	assert.Contains(t, message, "　・止盈 96（往下，賺 200）")
	assert.NotContains(t, message, "強制平倉")
	assert.Contains(t, message, "　・A（1h）：賣出")
}

func TestStrategyBotMessageWarnsOfAContractStopBeyondTheMargin(t *testing.T) {
	round := aContractRound()
	settings := aContractPositionPlanSettings()
	settings.Leverage = decimal.NewFromInt(10)
	settings.StopLossPercentage = decimal.NewFromInt(10)
	positionPlan, _ := domains.NewPositionPlanDomain(settings)
	round.PositionPlan, round.HasPositionPlan = positionPlan.PlanFor(position.TargetPositionShort, round.ReferencePrice, true)

	message := domains.NewStrategyBotMessageDomain(round).Text()

	assert.Contains(t, message, "還沒到止損就會先被強制平倉")
}

func TestStrategyBotMessageSaysAContractPriceCouldNotBeRead(t *testing.T) {
	round := aContractRound()
	round.HasReference = false
	round.HasPositionPlan = false

	message := domains.NewStrategyBotMessageDomain(round).Text()

	assert.Contains(t, message, "💰 參考價 目前讀不到這個交易標的的最新合約 K 線")
}

func TestStrategyBotMessageNamesTheSideAContractCloseIsAbout(t *testing.T) {
	round := aContractRound()
	round.ContractTradingMode = "longOnly"
	round.HasPositionPlan = false

	message := domains.NewStrategyBotMessageDomain(round).Text()

	assert.Equal(t, "⚪【平多】合約突破 · BTCUSDT 永續合約", strings.Split(message, "\n")[0])
	assert.Contains(t, message, "⚙️ 交易模式 只做多")
	assert.NotContains(t, message, "建議部位")
}

func TestStrategyBotMarketDomainRefusesAContractRoundWhoseCandlesStoppedArriving(t *testing.T) {
	now := time.Date(2026, 9, 24, 10, 0, 30, 0, time.UTC)

	testCases := []struct {
		name          string
		newestCandle  time.Time
		hasCandle     bool
		expectsStale  bool
		expectedWords string
	}{
		{name: "the minute that just finished", newestCandle: now.Add(-90 * time.Second), hasCandle: true},
		{name: "a late write a few minutes behind", newestCandle: now.Add(-5 * time.Minute), hasCandle: true},
		{name: "more than five minutes behind", newestCandle: now.Add(-5*time.Minute - time.Second),
			hasCandle: true, expectsStale: true},
		{name: "a day behind", newestCandle: now.Add(-30 * time.Hour), hasCandle: true, expectsStale: true,
			expectedWords: "最新一根合約 K 線停在"},
		{name: "no candle at all", hasCandle: false, expectsStale: true,
			expectedWords: "這個合約標的還沒有任何一分鐘合約 K 線"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			market := domains.NewStrategyBotMarketDomain("contractKCandle", "longShort")

			staleError := market.RequireCurrentMarket(testCase.newestCandle, testCase.hasCandle, now)

			if testCase.expectsStale {
				assert.ErrorIs(t, staleError, domains.ErrStrategyBotMarketDataStale)
				assert.ErrorContains(t, staleError, testCase.expectedWords)

				return
			}

			assert.NoError(t, staleError)
		})
	}
}

// Spot markets close, so an old newest candle is not refused.
func TestStrategyBotMarketDomainDoesNotAskASpotRoundHowOldItsCandlesAre(t *testing.T) {
	now := time.Date(2026, 9, 24, 10, 0, 30, 0, time.UTC)
	spot := domains.NewStrategyBotMarketDomain("kCandle", "")

	assert.NoError(t, spot.RequireCurrentMarket(now.Add(-72*time.Hour), true, now))
	assert.NoError(t, spot.RequireCurrentMarket(time.Time{}, false, now))
}

func TestStrategyBotMessageSuggestsOneTimesForAContractBotSavedWithoutLeverage(t *testing.T) {
	writeDto := aContractBotWrite()
	writeDto.PositionPlan = dto.PositionPlanSettingsDto{Capital: decimal.NewFromInt(1000)}
	bot, buildError := domains.NewStrategyBotDomain(writeDto)
	require.NoError(t, buildError)

	storedPlan := bot.ToEntity().PositionPlanSettingsDto()
	positionPlan, planError := domains.NewPositionPlanDomain(storedPlan)
	require.NoError(t, planError)

	round := aContractRound()
	round.Verdict = string(position.SignalBuy)
	round.PositionPlan, round.HasPositionPlan = positionPlan.PlanFor(position.TargetPositionLong, round.ReferencePrice, true)

	message := domains.NewStrategyBotMessageDomain(round).Text()

	assert.Contains(t, message, "　・保證金 1000（1 倍槓桿，名目 1000）")
}

func TestABotFollowsATradingStrategyOfItsOwnKind(t *testing.T) {
	kCandleKind, err := market.NewMarketDataKindDomain("kCandle")
	require.NoError(t, err)
	contractKind, err := market.NewMarketDataKindDomain("contractKCandle")
	require.NoError(t, err)

	t.Run("a bot may follow a trading strategy of its own kind", func(t *testing.T) {
		assert.NoError(t, domains.NewStrategyBotMarketDataKindDomain(kCandleKind).RequireFollowing(kCandleKind))
		assert.NoError(t, domains.NewStrategyBotMarketDataKindDomain(contractKind).RequireFollowing(contractKind))
	})

	t.Run("a spot bot may not follow a contract trading strategy", func(t *testing.T) {
		followError := domains.NewStrategyBotMarketDataKindDomain(kCandleKind).RequireFollowing(contractKind)

		require.ErrorIs(t, followError, domains.ErrStrategyBotValidation)
		assert.Contains(t, followError.Error(), "這台機器人吃的是 K 線，那份交易策略吃的是合約行情")
	})

	t.Run("a contract bot may not follow a K candle trading strategy", func(t *testing.T) {
		followError := domains.NewStrategyBotMarketDataKindDomain(contractKind).RequireFollowing(kCandleKind)

		require.ErrorIs(t, followError, domains.ErrStrategyBotValidation)
		assert.Contains(t, followError.Error(), "這台機器人吃的是合約行情，那份交易策略吃的是 K 線")
	})
}
