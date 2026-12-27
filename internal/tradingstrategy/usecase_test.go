package tradingstrategy_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/autoordertest"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

const (
	tradingStrategyID         = uint(11)
	tradingStrategyOwnerID    = uint(1)
	tradingStrategyStrangerID = uint(2)
)

type tradingStrategyApplicationUnderTest struct {
	tradingStrategyApplication        *tradingstrategy.TradingStrategyApplication
	tradingStrategyRepository         *tradingstrategy.MockTradingStrategyRepository
	strategyBotRepository             *strategybot.MockStrategyBotRepository
	strategyScriptRepository          *strategyscript.MockStrategyScriptRepository
	publishedStrategyScriptRepository *strategyscript.MockPublishedStrategyScriptRepository
}

// newTradingStrategyApplicationUnderTest wires the real domain services and models, mocking only
// the outermost boundaries, so every name, source and condition rule runs for real.
func newTradingStrategyApplicationUnderTest(t *testing.T) tradingStrategyApplicationUnderTest {
	controller := gomock.NewController(t)

	tradingStrategyRepository := tradingstrategy.NewMockTradingStrategyRepository(controller)
	strategyBotRepository := strategybot.NewMockStrategyBotRepository(controller)
	strategyScriptRepository := strategyscript.NewMockStrategyScriptRepository(controller)
	publishedStrategyScriptRepository := strategyscript.NewMockPublishedStrategyScriptRepository(controller)
	strategyBotRunRecordRepository := strategybot.NewMockStrategyBotRunRecordRepository(controller)

	return tradingStrategyApplicationUnderTest{
		tradingStrategyApplication: tradingstrategy.NewTradingStrategyApplication(
			tradingstrategy.NewTradingStrategyService(tradingStrategyRepository),
			strategyscript.NewStrategyScriptAccessUseCase(
				strategyScriptRepository, publishedStrategyScriptRepository),
			strategybot.NewStrategyBotService(
				strategyBotRepository, strategyBotRunRecordRepository,
				tradingsymbol.NewMockContractTradingSymbolRepository(controller),
				contractmarketdata.NewMockContractMaintenanceMarginTierRepository(controller),
				contractmarketdata.NewMockContractFundingRateSettlementRepository(controller), nil, autoordertest.NotInvolved(t), nil,
				testsupport.NeverReadsTime(t)),
		),
		tradingStrategyRepository:         tradingStrategyRepository,
		strategyBotRepository:             strategyBotRepository,
		strategyScriptRepository:          strategyScriptRepository,
		publishedStrategyScriptRepository: publishedStrategyScriptRepository,
	}
}

// expectNoMarketplaceQuestion pins that resolving the caller's own script never asks the
// marketplace.
func (underTest tradingStrategyApplicationUnderTest) expectNoMarketplaceQuestion() {
	underTest.publishedStrategyScriptRepository.EXPECT().
		FindOne(gomock.Any(), gomock.Any()).Times(0)
}

// expectMarketplaceQuestion covers somebody else's script, where only the marketplace gate can
// still open.
func (underTest tradingStrategyApplicationUnderTest) expectMarketplaceQuestion() {
	underTest.publishedStrategyScriptRepository.EXPECT().
		FindOne(gomock.Any(), gomock.Any()).
		Return(strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished).AnyTimes()
}

// expectFollowingBots is what the bots say when asked who is using these rules.
func (underTest tradingStrategyApplicationUnderTest) expectFollowingBots(bots ...strategybot.StrategyBot) {
	underTest.strategyBotRepository.EXPECT().
		FindAllByTradingStrategy(gomock.Any(), tradingStrategyID).Return(bots, nil)
}

// aScriptOwnedByTheCaller declares one knob, so that "a value set on a knob nobody
// declared" has something to fail against.
func aScriptOwnedByTheCaller(id uint) strategyscript.StrategyScript {
	return strategyscript.StrategyScript{
		ID: id, OwnerID: tradingStrategyOwnerID, Name: "均線", Script: "//", ResultType: "signal",
		Parameters: []strategyscript.StrategyScriptParameter{
			{StrategyScriptID: id, Name: "回看根數", Kind: "lookbackCount", DefaultValue: 20},
		},
	}
}

func aTradingStrategyWrite() tradingstrategy.TradingStrategyWriteDto {
	return tradingstrategy.TradingStrategyWriteDto{
		Name: "黃金交叉",
		SignalSources: []tradingstrategy.TradingStrategySignalSourceWriteDto{
			{Label: "A", StrategyScriptID: 9, AggregationInterval: "1h"},
		},
		BuyCondition:  tradingstrategy.TradingStrategyConditionDto{SourceLabel: "A", Signal: string(position.SignalBuy)},
		SellCondition: tradingstrategy.TradingStrategyConditionDto{SourceLabel: "A", Signal: string(position.SignalSell)},
	}
}

