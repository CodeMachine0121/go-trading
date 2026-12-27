package tradingsymbol

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

type contractSymbolUnderTest struct {
	useCase            *ContractTradingSymbolUseCase
	symbolRepository   *MockContractTradingSymbolRepository
	candleSymbolLister *MockContractKCandleSymbolLister
	lookupProxy        *MockContractSymbolLookupProxy
}

func newContractSymbolUnderTest(t *testing.T) contractSymbolUnderTest {
	t.Helper()

	symbolRepository := NewMockContractTradingSymbolRepository(t)
	candleSymbolLister := NewMockContractKCandleSymbolLister(t)
	lookupProxy := NewMockContractSymbolLookupProxy(t)
	now := func() time.Time { return specificationConfirmedAt }

	return contractSymbolUnderTest{
		useCase: NewContractTradingSymbolUseCase(
			symbolRepository, candleSymbolLister, lookupProxy, now),
		symbolRepository:   symbolRepository,
		candleSymbolLister: candleSymbolLister,
		lookupProxy:        lookupProxy,
	}
}

func TestContractTradingSymbolUseCaseListsRegisteredSymbolsSortedByName(t *testing.T) {
	underTest := newContractSymbolUnderTest(t)
	underTest.symbolRepository.EXPECT().FindAll(mock.Anything).Return(
		[]ContractTradingSymbol{
			{Symbol: "ETHUSDT", IsWatched: false},
			{Symbol: "BTCUSDT", IsWatched: true},
			{Symbol: "1000PEPEUSDT", IsWatched: false},
		}, nil).Once()

	contractSymbols, listError := underTest.useCase.ListContractTradingSymbols(t.Context())

	require.NoError(t, listError)
	require.Len(t, contractSymbols, 3)
	assert.Equal(t, "1000PEPEUSDT", contractSymbols[0].Symbol)
	assert.False(t, contractSymbols[0].IsWatched)
	assert.Nil(t, contractSymbols[0].TradingSpecification)
	assert.Equal(t, "BTCUSDT", contractSymbols[1].Symbol)
	assert.True(t, contractSymbols[1].IsWatched)
	assert.Equal(t, "ETHUSDT", contractSymbols[2].Symbol)
	assert.False(t, contractSymbols[2].IsWatched)
}

func TestContractTradingSymbolUseCaseAddsAListedContract(t *testing.T) {
	underTest := newContractSymbolUnderTest(t)
	underTest.lookupProxy.EXPECT().LookUpSymbol(mock.Anything, "1000PEPEUSDT").
		Return(ContractSymbolListingVo{IsListed: true}, nil).Once()
	underTest.symbolRepository.EXPECT().Save(mock.Anything, ContractTradingSymbol{
		Symbol: "1000PEPEUSDT", IsWatched: true,
	}).Return(nil).Once()

	addError := underTest.useCase.AddToWatchlist(t.Context(), "1000PEPEUSDT")

	assert.NoError(t, addError)
}

func TestContractTradingSymbolUseCaseRefusesAContractTheVenueDoesNotList(t *testing.T) {
	underTest := newContractSymbolUnderTest(t)
	underTest.lookupProxy.EXPECT().LookUpSymbol(mock.Anything, "NOSUCHPAIR").
		Return(ContractSymbolListingVo{}, nil).Once()

	addError := underTest.useCase.AddToWatchlist(t.Context(), "NOSUCHPAIR")

	assert.ErrorIs(t, addError, ErrTradingSymbolNotInMarket)
}

func TestContractTradingSymbolUseCaseAddsNothingWhenTheVenueCannotBeReached(t *testing.T) {
	underTest := newContractSymbolUnderTest(t)
	underTest.lookupProxy.EXPECT().LookUpSymbol(mock.Anything, "BTCUSDT").
		Return(ContractSymbolListingVo{}, errContractVenueUnreachable).Once()

	addError := underTest.useCase.AddToWatchlist(t.Context(), "BTCUSDT")

	assert.ErrorIs(t, addError, ErrMarketDataSourceUnavailable)
}

func TestContractTradingSymbolUseCaseRefusesANameItCannotRead(t *testing.T) {
	underTest := newContractSymbolUnderTest(t)

	addError := underTest.useCase.AddToWatchlist(t.Context(), "   ")
	removeError := underTest.useCase.RemoveFromWatchlist(t.Context(), "   ")

	assert.ErrorIs(t, addError, ErrWatchlistEntryValidation)
	assert.ErrorIs(t, removeError, ErrWatchlistEntryValidation)
}

