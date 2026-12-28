package contractmarketdata

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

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

	settlementRepository := NewMockContractFundingRateSettlementRepository(t)
	symbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(t)
	fundingRateProxy := NewMockContractFundingRateProxy(t)
	now := func() time.Time { return fundingRoundTime }

	return fundingRateUseCaseUnderTest{
		useCase: NewContractFundingRateUseCase(
			settlementRepository, symbolRepository, fundingRateProxy, now, 3),
		settlementRepository: settlementRepository,
		symbolRepository:     symbolRepository,
		fundingRateProxy:     fundingRateProxy,
	}
}

func (f fundingRateUseCaseUnderTest) watching(symbols ...string) {
	watchedSymbols := make([]tradingsymbol.ContractTradingSymbol, 0, len(symbols))
	for _, symbol := range symbols {
		watchedSymbols = append(watchedSymbols, tradingsymbol.ContractTradingSymbol{Symbol: symbol, IsWatched: true})
	}
	f.symbolRepository.EXPECT().ListWatched(mock.Anything).Return(watchedSymbols, nil).Once()
}

func (f fundingRateUseCaseUnderTest) latestHeld(symbol string, settlementTime time.Time) {
	f.settlementRepository.EXPECT().FindLatest(mock.Anything, symbol).Return(
		ContractFundingRateSettlement{Symbol: symbol, SettlementTime: settlementTime}, true, nil).Once()
}

func (f fundingRateUseCaseUnderTest) nothingHeld(symbol string) {
	f.settlementRepository.EXPECT().FindLatest(mock.Anything, symbol).Return(
		ContractFundingRateSettlement{}, false, nil).Once()
}

func TestContractFundingRateUseCase_FundingRateRoundAsksOnlyForWhatCameAfterTheLastHeldSettlement(t *testing.T) {
	underTest := newFundingRateUseCaseUnderTest(t)
	underTest.watching("BTCUSDT")
	underTest.latestHeld("BTCUSDT", settledAt(0))
	underTest.fundingRateProxy.EXPECT().FetchFundingRateSettlements(mock.Anything, "BTCUSDT", settledAt(0)).
		Return([]ContractFundingRateSettlementVo{venueSettlement("BTCUSDT", settledAt(8), "87000")}, nil).Once()
	underTest.settlementRepository.EXPECT().SaveAllIfAbsent(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, settlements []ContractFundingRateSettlement) (int, error) {
			require.Len(t, settlements, 1)
			assert.Equal(t, settledAt(8), settlements[0].SettlementTime)

			return 1, nil
		}).Once()

	report, err := underTest.useCase.RunRound(t.Context())

	require.NoError(t, err)
	require.Len(t, report.SymbolReports, 1)
	assert.Equal(t, "BTCUSDT", report.SymbolReports[0].Symbol)
	assert.Equal(t, 1, report.SymbolReports[0].StoredCount)
	assert.Empty(t, report.SymbolReports[0].FetchFailureReason)
}

func TestContractFundingRateUseCase_FundingRateRoundAsksFromTheFirstSettlementWhenNothingIsHeld(t *testing.T) {
	underTest := newFundingRateUseCaseUnderTest(t)
	underTest.watching("BTCUSDT")
	underTest.nothingHeld("BTCUSDT")
	underTest.fundingRateProxy.EXPECT().FetchFundingRateSettlements(mock.Anything, "BTCUSDT", time.Time{}).
		Return(nil, nil).Once()
	underTest.settlementRepository.EXPECT().SaveAllIfAbsent(mock.Anything, mock.MatchedBy(func(contractFundingRateSettlements []ContractFundingRateSettlement) bool {
		return len(contractFundingRateSettlements) == 0
	})).Return(0, nil).Once()

	report, err := underTest.useCase.RunRound(t.Context())

	require.NoError(t, err)
	assert.Equal(t, 0, report.SymbolReports[0].StoredCount)
	assert.Empty(t, report.SymbolReports[0].FetchFailureReason)
	assert.Equal(t, 0, report.SymbolReports[0].SkippedCount)
}

