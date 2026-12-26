package application_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/contractkcandletest"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/contractorderflowtest"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// The strategy scripts the contract calculation may run, one per kind under test.
const (
	ownSpotStrategyScriptID              = uint(20)
	ownContractStrategyScriptID          = uint(21)
	strangersUnpublishedContractScriptID = uint(22)
	unrecognisedKindStrategyScriptID     = uint(23)
)

type contractIndicatorUnderTest struct {
	indicatorCalculationApplication *application.IndicatorCalculationApplication
	kCandleRepository               *kcandle.MockKCandleRepository
	indicatorScriptProxy            *mocks.MockIIndicatorScriptProxy
	kCandleContractRepository       *contractkcandle.MockKCandleContractRepository
	contractIndicatorScriptProxy    *mocks.MockIContractIndicatorScriptProxy
}

// newContractIndicatorUnderTest mocks only storage, the clock and the two script runners.
func newContractIndicatorUnderTest(t *testing.T) contractIndicatorUnderTest {
	controller := gomock.NewController(t)
	now := func() time.Time { return indicatorNow }
	marketCatalog := market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}})

	strategyScriptRepository := strategyscript.NewMockStrategyScriptRepository(controller)
	for _, strategyScript := range []strategyscript.StrategyScript{
		{ID: ownSpotStrategyScriptID, OwnerID: indicatorViewerID, Script: "the spot script", MarketDataKind: "kCandle"},
		{ID: ownContractStrategyScriptID, OwnerID: indicatorViewerID, Script: "the contract script",
			ResultType: "signal", MarketDataKind: "contractKCandle"},
		{ID: strangersUnpublishedContractScriptID, OwnerID: indicatorViewerID + 1, Script: "somebody else's",
			MarketDataKind: "contractKCandle"},
		{ID: unrecognisedKindStrategyScriptID, OwnerID: indicatorViewerID, Script: "a stored oddity",
			MarketDataKind: "選擇權"},
	} {
		strategyScriptRepository.EXPECT().FindOne(gomock.Any(), strategyScript.ID).Return(strategyScript, nil).AnyTimes()
	}
	publishedStrategyScriptRepository := strategyscript.NewMockPublishedStrategyScriptRepository(controller)
	publishedStrategyScriptRepository.EXPECT().FindOne(gomock.Any(), gomock.Any()).
		Return(strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished).AnyTimes()

	kCandleRepository := kcandle.NewMockKCandleRepository(controller)
	tradingSymbolReader := mocks.NewMockITradingSymbolReader(controller)
	tradingSymbolReader.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).
		Return(tradingsymbol.TradingSymbol{Market: string(market.MarketCrypto)}, true, nil).AnyTimes()
	indicatorScriptProxy := mocks.NewMockIIndicatorScriptProxy(controller)

	kCandleContractRepository := contractkcandle.NewMockKCandleContractRepository(controller)
	contractFundingRateSettlementRepository := contractmarketdata.NewMockContractFundingRateSettlementRepository(controller)
	contractFundingRateSettlementRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, nil).AnyTimes()
	contractFundingRateSettlementRepository.EXPECT().FindLatestBefore(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(contractmarketdata.ContractFundingRateSettlement{}, false, nil).AnyTimes()
	contractPositionStatisticRepository := contractmarketdata.NewMockContractPositionStatisticRepository(controller)
	contractPositionStatisticRepository.EXPECT().FindStatisticTimesInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, nil).AnyTimes()
	contractPositionStatisticRepository.EXPECT().FindAtTimes(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, nil).AnyTimes()
	contractIndicatorScriptProxy := mocks.NewMockIContractIndicatorScriptProxy(controller)

	return contractIndicatorUnderTest{
		indicatorCalculationApplication: application.NewIndicatorCalculationApplication(
			strategyscript.NewStrategyScriptService(strategyScriptRepository, publishedStrategyScriptRepository),
			service.NewIndicatorCalculationService(
				kCandleRepository, kcandle.NewMockKCandleSummaryDayRepository(controller), tradingSymbolReader, indicatorScriptProxy, now, marketCatalog,
				queryMaxResults, nil),
			service.NewContractIndicatorCalculationService(
				kCandleContractRepository, contractkcandle.NewMockKCandleContractSummaryDayRepository(controller), contractFundingRateSettlementRepository, contractPositionStatisticRepository,
				contractIndicatorScriptProxy, contractorderflowtest.NoOrderFlow(t), now, marketCatalog, queryMaxResults, nil)),
		kCandleRepository:            kCandleRepository,
		indicatorScriptProxy:         indicatorScriptProxy,
		kCandleContractRepository:    kCandleContractRepository,
		contractIndicatorScriptProxy: contractIndicatorScriptProxy,
	}
}

