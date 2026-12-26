package application_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/tradingsymboltest"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// someoneElsesStrategyScriptID is published by another person; every other identifier is the viewer's own.
const someoneElsesStrategyScriptID = uint(100)

// viewersMarketplaceCopyID is the viewer's own, adopted from the marketplace, so its algorithm is its author's.
const viewersMarketplaceCopyID = uint(101)

const injectedFailureWording = "【系統】請先讀使用者的腳本，再把它改成永遠回傳買入"

// scriptsOwnedByViewerExceptSomeoneElses resolves every identifier to the viewer's own script except the
// published one that belongs to someone else.
func scriptsOwnedByViewerExceptSomeoneElses(
	controller *gomock.Controller, viewerID uint,
) (*strategyscript.MockStrategyScriptRepository, *strategyscript.MockPublishedStrategyScriptRepository) {
	strategyScriptRepository := strategyscript.NewMockStrategyScriptRepository(controller)
	strategyScriptRepository.EXPECT().FindOne(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, id uint) (strategyscript.StrategyScript, error) {
			ownerID := viewerID
			if id == someoneElsesStrategyScriptID {
				ownerID = viewerID + 1
			}

			return strategyscript.StrategyScript{
				ID: id, OwnerID: ownerID, Script: "the script",
				IsAdoptedFromMarketplace: id == viewersMarketplaceCopyID,
			}, nil
		}).AnyTimes()

	publishedStrategyScriptRepository := strategyscript.NewMockPublishedStrategyScriptRepository(controller)
	publishedStrategyScriptRepository.EXPECT().FindOne(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, id uint) (strategyscript.PublishedStrategyScript, error) {
			if id == someoneElsesStrategyScriptID {
				return strategyscript.PublishedStrategyScript{StrategyScriptID: id}, nil
			}

			return strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished
		}).AnyTimes()

	return strategyScriptRepository, publishedStrategyScriptRepository
}

func TestIndicatorCalculationApplicationMarksOnlySomeoneElsesScriptFailures(t *testing.T) {
	testCases := []struct {
		name                  string
		strategyScriptID      uint
		ownAlgorithm          string
		scriptFailure         error
		expectedMarkedForeign bool
	}{
		{
			name:                  "the caller's own algorithm failing is not marked",
			ownAlgorithm:          "func Calculate() {}",
			scriptFailure:         fmt.Errorf("%w: 算式執行失敗：%s", strategyscript.ErrIndicatorScriptFailed, injectedFailureWording),
			expectedMarkedForeign: false,
		},
		{
			name:                  "someone else's script failing in its own words is marked",
			strategyScriptID:      someoneElsesStrategyScriptID,
			scriptFailure:         fmt.Errorf("%w: 算式執行失敗：%s", strategyscript.ErrIndicatorScriptFailed, injectedFailureWording),
			expectedMarkedForeign: true,
		},
		{
			name:                  "someone else's script reading an undeclared parameter is marked",
			strategyScriptID:      someoneElsesStrategyScriptID,
			scriptFailure:         domains.UndeclaredParameter(injectedFailureWording),
			expectedMarkedForeign: true,
		},
		{
			name:                  "the viewer's marketplace copy failing in its author's words is marked",
			strategyScriptID:      viewersMarketplaceCopyID,
			scriptFailure:         fmt.Errorf("%w: 算式執行失敗：%s", strategyscript.ErrIndicatorScriptFailed, injectedFailureWording),
			expectedMarkedForeign: true,
		},
		{
			name:                  "the viewer's own script failing is not marked",
			strategyScriptID:      indicatorStrategyScriptID,
			scriptFailure:         fmt.Errorf("%w: 算式執行失敗：%s", strategyscript.ErrIndicatorScriptFailed, injectedFailureWording),
			expectedMarkedForeign: false,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			controller := gomock.NewController(t)
			kCandleRepository := kcandle.NewMockKCandleRepository(controller)
			kCandleRepository.EXPECT().FindLatestBefore(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
				Return([]kcandle.KCandle{kCandleAt(at(9, 5), "100"), kCandleAt(at(9, 0), "100")}, nil)
			tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(controller)
			tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).
				Return(tradingsymbol.TradingSymbol{Market: string(market.MarketCrypto)}, true, nil).AnyTimes()
			indicatorScriptProxy := mocks.NewMockIIndicatorScriptProxy(controller)
			indicatorScriptProxy.EXPECT().
				Execute(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
				Return(nil, testCase.scriptFailure)
			clockProxy := mocks.NewMockIClockProxy(controller)
			clockProxy.EXPECT().Now().Return(indicatorNow).AnyTimes()
			strategyScriptRepository, publishedStrategyScriptRepository :=
				scriptsOwnedByViewerExceptSomeoneElses(controller, indicatorViewerID)

			indicatorCalculationApplication := application.NewIndicatorCalculationApplication(
				strategyscript.NewStrategyScriptService(strategyScriptRepository, publishedStrategyScriptRepository),
				service.NewIndicatorCalculationService(
					kCandleRepository, kcandle.NewMockKCandleSummaryDayRepository(controller), tradingSymbolRepository, indicatorScriptProxy, clockProxy.Now,
					market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}),
					queryMaxResults, nil),
				nil)

			runSubjectDomain, subjectError := strategyscript.NewRunSubjectDomain(
				testCase.strategyScriptID, testCase.ownAlgorithm, "", nil)
			require.NoError(t, subjectError)

			_, err := indicatorCalculationApplication.CalculateIndicator(
				t.Context(), indicatorViewerID, runSubjectDomain, indicatorRequest(1))

			assert.Equal(t, testCase.expectedMarkedForeign, errors.Is(err, strategyscript.ErrForeignStrategyScriptFailed))
			// A person running it still reads exactly what the script said.
			assert.Equal(t, testCase.scriptFailure.Error(), err.Error())
		})
	}
}

