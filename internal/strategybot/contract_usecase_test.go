package strategybot_test

import (
	"context"
	"errors"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/telegramdelivery"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// aContractBotWrite is a contract bot as it arrives to be saved: it watches BTCUSDT on
// the contract side and follows the rules botsTradingStrategyID names.
func aContractBotWrite() strategybot.StrategyBotWriteDto {
	writeDto := aBotWrite()
	writeDto.Name = "合約突破"
	writeDto.MarketDataKind = string(market.MarketDataKindContractKCandle)

	return writeDto
}

// expectTheNamedTradingStrategyIsOfKind makes the rules the bot names this person's,
// written for this kind of market.
func (underTest strategyBotApplicationUnderTest) expectTheNamedTradingStrategyIsOfKind(
	marketDataKind market.MarketDataKindVo,
) {
	underTest.tradingStrategyRepository.EXPECT().
		FindOne(gomock.Any(), botsTradingStrategyID).
		Return(tradingstrategy.TradingStrategy{
			ID: botsTradingStrategyID, OwnerID: strategyBotOwnerID, Name: "合約黃金交叉",
			MarketDataKind: string(marketDataKind),
		}, nil)
}

// expectTheContract says how the system stands with BTCUSDT on the contract side:
// whether it follows it, and the ladder it holds for it.
func (underTest strategyBotApplicationUnderTest) expectTheContract(
	isWatched bool, tiers []contractmarketdata.ContractMaintenanceMarginTier,
) {
	underTest.contractTradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
		Return(tradingsymbol.ContractTradingSymbol{Symbol: "BTCUSDT", IsWatched: isWatched}, true, nil)
	underTest.contractMaintenanceMarginTierRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
		Return(tiers, nil)
}

// aLadderAllowing is a ladder whose smallest tier allows that much leverage.
func aLadderAllowing(maximumLeverage int) []contractmarketdata.ContractMaintenanceMarginTier {
	return []contractmarketdata.ContractMaintenanceMarginTier{
		{Symbol: "BTCUSDT", Tier: 1, MaximumLeverage: maximumLeverage},
		{Symbol: "BTCUSDT", Tier: 2, MaximumLeverage: maximumLeverage / 5},
	}
}

func storedContractBot(runState strategybot.StrategyBotRunStateVo) strategybot.StrategyBot {
	bot := storedBot(runState)
	bot.Name = "合約突破"
	bot.MarketDataKind = string(market.MarketDataKindContractKCandle)
	bot.PositionPlanLeverage = decimal.NewFromInt(5)

	return bot
}

func TestStrategyBotApplicationCreatesAContractBot(t *testing.T) {
	underTest := newStrategyBotApplicationUnderTest(t)
	underTest.expectTheNamedTradingStrategyIsOfKind(market.MarketDataKindContractKCandle)
	underTest.expectTheContract(true, aLadderAllowing(125))
	underTest.strategyBotRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, bot strategybot.StrategyBot) (strategybot.StrategyBot, error) {
			assert.Equal(t, string(market.MarketDataKindContractKCandle), bot.MarketDataKind)
			assert.Equal(t, "5", bot.PositionPlanLeverage.String())

			return storedContractBot(strategybot.StrategyBotStopped), nil
		})

	writeDto := aContractBotWrite()
	writeDto.DeclaredLeverage = decimal.NewFromInt(5)

	botDto, createError := underTest.strategyBotApplication.CreateStrategyBot(
		context.Background(), strategyBotOwnerID, writeDto)

	require.NoError(t, createError)
	assert.Equal(t, string(market.MarketDataKindContractKCandle), botDto.MarketDataKind)
	assert.Equal(t, "5", botDto.PositionPlan.Leverage.String())
}

