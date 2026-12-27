package contractmarketdata

import (
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

var fundingRoundTime = time.Date(2026, 9, 23, 9, 30, 0, 0, time.UTC)

func settledAt(hour int) time.Time {
	return time.Date(2026, 9, 23, hour, 0, 0, 0, time.UTC)
}

func venueSettlement(symbol string, settlementTime time.Time, markPrice string) ContractFundingRateSettlementVo {
	return ContractFundingRateSettlementVo{
		Symbol:         symbol,
		SettlementTime: settlementTime,
		FundingRate:    decimal.RequireFromString("0.0001"),
		MarkPrice:      decimal.NewNullDecimal(decimal.RequireFromString(markPrice)),
	}
}

type fundingRateUseCaseUnderTest struct {
	useCase              *ContractFundingRateUseCase
	settlementRepository *MockContractFundingRateSettlementRepository
	symbolRepository     *tradingsymbol.MockContractTradingSymbolRepository
	fundingRateProxy     *MockContractFundingRateProxy
}

func newFundingRateUseCaseUnderTest(t *testing.T) fundingRateUseCaseUnderTest {
	t.Helper()

	mockController := gomock.NewController(t)
	settlementRepository := NewMockContractFundingRateSettlementRepository(mockController)
	symbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(t)
	fundingRateProxy := NewMockContractFundingRateProxy(mockController)
	now := func() time.Time { return fundingRoundTime }

	return fundingRateUseCaseUnderTest{
		useCase: NewContractFundingRateUseCase(
			settlementRepository, symbolRepository, fundingRateProxy, now, 3),
		settlementRepository: settlementRepository,
		symbolRepository:     symbolRepository,
		fundingRateProxy:     fundingRateProxy,
	}
}

func (underTest fundingRateUseCaseUnderTest) watching(symbols ...string) {
	watchedSymbols := make([]tradingsymbol.ContractTradingSymbol, 0, len(symbols))
	for _, symbol := range symbols {
		watchedSymbols = append(watchedSymbols, tradingsymbol.ContractTradingSymbol{Symbol: symbol, IsWatched: true})
	}
	underTest.symbolRepository.EXPECT().FindWatched(mock.Anything).Return(watchedSymbols, nil).Once()
}

func (underTest fundingRateUseCaseUnderTest) latestHeld(symbol string, settlementTime time.Time) {
	underTest.settlementRepository.EXPECT().FindLatest(gomock.Any(), symbol).Return(
		ContractFundingRateSettlement{Symbol: symbol, SettlementTime: settlementTime}, true, nil)
}

func (underTest fundingRateUseCaseUnderTest) nothingHeld(symbol string) {
	underTest.settlementRepository.EXPECT().FindLatest(gomock.Any(), symbol).Return(
		ContractFundingRateSettlement{}, false, nil)
}

func TestFundingRateRoundAsksOnlyForWhatCameAfterTheLastHeldSettlement(t *testing.T) {
	underTest := newFundingRateUseCaseUnderTest(t)
	underTest.watching("BTCUSDT")
	underTest.latestHeld("BTCUSDT", settledAt(0))
	underTest.fundingRateProxy.EXPECT().FetchFundingRateSettlements(gomock.Any(), "BTCUSDT", settledAt(0)).
		Return([]ContractFundingRateSettlementVo{venueSettlement("BTCUSDT", settledAt(8), "87000")}, nil)
	underTest.settlementRepository.EXPECT().SaveAllIfAbsent(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ any, settlements []ContractFundingRateSettlement) (int, error) {
			require.Len(t, settlements, 1)
			assert.Equal(t, settledAt(8), settlements[0].SettlementTime)

			return 1, nil
		})

	report, roundError := underTest.useCase.RunRound(t.Context())

	require.NoError(t, roundError)
	require.Len(t, report.SymbolReports, 1)
	assert.Equal(t, "BTCUSDT", report.SymbolReports[0].Symbol)
	assert.Equal(t, 1, report.SymbolReports[0].StoredCount)
	assert.Empty(t, report.SymbolReports[0].FetchFailureReason)
}