func TestContractFundingRateUseCase_FundingRateRoundSkipsTheSettlementThatBreaksARuleAndStoresTheRest(t *testing.T) {
	underTest := newFundingRateUseCaseUnderTest(t)
	underTest.watching("BTCUSDT")
	underTest.latestHeld("BTCUSDT", settledAt(0))
	underTest.fundingRateProxy.EXPECT().FetchFundingRateSettlements(mock.Anything, mock.Anything, mock.Anything).
		Return([]ContractFundingRateSettlementVo{
			venueSettlement("BTCUSDT", settledAt(4), "0"),
			venueSettlement("BTCUSDT", settledAt(8), "87000"),
		}, nil).Once()
	underTest.settlementRepository.EXPECT().SaveAllIfAbsent(mock.Anything, mock.MatchedBy(func(contractFundingRateSettlements []ContractFundingRateSettlement) bool {
		return len(contractFundingRateSettlements) == 1
	})).Return(1, nil).Once()

	report, err := underTest.useCase.RunRound(t.Context())

	require.NoError(t, err)
	symbolReport := report.SymbolReports[0]
	assert.Equal(t, 1, symbolReport.StoredCount)
	assert.Equal(t, 1, symbolReport.SkippedCount)
	require.Len(t, symbolReport.SkippedRecords, 1)
	assert.Equal(t, settledAt(4), symbolReport.SkippedRecords[0].RecordTime)
	assert.Contains(t, symbolReport.SkippedRecords[0].Reason, "結算當下的標記價格必須大於零")
}

func TestContractFundingRateUseCase_FundingRateRoundLeavesOneContractsFailureToItself(t *testing.T) {
	underTest := newFundingRateUseCaseUnderTest(t)
	underTest.watching("BTCUSDT", "ETHUSDT")
	underTest.latestHeld("BTCUSDT", settledAt(0))
	underTest.latestHeld("ETHUSDT", settledAt(0))
	underTest.fundingRateProxy.EXPECT().FetchFundingRateSettlements(mock.Anything, "BTCUSDT", mock.Anything).
		Return(nil, errors.New("venue unreachable")).Once()
	underTest.fundingRateProxy.EXPECT().FetchFundingRateSettlements(mock.Anything, "ETHUSDT", mock.Anything).
		Return([]ContractFundingRateSettlementVo{venueSettlement("ETHUSDT", settledAt(8), "3000")}, nil).Once()
	underTest.settlementRepository.EXPECT().SaveAllIfAbsent(mock.Anything, mock.MatchedBy(func(contractFundingRateSettlements []ContractFundingRateSettlement) bool {
		return len(contractFundingRateSettlements) == 1
	})).Return(1, nil).Once()

	report, err := underTest.useCase.RunRound(t.Context())

	require.NoError(t, err)
	require.Len(t, report.SymbolReports, 2)
	assert.Equal(t, "BTCUSDT", report.SymbolReports[0].Symbol)
	assert.Contains(t, report.SymbolReports[0].FetchFailureReason, "venue unreachable")
	assert.Equal(t, 0, report.SymbolReports[0].StoredCount)
	assert.Equal(t, 1, report.SymbolReports[1].StoredCount)
	assert.Empty(t, report.SymbolReports[1].FetchFailureReason)
}

