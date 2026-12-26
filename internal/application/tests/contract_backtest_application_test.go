package application_test

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/contractorderflowtest"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/tradingsymboltest"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

const (
	contractReplayScriptID          = uint(21)
	contractReplayKCandleScriptID   = uint(22)
	contractReplayTradingStrategyID = uint(31)
)

type contractBacktestUnderTest struct {
	backtestApplication                *application.BacktestApplication
	tradingStrategyBacktestApplication *application.TradingStrategyBacktestApplication
	contractBacktestService            *service.ContractBacktestService
	runQueue                           backtestRunQueue
	kCandleContractRepository          *contractkcandle.MockKCandleContractRepository
	contractTradingSymbolRepository    *tradingsymbol.MockContractTradingSymbolRepository
	contractIndicatorScriptProxy       *indicator.MockContractIndicatorScriptProxy
	tradingStrategyRepository          *tradingstrategy.MockTradingStrategyRepository
}

// newContractBacktestUnderTest mocks only storage, the script runner and the clock; funding,
// positioning and ladder are empty unless a test says otherwise.
func newContractBacktestUnderTest(t *testing.T) contractBacktestUnderTest {
	controller := gomock.NewController(t)
	clockProxy := mocks.NewMockIClockProxy(controller)
	clockProxy.EXPECT().Now().Return(backtestNow).AnyTimes()

	kCandleRepository := kcandle.NewMockKCandleRepository(controller)
	indicatorScriptProxy := indicator.NewMockIndicatorScriptProxy(controller)
	kCandleContractRepository := contractkcandle.NewMockKCandleContractRepository(controller)
	contractFundingRateSettlementRepository := contractmarketdata.NewMockContractFundingRateSettlementRepository(controller)
	contractFundingRateSettlementRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return([]contractmarketdata.ContractFundingRateSettlement{}, nil).AnyTimes()
	contractFundingRateSettlementRepository.EXPECT().FindLatestBefore(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(contractmarketdata.ContractFundingRateSettlement{}, false, nil).AnyTimes()
	contractPositionStatisticRepository := contractmarketdata.NewMockContractPositionStatisticRepository(controller)
	contractPositionStatisticRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return([]contractmarketdata.ContractPositionStatistic{}, nil).AnyTimes()
	contractTradingSymbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(controller)
	contractMaintenanceMarginTierRepository := contractmarketdata.NewMockContractMaintenanceMarginTierRepository(controller)
	contractMaintenanceMarginTierRepository.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).
		Return([]contractmarketdata.ContractMaintenanceMarginTier{}, nil).AnyTimes()
	contractIndicatorScriptProxy := indicator.NewMockContractIndicatorScriptProxy(controller)

	strategyScriptRepository := strategyscript.NewMockStrategyScriptRepository(controller)
	strategyScriptRepository.EXPECT().FindOne(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, id uint) (strategyscript.StrategyScript, error) {
			marketDataKind := string(market.MarketDataKindContractKCandle)
			if id == contractReplayKCandleScriptID {
				marketDataKind = string(market.MarketDataKindKCandle)
			}
			usage := ""
			if id == contractReplayChartScriptID {
				usage = string(strategyscript.StrategyScriptUsageChart)
			}

			return strategyscript.StrategyScript{
				ID: id, OwnerID: backtestViewerID, Script: "the script", MarketDataKind: marketDataKind, Usage: usage,
			}, nil
		}).AnyTimes()
	publishedStrategyScriptRepository := strategyscript.NewMockPublishedStrategyScriptRepository(controller)
	publishedStrategyScriptRepository.EXPECT().FindOne(gomock.Any(), gomock.Any()).
		Return(strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished).AnyTimes()
	tradingStrategyRepository := tradingstrategy.NewMockTradingStrategyRepository(controller)

	strategyScriptService := strategyscript.NewStrategyScriptService(strategyScriptRepository, publishedStrategyScriptRepository)
	backtestService := service.NewBacktestService(kCandleRepository, indicatorScriptProxy, clockProxy, tradingsymboltest.Unregistered(t), testsupport.CryptoOnlyMarketCatalog(), queryMaxResults, 0)
	contractBacktestService := service.NewContractBacktestService(
		kCandleContractRepository,
		contractFundingRateSettlementRepository,
		contractPositionStatisticRepository,
		contractTradingSymbolRepository,
		contractMaintenanceMarginTierRepository,
		contractIndicatorScriptProxy, contractorderflowtest.NoOrderFlow(t),
		clockProxy,
		queryMaxResults,
		0,
	)
	runQueue := newBacktestRunQueue(controller)
	backtestRunService := newQueueingBacktestRunService(t, controller, runQueue, backtestService, contractBacktestService)

	parameterSweepService := service.NewBacktestParameterSweepService(
		backtestService, contractBacktestService, parameterSweepMaximumCellCount)
	walkForwardService := service.NewBacktestWalkForwardValidationService(
		parameterSweepService, clockProxy, parameterSweepMaximumCellCount)

	return contractBacktestUnderTest{
		backtestApplication: application.NewBacktestApplication(
			strategyScriptService, backtestService, contractBacktestService, backtestRunService, parameterSweepService,
			walkForwardService, nil),
		tradingStrategyBacktestApplication: application.NewTradingStrategyBacktestApplication(
			tradingstrategy.NewTradingStrategyService(tradingStrategyRepository),
			service.NewBacktestSignalSourceService(strategyScriptService), backtestService, contractBacktestService, backtestRunService, parameterSweepService,
			walkForwardService, nil, time.Minute),
		contractBacktestService:         contractBacktestService,
		runQueue:                        runQueue,
		kCandleContractRepository:       kCandleContractRepository,
		contractTradingSymbolRepository: contractTradingSymbolRepository,
		contractIndicatorScriptProxy:    contractIndicatorScriptProxy,
		tradingStrategyRepository:       tradingStrategyRepository,
	}
}

