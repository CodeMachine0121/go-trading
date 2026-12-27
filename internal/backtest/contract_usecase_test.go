package backtest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/contractorderflow"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/contractorderflowtest"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/indicatortest"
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
	backtestApplication                *BacktestApplication
	tradingStrategyBacktestApplication *TradingStrategyBacktestApplication
	contractBacktestService            *ContractBacktestService
	runQueue                           backtestRunQueue
	kCandleContractRepository          *contractkcandle.MockKCandleContractRepository
	contractTradingSymbolReader        *MockContractTradingSymbolReader
	contractIndicatorScriptProxy       *indicator.MockContractIndicatorScriptProxy
	tradingStrategyRepository          *tradingstrategy.MockTradingStrategyRepository
}

// newContractBacktestUnderTest mocks only storage, the script runner and the clock; funding,
// positioning and ladder are empty unless a test says otherwise.
func newContractBacktestUnderTest(t *testing.T) contractBacktestUnderTest {
	controller := gomock.NewController(t)
	now := func() time.Time { return backtestNow }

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
	contractTradingSymbolReader := NewMockContractTradingSymbolReader(controller)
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

	strategyScriptAccessUseCase := strategyscript.NewStrategyScriptAccessUseCase(strategyScriptRepository, publishedStrategyScriptRepository)
	backtestService := NewBacktestService(kCandleRepository, indicatorScriptProxy, now, tradingsymboltest.Unregistered(t), testsupport.CryptoOnlyMarketCatalog(), backtestQueryMaxResults, 0)
	contractBacktestService := NewContractBacktestService(
		kCandleContractRepository,
		contractFundingRateSettlementRepository,
		contractPositionStatisticRepository,
		contractTradingSymbolReader,
		contractMaintenanceMarginTierRepository,
		contractIndicatorScriptProxy, contractorderflowtest.NoOrderFlow(t),
		now,
		backtestQueryMaxResults,
		0,
	)
	runQueue := newBacktestRunQueue(controller)
	backtestRunService := newQueueingBacktestRunService(t, controller, runQueue, backtestService, contractBacktestService)

	return contractBacktestUnderTest{
		backtestApplication: NewBacktestApplication(strategyScriptAccessUseCase, backtestRunService),
		tradingStrategyBacktestApplication: NewTradingStrategyBacktestApplication(
			tradingstrategy.NewTradingStrategyUseCase(tradingStrategyRepository, nil, nil),
			NewBacktestSignalSourceService(strategyScriptAccessUseCase), backtestService, backtestRunService, time.Minute),
		contractBacktestService:      contractBacktestService,
		runQueue:                     runQueue,
		kCandleContractRepository:    kCandleContractRepository,
		contractTradingSymbolReader:  contractTradingSymbolReader,
		contractIndicatorScriptProxy: contractIndicatorScriptProxy,
		tradingStrategyRepository:    tradingStrategyRepository,
	}
}

func (fixture contractBacktestUnderTest) expectTheSymbolIsSpecified() {
	confirmedAt := backtestStart
	fundingIntervalHours := 8
	fixture.contractTradingSymbolReader.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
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

func contractBacktestRequestDto() ContractBacktestRequestDto {
	return ContractBacktestRequestDto{
		Symbol:              "BTCUSDT",
		AggregationInterval: "1h",
		StartTime:           backtestStart,
		EndTime:             backtestStart.Add(4 * time.Hour),
		InitialCapital:      decimal.NewFromInt(10000),
		Leverage:            decimal.NewFromInt(5),
	}
}

// contractReplayRequestDto is the request as the queue later hands it to the replay, script already resolved.
func contractReplayRequestDto() ContractBacktestRequestDto {
	requestDto := contractBacktestRequestDto()
	requestDto.Script = "the script"

	return requestDto
}

func TestSubmitContractBacktest(t *testing.T) {
	t.Run("a named contract strategy script is queued with its leverage and trading mode", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		saved := fixture.runQueue.acceptsOneRun(0)
		fixture.expectTheSymbolIsSpecified()

		runDto, err := fixture.backtestApplication.SubmitContractBacktest(context.Background(), backtestViewerID, ContractBacktestSubmissionDto{
			RunSubject: namingStrategyScript(contractReplayScriptID), Request: contractBacktestRequestDto(),
		})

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
				Return(indicatortest.SignalsSaying(testCase.signals...), nil)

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
			Return(indicatortest.SignalsSaying(position.SignalBuy, position.SignalSell), nil)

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

		_, err := fixture.backtestApplication.SubmitContractBacktest(context.Background(), backtestViewerID, ContractBacktestSubmissionDto{
			RunSubject: namingStrategyScript(contractReplayKCandleScriptID), Request: contractBacktestRequestDto(),
		})

		require.ErrorIs(t, err, strategyscript.ErrStrategyScriptMarketDataKindMismatch)
		assert.Contains(t, err.Error(), "吃的是 K 線")
	})

	t.Run("a symbol without a trading specification is refused and nothing is queued", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.runQueue.queuesNothing()
		fixture.contractTradingSymbolReader.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
			Return(tradingsymbol.ContractTradingSymbol{}, false, nil)

		_, err := fixture.backtestApplication.SubmitContractBacktest(context.Background(), backtestViewerID, ContractBacktestSubmissionDto{
			RunSubject: namingStrategyScript(contractReplayScriptID), Request: contractBacktestRequestDto(),
		})

		require.ErrorIs(t, err, ErrBacktestValidation)
		assert.Contains(t, err.Error(), "還沒有交易規格")
	})

	t.Run("a spot replay of a contract strategy script is refused for what it is", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.runQueue.queuesNothing()

		_, err := fixture.backtestApplication.SubmitBacktest(context.Background(), backtestViewerID, BacktestSubmissionDto{
			RunSubject: namingStrategyScript(contractReplayScriptID), Request: backtestRequestDto(),
		})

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

func contractTradingStrategyBacktestRequestDto() ContractTradingStrategyBacktestRequestDto {
	return ContractTradingStrategyBacktestRequestDto{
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
			Return(indicatortest.SignalsSaying(position.SignalSell, position.SignalBuy), nil)

		fixture.expectTheSymbolIsSpecified()
		queued := fixture.runQueue.acceptsOneRun(0)
		requestDto := contractTradingStrategyBacktestRequestDto()
		requestDto.TradingMode = "shortOnly"
		runDto, err := fixture.tradingStrategyBacktestApplication.SubmitContractTradingStrategyBacktest(context.Background(), backtestViewerID, ContractTradingStrategyBacktestSubmissionDto{
			TradingStrategyID: contractReplayTradingStrategyID, Request: requestDto,
		})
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

		_, err := fixture.tradingStrategyBacktestApplication.SubmitContractTradingStrategyBacktest(context.Background(), backtestViewerID, ContractTradingStrategyBacktestSubmissionDto{
			TradingStrategyID: contractReplayTradingStrategyID, Request: contractTradingStrategyBacktestRequestDto(),
		})

		require.ErrorIs(t, err, strategyscript.ErrStrategyScriptUsageNotCalculation)
		assert.Contains(t, err.Error(), "這支策略腳本是圖表用，不能當信號來源")
	})

	t.Run("a K candle trading strategy cannot be replayed on a contract account", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.runQueue.queuesNothing()
		fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), contractReplayTradingStrategyID).
			Return(aContractTradingStrategy(""), nil)
		fixture.expectTheSymbolIsSpecified()

		_, err := fixture.tradingStrategyBacktestApplication.SubmitContractTradingStrategyBacktest(context.Background(), backtestViewerID, ContractTradingStrategyBacktestSubmissionDto{
			TradingStrategyID: contractReplayTradingStrategyID, Request: contractTradingStrategyBacktestRequestDto(),
		})

		require.ErrorIs(t, err, ErrBacktestValidation)
		assert.Contains(t, err.Error(), "吃的是 K 線")
	})

	t.Run("a contract trading strategy cannot be replayed on spot", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.runQueue.queuesNothing()
		fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), contractReplayTradingStrategyID).
			Return(aContractTradingStrategy("contractKCandle"), nil)

		_, err := fixture.tradingStrategyBacktestApplication.SubmitTradingStrategyBacktest(context.Background(), backtestViewerID, TradingStrategyBacktestSubmissionDto{
			TradingStrategyID: contractReplayTradingStrategyID, Request: tradingStrategyBacktestRequestDto(),
		})

		require.ErrorIs(t, err, ErrBacktestValidation)
		assert.Contains(t, err.Error(), "吃的是合約行情")
	})
}