func TestContractTradingSymbolUseCaseStopsFollowingWithoutForgettingTheContract(t *testing.T) {
	underTest := newContractSymbolUnderTest(t)
	underTest.symbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").Return(
		ContractTradingSymbol{Symbol: "BTCUSDT", IsWatched: true}, true, nil).Once()
	underTest.symbolRepository.EXPECT().Save(mock.Anything, ContractTradingSymbol{
		Symbol: "BTCUSDT", IsWatched: false,
	}).Return(nil).Once()

	removeError := underTest.useCase.RemoveFromWatchlist(t.Context(), "BTCUSDT")

	assert.NoError(t, removeError)
}

func TestContractTradingSymbolUseCaseTreatsRemovingWhatIsNotFollowedAsDone(t *testing.T) {
	underTest := newContractSymbolUnderTest(t)
	underTest.symbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").Return(
		ContractTradingSymbol{}, false, nil).Once()
	underTest.symbolRepository.EXPECT().FindBySymbol(mock.Anything, "ETHUSDT").Return(
		ContractTradingSymbol{Symbol: "ETHUSDT", IsWatched: false}, true, nil).Once()

	unregisteredError := underTest.useCase.RemoveFromWatchlist(t.Context(), "BTCUSDT")
	alreadyStoppedError := underTest.useCase.RemoveFromWatchlist(t.Context(), "ETHUSDT")

	assert.NoError(t, unregisteredError)
	assert.NoError(t, alreadyStoppedError)
}

func TestContractTradingSymbolUseCasePassesStorageFailuresOn(t *testing.T) {
	underTest := newContractSymbolUnderTest(t)
	underTest.symbolRepository.EXPECT().FindAll(mock.Anything).Return(nil, errContractVenueUnreachable).Once()
	underTest.symbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").
		Return(ContractTradingSymbol{}, false, errContractVenueUnreachable).Once()

	_, listError := underTest.useCase.ListContractTradingSymbols(t.Context())
	removeError := underTest.useCase.RemoveFromWatchlist(t.Context(), "BTCUSDT")

	assert.ErrorIs(t, listError, errContractVenueUnreachable)
	assert.ErrorIs(t, removeError, errContractVenueUnreachable)
}

func TestContractTradingSymbolUseCaseBackfillsHeldSymbolsIdempotently(t *testing.T) {
	t.Run("registers unregistered contracts holding candles as unwatched", func(t *testing.T) {
		underTest := newContractSymbolUnderTest(t)
		underTest.symbolRepository.EXPECT().FindAll(mock.Anything).Return(
			[]ContractTradingSymbol{{Symbol: "BTCUSDT", IsWatched: true}}, nil).Once()
		underTest.candleSymbolLister.EXPECT().FindDistinctSymbols(mock.Anything).Return(
			[]string{"BTCUSDT", "ETHUSDT", "1000PEPEUSDT"}, nil).Once()
		underTest.symbolRepository.EXPECT().RegisterAll(mock.Anything, []ContractTradingSymbol{
			{Symbol: "ETHUSDT", IsWatched: false},
			{Symbol: "1000PEPEUSDT", IsWatched: false},
		}).Return(nil).Once()

		registered, err := underTest.useCase.RegisterHeldContractTradingSymbols(t.Context())

		require.NoError(t, err)
		assert.Equal(t, []string{"1000PEPEUSDT", "ETHUSDT"}, registered)
	})

	t.Run("does nothing when every held contract is already registered", func(t *testing.T) {
		underTest := newContractSymbolUnderTest(t)
		underTest.symbolRepository.EXPECT().FindAll(mock.Anything).Return(
			[]ContractTradingSymbol{{Symbol: "BTCUSDT", IsWatched: true}}, nil).Once()
		underTest.candleSymbolLister.EXPECT().FindDistinctSymbols(mock.Anything).Return(
			[]string{"BTCUSDT"}, nil).Once()

		registered, err := underTest.useCase.RegisterHeldContractTradingSymbols(t.Context())

		require.NoError(t, err)
		assert.Empty(t, registered)
	})

	t.Run("propagates storage failures", func(t *testing.T) {
		underTest := newContractSymbolUnderTest(t)
		underTest.symbolRepository.EXPECT().FindAll(mock.Anything).Return([]ContractTradingSymbol{}, nil).Once()
		underTest.candleSymbolLister.EXPECT().FindDistinctSymbols(mock.Anything).Return(nil, errContractVenueUnreachable).Once()

		_, err := underTest.useCase.RegisterHeldContractTradingSymbols(t.Context())

		assert.ErrorIs(t, err, errContractVenueUnreachable)
	})
}

