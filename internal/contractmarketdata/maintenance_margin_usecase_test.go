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

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

var ladderConfirmedAt = time.Date(2026, 9, 23, 0, 0, 0, 0, time.UTC)

var errStorageUnreachable = errors.New("storage unreachable")

func ladderTier(tier int, floor string, cap string, rate string) ContractMaintenanceMarginTierVo {
	return ContractMaintenanceMarginTierVo{
		Tier: tier, NotionalFloor: decimal.RequireFromString(floor), NotionalCap: decimal.RequireFromString(cap),
		MaintenanceMarginRate: decimal.RequireFromString(rate), MaintenanceAmount: decimal.Zero, MaximumLeverage: 50,
	}
}

type marginTierUseCaseUnderTest struct {
	useCase          *ContractMaintenanceMarginTierUseCase
	tierRepository   *MockContractMaintenanceMarginTierRepository
	symbolRepository *tradingsymbol.MockContractTradingSymbolRepository
	tierProxy        *MockContractMaintenanceMarginTierProxy
}

func newMarginTierUseCaseUnderTest(t *testing.T) marginTierUseCaseUnderTest {
	t.Helper()

	mockController := gomock.NewController(t)
	tierRepository := NewMockContractMaintenanceMarginTierRepository(mockController)
	symbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(t)
	tierProxy := NewMockContractMaintenanceMarginTierProxy(mockController)
	now := func() time.Time { return ladderConfirmedAt }

	return marginTierUseCaseUnderTest{
		useCase:          NewContractMaintenanceMarginTierUseCase(tierRepository, symbolRepository, tierProxy, now),
		tierRepository:   tierRepository,
		symbolRepository: symbolRepository,
		tierProxy:        tierProxy,
	}
}

func (underTest marginTierUseCaseUnderTest) registered(symbols ...string) {
	registeredSymbols := make([]tradingsymbol.ContractTradingSymbol, 0, len(symbols))
	for _, symbol := range symbols {
		registeredSymbols = append(registeredSymbols, tradingsymbol.ContractTradingSymbol{Symbol: symbol})
	}
	underTest.symbolRepository.EXPECT().FindAll(mock.Anything).Return(registeredSymbols, nil).Once()
}

func TestMaintenanceMarginRefreshReplacesTheLadderOfEveryRegisteredContractReported(t *testing.T) {
	underTest := newMarginTierUseCaseUnderTest(t)
	underTest.tierProxy.EXPECT().FetchMaintenanceMarginLadders(gomock.Any()).Return(
		[]ContractMaintenanceMarginLadderVo{
			{Symbol: "BTCUSDT", Tiers: []ContractMaintenanceMarginTierVo{
				ladderTier(1, "0", "50000", "0.004"), ladderTier(2, "50000", "250000", "0.005")}},
			{Symbol: "ETHUSDT", Tiers: []ContractMaintenanceMarginTierVo{ladderTier(1, "0", "10000", "0.0065")}},
			{Symbol: "1000PEPEUSDT", Tiers: []ContractMaintenanceMarginTierVo{ladderTier(1, "0", "5000", "0.01")}},
		}, nil)
	// OMGUSDT is registered but not reported: it is not named, so it keeps its ladder.
	underTest.registered("BTCUSDT", "ETHUSDT", "OMGUSDT")
	underTest.tierRepository.EXPECT().ReplaceLadders(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ any, laddersBySymbol map[string][]ContractMaintenanceMarginTier) error {
			require.Len(t, laddersBySymbol, 2)
			require.Len(t, laddersBySymbol["BTCUSDT"], 2)
			assert.Equal(t, 2, laddersBySymbol["BTCUSDT"][1].Tier)
			assert.Equal(t, ladderConfirmedAt, laddersBySymbol["BTCUSDT"][1].ConfirmedAt)
			assert.True(t, decimal.RequireFromString("0.0065").Equal(laddersBySymbol["ETHUSDT"][0].MaintenanceMarginRate))
			assert.NotContains(t, laddersBySymbol, "OMGUSDT")
			assert.NotContains(t, laddersBySymbol, "1000PEPEUSDT")

			return nil
		})

	refreshReport, refreshError := underTest.useCase.RefreshLadders(t.Context())

	require.NoError(t, refreshError)
	assert.Equal(t, 2, refreshReport.RefreshedCount)
	assert.Empty(t, refreshReport.RefusedLadders)
}

func TestMaintenanceMarginRefreshKeepsOnlyTheContractWhoseLadderCannotBeOne(t *testing.T) {
	underTest := newMarginTierUseCaseUnderTest(t)
	underTest.tierProxy.EXPECT().FetchMaintenanceMarginLadders(gomock.Any()).Return(
		[]ContractMaintenanceMarginLadderVo{
			{Symbol: "BTCUSDT", Tiers: []ContractMaintenanceMarginTierVo{
				ladderTier(1, "0", "50000", "0.004"), ladderTier(2, "40000", "250000", "0.005")}},
			{Symbol: "ETHUSDT", Tiers: []ContractMaintenanceMarginTierVo{ladderTier(1, "0", "10000", "0.0065")}},
		}, nil)
	underTest.registered("BTCUSDT", "ETHUSDT")
	underTest.tierRepository.EXPECT().ReplaceLadders(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ any, laddersBySymbol map[string][]ContractMaintenanceMarginTier) error {
			assert.NotContains(t, laddersBySymbol, "BTCUSDT")
			assert.Contains(t, laddersBySymbol, "ETHUSDT")

			return nil
		})

	refreshReport, refreshError := underTest.useCase.RefreshLadders(t.Context())

	require.NoError(t, refreshError)
	assert.Equal(t, 1, refreshReport.RefreshedCount)
	require.Len(t, refreshReport.RefusedLadders, 1)
	assert.Equal(t, "BTCUSDT", refreshReport.RefusedLadders[0].Symbol)
	assert.Contains(t, refreshReport.RefusedLadders[0].Reason, "分級重疊")
}