func TestSubmitContractBacktestEdges(t *testing.T) {
	t.Run("a script written in the request is queued as written", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		saved := fixture.runQueue.acceptsOneRun(0)
		fixture.expectTheSymbolIsSpecified()

		runDto, err := fixture.backtestApplication.SubmitContractBacktest(context.Background(), backtestViewerID, ContractBacktestSubmissionDto{
			RunSubject: strategyscript.RunSubjectDto{Script: "written here"}, Request: contractBacktestRequestDto(),
		})

		require.NoError(t, err)
		assert.Nil(t, runDto.StrategyScriptID)
		assert.Equal(t, "written here", saved.Request.ContractScript.Script)
	})

	t.Run("a named script whose kind cannot be read is refused", func(t *testing.T) {
		controller := gomock.NewController(t)
		strategyScriptRepository := strategyscript.NewMockStrategyScriptRepository(controller)
		strategyScriptRepository.EXPECT().FindOne(gomock.Any(), gomock.Any()).
			Return(strategyscript.StrategyScript{ID: 5, OwnerID: backtestViewerID, MarketDataKind: "option"}, nil)
		backtestApplication := NewBacktestApplication(
			strategyscript.NewStrategyScriptAccessUseCase(strategyScriptRepository,
				strategyscript.NewMockPublishedStrategyScriptRepository(controller)), nil)

		_, err := backtestApplication.SubmitContractBacktest(context.Background(), backtestViewerID, ContractBacktestSubmissionDto{
			RunSubject: namingStrategyScript(5), Request: contractBacktestRequestDto(),
		})

		assert.Error(t, err)
	})

	t.Run("a contract trading strategy that is not this person's is not found", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.runQueue.queuesNothing()
		fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), contractReplayTradingStrategyID).
			Return(tradingstrategy.TradingStrategy{}, tradingstrategy.ErrTradingStrategyNotFound)

		_, err := fixture.tradingStrategyBacktestApplication.SubmitContractTradingStrategyBacktest(context.Background(), backtestViewerID, ContractTradingStrategyBacktestSubmissionDto{
			TradingStrategyID: contractReplayTradingStrategyID, Request: contractTradingStrategyBacktestRequestDto(),
		})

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
		tradingStrategyBacktestApplication := NewTradingStrategyBacktestApplication(
			tradingstrategy.NewTradingStrategyUseCase(tradingStrategyRepository, nil, nil),
			NewBacktestSignalSourceService(strategyscript.NewStrategyScriptAccessUseCase(strategyScriptRepository,
				strategyscript.NewMockPublishedStrategyScriptRepository(controller))),
			nil, nil, time.Minute)

		_, err := tradingStrategyBacktestApplication.SubmitContractTradingStrategyBacktest(context.Background(), backtestViewerID, ContractTradingStrategyBacktestSubmissionDto{
			TradingStrategyID: contractReplayTradingStrategyID, Request: contractTradingStrategyBacktestRequestDto(),
		})

		require.ErrorIs(t, err, strategyscript.ErrStrategyScriptNotFound)
	})
}

var contractBacktestServiceStart = time.Date(2026, 8, 29, 0, 0, 0, 0, time.UTC)

var errStorageUnavailable = errors.New("storage unavailable")