var specificationConfirmedAt = time.Date(2026, 9, 23, 0, 0, 0, 0, time.UTC)

var (
	errContractSymbolStorageUnreachable = errors.New("storage unreachable")
	errContractVenueUnreachable         = errors.New("market source unreachable")
)

func intervalOf(hours int) *int {
	return &hours
}

func reportedSpecificationOf(symbol string, tickSize string, fundingIntervalHours *int) ContractTradingSpecificationVo {
	return ContractTradingSpecificationVo{
		Symbol:                symbol,
		TickSize:              decimal.RequireFromString(tickSize),
		QuantityStep:          decimal.RequireFromString("0.001"),
		MinimumQuantity:       decimal.RequireFromString("0.001"),
		MinimumNotional:       decimal.RequireFromString("50"),
		MaintenanceMarginRate: decimal.RequireFromString("0.025"),
		LiquidationFeeRate:    decimal.RequireFromString("0.0125"),
		FundingIntervalHours:  fundingIntervalHours,
	}
}

func TestContractTradingSymbolUseCaseRecordsTheSpecificationWhenAddingAContract(t *testing.T) {
	underTest := newContractSymbolUnderTest(t)
	underTest.lookupProxy.EXPECT().LookUpSymbol(mock.Anything, "BTCUSDT").Return(ContractSymbolListingVo{
		IsListed: true, Specification: reportedSpecificationOf("BTCUSDT", "0.1", nil),
	}, nil).Once()
	underTest.symbolRepository.EXPECT().Save(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, saved ContractTradingSymbol) error {
			assert.Equal(t, "BTCUSDT", saved.Symbol)
			assert.True(t, saved.IsWatched)
			assert.True(t, decimal.RequireFromString("0.1").Equal(saved.TickSize.Decimal))
			assert.True(t, decimal.RequireFromString("0.001").Equal(saved.QuantityStep.Decimal))
			assert.True(t, decimal.RequireFromString("50").Equal(saved.MinimumNotional.Decimal))
			require.NotNil(t, saved.FundingIntervalHours)
			assert.Equal(t, 8, *saved.FundingIntervalHours)
			require.NotNil(t, saved.SpecificationUpdatedAt)
			assert.Equal(t, specificationConfirmedAt, *saved.SpecificationUpdatedAt)

			return nil
		}).Once()

	addError := underTest.useCase.AddToWatchlist(t.Context(), "BTCUSDT")

	assert.NoError(t, addError)
}

func TestContractTradingSymbolUseCaseRefreshesEveryKnownContractTheVenueStillLists(t *testing.T) {
	underTest := newContractSymbolUnderTest(t)
	underTest.symbolRepository.EXPECT().FindAll(mock.Anything).Return([]ContractTradingSymbol{
		{Symbol: "BTCUSDT", IsWatched: true, TickSize: decimal.NewNullDecimal(decimal.RequireFromString("0.1"))},
		{Symbol: "ETHUSDT", IsWatched: false},
		{Symbol: "OMGUSDT", IsWatched: false},
	}, nil).Once()
	underTest.lookupProxy.EXPECT().FetchTradingSpecifications(mock.Anything).Return(
		[]ContractTradingSpecificationVo{
			reportedSpecificationOf("BTCUSDT", "0.01", nil),
			reportedSpecificationOf("ETHUSDT", "0.01", intervalOf(4)),
			reportedSpecificationOf("NOTREGISTEREDUSDT", "0.01", nil),
		}, nil).Once()
	underTest.symbolRepository.EXPECT().SaveTradingSpecifications(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, refreshed []ContractTradingSymbol) error {
			require.Len(t, refreshed, 2)
			assert.Equal(t, "BTCUSDT", refreshed[0].Symbol)
			assert.True(t, refreshed[0].IsWatched)
			assert.True(t, decimal.RequireFromString("0.01").Equal(refreshed[0].TickSize.Decimal))
			assert.Equal(t, 8, *refreshed[0].FundingIntervalHours)
			assert.Equal(t, specificationConfirmedAt, *refreshed[0].SpecificationUpdatedAt)
			assert.Equal(t, "ETHUSDT", refreshed[1].Symbol)
			assert.False(t, refreshed[1].IsWatched)
			assert.Equal(t, 4, *refreshed[1].FundingIntervalHours)

			return nil
		}).Once()

	refreshedCount, refreshError := underTest.useCase.RefreshTradingSpecifications(t.Context())

	require.NoError(t, refreshError)
	assert.Equal(t, 2, refreshedCount)
}