func (fixture contractBacktestUnderTest) expectTheSymbolIsSpecified() {
	confirmedAt := backtestStart
	fundingIntervalHours := 8
	fixture.contractTradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
		Return(tradingsymbol.ContractTradingSymbol{
			Symbol:                 "BTCUSDT",
			TickSize:               decimal.NewNullDecimal(decimal.RequireFromString("0.01")),
			QuantityStep:           decimal.NewNullDecimal(decimal.RequireFromString("0.001")),
			MinimumQuantity:        decimal.NewNullDecimal(decimal.RequireFromString("0.001")),
			MinimumNotional:        decimal.NewNullDecimal(decimal.RequireFromString("5")),
			MaintenanceMarginRate:  decimal.NewNullDecimal(decimal.RequireFromString("0.005")),
			LiquidationFeeRate:     decimal.NewNullDecimal(decimal.RequireFromString("0.005")),
			FundingIntervalHours:   &fundingIntervalHours,
			SpecificationUpdatedAt: &confirmedAt,
		}, true, nil)
}

// expectHourlyContractBars stores one contract K candle per hour at these closes.
func (fixture contractBacktestUnderTest) expectHourlyContractBars(closes ...string) {
	kCandleContracts := make([]contractkcandle.KCandleContract, 0, len(closes))
	for hour, closePrice := range closes {
		price := decimal.RequireFromString(closePrice)
		kCandleContracts = append(kCandleContracts, contractkcandle.KCandleContract{
			Symbol:   "BTCUSDT",
			OpenTime: backtestStart.Add(time.Duration(hour) * time.Hour),
			Open:     price, High: price, Low: price, Close: price,
			MarkOpen: price, MarkHigh: price, MarkLow: price, MarkClose: price,
		})
	}
	fixture.kCandleContractRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(kCandleContracts, nil)
}