func TestFundingRateRoundAsksFromTheFirstSettlementWhenNothingIsHeld(t *testing.T) {
	underTest := newFundingRateUseCaseUnderTest(t)
	underTest.watching("BTCUSDT")
	underTest.nothingHeld("BTCUSDT")
	underTest.fundingRateProxy.EXPECT().FetchFundingRateSettlements(gomock.Any(), "BTCUSDT", time.Time{}).
		Return(nil, nil)
	underTest.settlementRepository.EXPECT().SaveAllIfAbsent(gomock.Any(), gomock.Len(0)).Return(0, nil)

	report, roundError := underTest.useCase.RunRound(t.Context())

	require.NoError(t, roundError)
	assert.Equal(t, 0, report.SymbolReports[0].StoredCount)
	assert.Empty(t, report.SymbolReports[0].FetchFailureReason)
	assert.Equal(t, 0, report.SymbolReports[0].SkippedCount)
}

func TestFundingRateRoundSkipsTheSettlementThatBreaksARuleAndStoresTheRest(t *testing.T) {
	underTest := newFundingRateUseCaseUnderTest(t)
	underTest.watching("BTCUSDT")
	underTest.latestHeld("BTCUSDT", settledAt(0))
	underTest.fundingRateProxy.EXPECT().FetchFundingRateSettlements(gomock.Any(), gomock.Any(), gomock.Any()).
		Return([]ContractFundingRateSettlementVo{
			venueSettlement("BTCUSDT", settledAt(4), "0"),
			venueSettlement("BTCUSDT", settledAt(8), "87000"),
		}, nil)
	underTest.settlementRepository.EXPECT().SaveAllIfAbsent(gomock.Any(), gomock.Len(1)).Return(1, nil)

	report, roundError := underTest.useCase.RunRound(t.Context())

	require.NoError(t, roundError)
	symbolReport := report.SymbolReports[0]
	assert.Equal(t, 1, symbolReport.StoredCount)
	assert.Equal(t, 1, symbolReport.SkippedCount)
	require.Len(t, symbolReport.SkippedRecords, 1)
	assert.Equal(t, settledAt(4), symbolReport.SkippedRecords[0].RecordTime)
	assert.Contains(t, symbolReport.SkippedRecords[0].Reason, "結算當下的標記價格必須大於零")
}

func TestFundingRateRoundLeavesOneContractsFailureToItself(t *testing.T) {
	underTest := newFundingRateUseCaseUnderTest(t)
	underTest.watching("BTCUSDT", "ETHUSDT")
	underTest.latestHeld("BTCUSDT", settledAt(0))
	underTest.latestHeld("ETHUSDT", settledAt(0))
	underTest.fundingRateProxy.EXPECT().FetchFundingRateSettlements(gomock.Any(), "BTCUSDT", gomock.Any()).
		Return(nil, errors.New("venue unreachable"))
	underTest.fundingRateProxy.EXPECT().FetchFundingRateSettlements(gomock.Any(), "ETHUSDT", gomock.Any()).
		Return([]ContractFundingRateSettlementVo{venueSettlement("ETHUSDT", settledAt(8), "3000")}, nil)
	underTest.settlementRepository.EXPECT().SaveAllIfAbsent(gomock.Any(), gomock.Len(1)).Return(1, nil)

	report, roundError := underTest.useCase.RunRound(t.Context())

	require.NoError(t, roundError)
	require.Len(t, report.SymbolReports, 2)
	assert.Equal(t, "BTCUSDT", report.SymbolReports[0].Symbol)
	assert.Contains(t, report.SymbolReports[0].FetchFailureReason, "venue unreachable")
	assert.Equal(t, 0, report.SymbolReports[0].StoredCount)
	assert.Equal(t, 1, report.SymbolReports[1].StoredCount)
	assert.Empty(t, report.SymbolReports[1].FetchFailureReason)
}

func TestFundingRateRoundReportsStorageFailingForThatContract(t *testing.T) {
	testCases := []struct {
		name    string
		arrange func(underTest fundingRateUseCaseUnderTest)
	}{
		{name: "讀不到上一次存到哪", arrange: func(underTest fundingRateUseCaseUnderTest) {
			underTest.settlementRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT").
				Return(ContractFundingRateSettlement{}, false, errors.New("storage unreachable"))
		}},
		{name: "存不進去", arrange: func(underTest fundingRateUseCaseUnderTest) {
			underTest.latestHeld("BTCUSDT", settledAt(0))
			underTest.fundingRateProxy.EXPECT().FetchFundingRateSettlements(gomock.Any(), gomock.Any(), gomock.Any()).
				Return([]ContractFundingRateSettlementVo{venueSettlement("BTCUSDT", settledAt(8), "1")}, nil)
			underTest.settlementRepository.EXPECT().SaveAllIfAbsent(gomock.Any(), gomock.Any()).
				Return(0, errors.New("storage unreachable"))
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newFundingRateUseCaseUnderTest(t)
			underTest.watching("BTCUSDT")
			testCase.arrange(underTest)

			report, roundError := underTest.useCase.RunRound(t.Context())

			require.NoError(t, roundError)
			assert.Contains(t, report.SymbolReports[0].FetchFailureReason, "storage unreachable")
			assert.Equal(t, 0, report.SymbolReports[0].StoredCount)
		})
	}
}