// contractBacktestServiceMocks answer normally unless a case makes one fail.
type contractBacktestServiceMocks struct {
	kCandleContractRepository    *contractkcandle.MockKCandleContractRepository
	settlementRepository         *contractmarketdata.MockContractFundingRateSettlementRepository
	statisticRepository          *contractmarketdata.MockContractPositionStatisticRepository
	tradingSymbolReader          *MockContractTradingSymbolReader
	tierRepository               *contractmarketdata.MockContractMaintenanceMarginTierRepository
	contractIndicatorScriptProxy *indicator.MockContractIndicatorScriptProxy
	tradeHistoryProxy            *contractorderflow.MockContractTradeHistoryProxy
}

type contractBacktestServiceFailure struct {
	name     string
	failWith func(contractBacktestServiceMocks)
}

func newContractBacktestServiceUnderTest(
	t *testing.T, failure func(contractBacktestServiceMocks),
) *ContractBacktestService {
	return newContractBacktestServiceWarmingUp(t, failure, 0)
}

// newContractBacktestServiceWarmingUp adds that many bars of warm-up to every replay that names none, as the server does.
func newContractBacktestServiceWarmingUp(
	t *testing.T, failure func(contractBacktestServiceMocks), defaultWarmupBarCount int,
) *ContractBacktestService {
	controller := gomock.NewController(t)
	boundaries := contractBacktestServiceMocks{
		kCandleContractRepository:    contractkcandle.NewMockKCandleContractRepository(controller),
		settlementRepository:         contractmarketdata.NewMockContractFundingRateSettlementRepository(controller),
		statisticRepository:          contractmarketdata.NewMockContractPositionStatisticRepository(controller),
		tradingSymbolReader:          NewMockContractTradingSymbolReader(controller),
		tierRepository:               contractmarketdata.NewMockContractMaintenanceMarginTierRepository(controller),
		contractIndicatorScriptProxy: indicator.NewMockContractIndicatorScriptProxy(controller),
		tradeHistoryProxy:            contractorderflow.NewMockContractTradeHistoryProxy(controller),
	}
	failure(boundaries)

	confirmedAt := contractBacktestServiceStart
	fundingIntervalHours := 8
	boundaries.tradingSymbolReader.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
		Return(tradingsymbol.ContractTradingSymbol{
			Symbol:                 "BTCUSDT",
			MaintenanceMarginRate:  decimal.NewNullDecimal(decimal.RequireFromString("0.005")),
			FundingIntervalHours:   &fundingIntervalHours,
			SpecificationUpdatedAt: &confirmedAt,
		}, true, nil).AnyTimes()
	boundaries.tierRepository.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).
		Return([]contractmarketdata.ContractMaintenanceMarginTier{}, nil).AnyTimes()

	kCandleContracts := make([]contractkcandle.KCandleContract, 0, 2)
	for hour := range 2 {
		price := decimal.NewFromInt(100)
		kCandleContracts = append(kCandleContracts, contractkcandle.KCandleContract{
			Symbol: "BTCUSDT", OpenTime: contractBacktestServiceStart.Add(time.Duration(hour) * time.Hour),
			Open: price, High: price, Low: price, Close: price,
			MarkOpen: price, MarkHigh: price, MarkLow: price, MarkClose: price,
		})
	}
	boundaries.kCandleContractRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(kCandleContracts, nil).AnyTimes()
	boundaries.settlementRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return([]contractmarketdata.ContractFundingRateSettlement{}, nil).AnyTimes()
	boundaries.settlementRepository.EXPECT().FindLatestBefore(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(contractmarketdata.ContractFundingRateSettlement{}, false, nil).AnyTimes()
	boundaries.statisticRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return([]contractmarketdata.ContractPositionStatistic{}, nil).AnyTimes()
	boundaries.contractIndicatorScriptProxy.EXPECT().
		ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return([]map[string]indicator.IndicatorValueVo{
			{position.SignalIndicatorKey: {Signal: position.SignalBuy}},
			{position.SignalIndicatorKey: {Signal: position.SignalHold}},
		}, nil).AnyTimes()

	now := func() time.Time { return contractBacktestServiceStart.Add(24 * time.Hour) }

	return NewContractBacktestService(
		boundaries.kCandleContractRepository,
		boundaries.settlementRepository,
		boundaries.statisticRepository,
		boundaries.tradingSymbolReader,
		boundaries.tierRepository,
		boundaries.contractIndicatorScriptProxy,
		contractorderflow.NewContractOrderFlowUseCase(boundaries.tradeHistoryProxy, now, contractorderflow.NewContractOrderFlowMemory(1<<20)),
		now,
		1000,
		defaultWarmupBarCount,
	)
}

func contractBacktestServiceRequest() ContractBacktestRequestDto {
	return ContractBacktestRequestDto{
		Symbol:              "BTCUSDT",
		AggregationInterval: "1h",
		StartTime:           contractBacktestServiceStart,
		EndTime:             contractBacktestServiceStart.Add(4 * time.Hour),
		Script:              "the script",
		InitialCapital:      decimal.NewFromInt(10000),
	}
}

func contractTradingStrategyBacktestServiceRequest() ContractTradingStrategyBacktestRequestDto {
	return ContractTradingStrategyBacktestRequestDto{
		Symbol:    "BTCUSDT",
		StartTime: contractBacktestServiceStart,
		EndTime:   contractBacktestServiceStart.Add(4 * time.Hour),
		SignalSources: []ResolvedSignalSourceDto{
			{Label: "A", AggregationInterval: "1h", Script: "the script", MarketDataKind: "contractKCandle"},
		},
		BuyCondition:                  tradingstrategy.TradingStrategyConditionDto{SourceLabel: "A", Signal: "buy"},
		SellCondition:                 tradingstrategy.TradingStrategyConditionDto{SourceLabel: "A", Signal: "sell"},
		TradingStrategyMarketDataKind: "contractKCandle",
		InitialCapital:                decimal.NewFromInt(10000),
	}
}