func contractBacktestRequestDto() dto.ContractBacktestRequestDto {
	return dto.ContractBacktestRequestDto{
		Symbol:              "BTCUSDT",
		AggregationInterval: "1h",
		StartTime:           backtestStart,
		EndTime:             backtestStart.Add(4 * time.Hour),
		InitialCapital:      decimal.NewFromInt(10000),
		Leverage:            decimal.NewFromInt(5),
	}
}

// contractReplayRequestDto is the request as the queue later hands it to the replay, script already resolved.
func contractReplayRequestDto() dto.ContractBacktestRequestDto {
	requestDto := contractBacktestRequestDto()
	requestDto.Script = "the script"

	return requestDto
}

func TestSubmitContractBacktest(t *testing.T) {
	t.Run("a named contract strategy script is queued with its leverage and trading mode", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		saved := fixture.runQueue.acceptsOneRun(0)
		fixture.expectTheSymbolIsSpecified()

		runDto, err := fixture.backtestApplication.SubmitContractBacktest(context.Background(), backtestViewerID,
			namingStrategyScript(t, contractReplayScriptID), contractBacktestRequestDto(), nil, nil)

		require.NoError(t, err)
		assert.Equal(t, "queued", runDto.Status)
		assert.Equal(t, "contractScript", runDto.Kind)
		require.NotNil(t, runDto.Leverage)
		assert.True(t, decimal.NewFromInt(5).Equal(*runDto.Leverage))
		require.NotNil(t, runDto.TradingMode)
		assert.Equal(t, "longShort", *runDto.TradingMode)
		assert.Equal(t, "the script", saved.Request.ContractScript.Script)
	})
}

func TestRunContractBacktestSaysWhenAPositionIsStillHeldAtTheEnd(t *testing.T) {
	testCases := []struct {
		name           string
		signals        []position.SignalVo
		expectsHolding bool
	}{
		{name: "bought and never sold", signals: []position.SignalVo{position.SignalBuy, position.SignalHold}, expectsHolding: true},
		{name: "bought and sold", signals: []position.SignalVo{position.SignalBuy, position.SignalSell}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newContractBacktestUnderTest(t)
			fixture.expectTheSymbolIsSpecified()
			fixture.expectHourlyContractBars("100", "110")
			requestDto := contractReplayRequestDto()
			requestDto.TradingMode = "longOnly"
			fixture.contractIndicatorScriptProxy.EXPECT().
				ExecuteForEachCandle(gomock.Any(), "the script", gomock.Any(), gomock.Len(2), gomock.Any(), gomock.Any()).
				Return(signalsSaying(testCase.signals...), nil)

			resultDto, err := fixture.contractBacktestService.RunContractBacktest(context.Background(), requestDto, nil)

			require.NoError(t, err)
			if testCase.expectsHolding {
				require.NotNil(t, resultDto.OpenPositionEntryTime)
				assert.Equal(t, backtestStart, *resultDto.OpenPositionEntryTime)
			} else {
				assert.Nil(t, resultDto.OpenPositionEntryTime)
			}
		})
	}
}