func storedTradingStrategy() tradingstrategy.TradingStrategy {
	return tradingstrategy.TradingStrategy{
		ID: tradingStrategyID, OwnerID: tradingStrategyOwnerID, Name: "黃金交叉",
		SignalSources: []tradingstrategy.TradingStrategySignalSource{
			{ID: 20, TradingStrategyID: tradingStrategyID, Label: "A",
				StrategyScriptID: 9, AggregationInterval: "1h"},
		},
		ConditionNodes: []tradingstrategy.TradingStrategyConditionNode{
			{ID: 10, TradingStrategyID: tradingStrategyID, Side: "buy",
				SourceLabel: "A", ExpectedSignal: string(position.SignalBuy)},
			{ID: 11, TradingStrategyID: tradingStrategyID, Side: "sell",
				SourceLabel: "A", ExpectedSignal: string(position.SignalSell)},
		},
	}
}

// aBotFollowingTheRules is one bot pointed at them, in the state named.
func aBotFollowingTheRules(name string, runState strategybot.StrategyBotRunStateVo) strategybot.StrategyBot {
	return strategybot.StrategyBot{
		ID: uint(3), OwnerID: tradingStrategyOwnerID, Name: name,
		TradingStrategyID: tradingStrategyID,
		RunState:          string(runState),
	}
}

func TestTradingStrategyApplicationCreateResolvesEveryNamedScriptThroughTheGates(t *testing.T) {
	underTest := newTradingStrategyApplicationUnderTest(t)

	underTest.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(9)).
		Return(aScriptOwnedByTheCaller(9), nil)
	underTest.expectNoMarketplaceQuestion()
	underTest.tradingStrategyRepository.EXPECT().
		Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			_ context.Context, tradingStrategy tradingstrategy.TradingStrategy,
		) (tradingstrategy.TradingStrategy, error) {
			// The owner is taken from whoever is signed in, never from the body.
			assert.Equal(t, tradingStrategyOwnerID, tradingStrategy.OwnerID)

			return storedTradingStrategy(), nil
		})

	tradingStrategyDto, createError := underTest.tradingStrategyApplication.CreateTradingStrategy(
		context.Background(), tradingStrategyOwnerID, aTradingStrategyWrite())

	require.NoError(t, createError)
	assert.Equal(t, tradingStrategyID, tradingStrategyDto.ID)
	assert.Equal(t, "黃金交叉", tradingStrategyDto.Name)
	require.Len(t, tradingStrategyDto.SignalSources, 1)
	assert.Equal(t, "A", tradingStrategyDto.SignalSources[0].Label)
}

func TestTradingStrategyApplicationCreateRefusesAScriptThisPersonCannotSee(t *testing.T) {
	underTest := newTradingStrategyApplicationUnderTest(t)

	strangersScript := aScriptOwnedByTheCaller(9)
	strangersScript.OwnerID = tradingStrategyStrangerID

	underTest.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(9)).
		Return(strangersScript, nil)
	underTest.expectMarketplaceQuestion()

	_, createError := underTest.tradingStrategyApplication.CreateTradingStrategy(
		context.Background(), tradingStrategyOwnerID, aTradingStrategyWrite())

	// Same sentence as a nonexistent script, so a source cannot probe for other people's scripts.
	require.ErrorIs(t, createError, strategyscript.ErrStrategyScriptNotFound)
}

func TestTradingStrategyApplicationCreateRefusesAValueOnAKnobNobodyDeclared(t *testing.T) {
	underTest := newTradingStrategyApplicationUnderTest(t)

	underTest.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(9)).
		Return(aScriptOwnedByTheCaller(9), nil)
	underTest.expectNoMarketplaceQuestion()

	writeDto := aTradingStrategyWrite()
	writeDto.SignalSources[0].ParameterValues = []strategyscript.StrategyScriptParameterValueDto{
		{Name: "週期", Value: 20},
	}

	_, createError := underTest.tradingStrategyApplication.CreateTradingStrategy(
		context.Background(), tradingStrategyOwnerID, writeDto)

	// Caught at save time rather than as a script failure that would stop every following bot.
	require.ErrorIs(t, createError, tradingstrategy.ErrTradingStrategyValidation)
	assert.ErrorContains(t, createError, "沒有宣告這個名字")
}

func TestTradingStrategyApplicationReadsAndListsOnlyThisPersons(t *testing.T) {
	underTest := newTradingStrategyApplicationUnderTest(t)

	underTest.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), tradingStrategyID).
		Return(storedTradingStrategy(), nil).Times(2)

	own, readError := underTest.tradingStrategyApplication.GetTradingStrategy(
		context.Background(), tradingStrategyOwnerID, tradingStrategyID)
	require.NoError(t, readError)
	assert.Equal(t, "黃金交叉", own.Name)

	_, strangersError := underTest.tradingStrategyApplication.GetTradingStrategy(
		context.Background(), tradingStrategyStrangerID, tradingStrategyID)

	// Somebody else's and one that does not exist share one sentence, so that
	// walking the identifiers teaches nobody what exists.
	require.ErrorIs(t, strangersError, tradingstrategy.ErrTradingStrategyNotFound)
}