func TestFundingRateRoundAsksNothingOfAnEmptyWatchlist(t *testing.T) {
	underTest := newFundingRateUseCaseUnderTest(t)
	underTest.watching()

	report, roundError := underTest.useCase.RunRound(t.Context())

	require.NoError(t, roundError)
	assert.Empty(t, report.SymbolReports)
}

func TestFundingRateRoundDoesNotRunWhenTheWatchlistCannotBeRead(t *testing.T) {
	underTest := newFundingRateUseCaseUnderTest(t)
	underTest.symbolRepository.EXPECT().FindWatched(mock.Anything).Return(nil, errors.New("storage unreachable")).Once()

	_, roundError := underTest.useCase.RunRound(t.Context())

	assert.ErrorContains(t, roundError, "storage unreachable")
}

func TestFundingRateRoundForOneContractCatchesUpARegisteredOne(t *testing.T) {
	underTest := newFundingRateUseCaseUnderTest(t)
	underTest.symbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").
		Return(tradingsymbol.ContractTradingSymbol{Symbol: "BTCUSDT", IsWatched: true}, true, nil).Once()
	underTest.nothingHeld("BTCUSDT")
	underTest.fundingRateProxy.EXPECT().FetchFundingRateSettlements(gomock.Any(), "BTCUSDT", time.Time{}).
		Return([]ContractFundingRateSettlementVo{venueSettlement("BTCUSDT", settledAt(8), "1")}, nil)
	underTest.settlementRepository.EXPECT().SaveAllIfAbsent(gomock.Any(), gomock.Len(1)).Return(1, nil)

	symbolReport, catchUpError := underTest.useCase.RunRoundFor(t.Context(), " btcusdt ")

	require.NoError(t, catchUpError)
	assert.Equal(t, "BTCUSDT", symbolReport.Symbol)
	assert.Equal(t, 1, symbolReport.StoredCount)
}

func TestFundingRateRoundForOneContractRefusesWhatItCannotReach(t *testing.T) {
	testCases := []struct {
		name          string
		symbol        string
		arrange       func(underTest fundingRateUseCaseUnderTest)
		expectedError error
	}{
		{name: "沒有代號", symbol: "  ", arrange: func(fundingRateUseCaseUnderTest) {},
			expectedError: tradingsymbol.ErrTradingSymbolNamed},
		{name: "沒有登錄", symbol: "BTCUSDT", arrange: func(underTest fundingRateUseCaseUnderTest) {
			underTest.symbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").
				Return(tradingsymbol.ContractTradingSymbol{}, false, nil).Once()
		}, expectedError: tradingsymbol.ErrTradingSymbolNotRegistered},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newFundingRateUseCaseUnderTest(t)
			testCase.arrange(underTest)

			_, catchUpError := underTest.useCase.RunRoundFor(t.Context(), testCase.symbol)

			assert.ErrorIs(t, catchUpError, testCase.expectedError)
		})
	}
}

func TestFundingRateRoundForOneContractPassesAStorageFailureOn(t *testing.T) {
	underTest := newFundingRateUseCaseUnderTest(t)
	underTest.symbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").
		Return(tradingsymbol.ContractTradingSymbol{}, false, errors.New("storage unreachable")).Once()

	_, catchUpError := underTest.useCase.RunRoundFor(t.Context(), "BTCUSDT")

	assert.ErrorContains(t, catchUpError, "storage unreachable")
}

func TestFundingRateSettlementsReadBackEarliestFirst(t *testing.T) {
	underTest := newFundingRateUseCaseUnderTest(t)
	underTest.settlementRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), 4).Return(
		[]ContractFundingRateSettlement{
			{Symbol: "BTCUSDT", SettlementTime: settledAt(0), FundingRate: decimal.RequireFromString("0.0001")},
			{Symbol: "BTCUSDT", SettlementTime: settledAt(8), FundingRate: decimal.RequireFromString("-0.0002")},
		}, nil)

	settlements, findError := underTest.useCase.GetSettlementsInRange(t.Context(), kcandle.KCandleQueryDto{
		Symbol: "BTCUSDT", StartTime: settledAt(0), EndTime: settledAt(8),
	})

	require.NoError(t, findError)
	require.Len(t, settlements, 2)
	assert.Equal(t, settledAt(0), settlements[0].SettlementTime)
	assert.True(t, decimal.RequireFromString("-0.0002").Equal(settlements[1].FundingRate))
}