func TestContractTradingSymbolUseCaseRefreshLeavesOutASpecificationThatCannotBeOne(t *testing.T) {
	underTest := newContractSymbolUnderTest(t)
	underTest.symbolRepository.EXPECT().FindAll(mock.Anything).Return(
		[]ContractTradingSymbol{{Symbol: "BTCUSDT"}, {Symbol: "ETHUSDT"}}, nil).Once()
	underTest.lookupProxy.EXPECT().FetchTradingSpecifications(mock.Anything).Return(
		[]ContractTradingSpecificationVo{
			reportedSpecificationOf("BTCUSDT", "0", nil),
			reportedSpecificationOf("ETHUSDT", "0.01", nil),
		}, nil).Once()
	underTest.symbolRepository.EXPECT().SaveTradingSpecifications(mock.Anything, mock.MatchedBy(func(contractTradingSymbols []ContractTradingSymbol) bool {
		return len(contractTradingSymbols) == 1
	})).Return(nil).Once()

	refreshedCount, refreshError := underTest.useCase.RefreshTradingSpecifications(t.Context())

	require.NoError(t, refreshError)
	assert.Equal(t, 1, refreshedCount)
}

func TestContractTradingSymbolUseCaseRefreshWritesNothingWhenNothingIsListed(t *testing.T) {
	underTest := newContractSymbolUnderTest(t)
	underTest.symbolRepository.EXPECT().FindAll(mock.Anything).Return(
		[]ContractTradingSymbol{{Symbol: "OMGUSDT"}}, nil).Once()
	underTest.lookupProxy.EXPECT().FetchTradingSpecifications(mock.Anything).Return(
		[]ContractTradingSpecificationVo{reportedSpecificationOf("BTCUSDT", "0.1", nil)}, nil).Once()

	refreshedCount, refreshError := underTest.useCase.RefreshTradingSpecifications(t.Context())

	require.NoError(t, refreshError)
	assert.Equal(t, 0, refreshedCount)
}

func TestContractTradingSymbolUseCaseRefreshChangesNothingWhenItCannotFinish(t *testing.T) {
	testCases := []struct {
		name          string
		arrange       func(underTest contractSymbolUnderTest)
		expectedError error
	}{
		{name: "來源不答話", arrange: func(underTest contractSymbolUnderTest) {
			underTest.symbolRepository.EXPECT().FindAll(mock.Anything).
				Return([]ContractTradingSymbol{{Symbol: "BTCUSDT"}}, nil).Once()
			underTest.lookupProxy.EXPECT().FetchTradingSpecifications(mock.Anything).
				Return(nil, errors.New("venue unreachable")).Once()
		}, expectedError: ErrMarketDataSourceUnavailable},
		{name: "讀不到認得哪些合約", arrange: func(underTest contractSymbolUnderTest) {
			underTest.symbolRepository.EXPECT().FindAll(mock.Anything).Return(nil, errContractSymbolStorageUnreachable).Once()
		}, expectedError: errContractSymbolStorageUnreachable},
		{name: "存不進去", arrange: func(underTest contractSymbolUnderTest) {
			underTest.symbolRepository.EXPECT().FindAll(mock.Anything).
				Return([]ContractTradingSymbol{{Symbol: "BTCUSDT"}}, nil).Once()
			underTest.lookupProxy.EXPECT().FetchTradingSpecifications(mock.Anything).
				Return([]ContractTradingSpecificationVo{reportedSpecificationOf("BTCUSDT", "0.1", nil)}, nil).Once()
			underTest.symbolRepository.EXPECT().SaveTradingSpecifications(mock.Anything, mock.Anything).
				Return(errContractSymbolStorageUnreachable).Once()
		}, expectedError: errContractSymbolStorageUnreachable},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newContractSymbolUnderTest(t)
			testCase.arrange(underTest)

			refreshedCount, refreshError := underTest.useCase.RefreshTradingSpecifications(t.Context())

			assert.ErrorIs(t, refreshError, testCase.expectedError)
			assert.Equal(t, 0, refreshedCount)
		})
	}
}