func TestStrategyBotApplicationRefusesAContractBotItCannotSave(t *testing.T) {
	testCases := []struct {
		name            string
		arrange         func(underTest strategyBotApplicationUnderTest)
		leverage        int64
		expectedRefusal string
	}{
		{
			name: "one following a K candle trading strategy",
			arrange: func(underTest strategyBotApplicationUnderTest) {
				underTest.expectTheNamedTradingStrategyIsOfKind(market.MarketDataKindKCandle)
			},
			expectedRefusal: "這台機器人吃的是合約行情，那份交易策略吃的是 K 線",
		},
		{
			name: "one watching a contract nobody follows",
			arrange: func(underTest strategyBotApplicationUnderTest) {
				underTest.expectTheNamedTradingStrategyIsOfKind(market.MarketDataKindContractKCandle)
				underTest.expectTheContract(false, nil)
			},
			expectedRefusal: "BTCUSDT 不在合約追蹤名單上",
		},
		{
			name: "one asking for more leverage than the contract allows",
			arrange: func(underTest strategyBotApplicationUnderTest) {
				underTest.expectTheNamedTradingStrategyIsOfKind(market.MarketDataKindContractKCandle)
				underTest.expectTheContract(true, aLadderAllowing(125))
			},
			leverage:        150,
			expectedRefusal: "BTCUSDT 最高只能開 125 倍槓桿",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newStrategyBotApplicationUnderTest(t)
			testCase.arrange(underTest)
			underTest.strategyBotRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Times(0)

			writeDto := aContractBotWrite()
			writeDto.DeclaredLeverage = decimal.NewFromInt(testCase.leverage)

			_, createError := underTest.strategyBotApplication.CreateStrategyBot(
				context.Background(), strategyBotOwnerID, writeDto)

			require.ErrorIs(t, createError, strategybot.ErrStrategyBotValidation)
			assert.ErrorContains(t, createError, testCase.expectedRefusal)
		})
	}
}

// A contract with no ladder yet names no ceiling, and saving does not invent one.
func TestStrategyBotApplicationSavesAContractBotWhoseContractHasNoLadderYet(t *testing.T) {
	underTest := newStrategyBotApplicationUnderTest(t)
	underTest.expectTheNamedTradingStrategyIsOfKind(market.MarketDataKindContractKCandle)
	underTest.expectTheContract(true, nil)
	underTest.strategyBotRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		Return(storedContractBot(strategybot.StrategyBotStopped), nil)

	writeDto := aContractBotWrite()
	writeDto.DeclaredLeverage = decimal.NewFromInt(150)

	_, createError := underTest.strategyBotApplication.CreateStrategyBot(
		context.Background(), strategyBotOwnerID, writeDto)

	assert.NoError(t, createError)
}

// A spot bot is not asked about the contract side at all: the two contract readers
// have no expectations, so reaching either would fail this test.
func TestStrategyBotApplicationDoesNotAskTheContractSideAboutASpotBot(t *testing.T) {
	underTest := newStrategyBotApplicationUnderTest(t)
	underTest.expectTheNamedTradingStrategyIsOfKind(market.MarketDataKindKCandle)
	underTest.strategyBotRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, bot strategybot.StrategyBot) (strategybot.StrategyBot, error) {
			assert.Equal(t, string(market.MarketDataKindKCandle), bot.MarketDataKind)
			assert.True(t, bot.PositionPlanLeverage.IsZero())

			return storedBot(strategybot.StrategyBotStopped), nil
		})

	botDto, createError := underTest.strategyBotApplication.CreateStrategyBot(
		context.Background(), strategyBotOwnerID, aBotWrite())

	require.NoError(t, createError)
	assert.Equal(t, string(market.MarketDataKindKCandle), botDto.MarketDataKind)
}