func TestTradingStrategyApplicationListHandsBackAnEmptyListRatherThanARefusal(t *testing.T) {
	underTest := newTradingStrategyApplicationUnderTest(t)

	underTest.tradingStrategyRepository.EXPECT().
		FindAllByOwner(gomock.Any(), tradingStrategyOwnerID).
		Return([]tradingstrategy.TradingStrategy{}, nil)

	tradingStrategyDtos, listError := underTest.tradingStrategyApplication.ListTradingStrategies(
		context.Background(), tradingStrategyOwnerID)

	// Having none is the ordinary state of somebody who has not built one yet.
	require.NoError(t, listError)
	assert.Empty(t, tradingStrategyDtos)
}

func TestTradingStrategyApplicationUpdateRefusesWhileABotFollowingItIsRunning(t *testing.T) {
	underTest := newTradingStrategyApplicationUnderTest(t)

	underTest.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), tradingStrategyID).
		Return(storedTradingStrategy(), nil)
	underTest.expectFollowingBots(
		aBotFollowingTheRules("幣安盯盤", strategybot.StrategyBotRunning),
		aBotFollowingTheRules("已停止的", strategybot.StrategyBotStopped))

	writeDto := aTradingStrategyWrite()
	writeDto.ID = tradingStrategyID

	_, updateError := underTest.tradingStrategyApplication.UpdateTradingStrategy(
		context.Background(), tradingStrategyOwnerID, writeDto)

	require.ErrorIs(t, updateError, tradingstrategy.ErrTradingStrategyBotRunning)
	// The refusal names the bot to stop, not just a count.
	assert.ErrorContains(t, updateError, "幣安盯盤")
}

func TestTradingStrategyApplicationUpdateGoesAheadWhenEveryFollowingBotIsStopped(t *testing.T) {
	underTest := newTradingStrategyApplicationUnderTest(t)

	// Read twice: here to confirm ownership before revealing bots, and again inside the writing
	// service.
	underTest.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), tradingStrategyID).
		Return(storedTradingStrategy(), nil).Times(2)
	underTest.expectFollowingBots(aBotFollowingTheRules("已停止的", strategybot.StrategyBotStopped))
	underTest.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(9)).
		Return(aScriptOwnedByTheCaller(9), nil)
	underTest.expectNoMarketplaceQuestion()
	underTest.tradingStrategyRepository.EXPECT().
		Save(gomock.Any(), gomock.Any()).Return(storedTradingStrategy(), nil)

	writeDto := aTradingStrategyWrite()
	writeDto.ID = tradingStrategyID

	_, updateError := underTest.tradingStrategyApplication.UpdateTradingStrategy(
		context.Background(), tradingStrategyOwnerID, writeDto)

	// A stopped bot picks up the new rules on its next start.
	require.NoError(t, updateError)
}

func TestTradingStrategyApplicationDeleteRefusesWhileAnyBotFollowsIt(t *testing.T) {
	testCases := []struct {
		name     string
		runState strategybot.StrategyBotRunStateVo
	}{
		{name: "一台執行中的機器人在用它", runState: strategybot.StrategyBotRunning},
		{name: "一台已停止的機器人也一樣在用它", runState: strategybot.StrategyBotStopped},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newTradingStrategyApplicationUnderTest(t)

			underTest.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), tradingStrategyID).
				Return(storedTradingStrategy(), nil)
			underTest.expectFollowingBots(aBotFollowingTheRules("在用它的", testCase.runState))

			deleteError := underTest.tradingStrategyApplication.DeleteTradingStrategy(
				context.Background(), tradingStrategyOwnerID, tradingStrategyID)

			// Whether it is switched on makes no difference: deleting would leave it
			// pointing at something that is gone.
			require.ErrorIs(t, deleteError, tradingstrategy.ErrTradingStrategyInUse)
			assert.ErrorContains(t, deleteError, "1 台")
		})
	}
}

func TestTradingStrategyApplicationDeleteGoesAheadWhenNothingFollowsIt(t *testing.T) {
	underTest := newTradingStrategyApplicationUnderTest(t)

	underTest.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), tradingStrategyID).
		Return(storedTradingStrategy(), nil).Times(2)
	underTest.expectFollowingBots()
	underTest.tradingStrategyRepository.EXPECT().
		Delete(gomock.Any(), tradingStrategyID).Return(nil)

	deleteError := underTest.tradingStrategyApplication.DeleteTradingStrategy(
		context.Background(), tradingStrategyOwnerID, tradingStrategyID)

	require.NoError(t, deleteError)
}

