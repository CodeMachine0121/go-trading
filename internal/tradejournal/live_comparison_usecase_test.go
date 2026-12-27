package tradejournal

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/contractorderflowtest"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/indicatortest"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

type liveComparisonUnderTest struct {
	useCase                         *ContractTradeLiveComparisonUseCase
	contractTradeRecordRepository   *MockContractTradeRecordRepository
	tradingStrategyRepository       *tradingstrategy.MockTradingStrategyRepository
	strategyScriptRepository        *strategyscript.MockStrategyScriptRepository
	contractTradingSymbolRepository *tradingsymbol.MockContractTradingSymbolRepository
	kCandleContractRepository       *contractkcandle.MockKCandleContractRepository
	contractIndicatorScriptProxy    *indicator.MockContractIndicatorScriptProxy
}

func newLiveComparisonUnderTest(t *testing.T) liveComparisonUnderTest {
	return newLiveComparisonAllowing(t, time.Minute)
}

func newLiveComparisonAllowing(t *testing.T, onDemandAllowance time.Duration) liveComparisonUnderTest {
	controller := gomock.NewController(t)
	now := func() time.Time { return comparisonStart.Add(30 * 24 * time.Hour) }
	fixture := liveComparisonUnderTest{
		contractTradeRecordRepository:   NewMockContractTradeRecordRepository(t),
		tradingStrategyRepository:       tradingstrategy.NewMockTradingStrategyRepository(t),
		strategyScriptRepository:        strategyscript.NewMockStrategyScriptRepository(t),
		contractTradingSymbolRepository: tradingsymbol.NewMockContractTradingSymbolRepository(controller),
		kCandleContractRepository:       contractkcandle.NewMockKCandleContractRepository(controller),
		contractIndicatorScriptProxy:    indicator.NewMockContractIndicatorScriptProxy(t),
	}
	fundingRateSettlementRepository := contractmarketdata.NewMockContractFundingRateSettlementRepository(controller)
	fundingRateSettlementRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return([]contractmarketdata.ContractFundingRateSettlement{}, nil).AnyTimes()
	fundingRateSettlementRepository.EXPECT().FindInSymbolWindows(gomock.Any(), gomock.Any()).
		Return([]contractmarketdata.ContractFundingRateSettlement{}, nil).AnyTimes()
	// The journal's live figures read every traded contract at once; only the replay reads one by name.
	fixture.contractTradingSymbolRepository.EXPECT().FindBySymbols(gomock.Any(), gomock.Any()).
		DoAndReturn(registeredContracts).AnyTimes()
	fundingRateSettlementRepository.EXPECT().FindLatestBefore(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(contractmarketdata.ContractFundingRateSettlement{}, false, nil).AnyTimes()
	positionStatisticRepository := contractmarketdata.NewMockContractPositionStatisticRepository(controller)
	positionStatisticRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return([]contractmarketdata.ContractPositionStatistic{}, nil).AnyTimes()
	maintenanceMarginTierRepository := contractmarketdata.NewMockContractMaintenanceMarginTierRepository(controller)
	maintenanceMarginTierRepository.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).
		Return([]contractmarketdata.ContractMaintenanceMarginTier{}, nil).AnyTimes()
	tradeJournalSettingRepository := NewMockTradeJournalSettingRepository(t)
	tradeJournalSettingRepository.EXPECT().FindOneByUser(mock.Anything, comparisonViewerID).
		Return(TradeJournalSetting{TakerFeeRate: percentage("0.05")}, true, nil).Maybe()
	publishedStrategyScriptRepository := strategyscript.NewMockPublishedStrategyScriptRepository(t)
	publishedStrategyScriptRepository.EXPECT().FindOne(mock.Anything, mock.Anything).
		Return(strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished).Maybe()

	fixture.useCase = NewContractTradeLiveComparisonUseCase(
		contractTradeJournalOver(Deps{
			ContractTradeRecords:           fixture.contractTradeRecordRepository,
			TradeTags:                      NewMockTradeTagRepository(t),
			Settings:                       tradeJournalSettingRepository,
			TradingStrategies:              fixture.tradingStrategyRepository,
			ContractTradingSymbols:         fixture.contractTradingSymbolRepository,
			ContractMaintenanceMarginTiers: maintenanceMarginTierRepository,
			ContractFundingRateSettlements: fundingRateSettlementRepository,
			ContractKCandles:               fixture.kCandleContractRepository,
			Now:                            now,
		}),
		tradingstrategy.NewTradingStrategyUseCase(fixture.tradingStrategyRepository, nil, nil),
		backtest.NewBacktestSignalSourceUseCase(strategyscript.NewStrategyScriptAccessUseCase(fixture.strategyScriptRepository, publishedStrategyScriptRepository)),
		backtest.NewContractBacktestUseCase(
			fixture.kCandleContractRepository, fundingRateSettlementRepository, positionStatisticRepository,
			fixture.contractTradingSymbolRepository, maintenanceMarginTierRepository,
			fixture.contractIndicatorScriptProxy, contractorderflowtest.NoOrderFlow(t), now, journalQueryMaxResults, 0), onDemandAllowance,
	)

	return fixture
}