func TestRunContractBacktest(t *testing.T) {
	t.Run("replays a contract strategy script on a contract account", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.expectTheSymbolIsSpecified()
		fixture.expectHourlyContractBars("100", "110")
		fixture.contractIndicatorScriptProxy.EXPECT().
			ExecuteForEachCandle(gomock.Any(), "the script", gomock.Any(), gomock.Len(2), gomock.Any(), gomock.Any()).
			Return(signalsSaying(position.SignalBuy, position.SignalSell), nil)

		resultDto, err := fixture.contractBacktestService.RunContractBacktest(
			context.Background(), contractReplayRequestDto(), nil)

		require.NoError(t, err)
		assert.Equal(t, "BTCUSDT", resultDto.Symbol)
		assert.Equal(t, "1h", resultDto.Interval)
		assert.Equal(t, "longShort", resultDto.TradingMode)
		require.Len(t, resultDto.ClosedTrades, 1)
		// 500 units bought at 100, sold at 110.
		assert.True(t, decimal.NewFromInt(5000).Equal(resultDto.ClosedTrades[0].Profit))
		assert.Equal(t, 2, resultDto.Summary.PositionOpenCount)
	})

	t.Run("a K candle strategy script is refused for what it is and nothing is queued", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.runQueue.queuesNothing()

		_, err := fixture.backtestApplication.SubmitContractBacktest(context.Background(), backtestViewerID,
			namingStrategyScript(t, contractReplayKCandleScriptID), contractBacktestRequestDto(), nil, nil)

		require.ErrorIs(t, err, strategyscript.ErrStrategyScriptMarketDataKindMismatch)
		assert.Contains(t, err.Error(), "吃的是 K 線")
	})

	t.Run("a symbol without a trading specification is refused and nothing is queued", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.runQueue.queuesNothing()
		fixture.contractTradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
			Return(tradingsymbol.ContractTradingSymbol{}, false, nil)

		_, err := fixture.backtestApplication.SubmitContractBacktest(context.Background(), backtestViewerID,
			namingStrategyScript(t, contractReplayScriptID), contractBacktestRequestDto(), nil, nil)

		require.ErrorIs(t, err, domains.ErrBacktestValidation)
		assert.Contains(t, err.Error(), "還沒有交易規格")
	})

	t.Run("a spot replay of a contract strategy script is refused for what it is", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.runQueue.queuesNothing()

		_, err := fixture.backtestApplication.SubmitBacktest(context.Background(), backtestViewerID,
			namingStrategyScript(t, contractReplayScriptID), backtestRequestDto(), nil, nil, nil)

		require.ErrorIs(t, err, strategyscript.ErrStrategyScriptMarketDataKindMismatch)
		assert.Contains(t, err.Error(), "吃的是合約行情")
	})
}

// contractReplayChartScriptID names a script its owner switched to the chart.
const contractReplayChartScriptID = uint(77)

// aContractTradingStrategy is one contract source A buying and selling on its own word.
func aContractTradingStrategy(marketDataKind string) tradingstrategy.TradingStrategy {
	return tradingstrategy.TradingStrategy{
		ID: contractReplayTradingStrategyID, OwnerID: backtestViewerID, Name: "合約黃金交叉",
		MarketDataKind: marketDataKind,
		SignalSources: []tradingstrategy.TradingStrategySignalSource{{
			ID: 40, TradingStrategyID: contractReplayTradingStrategyID,
			Label: "A", StrategyScriptID: contractReplayScriptID, AggregationInterval: "1h",
		}},
		ConditionNodes: []tradingstrategy.TradingStrategyConditionNode{
			{ID: 41, TradingStrategyID: contractReplayTradingStrategyID, Side: "buy", SourceLabel: "A", ExpectedSignal: "buy"},
			{ID: 42, TradingStrategyID: contractReplayTradingStrategyID, Side: "sell", SourceLabel: "A", ExpectedSignal: "sell"},
		},
	}
}

func contractTradingStrategyBacktestRequestDto() dto.ContractTradingStrategyBacktestRequestDto {
	return dto.ContractTradingStrategyBacktestRequestDto{
		Symbol:         "BTCUSDT",
		StartTime:      backtestStart,
		EndTime:        backtestStart.Add(4 * time.Hour),
		InitialCapital: decimal.NewFromInt(10000),
		Leverage:       decimal.NewFromInt(5),
	}
}