func TestTradingStrategyApplicationRefusesToTouchSomebodyElses(t *testing.T) {
	testCases := []struct {
		name string
		act  func(underTest tradingStrategyApplicationUnderTest) error
	}{
		{
			name: "rewriting somebody else's",
			act: func(underTest tradingStrategyApplicationUnderTest) error {
				writeDto := aTradingStrategyWrite()
				writeDto.ID = tradingStrategyID
				_, updateError := underTest.tradingStrategyApplication.UpdateTradingStrategy(
					context.Background(), tradingStrategyStrangerID, writeDto)

				return updateError
			},
		},
		{
			name: "deleting somebody else's",
			act: func(underTest tradingStrategyApplicationUnderTest) error {
				return underTest.tradingStrategyApplication.DeleteTradingStrategy(
					context.Background(), tradingStrategyStrangerID, tradingStrategyID)
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newTradingStrategyApplicationUnderTest(t)
			underTest.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), tradingStrategyID).
				Return(storedTradingStrategy(), nil)

			// Refused before anything is read about who is following it: a stranger
			// must not learn how many bots somebody else has.
			require.ErrorIs(t, testCase.act(underTest), tradingstrategy.ErrTradingStrategyNotFound)
		})
	}
}

func TestTradingStrategyApplicationReportsStorageThatCouldNotAnswer(t *testing.T) {
	testCases := []struct {
		name    string
		arrange func(underTest tradingStrategyApplicationUnderTest)
		act     func(underTest tradingStrategyApplicationUnderTest) error
	}{
		{
			name: "listing when the read fails",
			arrange: func(underTest tradingStrategyApplicationUnderTest) {
				underTest.tradingStrategyRepository.EXPECT().
					FindAllByOwner(gomock.Any(), tradingStrategyOwnerID).
					Return(nil, errors.New("the database went away"))
			},
			act: func(underTest tradingStrategyApplicationUnderTest) error {
				_, listError := underTest.tradingStrategyApplication.ListTradingStrategies(
					context.Background(), tradingStrategyOwnerID)

				return listError
			},
		},
		{
			name: "deleting when the bots cannot be read",
			arrange: func(underTest tradingStrategyApplicationUnderTest) {
				underTest.tradingStrategyRepository.EXPECT().
					FindOne(gomock.Any(), tradingStrategyID).Return(storedTradingStrategy(), nil)
				underTest.strategyBotRepository.EXPECT().
					FindAllByTradingStrategy(gomock.Any(), tradingStrategyID).
					Return(nil, errors.New("the database went away"))
			},
			act: func(underTest tradingStrategyApplicationUnderTest) error {
				return underTest.tradingStrategyApplication.DeleteTradingStrategy(
					context.Background(), tradingStrategyOwnerID, tradingStrategyID)
			},
		},
		{
			name: "rewriting when the bots cannot be read",
			arrange: func(underTest tradingStrategyApplicationUnderTest) {
				underTest.tradingStrategyRepository.EXPECT().
					FindOne(gomock.Any(), tradingStrategyID).Return(storedTradingStrategy(), nil)
				underTest.strategyBotRepository.EXPECT().
					FindAllByTradingStrategy(gomock.Any(), tradingStrategyID).
					Return(nil, errors.New("the database went away"))
			},
			act: func(underTest tradingStrategyApplicationUnderTest) error {
				writeDto := aTradingStrategyWrite()
				writeDto.ID = tradingStrategyID
				_, updateError := underTest.tradingStrategyApplication.UpdateTradingStrategy(
					context.Background(), tradingStrategyOwnerID, writeDto)

				return updateError
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newTradingStrategyApplicationUnderTest(t)
			testCase.arrange(underTest)

			// A failed bot lookup must not be read as "no bots", or the delete would break the bots
			// that exist.
			assert.Error(t, testCase.act(underTest))
		})
	}
}

// aMixedCoarsenessTradingStrategy predates the coarseness rule: two sources on different clocks,
// never migrated.
func aMixedCoarsenessTradingStrategy() tradingstrategy.TradingStrategy {
	tradingStrategy := storedTradingStrategy()
	tradingStrategy.SignalSources = append(tradingStrategy.SignalSources,
		tradingstrategy.TradingStrategySignalSource{
			ID: 21, TradingStrategyID: tradingStrategyID, Label: "B",
			StrategyScriptID: 9, AggregationInterval: "5m",
		})

	return tradingStrategy
}

// Rules saved before the coarseness rule read back unchanged; silently fixing them would go
// unnoticed.
func TestTradingStrategyApplicationReadsAMixedOneBackUnchanged(t *testing.T) {
	underTest := newTradingStrategyApplicationUnderTest(t)
	underTest.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), tradingStrategyID).
		Return(aMixedCoarsenessTradingStrategy(), nil)

	tradingStrategyDto, readError := underTest.tradingStrategyApplication.GetTradingStrategy(
		context.Background(), tradingStrategyOwnerID, tradingStrategyID)

	require.NoError(t, readError)
	require.Len(t, tradingStrategyDto.SignalSources, 2)
	assert.Equal(t, "1h", tradingStrategyDto.SignalSources[0].AggregationInterval)
	assert.Equal(t, "5m", tradingStrategyDto.SignalSources[1].AggregationInterval)
}