// contractBacktestServiceFailures fails each boundary alone; its error must reach the caller, since a replay built on a failed read is wrong, not shorter.
func contractBacktestServiceFailures() []contractBacktestServiceFailure {
	return []contractBacktestServiceFailure{
		{name: "the symbol cannot be read", failWith: func(boundaries contractBacktestServiceMocks) {
			boundaries.tradingSymbolReader.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).
				Return(tradingsymbol.ContractTradingSymbol{}, false, errStorageUnavailable)
		}},
		{name: "the ladder cannot be read", failWith: func(boundaries contractBacktestServiceMocks) {
			boundaries.tierRepository.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).
				Return(nil, errStorageUnavailable)
		}},
		{name: "the contract K candles cannot be read", failWith: func(boundaries contractBacktestServiceMocks) {
			boundaries.kCandleContractRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
				Return(nil, errStorageUnavailable)
		}},
		{name: "the settlements cannot be read", failWith: func(boundaries contractBacktestServiceMocks) {
			boundaries.settlementRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
				Return(nil, errStorageUnavailable)
		}},
		{name: "the settlement before the stretch cannot be read", failWith: func(boundaries contractBacktestServiceMocks) {
			boundaries.settlementRepository.EXPECT().FindLatestBefore(gomock.Any(), gomock.Any(), gomock.Any()).
				Return(contractmarketdata.ContractFundingRateSettlement{}, false, errStorageUnavailable)
		}},
		{name: "the position statistics cannot be read", failWith: func(boundaries contractBacktestServiceMocks) {
			boundaries.statisticRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
				Return(nil, errStorageUnavailable)
		}},
		{name: "the script fails", failWith: func(boundaries contractBacktestServiceMocks) {
			boundaries.contractIndicatorScriptProxy.EXPECT().
				ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
				Return(nil, errStorageUnavailable)
		}},
	}
}

func TestContractBacktestServiceHandsOnEveryFailedRead(t *testing.T) {
	for _, failure := range contractBacktestServiceFailures() {
		t.Run("replaying a script when "+failure.name, func(t *testing.T) {
			contractBacktestService := newContractBacktestServiceUnderTest(t, failure.failWith)

			_, err := contractBacktestService.RunContractBacktest(context.Background(), contractBacktestServiceRequest(), nil)

			require.ErrorIs(t, err, errStorageUnavailable)
		})

		t.Run("replaying a trading strategy when "+failure.name, func(t *testing.T) {
			contractBacktestService := newContractBacktestServiceUnderTest(t, failure.failWith)

			_, err := contractBacktestService.RunContractTradingStrategyBacktest(
				context.Background(), contractTradingStrategyBacktestServiceRequest(), nil)

			require.ErrorIs(t, err, errStorageUnavailable)
		})
	}
}

func TestContractBacktestServiceRefusals(t *testing.T) {
	noFailure := func(contractBacktestServiceMocks) {}

	t.Run("a blank symbol is refused before anything is read", func(t *testing.T) {
		requestDto := contractBacktestServiceRequest()
		requestDto.Symbol = ""

		_, err := newContractBacktestServiceUnderTest(t, noFailure).RunContractBacktest(context.Background(), requestDto, nil)

		require.ErrorIs(t, err, ErrBacktestValidation)
	})

	t.Run("a trading strategy on a symbol without a specification is refused", func(t *testing.T) {
		contractBacktestService := newContractBacktestServiceUnderTest(t, func(boundaries contractBacktestServiceMocks) {
			boundaries.tradingSymbolReader.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).
				Return(tradingsymbol.ContractTradingSymbol{}, false, nil)
		})

		_, err := contractBacktestService.RunContractTradingStrategyBacktest(
			context.Background(), contractTradingStrategyBacktestServiceRequest(), nil)

		require.ErrorIs(t, err, ErrBacktestValidation)
	})

	t.Run("a stretch too short for two bars is refused", func(t *testing.T) {
		contractBacktestService := newContractBacktestServiceUnderTest(t, func(boundaries contractBacktestServiceMocks) {
			boundaries.kCandleContractRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
				Return([]contractkcandle.KCandleContract{}, nil)
		})

		_, err := contractBacktestService.RunContractBacktest(context.Background(), contractBacktestServiceRequest(), nil)

		require.ErrorIs(t, err, ErrBacktestValidation)
	})

	t.Run("a trading strategy replay refused by its own rules reads nothing", func(t *testing.T) {
		requestDto := contractTradingStrategyBacktestServiceRequest()
		requestDto.TradingMode = "sideways"

		_, err := newContractBacktestServiceUnderTest(t, noFailure).RunContractTradingStrategyBacktest(
			context.Background(), requestDto, nil)

		require.ErrorIs(t, err, ErrBacktestValidation)
	})

	t.Run("the funding in force before the stretch is lined up for the script but never paid", func(t *testing.T) {
		contractBacktestService := newContractBacktestServiceUnderTest(t, func(boundaries contractBacktestServiceMocks) {
			boundaries.settlementRepository.EXPECT().FindLatestBefore(gomock.Any(), gomock.Any(), gomock.Any()).
				Return(contractmarketdata.ContractFundingRateSettlement{
					Symbol: "BTCUSDT", SettlementTime: contractBacktestServiceStart.Add(-8 * time.Hour),
					FundingRate: decimal.RequireFromString("0.01"),
				}, true, nil)
		})

		resultDto, err := contractBacktestService.RunContractBacktest(context.Background(), contractBacktestServiceRequest(), nil)

		require.NoError(t, err)
		assert.True(t, decimal.Zero.Equal(resultDto.Summary.TotalFundingFee))
	})
}

// orderFlowWidth declares an order flow price step on a replayed script.
func orderFlowWidth(defaultValue float64) []strategyscript.StrategyScriptParameterWriteDto {
	return []strategyscript.StrategyScriptParameterWriteDto{{Name: "寬", Kind: "orderFlowPriceStep", DefaultValue: defaultValue}}
}