func TestStrategyBotApplicationKeepsABotsKindOnARewrite(t *testing.T) {
	t.Run("a spot bot cannot become a contract bot", func(t *testing.T) {
		underTest := newStrategyBotApplicationUnderTest(t)
		underTest.expectTheNamedTradingStrategyIsOfKind(market.MarketDataKindContractKCandle)
		underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
			Return(storedBot(strategybot.StrategyBotStopped), nil).AnyTimes()
		underTest.strategyBotRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Times(0)

		writeDto := aContractBotWrite()
		writeDto.ID = strategyBotID

		_, updateError := underTest.strategyBotApplication.UpdateStrategyBot(
			context.Background(), strategyBotOwnerID, writeDto)

		require.ErrorIs(t, updateError, strategybot.ErrStrategyBotValidation)
		assert.ErrorContains(t, updateError, "行情種類建立後不得更換")
	})

	t.Run("a contract bot renamed without naming its kind stays a contract bot", func(t *testing.T) {
		underTest := newStrategyBotApplicationUnderTest(t)
		underTest.expectTheNamedTradingStrategyIsOfKind(market.MarketDataKindContractKCandle)
		underTest.expectTheContract(true, aLadderAllowing(125))
		underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
			Return(storedContractBot(strategybot.StrategyBotStopped), nil).AnyTimes()
		underTest.strategyBotRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, bot strategybot.StrategyBot) (strategybot.StrategyBot, error) {
				assert.Equal(t, "新名字", bot.Name)
				assert.Equal(t, string(market.MarketDataKindContractKCandle), bot.MarketDataKind)

				return storedContractBot(strategybot.StrategyBotStopped), nil
			})

		writeDto := aContractBotWrite()
		writeDto.ID = strategyBotID
		writeDto.Name = "新名字"
		writeDto.MarketDataKind = ""

		_, updateError := underTest.strategyBotApplication.UpdateStrategyBot(
			context.Background(), strategyBotOwnerID, writeDto)

		require.NoError(t, updateError)
	})
}

func TestStrategyBotApplicationListsOneKindOfBotWhenAskedTo(t *testing.T) {
	storedBots := []strategybot.StrategyBot{
		storedBot(strategybot.StrategyBotStopped), storedBot(strategybot.StrategyBotRunning),
		storedContractBot(strategybot.StrategyBotStopped),
	}

	testCases := []struct {
		name          string
		kind          string
		expectedKinds []string
	}{
		{name: "only contract bots", kind: "contractKCandle", expectedKinds: []string{"contractKCandle"}},
		{name: "only spot bots", kind: "kCandle", expectedKinds: []string{"kCandle", "kCandle"}},
		{name: "every bot when no kind is named", kind: "",
			expectedKinds: []string{"kCandle", "kCandle", "contractKCandle"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newStrategyBotApplicationUnderTest(t)
			underTest.strategyBotRepository.EXPECT().FindAllByOwner(gomock.Any(), strategyBotOwnerID).
				Return(storedBots, nil)

			botDtos, listError := underTest.strategyBotApplication.ListStrategyBots(
				context.Background(), strategyBotOwnerID, testCase.kind)

			require.NoError(t, listError)
			listedKinds := make([]string, 0, len(botDtos))
			for _, botDto := range botDtos {
				listedKinds = append(listedKinds, botDto.MarketDataKind)
			}
			assert.Equal(t, testCase.expectedKinds, listedKinds)
		})
	}
}

// Naming a kind nobody recognises is refused rather than answered with nothing, which
// would read as "you have none".
func TestStrategyBotApplicationRefusesToListAKindNobodyRecognises(t *testing.T) {
	underTest := newStrategyBotApplicationUnderTest(t)

	_, listError := underTest.strategyBotApplication.ListStrategyBots(
		context.Background(), strategyBotOwnerID, "期貨")

	require.ErrorIs(t, listError, strategybot.ErrStrategyBotValidation)
}

// The running limit is this person's, not one per line: spot and contract bots count
// together.
func TestStrategyBotApplicationCountsContractBotsTowardsTheRunningLimit(t *testing.T) {
	testCases := []struct {
		name           string
		alreadyRunning int
		expectsStart   bool
	}{
		{name: "the tenth starts", alreadyRunning: 9, expectsStart: true},
		{name: "the eleventh is refused", alreadyRunning: 10, expectsStart: false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newStrategyBotApplicationUnderTest(t)
			underTest.telegramDeliveryRepository.EXPECT().
				FindOneByUser(gomock.Any(), strategyBotOwnerID).
				Return(telegramdelivery.TelegramDelivery{
					UserID: strategyBotOwnerID, SealedBotToken: "sealed", ChatID: "987654",
				}, nil).AnyTimes()
			underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
				Return(storedContractBot(strategybot.StrategyBotStopped), nil).AnyTimes()
			underTest.strategyBotRepository.EXPECT().CountRunningByOwner(gomock.Any(), strategyBotOwnerID).
				Return(testCase.alreadyRunning, nil)
			if testCase.expectsStart {
				underTest.strategyBotRepository.EXPECT().UpdateRunState(gomock.Any(), gomock.Any()).Return(nil)
			}

			_, startError := underTest.strategyBotApplication.StartStrategyBot(
				context.Background(), strategyBotOwnerID, strategyBotID)

			if testCase.expectsStart {
				require.NoError(t, startError)
				// What it says about itself names the perpetual contract.
				require.Len(t, underTest.announced(), 1)
				assert.Contains(t, underTest.announced()[0], "【已啟動】合約突破 · BTCUSDT 永續合約")

				return
			}

			assert.ErrorIs(t, startError, strategybot.ErrStrategyBotRunningLimitReached)
		})
	}
}