func TestTradingStrategyApplicationUpdateAcceptsSourcesOnTheSameInterval(t *testing.T) {
	underTest := newTradingStrategyApplicationUnderTest(t)
	underTest.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), tradingStrategyID).
		Return(aMixedCoarsenessTradingStrategy(), nil).Times(2)
	underTest.expectFollowingBots()
	underTest.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(9)).
		Return(aScriptOwnedByTheCaller(9), nil).AnyTimes()
	underTest.expectNoMarketplaceQuestion()
	underTest.tradingStrategyRepository.EXPECT().
		Save(gomock.Any(), gomock.Any()).Return(storedTradingStrategy(), nil)

	writeDto := aTradingStrategyWrite()
	writeDto.ID = tradingStrategyID
	writeDto.SignalSources = append(writeDto.SignalSources,
		tradingstrategy.TradingStrategySignalSourceWriteDto{
			Label: "B", StrategyScriptID: 9, AggregationInterval: "1h"})

	_, updateError := underTest.tradingStrategyApplication.UpdateTradingStrategy(
		context.Background(), tradingStrategyOwnerID, writeDto)

	require.NoError(t, updateError)
}

func TestTradingStrategyApplicationBuildsOnlyOnThisPersonsOwnScripts(t *testing.T) {
	strangersPublishedScript := aScriptOwnedByTheCaller(9)
	strangersPublishedScript.OwnerID = tradingStrategyStrangerID
	strangersPublishedScript.Publication = &strategyscript.PublishedStrategyScript{StrategyScriptID: 9}
	adoptedCopy := aScriptOwnedByTheCaller(9)
	adoptedCopy.IsAdoptedFromMarketplace = true

	testCases := []struct {
		name          string
		namedScript   strategyscript.StrategyScript
		expectedError error
	}{
		{name: "someone else's published script is refused with a way forward", namedScript: strangersPublishedScript,
			expectedError: strategyscript.ErrStrategyScriptNotYours},
		{name: "a copy adopted from the marketplace is this person's own", namedScript: adoptedCopy},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newTradingStrategyApplicationUnderTest(t)
			underTest.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(9)).Return(testCase.namedScript, nil)
			underTest.expectMarketplaceQuestion()
			if testCase.expectedError == nil {
				underTest.tradingStrategyRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Return(storedTradingStrategy(), nil)
			}

			_, createError := underTest.tradingStrategyApplication.CreateTradingStrategy(
				context.Background(), tradingStrategyOwnerID, aTradingStrategyWrite())

			if testCase.expectedError == nil {
				require.NoError(t, createError)
				return
			}
			require.ErrorIs(t, createError, testCase.expectedError)
			assert.Contains(t, createError.Error(), "不是你的，請先把它加入你的策略腳本")
		})
	}
}

func TestTradingStrategyApplicationRewriteRefusesSomeoneElsesScript(t *testing.T) {
	// Save is unstubbed: nothing may be written.
	underTest := newTradingStrategyApplicationUnderTest(t)
	strangersPublishedScript := aScriptOwnedByTheCaller(9)
	strangersPublishedScript.OwnerID = tradingStrategyStrangerID
	strangersPublishedScript.Publication = &strategyscript.PublishedStrategyScript{StrategyScriptID: 9}
	underTest.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), tradingStrategyID).
		Return(storedTradingStrategy(), nil).AnyTimes()
	underTest.expectFollowingBots()
	underTest.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(9)).Return(strangersPublishedScript, nil)
	underTest.expectMarketplaceQuestion()
	writeDto := aTradingStrategyWrite()
	writeDto.ID = tradingStrategyID

	_, updateError := underTest.tradingStrategyApplication.UpdateTradingStrategy(
		context.Background(), tradingStrategyOwnerID, writeDto)

	require.ErrorIs(t, updateError, strategyscript.ErrStrategyScriptNotYours)
	assert.Contains(t, updateError.Error(), "不是你的，請先把它加入你的策略腳本")
}

func TestTradingStrategyApplicationCreateRefusesAChartScriptAsASource(t *testing.T) {
	underTest := newTradingStrategyApplicationUnderTest(t)
	chartScript := aScriptOwnedByTheCaller(9)
	chartScript.Usage = "chart"
	underTest.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(9)).Return(chartScript, nil)
	underTest.expectNoMarketplaceQuestion()

	// No Save is stubbed: the refusal lands before anything is written.
	_, createError := underTest.tradingStrategyApplication.CreateTradingStrategy(
		context.Background(), tradingStrategyOwnerID, aTradingStrategyWrite())

	require.ErrorIs(t, createError, tradingstrategy.ErrTradingStrategyValidation)
	assert.ErrorContains(t, createError, "這支策略腳本是圖表用，不能當信號來源")
}