func TestContractFundingRateUseCase_FundingRateRoundReportsStorageFailingForThatContract(t *testing.T) {
	testCases := []struct {
		name    string
		arrange func(underTest fundingRateUseCaseUnderTest)
	}{
		{name: "讀不到上一次存到哪", arrange: func(underTest fundingRateUseCaseUnderTest) {
			underTest.settlementRepository.EXPECT().FindLatest(mock.Anything, "BTCUSDT").
				Return(ContractFundingRateSettlement{}, false, errors.New("storage unreachable")).Once()
		}},
		{name: "存不進去", arrange: func(underTest fundingRateUseCaseUnderTest) {
			underTest.latestHeld("BTCUSDT", settledAt(0))
			underTest.fundingRateProxy.EXPECT().FetchFundingRateSettlements(mock.Anything, mock.Anything, mock.Anything).
				Return([]ContractFundingRateSettlementVo{venueSettlement("BTCUSDT", settledAt(8), "1")}, nil).Once()
			underTest.settlementRepository.EXPECT().SaveAllIfAbsent(mock.Anything, mock.Anything).
				Return(0, errors.New("storage unreachable")).Once()
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newFundingRateUseCaseUnderTest(t)
			underTest.watching("BTCUSDT")
			testCase.arrange(underTest)

			report, err := underTest.useCase.RunRound(t.Context())

			require.NoError(t, err)
			assert.Contains(t, report.SymbolReports[0].FetchFailureReason, "storage unreachable")
			assert.Equal(t, 0, report.SymbolReports[0].StoredCount)
		})
	}
}

func TestContractFundingRateUseCase_FundingRateRoundAsksNothingOfAnEmptyWatchlist(t *testing.T) {
	underTest := newFundingRateUseCaseUnderTest(t)
	underTest.watching()

	report, err := underTest.useCase.RunRound(t.Context())

	require.NoError(t, err)
	assert.Empty(t, report.SymbolReports)
}

func TestContractFundingRateUseCase_FundingRateRoundDoesNotRunWhenTheWatchlistCannotBeRead(t *testing.T) {
	underTest := newFundingRateUseCaseUnderTest(t)
	underTest.symbolRepository.EXPECT().ListWatched(mock.Anything).Return(nil, errors.New("storage unreachable")).Once()

	_, err := underTest.useCase.RunRound(t.Context())

	assert.ErrorContains(t, err, "storage unreachable")
}

func TestContractFundingRateUseCase_FundingRateRoundForOneContractCatchesUpARegisteredOne(t *testing.T) {
	underTest := newFundingRateUseCaseUnderTest(t)
	underTest.symbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").
		Return(tradingsymbol.ContractTradingSymbol{Symbol: "BTCUSDT", IsWatched: true}, true, nil).Once()
	underTest.nothingHeld("BTCUSDT")
	underTest.fundingRateProxy.EXPECT().FetchFundingRateSettlements(mock.Anything, "BTCUSDT", time.Time{}).
		Return([]ContractFundingRateSettlementVo{venueSettlement("BTCUSDT", settledAt(8), "1")}, nil).Once()
	underTest.settlementRepository.EXPECT().SaveAllIfAbsent(mock.Anything, mock.MatchedBy(func(contractFundingRateSettlements []ContractFundingRateSettlement) bool {
		return len(contractFundingRateSettlements) == 1
	})).Return(1, nil).Once()

	symbolReport, err := underTest.useCase.RunRoundFor(t.Context(), " btcusdt ")

	require.NoError(t, err)
	assert.Equal(t, "BTCUSDT", symbolReport.Symbol)
	assert.Equal(t, 1, symbolReport.StoredCount)
}

func TestContractFundingRateUseCase_FundingRateRoundForOneContractRefusesWhatItCannotReach(t *testing.T) {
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

			_, err := underTest.useCase.RunRoundFor(t.Context(), testCase.symbol)

			assert.ErrorIs(t, err, testCase.expectedError)
		})
	}
}

func TestContractFundingRateUseCase_FundingRateRoundForOneContractPassesAStorageFailureOn(t *testing.T) {
	underTest := newFundingRateUseCaseUnderTest(t)
	underTest.symbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").
		Return(tradingsymbol.ContractTradingSymbol{}, false, errors.New("storage unreachable")).Once()

	_, err := underTest.useCase.RunRoundFor(t.Context(), "BTCUSDT")

	assert.ErrorContains(t, err, "storage unreachable")
}