// A contract bot being saved whose contract side cannot be read is not saved, and the
// failure is reported rather than read as a refusal.
func TestStrategyBotApplicationReportsAContractSideItCouldNotRead(t *testing.T) {
	testCases := []struct {
		name    string
		arrange func(underTest strategyBotApplicationUnderTest)
	}{
		{
			name: "the contract's entry",
			arrange: func(underTest strategyBotApplicationUnderTest) {
				underTest.contractTradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
					Return(tradingsymbol.ContractTradingSymbol{}, false, errors.New("the database went away"))
			},
		},
		{
			name: "the contract's ladder",
			arrange: func(underTest strategyBotApplicationUnderTest) {
				underTest.contractTradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
					Return(tradingsymbol.ContractTradingSymbol{IsWatched: true}, true, nil)
				underTest.contractMaintenanceMarginTierRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
					Return(nil, errors.New("the database went away"))
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newStrategyBotApplicationUnderTest(t)
			underTest.expectTheNamedTradingStrategyIsOfKind(market.MarketDataKindContractKCandle)
			testCase.arrange(underTest)
			underTest.strategyBotRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Times(0)

			_, createError := underTest.strategyBotApplication.CreateStrategyBot(
				context.Background(), strategyBotOwnerID, aContractBotWrite())

			assert.EqualError(t, createError, "the database went away")
		})
	}
}

// A stored kind nobody recognises is not quietly rewritten into one.
func TestStrategyBotApplicationRefusesToRewriteABotOfAnUnreadableKind(t *testing.T) {
	underTest := newStrategyBotApplicationUnderTest(t)
	underTest.expectTheNamedTradingStrategyIsOfKind(market.MarketDataKindKCandle)
	unreadable := storedBot(strategybot.StrategyBotStopped)
	unreadable.MarketDataKind = "option"
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).Return(unreadable, nil).AnyTimes()
	underTest.strategyBotRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Times(0)

	writeDto := aBotWrite()
	writeDto.ID = strategyBotID

	_, updateError := underTest.strategyBotApplication.UpdateStrategyBot(
		context.Background(), strategyBotOwnerID, writeDto)

	assert.ErrorIs(t, updateError, strategybot.ErrStrategyBotValidation)
}

// Every creation rule is checked again on rewrite, since the rules may have changed.
func TestStrategyBotApplicationChecksARewrittenContractBotLikeANewOne(t *testing.T) {
	testCases := []struct {
		name            string
		arrange         func(underTest strategyBotApplicationUnderTest)
		leverage        int64
		expectedRefusal string
	}{
		{
			name: "now following a K candle trading strategy",
			arrange: func(underTest strategyBotApplicationUnderTest) {
				underTest.expectTheNamedTradingStrategyIsOfKind(market.MarketDataKindKCandle)
			},
			expectedRefusal: "這台機器人吃的是合約行情，那份交易策略吃的是 K 線",
		},
		{
			name: "its contract since taken off the watchlist",
			arrange: func(underTest strategyBotApplicationUnderTest) {
				underTest.expectTheNamedTradingStrategyIsOfKind(market.MarketDataKindContractKCandle)
				underTest.expectTheContract(false, aLadderAllowing(125))
			},
			leverage:        5,
			expectedRefusal: "BTCUSDT 不在合約追蹤名單上",
		},
		{
			name: "a ladder that has since tightened below its leverage",
			arrange: func(underTest strategyBotApplicationUnderTest) {
				underTest.expectTheNamedTradingStrategyIsOfKind(market.MarketDataKindContractKCandle)
				underTest.expectTheContract(true, aLadderAllowing(20))
			},
			leverage:        50,
			expectedRefusal: "BTCUSDT 最高只能開 20 倍槓桿",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newStrategyBotApplicationUnderTest(t)
			testCase.arrange(underTest)
			stored := storedContractBot(strategybot.StrategyBotStopped)
			stored.PositionPlanLeverage = decimal.NewFromInt(50)
			underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).Return(stored, nil).AnyTimes()
			underTest.strategyBotRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Times(0)

			writeDto := aContractBotWrite()
			writeDto.ID = strategyBotID
			writeDto.MarketDataKind = ""
			writeDto.DeclaredLeverage = decimal.NewFromInt(testCase.leverage)

			_, updateError := underTest.strategyBotApplication.UpdateStrategyBot(
				context.Background(), strategyBotOwnerID, writeDto)

			require.ErrorIs(t, updateError, strategybot.ErrStrategyBotValidation)
			assert.ErrorContains(t, updateError, testCase.expectedRefusal)
		})
	}
}