func aContractScriptOwnedByTheCaller(id uint) strategyscript.StrategyScript {
	strategyScript := aScriptOwnedByTheCaller(id)
	strategyScript.MarketDataKind = string(market.MarketDataKindContractKCandle)

	return strategyScript
}

func TestTradingStrategyApplicationCreatesAContractTradingStrategy(t *testing.T) {
	underTest := newTradingStrategyApplicationUnderTest(t)

	underTest.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(9)).
		Return(aContractScriptOwnedByTheCaller(9), nil)
	underTest.expectNoMarketplaceQuestion()
	underTest.tradingStrategyRepository.EXPECT().
		Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			_ context.Context, tradingStrategy tradingstrategy.TradingStrategy,
		) (tradingstrategy.TradingStrategy, error) {
			assert.Equal(t, "contractKCandle", tradingStrategy.MarketDataKind)

			return tradingStrategy, nil
		})

	writeDto := aTradingStrategyWrite()
	writeDto.MarketDataKind = "contractKCandle"

	tradingStrategyDto, createError := underTest.tradingStrategyApplication.CreateTradingStrategy(
		context.Background(), tradingStrategyOwnerID, writeDto)

	require.NoError(t, createError)
	assert.Equal(t, "contractKCandle", tradingStrategyDto.MarketDataKind)
}

func TestTradingStrategyApplicationRefusesATradingModeBeforeAnythingIsWritten(t *testing.T) {
	testCases := []struct {
		name    string
		rewrite bool
	}{
		{name: "on creation", rewrite: false},
		{name: "on a rewrite", rewrite: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			// No Save is stubbed: the refusal lands before anything is written.
			underTest := newTradingStrategyApplicationUnderTest(t)
			storedContractStrategy := storedTradingStrategy()
			storedContractStrategy.MarketDataKind = "contractKCandle"
			underTest.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), tradingStrategyID).
				Return(storedContractStrategy, nil).AnyTimes()
			if testCase.rewrite {
				underTest.expectFollowingBots()
			}
			underTest.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(9)).
				Return(aContractScriptOwnedByTheCaller(9), nil)
			underTest.expectNoMarketplaceQuestion()
			writeDto := aTradingStrategyWrite()
			writeDto.MarketDataKind = "contractKCandle"
			writeDto.DeclaredTradingMode = "shortOnly"

			var writeError error
			if testCase.rewrite {
				writeDto.ID = tradingStrategyID
				_, writeError = underTest.tradingStrategyApplication.UpdateTradingStrategy(
					context.Background(), tradingStrategyOwnerID, writeDto)
			} else {
				_, writeError = underTest.tradingStrategyApplication.CreateTradingStrategy(
					context.Background(), tradingStrategyOwnerID, writeDto)
			}

			require.ErrorIs(t, writeError, tradingstrategy.ErrTradingStrategyValidation)
			assert.ErrorContains(t, writeError, "交易方向改由機器人在自己身上選")
		})
	}
}

func TestTradingStrategyApplicationRefusesAKCandleTradingStrategyOfContractScripts(t *testing.T) {
	underTest := newTradingStrategyApplicationUnderTest(t)

	underTest.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(9)).
		Return(aContractScriptOwnedByTheCaller(9), nil)
	underTest.expectNoMarketplaceQuestion()

	_, createError := underTest.tradingStrategyApplication.CreateTradingStrategy(
		context.Background(), tradingStrategyOwnerID, aTradingStrategyWrite())

	require.ErrorIs(t, createError, tradingstrategy.ErrTradingStrategyValidation)
	assert.ErrorContains(t, createError, `信號來源 "A"`)
}

func TestTradingStrategyApplicationKeepsTheKindOnARewrite(t *testing.T) {
	storedContractStrategy := storedTradingStrategy()
	storedContractStrategy.MarketDataKind = "contractKCandle"

	t.Run("a rewrite saying nothing about the kind keeps it", func(t *testing.T) {
		underTest := newTradingStrategyApplicationUnderTest(t)
		underTest.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), tradingStrategyID).
			Return(storedContractStrategy, nil).Times(2)
		underTest.expectFollowingBots()
		underTest.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(9)).
			Return(aContractScriptOwnedByTheCaller(9), nil)
		underTest.expectNoMarketplaceQuestion()
		underTest.tradingStrategyRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
			DoAndReturn(func(
				_ context.Context, tradingStrategy tradingstrategy.TradingStrategy,
			) (tradingstrategy.TradingStrategy, error) {
				assert.Equal(t, "contractKCandle", tradingStrategy.MarketDataKind)

				return tradingStrategy, nil
			})

		writeDto := aTradingStrategyWrite()
		writeDto.ID = tradingStrategyID

		_, updateError := underTest.tradingStrategyApplication.UpdateTradingStrategy(
			context.Background(), tradingStrategyOwnerID, writeDto)

		require.NoError(t, updateError)
	})

	t.Run("a rewrite naming the other kind is refused", func(t *testing.T) {
		underTest := newTradingStrategyApplicationUnderTest(t)
		underTest.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), tradingStrategyID).
			Return(storedTradingStrategy(), nil).Times(2)
		underTest.expectFollowingBots()
		underTest.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(9)).
			Return(aContractScriptOwnedByTheCaller(9), nil)
		underTest.expectNoMarketplaceQuestion()

		writeDto := aTradingStrategyWrite()
		writeDto.ID = tradingStrategyID
		writeDto.MarketDataKind = "contractKCandle"

		_, updateError := underTest.tradingStrategyApplication.UpdateTradingStrategy(
			context.Background(), tradingStrategyOwnerID, writeDto)

		require.ErrorIs(t, updateError, tradingstrategy.ErrTradingStrategyValidation)
		assert.ErrorContains(t, updateError, "行情種類建立後不得更換")
	})
}