func TestSubmitContractTradingStrategyBacktest(t *testing.T) {
	t.Run("a queued contract trading strategy replays by the trading mode it was sent", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), contractReplayTradingStrategyID).
			Return(aContractTradingStrategy("contractKCandle"), nil)
		fixture.expectTheSymbolIsSpecified()
		fixture.expectHourlyContractBars("100", "90")
		fixture.contractIndicatorScriptProxy.EXPECT().
			ExecuteForEachCandle(gomock.Any(), "the script", gomock.Any(), gomock.Len(2), gomock.Any(), gomock.Any()).
			Return(signalsSaying(position.SignalSell, position.SignalBuy), nil)

		fixture.expectTheSymbolIsSpecified()
		queued := fixture.runQueue.acceptsOneRun(0)
		requestDto := contractTradingStrategyBacktestRequestDto()
		requestDto.TradingMode = "shortOnly"
		runDto, err := fixture.tradingStrategyBacktestApplication.SubmitContractTradingStrategyBacktest(
			context.Background(), backtestViewerID, contractReplayTradingStrategyID, requestDto, nil, nil)
		require.NoError(t, err)
		assert.Equal(t, "contractTradingStrategy", runDto.Kind)
		assert.Equal(t, "合約黃金交叉", runDto.SubjectName)
		require.NotNil(t, runDto.TradingStrategyID)
		assert.Equal(t, contractReplayTradingStrategyID, *runDto.TradingStrategyID)
		require.NotNil(t, runDto.TradingMode)
		assert.Equal(t, "shortOnly", *runDto.TradingMode)
		require.NotNil(t, queued.Request.ContractTradingStrategy)

		resultDto, err := fixture.contractBacktestService.RunContractTradingStrategyBacktest(
			context.Background(), *queued.Request.ContractTradingStrategy, nil)

		require.NoError(t, err)
		assert.Equal(t, "shortOnly", resultDto.TradingMode)
		// The coarseness is the one the sources share, and every bar is on the curve.
		assert.Equal(t, "1h", resultDto.Interval)
		assert.Len(t, resultDto.EquityCurve, 2)
		require.Len(t, resultDto.ClosedTrades, 1)
		assert.Equal(t, "short", resultDto.ClosedTrades[0].Direction)
		// 500 units shorted at 100, bought back at 90.
		assert.True(t, decimal.NewFromInt(5000).Equal(resultDto.ClosedTrades[0].Profit))
		// Short only: the buy closed it and opened nothing.
		assert.Equal(t, 1, resultDto.Summary.PositionOpenCount)
	})

	t.Run("a trading strategy whose source was switched to the chart is not replayed", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.runQueue.queuesNothing()
		switchedRules := aContractTradingStrategy("contractKCandle")
		switchedRules.SignalSources[0].StrategyScriptID = contractReplayChartScriptID
		fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), contractReplayTradingStrategyID).
			Return(switchedRules, nil)

		_, err := fixture.tradingStrategyBacktestApplication.SubmitContractTradingStrategyBacktest(
			context.Background(), backtestViewerID, contractReplayTradingStrategyID,
			contractTradingStrategyBacktestRequestDto(), nil, nil)

		require.ErrorIs(t, err, strategyscript.ErrStrategyScriptUsageNotCalculation)
		assert.Contains(t, err.Error(), "這支策略腳本是圖表用，不能當信號來源")
	})

	t.Run("a K candle trading strategy cannot be replayed on a contract account", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.runQueue.queuesNothing()
		fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), contractReplayTradingStrategyID).
			Return(aContractTradingStrategy(""), nil)
		fixture.expectTheSymbolIsSpecified()

		_, err := fixture.tradingStrategyBacktestApplication.SubmitContractTradingStrategyBacktest(
			context.Background(), backtestViewerID, contractReplayTradingStrategyID,
			contractTradingStrategyBacktestRequestDto(), nil, nil)

		require.ErrorIs(t, err, domains.ErrBacktestValidation)
		assert.Contains(t, err.Error(), "吃的是 K 線")
	})

	t.Run("a contract trading strategy cannot be replayed on spot", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.runQueue.queuesNothing()
		fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), contractReplayTradingStrategyID).
			Return(aContractTradingStrategy("contractKCandle"), nil)

		_, err := fixture.tradingStrategyBacktestApplication.SubmitTradingStrategyBacktest(
			context.Background(), backtestViewerID, contractReplayTradingStrategyID,
			tradingStrategyBacktestRequestDto(), nil, nil, nil)

		require.ErrorIs(t, err, domains.ErrBacktestValidation)
		assert.Contains(t, err.Error(), "吃的是合約行情")
	})
}