// archivedTrade is one buyer-initiated trade the day's archive hands over.
func archivedTrade(at time.Time, price int64) func(context.Context, string, time.Time, func(contractorderflow.ContractAggregatedTradeVo)) (bool, error) {
	return func(_ context.Context, _ string, _ time.Time, visit func(contractorderflow.ContractAggregatedTradeVo)) (bool, error) {
		visit(contractorderflow.ContractAggregatedTradeVo{Price: decimal.NewFromInt(price), Quantity: 1, TradeCount: 1, TradeTime: at, BuyerIsTaker: true})

		return true, nil
	}
}

func TestAContractReplayHandsEveryBarItsFootprint(t *testing.T) {
	replayedBars := []contractkcandle.ContractKCandleVo{}
	contractBacktestService := newContractBacktestServiceUnderTest(t, func(boundaries contractBacktestServiceMocks) {
		boundaries.tradeHistoryProxy.EXPECT().VisitDailyTrades(gomock.Any(), "BTCUSDT", contractBacktestServiceStart, gomock.Any()).
			DoAndReturn(archivedTrade(contractBacktestServiceStart.Add(30*time.Minute), 104))
		boundaries.contractIndicatorScriptProxy.EXPECT().
			ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain, bars []contractkcandle.ContractKCandleVo,
				_ strategyscript.StrategyScriptParametersDomain, _ indicator.IReplayProgressSink) ([]map[string]indicator.IndicatorValueVo, error) {
				replayedBars = bars

				return []map[string]indicator.IndicatorValueVo{
					{position.SignalIndicatorKey: {Signal: position.SignalHold}}, {position.SignalIndicatorKey: {Signal: position.SignalHold}},
				}, nil
			})
	})
	requestDto := contractBacktestServiceRequest()
	requestDto.Parameters = orderFlowWidth(10)

	_, err := contractBacktestService.RunContractBacktest(context.Background(), requestDto, nil)

	require.NoError(t, err)
	require.Len(t, replayedBars, 2)
	assert.Equal(t, contractkcandle.OrderFlowFootprintVo{
		PriceStep: 10, Levels: []contractkcandle.OrderFlowPriceLevelVo{{Price: 100, BuyVolume: 1, TradeCount: 1}},
		Delta: 1, PointOfControl: 100,
	}, replayedBars[0].Footprint)
	assert.Equal(t, 10.0, replayedBars[1].Footprint.PriceStep)
	assert.Empty(t, replayedBars[1].Footprint.Levels)
}

// replayingWith captures the bars each replay of a source is handed, holding every bar.
func replayingWith(captured *[][]contractkcandle.ContractKCandleVo) func(context.Context, string, strategyscript.IndicatorResultTypeDomain,
	[]contractkcandle.ContractKCandleVo, strategyscript.StrategyScriptParametersDomain, indicator.IReplayProgressSink,
) ([]map[string]indicator.IndicatorValueVo, error) {
	return func(_ context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain, bars []contractkcandle.ContractKCandleVo,
		_ strategyscript.StrategyScriptParametersDomain, _ indicator.IReplayProgressSink,
	) ([]map[string]indicator.IndicatorValueVo, error) {
		*captured = append(*captured, bars)

		return []map[string]indicator.IndicatorValueVo{
			{position.SignalIndicatorKey: {Signal: position.SignalHold}}, {position.SignalIndicatorKey: {Signal: position.SignalHold}},
		}, nil
	}
}

func TestEachTradingStrategySourceReadsFootprintsAtItsOwnPriceStep(t *testing.T) {
	captured := [][]contractkcandle.ContractKCandleVo{}
	contractBacktestService := newContractBacktestServiceUnderTest(t, func(boundaries contractBacktestServiceMocks) {
		boundaries.tradeHistoryProxy.EXPECT().VisitDailyTrades(gomock.Any(), "BTCUSDT", contractBacktestServiceStart, gomock.Any()).
			DoAndReturn(archivedTrade(contractBacktestServiceStart.Add(30*time.Minute), 104)).Times(2)
		boundaries.contractIndicatorScriptProxy.EXPECT().
			ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
			DoAndReturn(replayingWith(&captured)).Times(2)
	})
	requestDto := contractTradingStrategyBacktestServiceRequest()
	requestDto.SignalSources = []ResolvedSignalSourceDto{
		{Label: "A", AggregationInterval: "1h", Script: "the script", MarketDataKind: "contractKCandle",
			Parameters: orderFlowWidth(10)},
		{Label: "B", AggregationInterval: "1h", Script: "the script", MarketDataKind: "contractKCandle",
			Parameters: orderFlowWidth(10), ParameterValues: []strategyscript.StrategyScriptParameterValueDto{{Name: "寬", Value: 50}}},
	}

	_, err := contractBacktestService.RunContractTradingStrategyBacktest(context.Background(), requestDto, nil)

	require.NoError(t, err)
	require.Len(t, captured, 2)
	assert.Equal(t, 10.0, captured[0][0].Footprint.PriceStep)
	assert.Equal(t, 100.0, captured[0][0].Footprint.Levels[0].Price)
	assert.Equal(t, 50.0, captured[1][0].Footprint.PriceStep)
	assert.Equal(t, 100.0, captured[1][0].Footprint.Levels[0].Price)
}