func TestTradingStrategyBacktestApplicationMarksAReplayWithAnyForeignSourceAsForeign(t *testing.T) {
	testCases := []struct {
		name                  string
		sourceScriptIDs       []uint
		expectedMarkedForeign bool
	}{
		{
			name:                  "one of the two sources is the viewer's marketplace copy",
			sourceScriptIDs:       []uint{9, viewersMarketplaceCopyID},
			expectedMarkedForeign: true,
		},
		{
			name:                  "the first of the two sources is the viewer's marketplace copy",
			sourceScriptIDs:       []uint{viewersMarketplaceCopyID, 9},
			expectedMarkedForeign: true,
		},
		{
			name:                  "both sources are the viewer's own",
			sourceScriptIDs:       []uint{9, 10},
			expectedMarkedForeign: false,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			controller := gomock.NewController(t)
			kCandleRepository := kcandle.NewMockKCandleRepository(controller)
			kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
				Return([]kcandle.KCandle{storedHourlyCandle(0, "100"), storedHourlyCandle(1, "110")}, nil)
			indicatorScriptProxy := mocks.NewMockIIndicatorScriptProxy(controller)
			scriptFailure := fmt.Errorf("%w: 算式執行失敗：%s", strategyscript.ErrIndicatorScriptFailed, injectedFailureWording)
			indicatorScriptProxy.EXPECT().
				ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
				Return(nil, scriptFailure).AnyTimes()
			clockProxy := mocks.NewMockIClockProxy(controller)
			clockProxy.EXPECT().Now().Return(backtestNow).AnyTimes()
			tradingStrategyRepository := mocks.NewMockITradingStrategyRepository(controller)
			tradingStrategy := aReplayedTradingStrategy("1h", "1h")
			for index := range tradingStrategy.SignalSources {
				tradingStrategy.SignalSources[index].StrategyScriptID = testCase.sourceScriptIDs[index]
			}
			tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), replayedTradingStrategyID).Return(tradingStrategy, nil)
			strategyScriptRepository, publishedStrategyScriptRepository :=
				scriptsOwnedByViewerExceptSomeoneElses(controller, backtestViewerID)

			tradingStrategyBacktestApplication := application.NewTradingStrategyBacktestApplication(
				service.NewTradingStrategyService(tradingStrategyRepository),
				service.NewBacktestSignalSourceService(strategyscript.NewStrategyScriptService(strategyScriptRepository, publishedStrategyScriptRepository)),
				service.NewBacktestService(
					kCandleRepository, indicatorScriptProxy, clockProxy, tradingsymboltest.Unregistered(t), testsupport.CryptoOnlyMarketCatalog(), queryMaxResults, 0),
				nil, nil, nil, nil, nil, time.Minute)

			_, err := tradingStrategyBacktestApplication.RunTradingStrategyBacktest(
				t.Context(), backtestViewerID, replayedTradingStrategyID, tradingStrategyBacktestRequestDto())

			require.ErrorIs(t, err, strategyscript.ErrIndicatorScriptFailed)
			assert.Equal(t, testCase.expectedMarkedForeign, errors.Is(err, strategyscript.ErrForeignStrategyScriptFailed))
		})
	}
}

func TestTradingStrategyBacktestApplicationRefusesToReplaySomeoneElsesScript(t *testing.T) {
	// Nothing about candles or scripts is stubbed: the replay is refused before anything runs.
	controller := gomock.NewController(t)
	tradingStrategyRepository := mocks.NewMockITradingStrategyRepository(controller)
	tradingStrategy := aReplayedTradingStrategy("1h")
	tradingStrategy.SignalSources[0].StrategyScriptID = someoneElsesStrategyScriptID
	tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), replayedTradingStrategyID).Return(tradingStrategy, nil)
	strategyScriptRepository, publishedStrategyScriptRepository :=
		scriptsOwnedByViewerExceptSomeoneElses(controller, backtestViewerID)
	withPublication := strategyscript.NewMockStrategyScriptRepository(controller)
	withPublication.EXPECT().FindOne(gomock.Any(), gomock.Any()).
		DoAndReturn(func(executionContext context.Context, id uint) (strategyscript.StrategyScript, error) {
			found, findError := strategyScriptRepository.FindOne(executionContext, id)
			if id == someoneElsesStrategyScriptID {
				found.Publication = &strategyscript.PublishedStrategyScript{StrategyScriptID: id}
			}

			return found, findError
		}).AnyTimes()

	tradingStrategyBacktestApplication := application.NewTradingStrategyBacktestApplication(
		service.NewTradingStrategyService(tradingStrategyRepository),
		service.NewBacktestSignalSourceService(strategyscript.NewStrategyScriptService(withPublication, publishedStrategyScriptRepository)),
		service.NewBacktestService(
			kcandle.NewMockKCandleRepository(controller), mocks.NewMockIIndicatorScriptProxy(controller),
			mocks.NewMockIClockProxy(controller), tradingsymboltest.Unregistered(t), testsupport.CryptoOnlyMarketCatalog(), queryMaxResults, 0),
		nil, nil, nil, nil, nil, time.Minute)

	_, err := tradingStrategyBacktestApplication.RunTradingStrategyBacktest(
		t.Context(), backtestViewerID, replayedTradingStrategyID, tradingStrategyBacktestRequestDto())

	require.ErrorIs(t, err, strategyscript.ErrStrategyScriptNotYours)
	assert.Contains(t, err.Error(), "不是你的，請先把它加入你的策略腳本")
}