// A bot with no kind is a spot bot and may not follow contract rules.
func TestStrategyBotApplicationRefusesASpotBotFollowingAContractTradingStrategy(t *testing.T) {
	underTest := newStrategyBotApplicationUnderTest(t)
	underTest.tradingStrategyRepository.EXPECT().
		FindOne(gomock.Any(), botsTradingStrategyID).
		Return(tradingstrategy.TradingStrategy{
			ID: botsTradingStrategyID, OwnerID: strategyBotOwnerID, Name: "合約黃金交叉",
			MarketDataKind: "contractKCandle",
		}, nil)
	underTest.strategyBotRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Times(0)

	_, createError := underTest.strategyBotApplication.CreateStrategyBot(
		context.Background(), strategyBotOwnerID, aBotWrite())

	require.ErrorIs(t, createError, strategybot.ErrStrategyBotValidation)
	assert.ErrorContains(t, createError, "這台機器人吃的是 K 線，那份交易策略吃的是合約行情")
}

func TestStrategyBotApplicationRefusesATradingStrategyOfAnUnreadableKind(t *testing.T) {
	underTest := newStrategyBotApplicationUnderTest(t)
	underTest.tradingStrategyRepository.EXPECT().
		FindOne(gomock.Any(), botsTradingStrategyID).
		Return(tradingstrategy.TradingStrategy{
			ID: botsTradingStrategyID, OwnerID: strategyBotOwnerID, Name: "壞掉的", MarketDataKind: "option",
		}, nil)

	_, createError := underTest.strategyBotApplication.CreateStrategyBot(
		context.Background(), strategyBotOwnerID, aBotWrite())

	assert.Error(t, createError)
}

func facing(directions ...string) *[]string {
	return &directions
}

// aStoredContractBotFacing is a stopped contract bot already holding this direction.
func aStoredContractBotFacing(mode position.ContractTradingModeVo) strategybot.StrategyBot {
	bot := storedContractBot(strategybot.StrategyBotStopped)
	bot.ContractTradingMode = string(mode)

	return bot
}

// expectsTheRewrite answers the stored bot and hands back whatever is saved.
func (underTest strategyBotApplicationUnderTest) expectsTheRewrite(stored strategybot.StrategyBot) *strategybot.StrategyBot {
	saved := &strategybot.StrategyBot{}
	underTest.expectTheNamedTradingStrategyIsOfKind(market.MarketDataKindVo(stored.MarketDataKind))
	if stored.MarketDataKind == string(market.MarketDataKindContractKCandle) {
		underTest.expectTheContract(true, aLadderAllowing(125))
	}
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).Return(stored, nil).AnyTimes()
	underTest.strategyBotRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, bot strategybot.StrategyBot) (strategybot.StrategyBot, error) {
			*saved = bot
			return bot, nil
		}).MaxTimes(1)

	return saved
}

func aContractBotRewrite() strategybot.StrategyBotWriteDto {
	writeDto := aContractBotWrite()
	writeDto.ID = strategyBotID
	writeDto.DeclaredLeverage = decimal.NewFromInt(5)

	return writeDto
}