func TestAContractReplayWhoseOrderFlowCannotBeReadFails(t *testing.T) {
	for _, replay := range []struct {
		name string
		run  func(*ContractBacktestService) error
	}{
		{name: "a script", run: func(contractBacktestService *ContractBacktestService) error {
			requestDto := contractBacktestServiceRequest()
			requestDto.Parameters = orderFlowWidth(10)
			_, err := contractBacktestService.RunContractBacktest(context.Background(), requestDto, nil)

			return err
		}},
		{name: "a trading strategy", run: func(contractBacktestService *ContractBacktestService) error {
			requestDto := contractTradingStrategyBacktestServiceRequest()
			requestDto.SignalSources[0].Parameters = orderFlowWidth(10)
			_, err := contractBacktestService.RunContractTradingStrategyBacktest(context.Background(), requestDto, nil)

			return err
		}},
	} {
		t.Run(replay.name, func(t *testing.T) {
			contractBacktestService := newContractBacktestServiceUnderTest(t, func(boundaries contractBacktestServiceMocks) {
				boundaries.tradeHistoryProxy.EXPECT().VisitDailyTrades(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(false, errStorageUnavailable)
			})

			err := replay.run(contractBacktestService)

			require.ErrorIs(t, err, contractorderflow.ErrContractOrderFlowUnavailable)
			assert.Contains(t, err.Error(), "讀不到訂單流")
		})
	}
}

func TestAContractReplayReachingPastThirtyOneDaysOfOrderFlowIsRefusedWhenSubmitted(t *testing.T) {
	longScriptRequest := contractBacktestServiceRequest()
	longScriptRequest.StartTime = contractBacktestServiceStart.AddDate(0, 0, -40)
	longScriptRequest.Parameters = orderFlowWidth(10)
	longStrategyRequest := contractTradingStrategyBacktestServiceRequest()
	longStrategyRequest.StartTime = contractBacktestServiceStart.AddDate(0, 0, -40)
	longStrategyRequest.SignalSources[0].Parameters = orderFlowWidth(10)
	shortScriptRequest := contractBacktestServiceRequest()
	shortScriptRequest.Parameters = orderFlowWidth(10)
	noOrderFlowRequest := contractBacktestServiceRequest()
	noOrderFlowRequest.StartTime = contractBacktestServiceStart.AddDate(0, 0, -40)
	contractBacktestService := newContractBacktestServiceUnderTest(t, func(contractBacktestServiceMocks) {})

	_, scriptError := contractBacktestService.ValidateContractBacktests(context.Background(), []ContractBacktestRequestDto{longScriptRequest})
	_, strategyError := contractBacktestService.ValidateContractTradingStrategyBacktests(
		context.Background(), []ContractTradingStrategyBacktestRequestDto{longStrategyRequest})

	require.ErrorIs(t, scriptError, ErrBacktestValidation)
	assert.Contains(t, scriptError.Error(), "訂單流一次至多涵蓋 31 天")
	require.ErrorIs(t, strategyError, ErrBacktestValidation)
	assert.Contains(t, strategyError.Error(), "訂單流一次至多涵蓋 31 天")
	_, shortScriptError := contractBacktestService.ValidateContractBacktests(
		context.Background(), []ContractBacktestRequestDto{shortScriptRequest})
	assert.NoError(t, shortScriptError)
	_, noOrderFlowError := contractBacktestService.ValidateContractBacktests(
		context.Background(), []ContractBacktestRequestDto{noOrderFlowRequest})
	assert.NoError(t, noOrderFlowError, "沒宣告訂單流的不受 31 天限制")
}

func TestTheUpFrontOrderFlowCheckCountsTheDefaultWarmUpTheReplayWillAdd(t *testing.T) {
	// Twenty-five days asked for, plus two hundred hourly bars of default warm-up, reaches past thirty-one days.
	requestDto := contractBacktestServiceRequest()
	requestDto.StartTime = contractBacktestServiceStart.AddDate(0, 0, -25)
	requestDto.Parameters = orderFlowWidth(10)
	strategyRequest := contractTradingStrategyBacktestServiceRequest()
	strategyRequest.StartTime = contractBacktestServiceStart.AddDate(0, 0, -25)
	strategyRequest.SignalSources[0].Parameters = orderFlowWidth(10)
	warmingUp := newContractBacktestServiceWarmingUp(t, func(contractBacktestServiceMocks) {}, 200)

	_, scriptError := warmingUp.ValidateContractBacktests(context.Background(), []ContractBacktestRequestDto{requestDto})
	_, strategyError := warmingUp.ValidateContractTradingStrategyBacktests(
		context.Background(), []ContractTradingStrategyBacktestRequestDto{strategyRequest})

	require.ErrorIs(t, scriptError, ErrBacktestValidation)
	assert.Contains(t, scriptError.Error(), "訂單流一次至多涵蓋 31 天")
	require.ErrorIs(t, strategyError, ErrBacktestValidation)
	assert.Contains(t, strategyError.Error(), "訂單流一次至多涵蓋 31 天")
}

// A paces at one hour and B reads four hours merged from the same contract K candles; B's first bar
// finishes with the fourth hour, so the replay can only go long there.
func TestAContractTradingStrategyHearsACoarserSourceOnlyOnceItsBarHasFinished(t *testing.T) {
	hourlyCandles := make([]contractkcandle.KCandleContract, 0, 8)
	for hour := range 8 {
		price := decimal.NewFromInt(int64(100 + 10*hour))
		hourlyCandles = append(hourlyCandles, contractkcandle.KCandleContract{
			Symbol: "BTCUSDT", OpenTime: contractBacktestServiceStart.Add(time.Duration(hour) * time.Hour),
			Open: price, High: price, Low: price, Close: price,
			MarkOpen: price, MarkHigh: price, MarkLow: price, MarkClose: price,
		})
	}
	answers := [][]position.SignalVo{
		{position.SignalBuy, position.SignalBuy, position.SignalBuy, position.SignalBuy, position.SignalBuy, position.SignalBuy, position.SignalBuy, position.SignalSell},
		{position.SignalBuy, position.SignalSell},
	}
	barCountsBySource := []int{}
	contractBacktestService := newContractBacktestServiceUnderTest(t, func(boundaries contractBacktestServiceMocks) {
		boundaries.kCandleContractRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
			Return(hourlyCandles, nil)
		boundaries.contractIndicatorScriptProxy.EXPECT().
			ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain, bars []contractkcandle.ContractKCandleVo,
				_ strategyscript.StrategyScriptParametersDomain, _ indicator.IReplayProgressSink,
			) ([]map[string]indicator.IndicatorValueVo, error) {
				answer := answers[len(barCountsBySource)]
				barCountsBySource = append(barCountsBySource, len(bars))
				perBarIndicatorValues := make([]map[string]indicator.IndicatorValueVo, 0, len(answer))
				for _, signal := range answer {
					perBarIndicatorValues = append(perBarIndicatorValues, map[string]indicator.IndicatorValueVo{
						position.SignalIndicatorKey: {Signal: signal},
					})
				}

				return perBarIndicatorValues, nil
			}).Times(2)
	})
	requestDto := contractTradingStrategyBacktestServiceRequest()
	requestDto.EndTime = contractBacktestServiceStart.Add(8 * time.Hour)
	requestDto.SignalSources = []ResolvedSignalSourceDto{
		{Label: "A", AggregationInterval: "1h", Script: "the script", MarketDataKind: "contractKCandle"},
		{Label: "B", AggregationInterval: "4h", Script: "the script", MarketDataKind: "contractKCandle"},
	}
	requestDto.BuyCondition = tradingstrategy.TradingStrategyConditionDto{Operator: "and", Conditions: []tradingstrategy.TradingStrategyConditionDto{
		{SourceLabel: "A", Signal: "buy"}, {SourceLabel: "B", Signal: "buy"},
	}}

	resultDto, err := contractBacktestService.RunContractTradingStrategyBacktest(context.Background(), requestDto, nil)

	require.NoError(t, err)
	assert.Equal(t, "1h", resultDto.Interval)
	assert.Equal(t, []int{8, 2}, barCountsBySource)
	require.NotEmpty(t, resultDto.ClosedTrades)
	assert.Equal(t, string(position.PositionDirectionLong), resultDto.ClosedTrades[0].Direction)
	assert.Equal(t, contractBacktestServiceStart.Add(3*time.Hour), resultDto.ClosedTrades[0].EntryTime)
	assert.True(t, decimal.NewFromInt(130).Equal(resultDto.ClosedTrades[0].EntryPrice))
}