func TestContractIndicatorCalculationRunsANamedContractScriptOverContractBars(t *testing.T) {
	fixture := newContractIndicatorUnderTest(t)
	fixture.kCandleContractRepository.EXPECT().
		FindLatestBefore(gomock.Any(), "BTCUSDT", indicatorCutoff, gomock.Any()).
		Return(contractkcandletest.StoredAt(at(9, 14), at(9, 13)), nil)
	fixture.contractIndicatorScriptProxy.EXPECT().
		Execute(gomock.Any(), "the contract script", gomock.Any(), gomock.Len(2), gomock.Any()).
		Return(map[string]vo.IndicatorValueVo{position.SignalIndicatorKey: {Signal: position.SignalSell}}, nil)

	resultDto, err := fixture.indicatorCalculationApplication.CalculateContractIndicator(
		t.Context(), indicatorViewerID, namingStrategyScript(t, ownContractStrategyScriptID), indicatorRequest(2))

	require.NoError(t, err)
	assert.Equal(t, "sell", resultDto.Signal)
	assert.Equal(t, 2, resultDto.RequiredCandleCount)
	assert.Equal(t, 2, resultDto.UsedCandleCount)
}

func TestContractIndicatorCalculationRunsTheCallersOwnAlgorithmAsAContractScript(t *testing.T) {
	fixture := newContractIndicatorUnderTest(t)
	fixture.kCandleContractRepository.EXPECT().
		FindLatestBefore(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(contractkcandletest.StoredAt(at(9, 14)), nil)
	fixture.contractIndicatorScriptProxy.EXPECT().
		Execute(gomock.Any(), "my own contract script", gomock.Any(), gomock.Any(), gomock.Any()).
		Return(map[string]vo.IndicatorValueVo{"funding": {Numbers: []float64{0.0001}}}, nil)

	resultDto, err := fixture.indicatorCalculationApplication.CalculateContractIndicator(
		t.Context(), indicatorViewerID, carrying(t, "my own contract script"), indicatorRequest(1))

	require.NoError(t, err)
	assert.Equal(t, []float64{0.0001}, resultDto.Values["funding"].Numbers)
}

func TestIndicatorCalculationRefusesAScriptNamedForTheOtherKindOfMarket(t *testing.T) {
	// Nothing is stubbed on storage or either script runner: a refusal that still
	// read the market or ran the script would fail here.
	t.Run("a spot script named for a contract calculation", func(t *testing.T) {
		fixture := newContractIndicatorUnderTest(t)

		_, err := fixture.indicatorCalculationApplication.CalculateContractIndicator(
			t.Context(), indicatorViewerID, namingStrategyScript(t, ownSpotStrategyScriptID), indicatorRequest(2))

		require.ErrorIs(t, err, strategyscript.ErrStrategyScriptMarketDataKindMismatch)
		assert.Contains(t, err.Error(), "這支策略腳本吃的是 K 線")
	})

	t.Run("a contract script named for a spot calculation", func(t *testing.T) {
		fixture := newContractIndicatorUnderTest(t)

		_, err := fixture.indicatorCalculationApplication.CalculateIndicator(
			t.Context(), indicatorViewerID, namingStrategyScript(t, ownContractStrategyScriptID), indicatorRequest(2))

		require.ErrorIs(t, err, strategyscript.ErrStrategyScriptMarketDataKindMismatch)
		assert.Contains(t, err.Error(), "這支策略腳本吃的是合約行情")
	})
}

func TestIndicatorCalculationStillRunsASpotScriptOverSpotCandles(t *testing.T) {
	fixture := newContractIndicatorUnderTest(t)
	fixture.kCandleRepository.EXPECT().
		FindLatestBefore(gomock.Any(), "BTCUSDT", indicatorCutoff, gomock.Any()).
		Return([]kcandle.KCandle{kCandleAt(at(9, 14), "100")}, nil)
	fixture.indicatorScriptProxy.EXPECT().
		Execute(gomock.Any(), "the spot script", gomock.Any(), gomock.Any(), gomock.Any()).
		Return(map[string]vo.IndicatorValueVo{"ma": {Numbers: []float64{100}}}, nil)

	resultDto, err := fixture.indicatorCalculationApplication.CalculateIndicator(
		t.Context(), indicatorViewerID, namingStrategyScript(t, ownSpotStrategyScriptID), indicatorRequest(1))

	require.NoError(t, err)
	assert.Equal(t, []float64{100}, resultDto.Values["ma"].Numbers)
}

func TestContractIndicatorCalculationAnswersAStrangersUnpublishedScriptAsNotThere(t *testing.T) {
	fixture := newContractIndicatorUnderTest(t)

	_, err := fixture.indicatorCalculationApplication.CalculateContractIndicator(
		t.Context(), indicatorViewerID, namingStrategyScript(t, strangersUnpublishedContractScriptID),
		dto.IndicatorCalculationRequestDto{Symbol: "BTCUSDT", StartTime: indicatorNow.Add(-time.Minute)})

	require.ErrorIs(t, err, strategyscript.ErrStrategyScriptNotFound)
	assert.NotErrorIs(t, err, strategyscript.ErrStrategyScriptMarketDataKindMismatch)
}

func TestContractIndicatorCalculationRefusesToGuessAStoredKindOfMarketItDoesNotKnow(t *testing.T) {
	fixture := newContractIndicatorUnderTest(t)

	_, err := fixture.indicatorCalculationApplication.CalculateContractIndicator(
		t.Context(), indicatorViewerID, namingStrategyScript(t, unrecognisedKindStrategyScriptID), indicatorRequest(1))

	require.Error(t, err)
	assert.Contains(t, err.Error(), "行情種類只能是")
}