func TestMaintenanceMarginRefreshWritesNothingWhenNoRegisteredContractIsReported(t *testing.T) {
	underTest := newMarginTierUseCaseUnderTest(t)
	underTest.tierProxy.EXPECT().FetchMaintenanceMarginLadders(gomock.Any()).Return(
		[]ContractMaintenanceMarginLadderVo{{Symbol: "ETHUSDT", Tiers: []ContractMaintenanceMarginTierVo{
			ladderTier(1, "0", "10000", "0.0065")}}}, nil)
	underTest.registered("BTCUSDT")

	refreshReport, refreshError := underTest.useCase.RefreshLadders(t.Context())

	require.NoError(t, refreshError)
	assert.Equal(t, 0, refreshReport.RefreshedCount)
}

func TestMaintenanceMarginRefreshChangesNothingWhenItCannotFinish(t *testing.T) {
	testCases := []struct {
		name          string
		arrange       func(underTest marginTierUseCaseUnderTest)
		expectedError error
	}{
		{name: "沒有帳戶金鑰", arrange: func(underTest marginTierUseCaseUnderTest) {
			underTest.tierProxy.EXPECT().FetchMaintenanceMarginLadders(gomock.Any()).
				Return(nil, ErrContractAccountCredentialsMissing)
		}, expectedError: ErrContractAccountCredentialsMissing},
		{name: "金鑰被拒", arrange: func(underTest marginTierUseCaseUnderTest) {
			underTest.tierProxy.EXPECT().FetchMaintenanceMarginLadders(gomock.Any()).
				Return(nil, ErrContractAccountCredentialsRefused)
		}, expectedError: ErrContractAccountCredentialsRefused},
		{name: "來源不答話", arrange: func(underTest marginTierUseCaseUnderTest) {
			underTest.tierProxy.EXPECT().FetchMaintenanceMarginLadders(gomock.Any()).
				Return(nil, errors.New("venue unreachable"))
		}, expectedError: tradingsymbol.ErrMarketDataSourceUnavailable},
		{name: "讀不到認得哪些合約", arrange: func(underTest marginTierUseCaseUnderTest) {
			underTest.tierProxy.EXPECT().FetchMaintenanceMarginLadders(gomock.Any()).Return(nil, nil)
			underTest.symbolRepository.EXPECT().FindAll(mock.Anything).Return(nil, errStorageUnreachable).Once()
		}, expectedError: errStorageUnreachable},
		{name: "存不進去", arrange: func(underTest marginTierUseCaseUnderTest) {
			underTest.tierProxy.EXPECT().FetchMaintenanceMarginLadders(gomock.Any()).Return(
				[]ContractMaintenanceMarginLadderVo{{Symbol: "BTCUSDT", Tiers: []ContractMaintenanceMarginTierVo{
					ladderTier(1, "0", "50000", "0.004")}}}, nil)
			underTest.registered("BTCUSDT")
			underTest.tierRepository.EXPECT().ReplaceLadders(gomock.Any(), gomock.Any()).Return(errStorageUnreachable)
		}, expectedError: errStorageUnreachable},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newMarginTierUseCaseUnderTest(t)
			testCase.arrange(underTest)

			refreshReport, refreshError := underTest.useCase.RefreshLadders(t.Context())

			assert.ErrorIs(t, refreshError, testCase.expectedError)
			assert.Equal(t, 0, refreshReport.RefreshedCount)
		})
	}
}

func TestMaintenanceMarginTiersReadBack(t *testing.T) {
	underTest := newMarginTierUseCaseUnderTest(t)
	underTest.tierRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").Return(
		[]ContractMaintenanceMarginTier{
			{Symbol: "BTCUSDT", Tier: 1, NotionalCap: decimal.RequireFromString("50000"), ConfirmedAt: ladderConfirmedAt},
			{Symbol: "BTCUSDT", Tier: 2, NotionalCap: decimal.RequireFromString("250000"), ConfirmedAt: ladderConfirmedAt},
		}, nil)

	tiers, findError := underTest.useCase.GetTiers(t.Context(), " btcusdt ")

	require.NoError(t, findError)
	require.Len(t, tiers, 2)
	assert.Equal(t, 1, tiers[0].Tier)
	assert.Equal(t, 2, tiers[1].Tier)
	assert.Equal(t, ladderConfirmedAt, tiers[1].ConfirmedAt)
}

func TestMaintenanceMarginTiersRefuseAQueryWithoutAContract(t *testing.T) {
	underTest := newMarginTierUseCaseUnderTest(t)

	_, findError := underTest.useCase.GetTiers(t.Context(), " ")

	assert.ErrorIs(t, findError, ErrContractMaintenanceMarginTierValidation)
	assert.ErrorContains(t, findError, "必須指定交易標的")
}

func TestMaintenanceMarginTiersPassAStorageFailureOn(t *testing.T) {
	underTest := newMarginTierUseCaseUnderTest(t)
	underTest.tierRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").Return(nil, errStorageUnreachable)

	_, findError := underTest.useCase.GetTiers(t.Context(), "BTCUSDT")

	assert.ErrorIs(t, findError, errStorageUnreachable)
}