// No four-hour bar finishes within two read hours, so B holds throughout and A alone never opens.
func TestAContractTradingStrategyCoarserSourceWithNoFinishedBarHolds(t *testing.T) {
	executedBarCounts := []int{}
	contractBacktestService := newContractBacktestServiceUnderTest(t, func(boundaries contractBacktestServiceMocks) {
		boundaries.contractIndicatorScriptProxy.EXPECT().
			ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain, bars []contractkcandle.ContractKCandleVo,
				_ strategyscript.StrategyScriptParametersDomain, _ indicator.IReplayProgressSink,
			) ([]map[string]indicator.IndicatorValueVo, error) {
				executedBarCounts = append(executedBarCounts, len(bars))

				return []map[string]indicator.IndicatorValueVo{
					{position.SignalIndicatorKey: {Signal: position.SignalBuy}}, {position.SignalIndicatorKey: {Signal: position.SignalBuy}},
				}, nil
			}).Times(1)
	})
	requestDto := contractTradingStrategyBacktestServiceRequest()
	requestDto.EndTime = contractBacktestServiceStart.Add(2 * time.Hour)
	requestDto.SignalSources = []ResolvedSignalSourceDto{
		{Label: "A", AggregationInterval: "1h", Script: "the script", MarketDataKind: "contractKCandle"},
		{Label: "B", AggregationInterval: "4h", Script: "the script", MarketDataKind: "contractKCandle"},
	}
	requestDto.BuyCondition = tradingstrategy.TradingStrategyConditionDto{Operator: "and", Conditions: []tradingstrategy.TradingStrategyConditionDto{
		{SourceLabel: "A", Signal: "buy"}, {SourceLabel: "B", Signal: "buy"},
	}}

	resultDto, err := contractBacktestService.RunContractTradingStrategyBacktest(context.Background(), requestDto, nil)

	require.NoError(t, err)
	assert.Equal(t, []int{2}, executedBarCounts)
	assert.Empty(t, resultDto.ClosedTrades)
	assert.Equal(t, 0, resultDto.Summary.PositionOpenCount)
}

func TestAContractTradingStrategyRefusesACoarseLookbackBeyondOneReplay(t *testing.T) {
	requestDto := contractTradingStrategyBacktestServiceRequest()
	requestDto.SignalSources = []ResolvedSignalSourceDto{
		{Label: "A", AggregationInterval: "1h", Script: "the script", MarketDataKind: "contractKCandle"},
		{Label: "B", AggregationInterval: "1d", Script: "the script", MarketDataKind: "contractKCandle",
			Parameters: []strategyscript.StrategyScriptParameterWriteDto{{Name: "回看", Kind: "lookbackCount", DefaultValue: 50}}},
	}

	_, err := newContractBacktestServiceUnderTest(t, func(contractBacktestServiceMocks) {}).RunContractTradingStrategyBacktest(
		context.Background(), requestDto, nil)

	require.ErrorIs(t, err, ErrBacktestValidation)
	assert.ErrorContains(t, err, "要 1200 根")
	assert.ErrorContains(t, err, "最多 1000 根")
}