func TestContractFundingRateUseCase_SettlementsReadBackEarliestFirst(t *testing.T) {
	underTest := newFundingRateUseCaseUnderTest(t)
	underTest.settlementRepository.EXPECT().ListInRange(mock.Anything, mock.Anything, 4).Return(
		[]ContractFundingRateSettlement{
			{Symbol: "BTCUSDT", SettlementTime: settledAt(0), FundingRate: decimal.RequireFromString("0.0001")},
			{Symbol: "BTCUSDT", SettlementTime: settledAt(8), FundingRate: decimal.RequireFromString("-0.0002")},
		}, nil).Once()

	settlements, err := underTest.useCase.ListSettlementsInRange(t.Context(), kcandle.KCandleQueryDto{
		Symbol: "BTCUSDT", StartTime: settledAt(0), EndTime: settledAt(8),
	})

	require.NoError(t, err)
	require.Len(t, settlements, 2)
	assert.Equal(t, settledAt(0), settlements[0].SettlementTime)
	assert.True(t, decimal.RequireFromString("-0.0002").Equal(settlements[1].FundingRate))
}

func TestContractFundingRateUseCase_SettlementsRefuseAQueryTheyCannotAnswer(t *testing.T) {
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
				underTest.settlementRepository.EXPECT().ListInRange(mock.Anything, mock.Anything, mock.Anything).
					Return(make([]ContractFundingRateSettlement, 4), nil).Once()
			}, expectedMessage: "單次最多 3 筆"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newFundingRateUseCaseUnderTest(t)
			testCase.arrange(underTest)

			_, err := underTest.useCase.ListSettlementsInRange(t.Context(), testCase.queryDto)

			assert.ErrorIs(t, err, ErrContractFundingRateSettlementValidation)
			assert.ErrorContains(t, err, testCase.expectedMessage)
		})
	}
}

func TestContractFundingRateUseCase_SettlementsPassAStorageFailureOn(t *testing.T) {
	underTest := newFundingRateUseCaseUnderTest(t)
	underTest.settlementRepository.EXPECT().ListInRange(mock.Anything, mock.Anything, mock.Anything).
		Return(nil, errors.New("storage unreachable")).Once()

	_, err := underTest.useCase.ListSettlementsInRange(t.Context(), kcandle.KCandleQueryDto{
		Symbol: "BTCUSDT", StartTime: settledAt(0), EndTime: settledAt(8),
	})

	assert.ErrorContains(t, err, "storage unreachable")
	assert.NotErrorIs(t, err, ErrContractFundingRateSettlementValidation)
}

func TestContractFundingRateUseCase_CatchesContractsUpThroughToStorage(t *testing.T) {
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
			report, err := fundingRateUseCase.RunRound(t.Context())
			if err != nil {
				return 0, err
			}
			require.Len(t, report.SymbolReports, 1)

			return report.SymbolReports[0].StoredCount, nil
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			settlementRepository := NewMockContractFundingRateSettlementRepository(t)
			symbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(t)
			fundingRateProxy := NewMockContractFundingRateProxy(t)
			now := func() time.Time { return roundTime }
			watched := tradingsymbol.ContractTradingSymbol{Symbol: "BTCUSDT", IsWatched: true}
			symbolRepository.EXPECT().ListWatched(mock.Anything).Return([]tradingsymbol.ContractTradingSymbol{watched}, nil).Maybe()
			symbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").Return(watched, true, nil).Maybe()
			settlementRepository.EXPECT().FindLatest(mock.Anything, "BTCUSDT").
				Return(ContractFundingRateSettlement{}, false, nil).Once()
			fundingRateProxy.EXPECT().FetchFundingRateSettlements(mock.Anything, "BTCUSDT", time.Time{}).
				Return([]ContractFundingRateSettlementVo{settlement}, nil).Once()
			settlementRepository.EXPECT().SaveAllIfAbsent(mock.Anything, mock.MatchedBy(func(contractFundingRateSettlements []ContractFundingRateSettlement) bool {
				return len(contractFundingRateSettlements) == 1
			})).Return(1, nil).Once()
			fundingRateUseCase := NewContractFundingRateUseCase(
				settlementRepository, symbolRepository, fundingRateProxy, now, 1000)

			storedCount, err := testCase.act(fundingRateUseCase)

			require.NoError(t, err)
			assert.Equal(t, 1, storedCount)
		})
	}
}