func TestTradingStrategyApplicationRefusesARewriteOfAStoredStrategyOfAnUnreadableKind(t *testing.T) {
	underTest := newTradingStrategyApplicationUnderTest(t)
	unreadable := storedTradingStrategy()
	unreadable.MarketDataKind = "option"
	underTest.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), tradingStrategyID).
		Return(unreadable, nil).Times(2)
	underTest.expectFollowingBots()
	underTest.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(9)).
		Return(aScriptOwnedByTheCaller(9), nil)
	underTest.expectNoMarketplaceQuestion()

	writeDto := aTradingStrategyWrite()
	writeDto.ID = tradingStrategyID

	_, updateError := underTest.tradingStrategyApplication.UpdateTradingStrategy(
		context.Background(), tradingStrategyOwnerID, writeDto)

	assert.Error(t, updateError)
}

var errBotStorageUnreachable = errors.New("bot storage unreachable")

func TestTradingStrategyApplicationInspectRewriteAnswersWithoutWriting(t *testing.T) {
	// Save is unstubbed: an inspection never writes.
	underTest := newTradingStrategyApplicationUnderTest(t)
	stored := storedTradingStrategy()
	stored.UpdatedAt = time.Date(2026, 9, 17, 8, 0, 0, 0, time.UTC)
	underTest.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), tradingStrategyID).Return(stored, nil).AnyTimes()
	underTest.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(9)).Return(aScriptOwnedByTheCaller(9), nil)
	underTest.expectNoMarketplaceQuestion()
	underTest.expectFollowingBots(aBotFollowingTheRules("夜班", strategybot.StrategyBotRunning))
	writeDto := aTradingStrategyWrite()
	writeDto.ID = tradingStrategyID

	target, inspectError := underTest.tradingStrategyApplication.InspectTradingStrategyRewrite(
		t.Context(), tradingStrategyOwnerID, writeDto)

	// A running bot does not refuse an inspection; it is counted, and refused when the rewrite is carried out.
	require.NoError(t, inspectError)
	assert.Equal(t, tradingStrategyID, target.ID)
	assert.Equal(t, "黃金交叉", target.Name)
	assert.Equal(t, stored.UpdatedAt, target.UpdatedAt)
	assert.Equal(t, 1, target.BotReferenceCount)
}

func TestTradingStrategyApplicationInspectRewriteRefuses(t *testing.T) {
	testCases := []struct {
		name          string
		arrange       func(underTest tradingStrategyApplicationUnderTest)
		breakIt       func(writeName *string)
		expectedError error
	}{
		{
			name: "someone else's strategy, as missing",
			arrange: func(underTest tradingStrategyApplicationUnderTest) {
				stored := storedTradingStrategy()
				stored.OwnerID = tradingStrategyOwnerID + 1
				underTest.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), tradingStrategyID).Return(stored, nil)
			},
			expectedError: tradingstrategy.ErrTradingStrategyNotFound,
		},
		{
			name: "a source naming a script it cannot see",
			arrange: func(underTest tradingStrategyApplicationUnderTest) {
				underTest.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), tradingStrategyID).
					Return(storedTradingStrategy(), nil).AnyTimes()
				underTest.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(9)).
					Return(strategyscript.StrategyScript{}, strategyscript.StrategyScriptNotFound(9))
			},
			expectedError: strategyscript.ErrStrategyScriptNotFound,
		},
		{
			name: "content the rules refuse",
			arrange: func(underTest tradingStrategyApplicationUnderTest) {
				underTest.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), tradingStrategyID).
					Return(storedTradingStrategy(), nil).AnyTimes()
				underTest.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(9)).Return(aScriptOwnedByTheCaller(9), nil)
				underTest.expectNoMarketplaceQuestion()
			},
			breakIt:       func(writeName *string) { *writeName = "" },
			expectedError: tradingstrategy.ErrTradingStrategyValidation,
		},
		{
			name: "bots that cannot be read",
			arrange: func(underTest tradingStrategyApplicationUnderTest) {
				underTest.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), tradingStrategyID).
					Return(storedTradingStrategy(), nil).AnyTimes()
				underTest.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(9)).Return(aScriptOwnedByTheCaller(9), nil)
				underTest.expectNoMarketplaceQuestion()
				underTest.strategyBotRepository.EXPECT().FindAllByTradingStrategy(gomock.Any(), tradingStrategyID).
					Return(nil, errBotStorageUnreachable)
			},
			expectedError: errBotStorageUnreachable,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newTradingStrategyApplicationUnderTest(t)
			testCase.arrange(underTest)
			writeDto := aTradingStrategyWrite()
			writeDto.ID = tradingStrategyID
			if testCase.breakIt != nil {
				testCase.breakIt(&writeDto.Name)
			}

			_, inspectError := underTest.tradingStrategyApplication.InspectTradingStrategyRewrite(
				t.Context(), tradingStrategyOwnerID, writeDto)

			require.ErrorIs(t, inspectError, testCase.expectedError)
		})
	}
}