func TestSubmitContractBacktestEdges(t *testing.T) {
	t.Run("a script written in the request is queued as written", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		saved := fixture.runQueue.acceptsOneRun(0)
		fixture.expectTheSymbolIsSpecified()
		runSubject, err := strategyscript.NewRunSubjectDomain(0, "written here", "", nil)
		require.NoError(t, err)

		runDto, err := fixture.backtestApplication.SubmitContractBacktest(
			context.Background(), backtestViewerID, runSubject, contractBacktestRequestDto(), nil, nil)

		require.NoError(t, err)
		assert.Nil(t, runDto.StrategyScriptID)
		assert.Equal(t, "written here", saved.Request.ContractScript.Script)
	})

	t.Run("a named script whose kind cannot be read is refused", func(t *testing.T) {
		controller := gomock.NewController(t)
		strategyScriptRepository := strategyscript.NewMockStrategyScriptRepository(controller)
		strategyScriptRepository.EXPECT().FindOne(gomock.Any(), gomock.Any()).
			Return(strategyscript.StrategyScript{ID: 5, OwnerID: backtestViewerID, MarketDataKind: "option"}, nil)
		backtestApplication := application.NewBacktestApplication(
			strategyscript.NewStrategyScriptService(strategyScriptRepository,
				strategyscript.NewMockPublishedStrategyScriptRepository(controller)), nil, nil, nil, nil, nil, nil)

		_, err := backtestApplication.SubmitContractBacktest(context.Background(), backtestViewerID,
			namingStrategyScript(t, 5), contractBacktestRequestDto(), nil, nil)

		assert.Error(t, err)
	})

	t.Run("a contract trading strategy that is not this person's is not found", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.runQueue.queuesNothing()
		fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), contractReplayTradingStrategyID).
			Return(tradingstrategy.TradingStrategy{}, tradingstrategy.ErrTradingStrategyNotFound)

		_, err := fixture.tradingStrategyBacktestApplication.SubmitContractTradingStrategyBacktest(
			context.Background(), backtestViewerID, contractReplayTradingStrategyID,
			contractTradingStrategyBacktestRequestDto(), nil, nil)

		require.ErrorIs(t, err, tradingstrategy.ErrTradingStrategyNotFound)
	})

	t.Run("a contract trading strategy naming a script nobody may read is not found", func(t *testing.T) {
		controller := gomock.NewController(t)
		tradingStrategyRepository := tradingstrategy.NewMockTradingStrategyRepository(controller)
		tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), contractReplayTradingStrategyID).
			Return(aContractTradingStrategy("contractKCandle"), nil)
		strategyScriptRepository := strategyscript.NewMockStrategyScriptRepository(controller)
		strategyScriptRepository.EXPECT().FindOne(gomock.Any(), gomock.Any()).
			Return(strategyscript.StrategyScript{}, strategyscript.ErrStrategyScriptNotFound)
		tradingStrategyBacktestApplication := application.NewTradingStrategyBacktestApplication(
			tradingstrategy.NewTradingStrategyService(tradingStrategyRepository),
			service.NewBacktestSignalSourceService(strategyscript.NewStrategyScriptService(strategyScriptRepository,
				strategyscript.NewMockPublishedStrategyScriptRepository(controller))),
			nil, nil, nil, nil, nil, nil, time.Minute)

		_, err := tradingStrategyBacktestApplication.SubmitContractTradingStrategyBacktest(
			context.Background(), backtestViewerID, contractReplayTradingStrategyID,
			contractTradingStrategyBacktestRequestDto(), nil, nil)

		require.ErrorIs(t, err, strategyscript.ErrStrategyScriptNotFound)
	})
}