// B reads four hours and declares order flow, so it is handed four-hour bars carrying that bar's whole footprint.
func TestACoarserTradingStrategySourceReadsFootprintsOnItsOwnBars(t *testing.T) {
	hourlyCandles := make([]contractkcandle.KCandleContract, 0, 8)
	for hour := range 8 {
		price := decimal.NewFromInt(100)
		hourlyCandles = append(hourlyCandles, contractkcandle.KCandleContract{
			Symbol: "BTCUSDT", OpenTime: contractBacktestServiceStart.Add(time.Duration(hour) * time.Hour),
			Open: price, High: price, Low: price, Close: price,
			MarkOpen: price, MarkHigh: price, MarkLow: price, MarkClose: price,
		})
	}
	captured := [][]contractkcandle.ContractKCandleVo{}
	contractBacktestService := newContractBacktestServiceUnderTest(t, func(boundaries contractBacktestServiceMocks) {
		boundaries.kCandleContractRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
			Return(hourlyCandles, nil)
		boundaries.tradeHistoryProxy.EXPECT().VisitDailyTrades(gomock.Any(), "BTCUSDT", contractBacktestServiceStart, gomock.Any()).
			DoAndReturn(archivedTrade(contractBacktestServiceStart.Add(150*time.Minute), 104))
		boundaries.contractIndicatorScriptProxy.EXPECT().
			ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain, bars []contractkcandle.ContractKCandleVo,
				_ strategyscript.StrategyScriptParametersDomain, _ indicator.IReplayProgressSink,
			) ([]map[string]indicator.IndicatorValueVo, error) {
				captured = append(captured, bars)
				perBarIndicatorValues := make([]map[string]indicator.IndicatorValueVo, 0, len(bars))
				for range bars {
					perBarIndicatorValues = append(perBarIndicatorValues, map[string]indicator.IndicatorValueVo{
						position.SignalIndicatorKey: {Signal: position.SignalHold},
					})
				}

				return perBarIndicatorValues, nil
			}).Times(2)
	})
	requestDto := contractTradingStrategyBacktestServiceRequest()
	requestDto.EndTime = contractBacktestServiceStart.Add(8 * time.Hour)
	requestDto.SignalSources = []ResolvedSignalSourceDto{
		{Label: "A", AggregationInterval: "1h", Script: "the script", MarketDataKind: "contractKCandle"},
		{Label: "B", AggregationInterval: "4h", Script: "the script", MarketDataKind: "contractKCandle",
			Parameters: orderFlowWidth(10)},
	}

	_, err := contractBacktestService.RunContractTradingStrategyBacktest(context.Background(), requestDto, nil)

	require.NoError(t, err)
	require.Len(t, captured, 2)
	require.Len(t, captured[1], 2)
	assert.Equal(t, contractBacktestServiceStart.Unix(), captured[1][0].OpenTimeUnixSeconds)
	assert.Equal(t, contractkcandle.OrderFlowFootprintVo{
		PriceStep: 10, Levels: []contractkcandle.OrderFlowPriceLevelVo{{Price: 100, BuyVolume: 1, TradeCount: 1}},
		Delta: 1, PointOfControl: 100,
	}, captured[1][0].Footprint)
	assert.Empty(t, captured[1][1].Footprint.Levels)
}

// B reads four hours and looks back two of them, so the read reaches eight hours before the start: B's
// script sees both warm-up bars and already says buy on the very first traded hour.
func TestACoarserSourceLooksBackInItsOwnBarsAndSpeaksFromTheFirstTradedBar(t *testing.T) {
	hourlyCandles := make([]contractkcandle.KCandleContract, 0, 16)
	for hour := -8; hour < 8; hour++ {
		price := decimal.NewFromInt(int64(108 + hour))
		hourlyCandles = append(hourlyCandles, contractkcandle.KCandleContract{
			Symbol: "BTCUSDT", OpenTime: contractBacktestServiceStart.Add(time.Duration(hour) * time.Hour),
			Open: price, High: price, Low: price, Close: price,
			MarkOpen: price, MarkHigh: price, MarkLow: price, MarkClose: price,
		})
	}
	var readQuery kcandle.KCandleQueryDomain
	barCountsBySource := []int{}
	contractBacktestService := newContractBacktestServiceUnderTest(t, func(boundaries contractBacktestServiceMocks) {
		boundaries.kCandleContractRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, query kcandle.KCandleQueryDomain, _ int) ([]contractkcandle.KCandleContract, error) {
				readQuery = query

				return hourlyCandles, nil
			})
		boundaries.contractIndicatorScriptProxy.EXPECT().
			ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain, bars []contractkcandle.ContractKCandleVo,
				_ strategyscript.StrategyScriptParametersDomain, _ indicator.IReplayProgressSink,
			) ([]map[string]indicator.IndicatorValueVo, error) {
				isPaceSource := len(barCountsBySource) == 0
				barCountsBySource = append(barCountsBySource, len(bars))
				perBarIndicatorValues := make([]map[string]indicator.IndicatorValueVo, 0, len(bars))
				for barIndex := range bars {
					signal := position.SignalBuy
					if isPaceSource && barIndex == len(bars)-1 {
						signal = position.SignalSell
					}
					perBarIndicatorValues = append(perBarIndicatorValues, map[string]indicator.IndicatorValueVo{
						position.SignalIndicatorKey: {Signal: signal},
					})
				}

				return perBarIndicatorValues, nil
			}).Times(2)
	})
	requestDto := contractTradingStrategyBacktestServiceRequest()
	requestDto.EndTime = contractBacktestServiceStart.Add(8 * time.Hour)
	requestDto.SignalSources = []ResolvedSignalSourceDto{
		{Label: "A", AggregationInterval: "1h", Script: "the script", MarketDataKind: "contractKCandle"},
		{Label: "B", AggregationInterval: "4h", Script: "the script", MarketDataKind: "contractKCandle",
			Parameters: []strategyscript.StrategyScriptParameterWriteDto{{Name: "回看", Kind: "lookbackCount", DefaultValue: 2}}},
	}
	requestDto.BuyCondition = tradingstrategy.TradingStrategyConditionDto{Operator: "and", Conditions: []tradingstrategy.TradingStrategyConditionDto{
		{SourceLabel: "A", Signal: "buy"}, {SourceLabel: "B", Signal: "buy"},
	}}

	resultDto, err := contractBacktestService.RunContractTradingStrategyBacktest(context.Background(), requestDto, nil)

	require.NoError(t, err)
	assert.Equal(t, contractBacktestServiceStart.Add(-8*time.Hour), readQuery.StartTime())
	assert.Equal(t, []int{16, 4}, barCountsBySource)
	require.NotEmpty(t, resultDto.ClosedTrades)
	assert.Equal(t, contractBacktestServiceStart, resultDto.ClosedTrades[0].EntryTime)
}