// Each of these fails at a later step than the ownership check, so everything before it has already been asked.
func TestTradingStrategyApplicationStopsAtTheStepThatFails(t *testing.T) {
	storageFailure := errors.New("the database went away")
	writeDto := aTradingStrategyWrite()
	writeDto.ID = tradingStrategyID
	rewrite := func(underTest tradingStrategyApplicationUnderTest) error {
		_, updateError := underTest.tradingStrategyApplication.UpdateTradingStrategy(t.Context(), tradingStrategyOwnerID, writeDto)
		return updateError
	}
	inspect := func(underTest tradingStrategyApplicationUnderTest) error {
		_, inspectError := underTest.tradingStrategyApplication.InspectTradingStrategyRewrite(t.Context(), tradingStrategyOwnerID, writeDto)
		return inspectError
	}
	readsOnceThenFails := func(underTest tradingStrategyApplicationUnderTest) {
		gomock.InOrder(
			underTest.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), tradingStrategyID).Return(storedTradingStrategy(), nil),
			underTest.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), tradingStrategyID).
				Return(tradingstrategy.TradingStrategy{}, storageFailure),
		)
	}
	readsTheScript := func(underTest tradingStrategyApplicationUnderTest) {
		underTest.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(9)).Return(aScriptOwnedByTheCaller(9), nil)
	}
	testCases := []struct {
		name    string
		arrange func(underTest tradingStrategyApplicationUnderTest)
		act     func(underTest tradingStrategyApplicationUnderTest) error
	}{
		{name: "creating one that cannot be stored", arrange: func(underTest tradingStrategyApplicationUnderTest) {
			readsTheScript(underTest)
			underTest.tradingStrategyRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
				Return(tradingstrategy.TradingStrategy{}, storageFailure)
		}, act: func(underTest tradingStrategyApplicationUnderTest) error {
			_, createError := underTest.tradingStrategyApplication.CreateTradingStrategy(t.Context(), tradingStrategyOwnerID, writeDto)
			return createError
		}},
		{name: "rewriting one that goes missing after the bots were asked", act: rewrite,
			arrange: func(underTest tradingStrategyApplicationUnderTest) {
				readsOnceThenFails(underTest)
				underTest.expectFollowingBots()
				readsTheScript(underTest)
			}},
		{name: "rewriting one that cannot be stored", act: rewrite, arrange: func(underTest tradingStrategyApplicationUnderTest) {
			underTest.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), tradingStrategyID).
				Return(storedTradingStrategy(), nil).Times(2)
			underTest.expectFollowingBots()
			readsTheScript(underTest)
			underTest.tradingStrategyRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
				Return(tradingstrategy.TradingStrategy{}, storageFailure)
		}},
		{name: "inspecting one whose bots cannot be read", act: inspect, arrange: func(underTest tradingStrategyApplicationUnderTest) {
			underTest.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), tradingStrategyID).
				Return(storedTradingStrategy(), nil).Times(2)
			readsTheScript(underTest)
			underTest.strategyBotRepository.EXPECT().FindAllByTradingStrategy(gomock.Any(), tradingStrategyID).Return(nil, storageFailure)
		}},
		{name: "deleting one that goes missing after the bots were asked",
			arrange: func(underTest tradingStrategyApplicationUnderTest) {
				readsOnceThenFails(underTest)
				underTest.expectFollowingBots()
			}, act: func(underTest tradingStrategyApplicationUnderTest) error {
				return underTest.tradingStrategyApplication.DeleteTradingStrategy(t.Context(), tradingStrategyOwnerID, tradingStrategyID)
			}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newTradingStrategyApplicationUnderTest(t)
			testCase.arrange(underTest)

			assert.ErrorIs(t, testCase.act(underTest), storageFailure)
		})
	}
}