func TestStrategyBotApplicationCreatesABotWithItsDirectionAndNotifications(t *testing.T) {
	off, on := false, true
	testCases := []struct {
		name                  string
		writeDto              func() strategybot.StrategyBotWriteDto
		contract              bool
		expectedDirections    []string
		expectedNotifications strategybot.StrategyBotNotificationsDto
	}{
		{name: "a contract bot facing long",
			writeDto: func() strategybot.StrategyBotWriteDto {
				writeDto := aContractBotWrite()
				writeDto.DeclaredLeverage = decimal.NewFromInt(5)
				writeDto.TradingDirections = facing("long")
				return writeDto
			}, contract: true, expectedDirections: []string{"long"},
			expectedNotifications: strategybot.StrategyBotNotificationsDto{Buy: true, Sell: true, Hold: false}},
		{name: "a contract bot saying nothing faces both",
			writeDto: func() strategybot.StrategyBotWriteDto {
				writeDto := aContractBotWrite()
				writeDto.DeclaredLeverage = decimal.NewFromInt(5)
				return writeDto
			}, contract: true, expectedDirections: []string{"long", "short"},
			expectedNotifications: strategybot.StrategyBotNotificationsDto{Buy: true, Sell: true, Hold: false}},
		{name: "a spot bot choosing its notifications",
			writeDto: func() strategybot.StrategyBotWriteDto {
				writeDto := aBotWrite()
				writeDto.Notifications = strategybot.StrategyBotNotificationsWriteDto{Buy: &off, Hold: &on}
				return writeDto
			}, contract: false, expectedDirections: nil,
			expectedNotifications: strategybot.StrategyBotNotificationsDto{Buy: false, Sell: true, Hold: true}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newStrategyBotApplicationUnderTest(t)
			if testCase.contract {
				underTest.expectTheNamedTradingStrategyIsOfKind(market.MarketDataKindContractKCandle)
				underTest.expectTheContract(true, aLadderAllowing(125))
			} else {
				underTest.expectTheNamedTradingStrategyIsThisPersons()
			}
			underTest.strategyBotRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
				DoAndReturn(func(_ context.Context, bot strategybot.StrategyBot) (strategybot.StrategyBot, error) {
					return bot, nil
				})

			botDto, createError := underTest.strategyBotApplication.CreateStrategyBot(
				context.Background(), strategyBotOwnerID, testCase.writeDto())

			require.NoError(t, createError)
			assert.Equal(t, testCase.expectedDirections, botDto.TradingDirections)
			assert.Equal(t, testCase.expectedNotifications, botDto.Notifications)
		})
	}
}

func TestStrategyBotApplicationRefusesADirectionItCannotSettle(t *testing.T) {
	testCases := []struct {
		name            string
		writeDto        func() strategybot.StrategyBotWriteDto
		contract        bool
		expectedMessage string
	}{
		{name: "a contract bot facing nothing", contract: true,
			writeDto: func() strategybot.StrategyBotWriteDto {
				writeDto := aContractBotWrite()
				writeDto.TradingDirections = facing()
				return writeDto
			}, expectedMessage: "至少要選一個交易方向"},
		{name: "a spot bot given a direction", contract: false,
			writeDto: func() strategybot.StrategyBotWriteDto {
				writeDto := aBotWrite()
				writeDto.TradingDirections = facing("long")
				return writeDto
			}, expectedMessage: "現貨機器人沒有交易方向"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newStrategyBotApplicationUnderTest(t)
			if testCase.contract {
				underTest.expectTheNamedTradingStrategyIsOfKind(market.MarketDataKindContractKCandle)
			} else {
				underTest.expectTheNamedTradingStrategyIsThisPersons()
			}
			underTest.strategyBotRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Times(0)

			_, createError := underTest.strategyBotApplication.CreateStrategyBot(
				context.Background(), strategyBotOwnerID, testCase.writeDto())

			require.ErrorIs(t, createError, strategybot.ErrStrategyBotValidation)
			assert.ErrorContains(t, createError, testCase.expectedMessage)
		})
	}
}