func (fixture liveComparisonUnderTest) theScriptIsOwned() {
	fixture.strategyScriptRepository.EXPECT().FindOne(mock.Anything, comparedContractScriptID).Return(strategyscript.StrategyScript{
		ID: comparedContractScriptID, OwnerID: comparisonViewerID, Script: "the script",
		MarketDataKind: string(market.MarketDataKindContractKCandle),
	}, nil).Maybe()
}

func aLinkedClosedTrade(id uint, symbol string, direction string, entry string, exit string, leverage int64, closedDay int) ContractTradeRecord {
	tradingStrategyID := comparedContractTradingStrategyID
	openedAt := comparisonStart.AddDate(0, 0, closedDay-1)
	closedAt := comparisonStart.AddDate(0, 0, closedDay)

	return ContractTradeRecord{
		ID: id, OwnerID: comparisonViewerID, Symbol: symbol, Direction: direction, Leverage: decimal.NewFromInt(leverage),
		Status: string(TradeStatusClosed), OpenedAt: openedAt, ClosedAt: &closedAt,
		TradingStrategyID: &tradingStrategyID,
		Fills: []ContractTradeFill{
			journalFill(id*10+1, ContractTradeFillKindEntry, openedAt, entry, "1"),
			journalFill(id*10+2, ContractTradeFillKindExit, closedAt, exit, "1"),
		},
	}
}

// slippedLinkedTrade marks a trade as started from a bot round quoting referencePrice; a short entered at 100 under 100.5 slipped 0.5 ÷ 100.5.
func slippedLinkedTrade(trade ContractTradeRecord, referencePrice string) ContractTradeRecord {
	strategyBotID, runNumber := uint(3), 412
	trade.SourceStrategyBotID = &strategyBotID
	trade.SourceRunNumber = &runNumber
	trade.SourceReferencePrice = percentage(referencePrice)

	return trade
}