func TestFundingRateSettlementsRefuseAQueryTheyCannotAnswer(t *testing.T) {
	testCases := []struct {
		name            string
		queryDto        kcandle.KCandleQueryDto
		arrange         func(underTest fundingRateUseCaseUnderTest)
		expectedMessage string
	}{
		{name: "沒指定合約標的", queryDto: kcandle.KCandleQueryDto{StartTime: settledAt(0), EndTime: settledAt(8)},
			arrange: func(fundingRateUseCaseUnderTest) {}, expectedMessage: "必須指定交易標的"},
		{name: "區間裡超過上限", queryDto: kcandle.KCandleQueryDto{Symbol: "BTCUSDT", StartTime: settledAt(0), EndTime: settledAt(8)},
			arrange: func(underTest fundingRateUseCaseUnderTest) {
				underTest.settlementRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(make([]ContractFundingRateSettlement, 4), nil)
			}, expectedMessage: "單次最多 3 筆"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newFundingRateUseCaseUnderTest(t)
			testCase.arrange(underTest)

			_, findError := underTest.useCase.GetSettlementsInRange(t.Context(), testCase.queryDto)

			assert.ErrorIs(t, findError, ErrContractFundingRateSettlementValidation)
			assert.ErrorContains(t, findError, testCase.expectedMessage)
		})
	}
}

func TestFundingRateSettlementsPassAStorageFailureOn(t *testing.T) {
	underTest := newFundingRateUseCaseUnderTest(t)
	underTest.settlementRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, errors.New("storage unreachable"))

	_, findError := underTest.useCase.GetSettlementsInRange(t.Context(), kcandle.KCandleQueryDto{
		Symbol: "BTCUSDT", StartTime: settledAt(0), EndTime: settledAt(8),
	})

	assert.ErrorContains(t, findError, "storage unreachable")
	assert.NotErrorIs(t, findError, ErrContractFundingRateSettlementValidation)
}

func TestContractFundingRateUseCaseCatchesContractsUpThroughToStorage(t *testing.T) {
	roundTime := time.Date(2026, 9, 23, 9, 30, 0, 0, time.UTC)
	settlement := ContractFundingRateSettlementVo{
		Symbol:         "BTCUSDT",
		SettlementTime: time.Date(2026, 9, 23, 8, 0, 0, 0, time.UTC),
		FundingRate:    decimal.RequireFromString("0.0001"),
		MarkPrice:      decimal.NewNullDecimal(decimal.RequireFromString("87000")),
	}
	testCases := []struct {
		name string
		act  func(fundingRateUseCase *ContractFundingRateUseCase) (int, error)
	}{
		{name: "名單上每一檔", act: func(fundingRateUseCase *ContractFundingRateUseCase) (int, error) {
			report, roundError := fundingRateUseCase.RunRound(t.Context())
			if roundError != nil {
				return 0, roundError
			}
			require.Len(t, report.SymbolReports, 1)

			return report.SymbolReports[0].StoredCount, nil
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			mockController := gomock.NewController(t)
			settlementRepository := NewMockContractFundingRateSettlementRepository(mockController)
			symbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(t)
			fundingRateProxy := NewMockContractFundingRateProxy(mockController)
			now := func() time.Time { return roundTime }
			watched := tradingsymbol.ContractTradingSymbol{Symbol: "BTCUSDT", IsWatched: true}
			symbolRepository.EXPECT().FindWatched(mock.Anything).Return([]tradingsymbol.ContractTradingSymbol{watched}, nil).Maybe()
			symbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").Return(watched, true, nil).Maybe()
			settlementRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT").
				Return(ContractFundingRateSettlement{}, false, nil)
			fundingRateProxy.EXPECT().FetchFundingRateSettlements(gomock.Any(), "BTCUSDT", time.Time{}).
				Return([]ContractFundingRateSettlementVo{settlement}, nil)
			settlementRepository.EXPECT().SaveAllIfAbsent(gomock.Any(), gomock.Len(1)).Return(1, nil)
			fundingRateUseCase := NewContractFundingRateUseCase(
				settlementRepository, symbolRepository, fundingRateProxy, now, 1000)

			storedCount, actError := testCase.act(fundingRateUseCase)

			require.NoError(t, actError)
			assert.Equal(t, 1, storedCount)
		})
	}
}