func TestStrategyBotApplicationTurnsABotAroundOnlyWhenItIsSafe(t *testing.T) {
	testCases := []struct {
		name               string
		stored             func() strategybot.StrategyBot
		unsettledSymbol    string
		declaredDirections *[]string
		expectedError      error
		expectedMessage    string
		expectedMode       string
	}{
		{name: "stopped, auto orders off and flat: turned around",
			stored:             func() strategybot.StrategyBot { return aStoredContractBotFacing(position.ContractTradingModeLongOnly) },
			declaredDirections: facing("short"), expectedMode: "shortOnly"},
		{name: "auto orders on: refused",
			stored: func() strategybot.StrategyBot {
				bot := aStoredContractBotFacing(position.ContractTradingModeLongOnly)
				bot.AutoOrderEnabled = true
				return bot
			},
			declaredDirections: facing("short"),
			expectedError:      strategybot.ErrStrategyBotTradingDirectionAutoOrderOn, expectedMessage: "請先到網頁上這台機器人的詳細頁關掉自動下單"},
		{name: "a watched symbol holding a position: refused",
			stored: func() strategybot.StrategyBot {
				bot := aStoredContractBotFacing(position.ContractTradingModeLongOnly)
				bot.WatchedSymbols[0].AutoOrderPositionDirection = "long"
				return bot
			},
			declaredDirections: facing("short"),
			expectedError:      strategybot.ErrStrategyBotWatchedSymbolHoldsPosition, expectedMessage: "BTCUSDT 還有機器人持倉"},
		{name: "a watched symbol with an auto order not yet done: refused",
			stored:             func() strategybot.StrategyBot { return aStoredContractBotFacing(position.ContractTradingModeLongOnly) },
			unsettledSymbol:    "BTCUSDT",
			declaredDirections: facing("short"),
			expectedError:      strategybot.ErrStrategyBotWatchedSymbolAutoOrderOutstanding, expectedMessage: "BTCUSDT 還有沒做完的自動下單"},
		{name: "auto orders on, direction unchanged: saved",
			stored: func() strategybot.StrategyBot {
				bot := aStoredContractBotFacing(position.ContractTradingModeLongOnly)
				bot.AutoOrderEnabled = true
				bot.WatchedSymbols[0].AutoOrderPositionDirection = "long"
				return bot
			},
			declaredDirections: facing("long"), expectedMode: "longOnly"},
		{name: "auto orders on, direction left out: kept and saved",
			stored: func() strategybot.StrategyBot {
				bot := aStoredContractBotFacing(position.ContractTradingModeShortOnly)
				bot.AutoOrderEnabled = true
				return bot
			},
			declaredDirections: nil, expectedMode: "shortOnly"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newStrategyBotApplicationUnderTest(t)
			if testCase.unsettledSymbol != "" {
				underTest.unsettledAutoOrderSymbols[testCase.unsettledSymbol] = true
			}
			saved := underTest.expectsTheRewrite(testCase.stored())
			writeDto := aContractBotRewrite()
			writeDto.TradingDirections = testCase.declaredDirections

			_, updateError := underTest.strategyBotApplication.UpdateStrategyBot(
				context.Background(), strategyBotOwnerID, writeDto)

			if testCase.expectedError != nil {
				require.ErrorIs(t, updateError, testCase.expectedError)
				assert.ErrorContains(t, updateError, testCase.expectedMessage)
				assert.Zero(t, saved.ID, "nothing was saved")
				return
			}
			require.NoError(t, updateError)
			assert.Equal(t, testCase.expectedMode, saved.ContractTradingMode)
		})
	}
}

func TestStrategyBotApplicationKeepsTheNotificationsARewriteLeavesOut(t *testing.T) {
	on := true
	underTest := newStrategyBotApplicationUnderTest(t)
	stored := storedBot(strategybot.StrategyBotStopped)
	stored.MutesSellNotification = true
	saved := underTest.expectsTheRewrite(stored)
	writeDto := aBotWrite()
	writeDto.ID = strategyBotID
	writeDto.Notifications = strategybot.StrategyBotNotificationsWriteDto{Hold: &on}

	_, updateError := underTest.strategyBotApplication.UpdateStrategyBot(
		context.Background(), strategyBotOwnerID, writeDto)

	require.NoError(t, updateError)
	assert.Equal(t, strategybot.StrategyBotNotificationsDto{Buy: true, Sell: false, Hold: true}, saved.NotificationsDto())
}