func TestContractTradeLiveComparisonUseCase(t *testing.T) {
	t.Run("a replay outlasting the on-demand allowance is cut off by it", func(t *testing.T) {
		fixture := newLiveComparisonAllowing(t, 20*time.Millisecond)
		fixture.theScriptIsOwned()
		fixture.contractTradeRecordRepository.EXPECT().
			FindClosedByOwnerAndTradingStrategy(mock.Anything, comparisonViewerID, comparedContractTradingStrategyID).
			Return([]ContractTradeRecord{aLinkedClosedTrade(1, "BTCUSDT", "short", "100", "90", 10, 2)}, nil).Once()
		fixture.tradingStrategyRepository.EXPECT().FindOne(mock.Anything, comparedContractTradingStrategyID).
			Return(aComparedContractTradingStrategy(), nil).Once()
		specifiedAt := comparisonStart
		fixture.contractTradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").Return(tradingsymbol.ContractTradingSymbol{
			Symbol: "BTCUSDT", TickSize: percentage("0.01"), QuantityStep: percentage("0.001"),
			MinimumQuantity: percentage("0.001"), MinimumNotional: percentage("5"),
			MaintenanceMarginRate: percentage("0.005"), SpecificationUpdatedAt: &specifiedAt,
		}, true, nil).AnyTimes()
		fixture.kCandleContractRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
			DoAndReturn(func(executionContext context.Context, _ kcandle.KCandleQueryDomain, _ int) ([]contractkcandle.KCandleContract, error) {
				<-executionContext.Done()
				return nil, executionContext.Err()
			})

		comparison, err := fixture.useCase.CompareWithBacktest(
			context.Background(), comparisonViewerID, comparedContractTradingStrategyID)

		require.NoError(t, err)
		require.Len(t, comparison.Rows, 1)
		assert.Nil(t, comparison.Rows[0].Backtest)
		assert.Contains(t, comparison.Rows[0].BacktestUnavailableReason, "重演在 0.02 秒內沒跑完")
	})

	t.Run("each symbol is replayed over the stretch its trades covered", func(t *testing.T) {
		fixture := newLiveComparisonUnderTest(t)
		fixture.theScriptIsOwned()
		fixture.contractTradeRecordRepository.EXPECT().
			FindClosedByOwnerAndTradingStrategy(mock.Anything, comparisonViewerID, comparedContractTradingStrategyID).
			Return([]ContractTradeRecord{
				slippedLinkedTrade(aLinkedClosedTrade(1, "BTCUSDT", "short", "100", "90", 10, 2), "100.5"),
				aLinkedClosedTrade(2, "BTCUSDT", "long", "100", "95", 5, 3),
				aLinkedClosedTrade(3, "ETHUSDT", "long", "3000", "3100", 5, 4),
			}, nil).Once()
		fixture.tradingStrategyRepository.EXPECT().FindOne(mock.Anything, comparedContractTradingStrategyID).
			Return(aComparedContractTradingStrategy(), nil).Once()
		specifiedAt := comparisonStart
		fixture.contractTradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").Return(tradingsymbol.ContractTradingSymbol{
			Symbol: "BTCUSDT", TickSize: percentage("0.01"), QuantityStep: percentage("0.001"),
			MinimumQuantity: percentage("0.001"), MinimumNotional: percentage("5"),
			MaintenanceMarginRate: percentage("0.005"), SpecificationUpdatedAt: &specifiedAt,
		}, true, nil).AnyTimes()
		fixture.contractTradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "ETHUSDT").
			Return(tradingsymbol.ContractTradingSymbol{}, false, nil).AnyTimes()
		fixture.kCandleContractRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).Return(
			[]contractkcandle.KCandleContract{
				{Symbol: "BTCUSDT", OpenTime: comparisonStart.AddDate(0, 0, 1), Open: decimal.NewFromInt(100), High: decimal.NewFromInt(100),
					Low: decimal.NewFromInt(100), Close: decimal.NewFromInt(100), MarkOpen: decimal.NewFromInt(100),
					MarkHigh: decimal.NewFromInt(100), MarkLow: decimal.NewFromInt(100), MarkClose: decimal.NewFromInt(100)},
				{Symbol: "BTCUSDT", OpenTime: comparisonStart.AddDate(0, 0, 1).Add(time.Hour), Open: decimal.NewFromInt(90), High: decimal.NewFromInt(90),
					Low: decimal.NewFromInt(90), Close: decimal.NewFromInt(90), MarkOpen: decimal.NewFromInt(90),
					MarkHigh: decimal.NewFromInt(90), MarkLow: decimal.NewFromInt(90), MarkClose: decimal.NewFromInt(90)},
			}, nil)
		fixture.contractIndicatorScriptProxy.EXPECT().
			ExecuteForEachCandle(mock.Anything, "the script", mock.Anything, mock.MatchedBy(func(items []contractkcandle.ContractKCandleVo) bool { return len(items) == 2 }), mock.Anything, nil).
			Return(indicatortest.SignalsSaying(position.SignalSell, position.SignalBuy), nil).Once()

		comparison, err := fixture.useCase.CompareWithBacktest(
			context.Background(), comparisonViewerID, comparedContractTradingStrategyID)

		require.NoError(t, err)
		assert.Equal(t, "合約黃金交叉", comparison.TradingStrategyName)
		assert.False(t, comparison.NoClosedTrades)
		require.Len(t, comparison.Rows, 2)
		bitcoin := comparison.Rows[0]
		assert.Equal(t, "BTCUSDT", bitcoin.Symbol)
		assert.True(t, bitcoin.StartTime.Equal(comparisonStart.AddDate(0, 0, 1)))
		assert.True(t, bitcoin.EndTime.Equal(comparisonStart.AddDate(0, 0, 3)))
		assert.Equal(t, "5", bitcoin.Leverage.String())
		assert.Equal(t, 2, bitcoin.Live.ClosedTradeCount)
		assert.InDelta(t, 0.5, *bitcoin.Live.WinRate, 0.0001)
		assert.InDelta(t, 1.0, *bitcoin.Live.ShortWinRate, 0.0001)
		assert.InDelta(t, 0.0, *bitcoin.Live.LongWinRate, 0.0001)
		require.NotNil(t, bitcoin.Backtest)
		assert.Equal(t, 1, bitcoin.Backtest.ClosedTradeCount)
		assert.InDelta(t, 1.0, *bitcoin.Backtest.WinRate, 0.0001)
		ethereum := comparison.Rows[1]
		assert.Equal(t, "ETHUSDT", ethereum.Symbol)
		assert.Equal(t, 1, ethereum.Live.ClosedTradeCount)
		assert.Nil(t, ethereum.Live.ShortWinRate)
		assert.Nil(t, ethereum.Backtest)
		assert.Equal(t, 1, bitcoin.Live.EntrySlippageTradeCount)
		assert.InDelta(t, 0.4975, *bitcoin.Live.AverageEntrySlippagePercentage, 0.0001)
		assert.Nil(t, ethereum.Live.AverageEntrySlippagePercentage)
		assert.Equal(t, 1, comparison.EntrySlippageTradeCount)
		assert.InDelta(t, 0.4975, *comparison.AverageEntrySlippagePercentage, 0.0001)
		assert.Contains(t, ethereum.BacktestUnavailableReason, "還沒有交易規格")
	})

	t.Run("a deleted strategy still shows its live figures, without replaying", func(t *testing.T) {
		fixture := newLiveComparisonUnderTest(t)
		fixture.contractTradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).
			Return(tradingsymbol.ContractTradingSymbol{}, true, nil).AnyTimes()
		fixture.contractTradeRecordRepository.EXPECT().
			FindClosedByOwnerAndTradingStrategy(mock.Anything, comparisonViewerID, comparedContractTradingStrategyID).
			Return([]ContractTradeRecord{aLinkedClosedTrade(1, "BTCUSDT", "long", "100", "110", 5, 2)}, nil).Once()
		fixture.tradingStrategyRepository.EXPECT().FindOne(mock.Anything, comparedContractTradingStrategyID).
			Return(tradingstrategy.TradingStrategy{}, tradingstrategy.TradingStrategyNotFound(comparedContractTradingStrategyID)).Once()

		comparison, err := fixture.useCase.CompareWithBacktest(
			context.Background(), comparisonViewerID, comparedContractTradingStrategyID)

		require.NoError(t, err)
		assert.True(t, comparison.TradingStrategyDeleted)
		require.Len(t, comparison.Rows, 1)
		assert.InDelta(t, 1.0, *comparison.Rows[0].Live.WinRate, 0.0001)
		assert.Equal(t, "交易策略已刪除，無法重演", comparison.Rows[0].BacktestUnavailableReason)
	})

	t.Run("a strategy with no closed trades is not replayed", func(t *testing.T) {
		fixture := newLiveComparisonUnderTest(t)
		fixture.contractTradeRecordRepository.EXPECT().
			FindClosedByOwnerAndTradingStrategy(mock.Anything, comparisonViewerID, comparedContractTradingStrategyID).
			Return(nil, nil).Once()
		fixture.tradingStrategyRepository.EXPECT().FindOne(mock.Anything, comparedContractTradingStrategyID).
			Return(aComparedContractTradingStrategy(), nil).Once()
		fixture.theScriptIsOwned()

		comparison, err := fixture.useCase.CompareWithBacktest(
			context.Background(), comparisonViewerID, comparedContractTradingStrategyID)

		require.NoError(t, err)
		assert.True(t, comparison.NoClosedTrades)
		assert.Empty(t, comparison.Rows)
	})

	t.Run("a strategy that is not the person's and has no trades is not found", func(t *testing.T) {
		fixture := newLiveComparisonUnderTest(t)
		fixture.contractTradeRecordRepository.EXPECT().
			FindClosedByOwnerAndTradingStrategy(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Once()
		fixture.tradingStrategyRepository.EXPECT().FindOne(mock.Anything, comparedContractTradingStrategyID).
			Return(tradingstrategy.TradingStrategy{}, tradingstrategy.TradingStrategyNotFound(comparedContractTradingStrategyID)).Once()

		_, err := fixture.useCase.CompareWithBacktest(
			context.Background(), comparisonViewerID, comparedContractTradingStrategyID)

		require.ErrorIs(t, err, tradingstrategy.ErrTradingStrategyNotFound)
	})

	t.Run("sources that cannot be resolved leave every row without a replay", func(t *testing.T) {
		fixture := newLiveComparisonUnderTest(t)
		fixture.contractTradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).
			Return(tradingsymbol.ContractTradingSymbol{}, true, nil).AnyTimes()
		fixture.contractTradeRecordRepository.EXPECT().
			FindClosedByOwnerAndTradingStrategy(mock.Anything, mock.Anything, mock.Anything).
			Return([]ContractTradeRecord{aLinkedClosedTrade(1, "BTCUSDT", "long", "100", "110", 5, 2)}, nil).Once()
		fixture.tradingStrategyRepository.EXPECT().FindOne(mock.Anything, comparedContractTradingStrategyID).
			Return(aComparedContractTradingStrategy(), nil).Once()
		fixture.strategyScriptRepository.EXPECT().FindOne(mock.Anything, comparedContractScriptID).
			Return(strategyscript.StrategyScript{}, strategyscript.StrategyScriptNotFound(comparedContractScriptID)).Once()

		comparison, err := fixture.useCase.CompareWithBacktest(
			context.Background(), comparisonViewerID, comparedContractTradingStrategyID)

		require.NoError(t, err)
		require.Len(t, comparison.Rows, 1)
		assert.Nil(t, comparison.Rows[0].Backtest)
		assert.NotEmpty(t, comparison.Rows[0].BacktestUnavailableReason)
	})

	t.Run("fee rates that cannot be read stop the comparison", func(t *testing.T) {
		controller := gomock.NewController(t)
		recordRepository := NewMockContractTradeRecordRepository(t)
		recordRepository.EXPECT().FindClosedByOwnerAndTradingStrategy(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Once()
		settingRepository := NewMockTradeJournalSettingRepository(t)
		settingRepository.EXPECT().FindOneByUser(mock.Anything, mock.Anything).Return(TradeJournalSetting{}, false, errStorageDown).Once()
		journalUseCase := contractTradeJournalOver(Deps{
			ContractTradeRecords:           recordRepository,
			TradeTags:                      NewMockTradeTagRepository(t),
			Settings:                       settingRepository,
			TradingStrategies:              tradingstrategy.NewMockTradingStrategyRepository(t),
			ContractTradingSymbols:         tradingsymbol.NewMockContractTradingSymbolRepository(controller),
			ContractMaintenanceMarginTiers: contractmarketdata.NewMockContractMaintenanceMarginTierRepository(controller),
			ContractFundingRateSettlements: contractmarketdata.NewMockContractFundingRateSettlementRepository(controller),
			ContractKCandles:               contractkcandle.NewMockKCandleContractRepository(controller),
			Now:                            testsupport.NeverReadsTime(t),
		})

		_, err := journalUseCase.PlanLiveComparison(context.Background(), comparisonViewerID, comparedContractTradingStrategyID)

		require.ErrorIs(t, err, errStorageDown)
	})

	t.Run("failures reading trades or the strategy come back", func(t *testing.T) {
		fixture := newLiveComparisonUnderTest(t)
		mock.InOrder(
			fixture.contractTradeRecordRepository.EXPECT().
				FindClosedByOwnerAndTradingStrategy(mock.Anything, mock.Anything, mock.Anything).Return(nil, errStorageDown).Once(),
			fixture.contractTradeRecordRepository.EXPECT().
				FindClosedByOwnerAndTradingStrategy(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Once(),
		)
		fixture.tradingStrategyRepository.EXPECT().FindOne(mock.Anything, comparedContractTradingStrategyID).
			Return(tradingstrategy.TradingStrategy{}, errStorageDown).Once()

		_, tradesError := fixture.useCase.CompareWithBacktest(context.Background(), comparisonViewerID, comparedContractTradingStrategyID)
		_, strategyError := fixture.useCase.CompareWithBacktest(context.Background(), comparisonViewerID, comparedContractTradingStrategyID)

		require.ErrorIs(t, tradesError, errStorageDown)
		require.ErrorIs(t, strategyError, errStorageDown)
	})
}

// What the comparisons of recorded trades with a replay share, spot and contract.
var comparisonStart = time.Date(2026, 8, 29, 0, 0, 0, 0, time.UTC)

const (
	comparisonViewerID                = uint(1)
	comparedContractScriptID          = uint(21)
	comparedContractTradingStrategyID = uint(31)
)

func aComparedContractTradingStrategy() tradingstrategy.TradingStrategy {
	return tradingstrategy.TradingStrategy{
		ID: comparedContractTradingStrategyID, OwnerID: comparisonViewerID, Name: "合約黃金交叉",
		MarketDataKind: "contractKCandle",
		SignalSources: []tradingstrategy.TradingStrategySignalSource{{
			ID: 40, TradingStrategyID: comparedContractTradingStrategyID,
			Label: "A", StrategyScriptID: comparedContractScriptID, AggregationInterval: "1h",
		}},
		ConditionNodes: []tradingstrategy.TradingStrategyConditionNode{
			{ID: 41, TradingStrategyID: comparedContractTradingStrategyID, Side: "buy", SourceLabel: "A", ExpectedSignal: "buy"},
			{ID: 42, TradingStrategyID: comparedContractTradingStrategyID, Side: "sell", SourceLabel: "A", ExpectedSignal: "sell"},
		},
	}
}