func TestContractTradingSymbolUseCaseListsEachContractWithItsSpecification(t *testing.T) {
	underTest := newContractSymbolUnderTest(t)
	fourHours := 4
	underTest.symbolRepository.EXPECT().FindAll(mock.Anything).Return([]ContractTradingSymbol{
		{Symbol: "BTCUSDT", IsWatched: true,
			TickSize:               decimal.NewNullDecimal(decimal.RequireFromString("0.1")),
			QuantityStep:           decimal.NewNullDecimal(decimal.RequireFromString("0.001")),
			MinimumQuantity:        decimal.NewNullDecimal(decimal.RequireFromString("0.001")),
			MinimumNotional:        decimal.NewNullDecimal(decimal.RequireFromString("50")),
			MaintenanceMarginRate:  decimal.NewNullDecimal(decimal.RequireFromString("0.025")),
			LiquidationFeeRate:     decimal.NewNullDecimal(decimal.RequireFromString("0.0125")),
			FundingIntervalHours:   &fourHours,
			SpecificationUpdatedAt: &specificationConfirmedAt},
		{Symbol: "ETHUSDT", IsWatched: true},
	}, nil).Once()

	listed, listError := underTest.useCase.ListContractTradingSymbols(t.Context())

	require.NoError(t, listError)
	require.Len(t, listed, 2)
	require.NotNil(t, listed[0].TradingSpecification)
	assert.True(t, decimal.RequireFromString("0.1").Equal(listed[0].TradingSpecification.TickSize))
	assert.True(t, decimal.RequireFromString("0.001").Equal(listed[0].TradingSpecification.QuantityStep))
	assert.True(t, decimal.RequireFromString("0.001").Equal(listed[0].TradingSpecification.MinimumQuantity))
	assert.True(t, decimal.RequireFromString("50").Equal(listed[0].TradingSpecification.MinimumNotional))
	assert.True(t, decimal.RequireFromString("0.025").Equal(listed[0].TradingSpecification.MaintenanceMarginRate))
	assert.True(t, decimal.RequireFromString("0.0125").Equal(listed[0].TradingSpecification.LiquidationFeeRate))
	assert.Equal(t, 4, listed[0].TradingSpecification.FundingIntervalHours)
	assert.Equal(t, specificationConfirmedAt, listed[0].TradingSpecification.SpecificationUpdatedAt)
	assert.Nil(t, listed[1].TradingSpecification)
}

func TestContractTradingSymbolUseCaseRefreshesSpecificationsThroughToStorage(t *testing.T) {
	symbolRepository := NewMockContractTradingSymbolRepository(t)
	lookupProxy := NewMockContractSymbolLookupProxy(t)
	now := func() time.Time { return time.Date(2026, 9, 23, 0, 0, 0, 0, time.UTC) }
	symbolRepository.EXPECT().FindAll(mock.Anything).
		Return([]ContractTradingSymbol{{Symbol: "BTCUSDT", IsWatched: true}}, nil).Once()
	lookupProxy.EXPECT().FetchTradingSpecifications(mock.Anything).Return([]ContractTradingSpecificationVo{{
		Symbol: "BTCUSDT", TickSize: decimal.RequireFromString("0.1"), QuantityStep: decimal.RequireFromString("0.001"),
		MinimumQuantity: decimal.RequireFromString("0.001"), MinimumNotional: decimal.RequireFromString("50"),
		MaintenanceMarginRate: decimal.RequireFromString("0.025"), LiquidationFeeRate: decimal.RequireFromString("0.0125"),
	}}, nil).Once()
	symbolRepository.EXPECT().SaveTradingSpecifications(mock.Anything, mock.MatchedBy(func(contractTradingSymbols []ContractTradingSymbol) bool {
		return len(contractTradingSymbols) == 1
	})).Return(nil).Once()
	symbolUseCase := NewContractTradingSymbolUseCase(
		symbolRepository, NewMockContractKCandleSymbolLister(t), lookupProxy, now)

	refreshedCount, refreshError := symbolUseCase.RefreshTradingSpecifications(t.Context())

	require.NoError(t, refreshError)
	assert.Equal(t, 1, refreshedCount)
}