func TestStrategyBotApplicationReportsAnAutoOrderItCouldNotReadWhenTurningABotAround(t *testing.T) {
	underTest := newStrategyBotApplicationUnderTest(t)
	readFailure := errors.New("storage unreachable")
	*underTest.autoOrderReadFailure = readFailure
	saved := underTest.expectsTheRewrite(aStoredContractBotFacing(position.ContractTradingModeLongOnly))
	writeDto := aContractBotRewrite()
	writeDto.TradingDirections = facing("short")

	_, updateError := underTest.strategyBotApplication.UpdateStrategyBot(
		context.Background(), strategyBotOwnerID, writeDto)

	require.ErrorIs(t, updateError, readFailure)
	assert.Zero(t, saved.ID, "nothing was saved")
}

func TestStrategyBotApplicationRefusesToTurnOrSilenceARunningBot(t *testing.T) {
	off := false
	testCases := []struct {
		name   string
		change func(writeDto *strategybot.StrategyBotWriteDto)
	}{
		{name: "turning it around", change: func(writeDto *strategybot.StrategyBotWriteDto) {
			writeDto.TradingDirections = facing("short")
		}},
		{name: "silencing its buys", change: func(writeDto *strategybot.StrategyBotWriteDto) {
			writeDto.Notifications.Buy = &off
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newStrategyBotApplicationUnderTest(t)
			running := aStoredContractBotFacing(position.ContractTradingModeLongOnly)
			running.RunState = string(strategybot.StrategyBotRunning)
			underTest.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), botsTradingStrategyID).
				Return(tradingstrategy.TradingStrategy{
					ID: botsTradingStrategyID, OwnerID: strategyBotOwnerID, MarketDataKind: "contractKCandle",
				}, nil).AnyTimes()
			underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).Return(running, nil).AnyTimes()
			// No Save is stubbed: the refusal lands before anything is written.
			writeDto := aContractBotRewrite()
			testCase.change(&writeDto)

			_, updateError := underTest.strategyBotApplication.UpdateStrategyBot(
				context.Background(), strategyBotOwnerID, writeDto)

			require.ErrorIs(t, updateError, strategybot.ErrStrategyBotRunning)
		})
	}
}

// Auto orders are asked about first: switching them off is the one fix that must come before anything else.
func TestStrategyBotApplicationNamesAutoOrdersBeforePositionsWhenTurningABotAround(t *testing.T) {
	underTest := newStrategyBotApplicationUnderTest(t)
	stored := aStoredContractBotFacing(position.ContractTradingModeLongOnly)
	stored.AutoOrderEnabled = true
	stored.WatchedSymbols[0].AutoOrderPositionDirection = "long"
	underTest.expectsTheRewrite(stored)
	writeDto := aContractBotRewrite()
	writeDto.TradingDirections = facing("short")

	_, updateError := underTest.strategyBotApplication.UpdateStrategyBot(
		context.Background(), strategyBotOwnerID, writeDto)

	require.ErrorIs(t, updateError, strategybot.ErrStrategyBotTradingDirectionAutoOrderOn)
}

func TestStrategyBotApplicationStartsABotThatAnnouncesNoConclusionStillSayingItStarted(t *testing.T) {
	underTest := newStrategyBotApplicationUnderTest(t)
	silent := storedBot(strategybot.StrategyBotStopped)
	silent.MutesBuyNotification = true
	silent.MutesSellNotification = true
	underTest.telegramDeliveryRepository.EXPECT().
		FindOneByUser(gomock.Any(), strategyBotOwnerID).
		Return(telegramdelivery.TelegramDelivery{UserID: strategyBotOwnerID}, nil).AnyTimes()
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).Return(silent, nil).AnyTimes()
	underTest.strategyBotRepository.EXPECT().CountRunningByOwner(gomock.Any(), strategyBotOwnerID).Return(0, nil)
	underTest.strategyBotRepository.EXPECT().UpdateRunState(gomock.Any(), gomock.Any()).Return(nil)

	_, startError := underTest.strategyBotApplication.StartStrategyBot(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.NoError(t, startError)
	require.Len(t, underTest.announced(), 1)
	assert.Contains(t, underTest.announced()[0], "已啟動")
}
