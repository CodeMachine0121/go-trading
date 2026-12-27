package contractkcandle

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

const contractQueryMaxResults = 3

func contractTradeCount(tradeCount int64) *int64 {
	return &tradeCount
}

func contractWriteDto() KCandleContractWriteDto {
	return KCandleContractWriteDto{
		Symbol:              "BTCUSDT",
		OpenTime:            ingestionAt(9, 0, 0),
		Open:                decimal.RequireFromString("100"),
		High:                decimal.RequireFromString("120"),
		Low:                 decimal.RequireFromString("90"),
		Close:               decimal.RequireFromString("110"),
		Volume:              decimal.RequireFromString("11"),
		QuoteVolume:         decimal.NewNullDecimal(decimal.RequireFromString("1200")),
		TakerBuyBaseVolume:  decimal.NewNullDecimal(decimal.RequireFromString("5")),
		TakerBuyQuoteVolume: decimal.NewNullDecimal(decimal.RequireFromString("600")),
		TradeCount:          contractTradeCount(7),
		MarkOpen:            decimal.NewNullDecimal(decimal.RequireFromString("101")),
		MarkHigh:            decimal.NewNullDecimal(decimal.RequireFromString("121")),
		MarkLow:             decimal.NewNullDecimal(decimal.RequireFromString("91")),
		MarkClose:           decimal.NewNullDecimal(decimal.RequireFromString("111")),
		IndexOpen:           decimal.NewNullDecimal(decimal.RequireFromString("102")),
		IndexHigh:           decimal.NewNullDecimal(decimal.RequireFromString("122")),
		IndexLow:            decimal.NewNullDecimal(decimal.RequireFromString("92")),
		IndexClose:          decimal.NewNullDecimal(decimal.RequireFromString("112")),
		PremiumIndexOpen:    decimal.NewNullDecimal(decimal.RequireFromString("-0.0001")),
		PremiumIndexHigh:    decimal.NewNullDecimal(decimal.RequireFromString("0.0002")),
		PremiumIndexLow:     decimal.NewNullDecimal(decimal.RequireFromString("-0.0003")),
		PremiumIndexClose:   decimal.NewNullDecimal(decimal.RequireFromString("0.0001")),
	}
}

func storedContractCandle(openTime time.Time, closePrice string) KCandleContract {
	return KCandleContract{
		Symbol:     "BTCUSDT",
		OpenTime:   openTime,
		Close:      decimal.RequireFromString(closePrice),
		MarkClose:  decimal.RequireFromString("111"),
		TradeCount: 7,
	}
}

type contractServiceUnderTest struct {
	useCase          *KCandleContractUseCase
	repository       *MockKCandleContractRepository
	symbolRepository *tradingsymbol.MockContractTradingSymbolRepository
}

func newContractServiceUnderTest(t *testing.T) contractServiceUnderTest {
	t.Helper()

	repository := NewMockKCandleContractRepository(t)
	symbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(t)
	now := func() time.Time { return ingestionAt(9, 7, 30) }

	return contractServiceUnderTest{
		// A closing market sits beside the round-the-clock one, so a contract series using the wrong calendar would lose closed hours.
		useCase: NewKCandleContractUseCase(
			repository,
			NewMockKCandleContractSummaryDayRepository(t),
			symbolRepository,
			now,
			market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{
				market.MarketCrypto: {},
				market.MarketTaiwanStock: {TradingSession: market.TradingSessionVo{
					Location:   time.FixedZone("Asia/Taipei", 8*60*60),
					DailyStart: 9 * time.Hour, DailyEnd: 13*time.Hour + 30*time.Minute,
					Weekdays: []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday},
				}},
			}), contractQueryMaxResults, nil),
		repository:       repository,
		symbolRepository: symbolRepository,
	}
}

func TestKCandleContractUseCaseStoresACandleAndAutoRegistersTheSymbol(t *testing.T) {
	underTest := newContractServiceUnderTest(t)
	underTest.repository.EXPECT().Save(mock.Anything, mock.Anything).
		Return(storedContractCandle(ingestionAt(9, 0, 0), "110"), nil).Once()
	underTest.symbolRepository.EXPECT().
		RegisterAll(mock.Anything, []tradingsymbol.ContractTradingSymbol{{Symbol: "BTCUSDT"}}).
		Return(nil).Once()

	savedCandle, saveError := underTest.useCase.SaveKCandleContract(t.Context(), contractWriteDto())

	require.NoError(t, saveError)
	assert.Equal(t, "BTCUSDT", savedCandle.Symbol)
	assert.True(t, decimal.RequireFromString("110").Equal(savedCandle.Close))
	assert.True(t, decimal.RequireFromString("111").Equal(savedCandle.MarkClose))
	assert.Equal(t, int64(7), savedCandle.TradeCount)
}

func TestKCandleContractUseCaseReportsAutoRegistrationFailureOnSave(t *testing.T) {
	underTest := newContractServiceUnderTest(t)
	registrationFailure := errors.New("registry unreachable")
	underTest.repository.EXPECT().Save(mock.Anything, mock.Anything).
		Return(storedContractCandle(ingestionAt(9, 0, 0), "110"), nil).Once()
	underTest.symbolRepository.EXPECT().
		RegisterAll(mock.Anything, []tradingsymbol.ContractTradingSymbol{{Symbol: "BTCUSDT"}}).
		Return(registrationFailure).Once()

	_, saveError := underTest.useCase.SaveKCandleContract(t.Context(), contractWriteDto())

	assert.ErrorIs(t, saveError, registrationFailure)
}

func TestKCandleContractUseCaseRefusesACandleWithoutItsMarkPrice(t *testing.T) {
	underTest := newContractServiceUnderTest(t)
	writeDto := contractWriteDto()
	writeDto.MarkClose = decimal.NullDecimal{}

	_, saveError := underTest.useCase.SaveKCandleContract(t.Context(), writeDto)

	assert.ErrorIs(t, saveError, ErrKCandleContractValidation)
}

func TestKCandleContractUseCaseReadsARangeAndRefusesOneTooWide(t *testing.T) {
	underTest := newContractServiceUnderTest(t)
	queryDto := kcandle.KCandleQueryDto{
		Symbol: "BTCUSDT", StartTime: ingestionAt(9, 0, 0), EndTime: ingestionAt(9, 9, 0),
	}
	underTest.repository.EXPECT().FindInRange(mock.Anything, mock.Anything, contractQueryMaxResults+1).
		Return([]KCandleContract{
			storedContractCandle(ingestionAt(9, 0, 0), "100"),
			storedContractCandle(ingestionAt(9, 1, 0), "101"),
		}, nil).Once()

	contractCandles, findError := underTest.useCase.GetKCandleContractsInRange(t.Context(), queryDto)

	require.NoError(t, findError)
	require.Len(t, contractCandles, 2)
	assert.True(t, decimal.RequireFromString("111").Equal(contractCandles[0].MarkClose))

	underTest.repository.EXPECT().FindInRange(mock.Anything, mock.Anything, contractQueryMaxResults+1).
		Return(make([]KCandleContract, contractQueryMaxResults+1), nil).Once()

	_, tooWideError := underTest.useCase.GetKCandleContractsInRange(t.Context(), queryDto)

	assert.ErrorIs(t, tooWideError, ErrKCandleContractValidation)
	assert.Contains(t, tooWideError.Error(), "3")
}

func TestKCandleContractUseCaseAnswersAnEmptyRangeWithNothingRatherThanAFailure(t *testing.T) {
	underTest := newContractServiceUnderTest(t)
	underTest.repository.EXPECT().FindInRange(mock.Anything, mock.Anything, mock.Anything).
		Return([]KCandleContract{}, nil).Once()

	contractCandles, findError := underTest.useCase.GetKCandleContractsInRange(
		t.Context(), kcandle.KCandleQueryDto{
			Symbol: "BTCUSDT", StartTime: ingestionAt(9, 0, 0), EndTime: ingestionAt(9, 9, 0),
		})

	require.NoError(t, findError)
	assert.Empty(t, contractCandles)
}

func TestKCandleContractUseCaseReadsUpdatesAndDeletesOneNamedCandle(t *testing.T) {
	underTest := newContractServiceUnderTest(t)
	underTest.repository.EXPECT().FindOne(mock.Anything, "BTCUSDT", ingestionAt(9, 0, 0)).
		Return(storedContractCandle(ingestionAt(9, 0, 0), "110"), nil).Once()
	underTest.repository.EXPECT().Update(mock.Anything, mock.Anything).
		Return(storedContractCandle(ingestionAt(9, 0, 0), "120"), nil).Once()
	underTest.repository.EXPECT().Delete(mock.Anything, "BTCUSDT", ingestionAt(9, 0, 0)).Return(nil).Once()

	readCandle, readError := underTest.useCase.GetKCandleContract(
		t.Context(), "BTCUSDT", ingestionAt(9, 0, 0))
	updatedCandle, updateError := underTest.useCase.UpdateKCandleContract(
		t.Context(), contractWriteDto())
	deleteError := underTest.useCase.DeleteKCandleContract(
		t.Context(), "BTCUSDT", ingestionAt(9, 0, 0))

	require.NoError(t, readError)
	require.NoError(t, updateError)
	require.NoError(t, deleteError)
	assert.True(t, decimal.RequireFromString("110").Equal(readCandle.Close))
	assert.True(t, decimal.RequireFromString("120").Equal(updatedCandle.Close))
}

func TestKCandleContractUseCaseRefusesANameItCannotRead(t *testing.T) {
	underTest := newContractServiceUnderTest(t)

	_, readError := underTest.useCase.GetKCandleContract(t.Context(), "", ingestionAt(9, 0, 0))
	deleteError := underTest.useCase.DeleteKCandleContract(t.Context(), "", ingestionAt(9, 0, 0))

	assert.ErrorIs(t, readError, ErrKCandleContractValidation)
	assert.ErrorIs(t, deleteError, ErrKCandleContractValidation)
}

func TestKCandleContractUseCaseRefusesAnUpdateThatBreaksARule(t *testing.T) {
	underTest := newContractServiceUnderTest(t)
	writeDto := contractWriteDto()
	writeDto.TradeCount = nil

	_, updateError := underTest.useCase.UpdateKCandleContract(t.Context(), writeDto)

	assert.ErrorIs(t, updateError, ErrKCandleContractValidation)
}

func TestKCandleContractUseCasePassesStorageFailuresOn(t *testing.T) {
	underTest := newContractServiceUnderTest(t)
	underTest.repository.EXPECT().Save(mock.Anything, mock.Anything).
		Return(KCandleContract{}, errSourceUnreachable).Once()
	underTest.repository.EXPECT().FindInRange(mock.Anything, mock.Anything, mock.Anything).
		Return(nil, errSourceUnreachable).Once()
	underTest.repository.EXPECT().FindOne(mock.Anything, mock.Anything, mock.Anything).
		Return(KCandleContract{}, errSourceUnreachable).Once()
	underTest.repository.EXPECT().Update(mock.Anything, mock.Anything).
		Return(KCandleContract{}, errSourceUnreachable).Once()

	_, saveError := underTest.useCase.SaveKCandleContract(t.Context(), contractWriteDto())
	_, rangeError := underTest.useCase.GetKCandleContractsInRange(t.Context(), kcandle.KCandleQueryDto{
		Symbol: "BTCUSDT", StartTime: ingestionAt(9, 0, 0), EndTime: ingestionAt(9, 9, 0),
	})
	_, readError := underTest.useCase.GetKCandleContract(t.Context(), "BTCUSDT", ingestionAt(9, 0, 0))
	_, updateError := underTest.useCase.UpdateKCandleContract(t.Context(), contractWriteDto())

	for _, storageError := range []error{saveError, rangeError, readError, updateError} {
		assert.ErrorIs(t, storageError, errSourceUnreachable)
	}
}

func TestKCandleContractUseCaseRefusesAQueryItCannotRead(t *testing.T) {
	underTest := newContractServiceUnderTest(t)

	_, queryError := underTest.useCase.GetKCandleContractsInRange(t.Context(), kcandle.KCandleQueryDto{
		Symbol: "", StartTime: ingestionAt(9, 0, 0), EndTime: ingestionAt(9, 9, 0),
	})

	assert.Error(t, queryError)
}

func TestKCandleContractUseCaseMergesAStretchByInterval(t *testing.T) {
	underTest := newContractServiceUnderTest(t)
	underTest.repository.EXPECT().FindInRange(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, query kcandle.KCandleQueryDomain, limit int) ([]KCandleContract, error) {
			assert.Equal(t, "BTCUSDT", query.Symbol())
			// Enough to read every minute of the stretch asked about.
			assert.GreaterOrEqual(t, limit, 10)

			first, second := storedContractCandle(ingestionAt(9, 0, 0), "110"), storedContractCandle(ingestionAt(9, 1, 0), "111")
			first.TradeCount, second.TradeCount = 7, 8

			return []KCandleContract{first, second}, nil
		}).Once()

	series, seriesError := underTest.useCase.GetKCandleContractSeries(t.Context(), kcandle.KCandleSeriesQueryDto{
		Symbol: "btcusdt", StartTime: ingestionAt(9, 0, 0), EndTime: ingestionAt(9, 9, 0), Interval: "5m",
	})

	require.NoError(t, seriesError)
	assert.Equal(t, "5m", series.Interval)
	require.Len(t, series.KCandles, 1)
	assert.Equal(t, int64(15), series.KCandles[0].TradeCount)
	assert.True(t, decimal.RequireFromString("111").Equal(series.KCandles[0].Close))
}

func TestKCandleContractUseCaseMergesAWeekendStretchBecauseContractsNeverClose(t *testing.T) {
	underTest := newContractServiceUnderTest(t)
	// The hours asked about are on a Sunday: a market that closes has no trading time in them.
	require.Equal(t, time.Sunday, ingestionAt(3, 0, 0).Weekday())
	underTest.repository.EXPECT().FindInRange(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, _ kcandle.KCandleQueryDomain, limit int) ([]KCandleContract, error) {
			// Every minute of all three hours can be read.
			assert.GreaterOrEqual(t, limit, 3*60)

			return []KCandleContract{
				storedContractCandle(ingestionAt(3, 0, 0), "110"),
				storedContractCandle(ingestionAt(5, 59, 0), "120"),
			}, nil
		}).Once()

	series, seriesError := underTest.useCase.GetKCandleContractSeries(t.Context(), kcandle.KCandleSeriesQueryDto{
		Symbol: "BTCUSDT", StartTime: ingestionAt(3, 0, 0), EndTime: ingestionAt(5, 59, 0), Interval: "1h",
	})

	require.NoError(t, seriesError)
	require.Len(t, series.KCandles, 2)
	assert.Equal(t, ingestionAt(3, 0, 0), series.KCandles[0].OpenTime.UTC())
	assert.Equal(t, ingestionAt(5, 0, 0), series.KCandles[1].OpenTime.UTC())
}

func TestKCandleContractUseCaseRefusesASeriesItCannotAnswerInItsOwnWords(t *testing.T) {
	displayable := 10
	oneMonth := ingestionAt(9, 0, 0).Add(30 * 24 * time.Hour)
	testCases := []struct {
		name            string
		queryDto        kcandle.KCandleSeriesQueryDto
		expectedMessage string
	}{
		{name: "兩種說法同時給", queryDto: kcandle.KCandleSeriesQueryDto{Symbol: "BTCUSDT", StartTime: ingestionAt(9, 0, 0),
			EndTime: ingestionAt(9, 9, 0), Interval: "5m", DisplayableCandleCount: &displayable},
			expectedMessage: "彙總刻度與可顯示根數只能挑一種說法"},
		{name: "認不得的刻度", queryDto: kcandle.KCandleSeriesQueryDto{Symbol: "BTCUSDT", StartTime: ingestionAt(9, 0, 0),
			EndTime: ingestionAt(9, 9, 0), Interval: "2m"}, expectedMessage: "彙總刻度只能是"},
		{name: "區間過大", queryDto: kcandle.KCandleSeriesQueryDto{Symbol: "BTCUSDT", StartTime: ingestionAt(9, 0, 0),
			EndTime: oneMonth, Interval: "1m"}, expectedMessage: "時間區間過大"},
		{name: "沒指定合約標的", queryDto: kcandle.KCandleSeriesQueryDto{StartTime: ingestionAt(9, 0, 0),
			EndTime: ingestionAt(9, 9, 0)}, expectedMessage: "必須指定交易標的"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newContractServiceUnderTest(t)

			_, seriesError := underTest.useCase.GetKCandleContractSeries(t.Context(), testCase.queryDto)

			assert.ErrorIs(t, seriesError, ErrKCandleContractValidation)
			assert.ErrorContains(t, seriesError, testCase.expectedMessage)
		})
	}
}

func TestKCandleContractUseCasePassesAStorageFailureOnWhenMergingASeries(t *testing.T) {
	underTest := newContractServiceUnderTest(t)
	underTest.repository.EXPECT().FindInRange(mock.Anything, mock.Anything, mock.Anything).
		Return(nil, errors.New("storage unreachable")).Once()

	_, seriesError := underTest.useCase.GetKCandleContractSeries(t.Context(), kcandle.KCandleSeriesQueryDto{
		Symbol: "BTCUSDT", StartTime: ingestionAt(9, 0, 0), EndTime: ingestionAt(9, 9, 0), Interval: "5m",
	})

	assert.ErrorContains(t, seriesError, "storage unreachable")
	assert.NotErrorIs(t, seriesError, ErrKCandleContractValidation)
}

func TestKCandleContractUseCaseReadsAContractsNewestCandle(t *testing.T) {
	testCases := []struct {
		name          string
		storedCandles []KCandleContract
		expectedFound bool
		expectedClose string
	}{
		{name: "the newest one there is",
			storedCandles: []KCandleContract{storedContractCandle(ingestionAt(9, 6, 0), "64000.5")},
			expectedFound: true, expectedClose: "64000.5"},
		{name: "nothing stored is an answer, not a failure", expectedFound: false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newContractServiceUnderTest(t)
			underTest.repository.EXPECT().FindLatest(mock.Anything, "BTCUSDT", 1).
				Return(testCase.storedCandles, nil).Once()

			latestCandle, found, readError := underTest.useCase.GetLatestKCandleContract(t.Context(), "BTCUSDT")

			require.NoError(t, readError)
			assert.Equal(t, testCase.expectedFound, found)
			if testCase.expectedFound {
				assert.Equal(t, testCase.expectedClose, latestCandle.Close.String())
			}
		})
	}
}

func TestKCandleContractUseCaseRefusesTheNewestCandleOfNoSymbol(t *testing.T) {
	underTest := newContractServiceUnderTest(t)

	_, _, readError := underTest.useCase.GetLatestKCandleContract(t.Context(), "")

	assert.ErrorIs(t, readError, ErrKCandleContractValidation)
}

func TestKCandleContractUseCaseReportsANewestCandleItCouldNotRead(t *testing.T) {
	underTest := newContractServiceUnderTest(t)
	underTest.repository.EXPECT().FindLatest(mock.Anything, "BTCUSDT", 1).
		Return(nil, errors.New("the database went away")).Once()

	_, _, readError := underTest.useCase.GetLatestKCandleContract(t.Context(), "BTCUSDT")

	assert.EqualError(t, readError, "the database went away")
}

func contractAt(hour int, minute int) time.Time {
	return time.Date(2026, 8, 30, hour, minute, 0, 0, time.UTC)
}

func contractTradeCountOf(tradeCount int64) *int64 {
	return &tradeCount
}

func contractCandleWriteDto() KCandleContractWriteDto {
	return KCandleContractWriteDto{
		Symbol:              "BTCUSDT",
		OpenTime:            contractAt(9, 0),
		Open:                decimal.RequireFromString("100"),
		High:                decimal.RequireFromString("120"),
		Low:                 decimal.RequireFromString("90"),
		Close:               decimal.RequireFromString("110"),
		Volume:              decimal.RequireFromString("11"),
		QuoteVolume:         decimal.NewNullDecimal(decimal.RequireFromString("1200")),
		TakerBuyBaseVolume:  decimal.NewNullDecimal(decimal.RequireFromString("5")),
		TakerBuyQuoteVolume: decimal.NewNullDecimal(decimal.RequireFromString("600")),
		TradeCount:          contractTradeCountOf(7),
		MarkOpen:            decimal.NewNullDecimal(decimal.RequireFromString("101")),
		MarkHigh:            decimal.NewNullDecimal(decimal.RequireFromString("121")),
		MarkLow:             decimal.NewNullDecimal(decimal.RequireFromString("91")),
		MarkClose:           decimal.NewNullDecimal(decimal.RequireFromString("111")),
		IndexOpen:           decimal.NewNullDecimal(decimal.RequireFromString("102")),
		IndexHigh:           decimal.NewNullDecimal(decimal.RequireFromString("122")),
		IndexLow:            decimal.NewNullDecimal(decimal.RequireFromString("92")),
		IndexClose:          decimal.NewNullDecimal(decimal.RequireFromString("112")),
		PremiumIndexOpen:    decimal.NewNullDecimal(decimal.RequireFromString("-0.0001")),
		PremiumIndexHigh:    decimal.NewNullDecimal(decimal.RequireFromString("0.0002")),
		PremiumIndexLow:     decimal.NewNullDecimal(decimal.RequireFromString("-0.0003")),
		PremiumIndexClose:   decimal.NewNullDecimal(decimal.RequireFromString("0.0001")),
	}
}

type contractApplicationsUnderTest struct {
	candleUseCase     *KCandleContractUseCase
	ingestionUseCase  *ContractKCandleIngestionUseCase
	candleRepository  *MockKCandleContractRepository
	symbolRepository  *tradingsymbol.MockContractTradingSymbolRepository
	syncRunRepository *MockKCandleContractHistorySyncRunRepository
	marketDataProxy   *MockContractMarketDataProxy
}

func newContractApplicationsUnderTest(t *testing.T) contractApplicationsUnderTest {
	t.Helper()

	mockController := gomock.NewController(t)
	candleRepository := NewMockKCandleContractRepository(t)
	symbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(t)
	syncRunRepository := NewMockKCandleContractHistorySyncRunRepository(t)
	marketDataProxy := NewMockContractMarketDataProxy(t)
	statisticRepository := contractmarketdata.NewMockContractPositionStatisticRepository(mockController)
	now := func() time.Time { return contractAt(9, 7) }

	// A history sync also fills position statistics; the archive is empty because these tests are
	// about candles.
	archiveProxy := contractmarketdata.NewMockContractPositionStatisticArchiveProxy(mockController)
	archiveProxy.EXPECT().FetchDailyPositionStatistics(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, false, nil).AnyTimes()
	statisticRepository.EXPECT().CountInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(0, nil).AnyTimes()
	positionStatisticUseCase := contractmarketdata.NewContractPositionStatisticUseCase(
		statisticRepository, symbolRepository,
		contractmarketdata.NewMockContractPositionStatisticProxy(mockController), archiveProxy, now, queryMaxResults)
	ingestionUseCase := NewContractKCandleIngestionUseCase(
		candleRepository, syncRunRepository, symbolRepository, marketDataProxy, now, testsupport.NeverSleeps(t),
		market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}),
		5, 24*time.Hour, positionStatisticUseCase, 2, "replica-under-test")

	return contractApplicationsUnderTest{
		candleUseCase: NewKCandleContractUseCase(candleRepository, NewMockKCandleContractSummaryDayRepository(t), symbolRepository, now,
			market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}), queryMaxResults, nil),
		ingestionUseCase:  ingestionUseCase,
		candleRepository:  candleRepository,
		symbolRepository:  symbolRepository,
		syncRunRepository: syncRunRepository,
		marketDataProxy:   marketDataProxy,
	}
}

func TestContractApplicationCarriesACandleThroughToStorage(t *testing.T) {
	underTest := newContractApplicationsUnderTest(t)
	underTest.candleRepository.EXPECT().Save(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, storedCandle KCandleContract) (KCandleContract, error) {
			return storedCandle, nil
		}).Once()
	underTest.symbolRepository.EXPECT().
		RegisterAll(mock.Anything, []tradingsymbol.ContractTradingSymbol{{Symbol: "BTCUSDT"}}).
		Return(nil).Once()

	savedCandle, saveError := underTest.candleUseCase.SaveKCandleContract(
		t.Context(), contractCandleWriteDto())

	require.NoError(t, saveError)
	assert.True(t, decimal.RequireFromString("111").Equal(savedCandle.MarkClose))
	assert.Equal(t, int64(7), savedCandle.TradeCount)
}

func TestContractApplicationReadsUpdatesAndDeletesOneCandle(t *testing.T) {
	underTest := newContractApplicationsUnderTest(t)
	storedCandle := KCandleContract{Symbol: "BTCUSDT", OpenTime: contractAt(9, 0)}
	underTest.candleRepository.EXPECT().FindInRange(mock.Anything, mock.Anything, mock.Anything).
		Return([]KCandleContract{storedCandle}, nil).Once()
	underTest.candleRepository.EXPECT().FindOne(mock.Anything, "BTCUSDT", contractAt(9, 0)).
		Return(storedCandle, nil).Once()
	underTest.candleRepository.EXPECT().Update(mock.Anything, mock.Anything).Return(storedCandle, nil).Once()
	underTest.candleRepository.EXPECT().Delete(mock.Anything, "BTCUSDT", contractAt(9, 0)).Return(nil).Once()

	rangeCandles, rangeError := underTest.candleUseCase.GetKCandleContractsInRange(
		t.Context(), kcandle.KCandleQueryDto{
			Symbol: "BTCUSDT", StartTime: contractAt(9, 0), EndTime: contractAt(9, 5),
		})
	readCandle, readError := underTest.candleUseCase.GetKCandleContract(
		t.Context(), "BTCUSDT", contractAt(9, 0))
	_, updateError := underTest.candleUseCase.UpdateKCandleContract(
		t.Context(), contractCandleWriteDto())
	deleteError := underTest.candleUseCase.DeleteKCandleContract(
		t.Context(), "BTCUSDT", contractAt(9, 0))

	require.NoError(t, rangeError)
	require.NoError(t, readError)
	require.NoError(t, updateError)
	require.NoError(t, deleteError)
	assert.Len(t, rangeCandles, 1)
	assert.Equal(t, "BTCUSDT", readCandle.Symbol)
}

func TestContractIngestionApplicationDrivesEveryWayOfFetching(t *testing.T) {
	underTest := newContractApplicationsUnderTest(t)
	underTest.symbolRepository.EXPECT().FindWatched(mock.Anything).Return(
		[]tradingsymbol.ContractTradingSymbol{{Symbol: "BTCUSDT", IsWatched: true}}, nil).Maybe()
	underTest.symbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").Return(
		tradingsymbol.ContractTradingSymbol{Symbol: "BTCUSDT", IsWatched: true}, true, nil).Maybe()
	underTest.candleRepository.EXPECT().FindLatest(mock.Anything, "BTCUSDT", 1).
		Return([]KCandleContract{}, nil).Maybe()
	underTest.marketDataProxy.EXPECT().FetchKCandles(mock.Anything, mock.Anything).
		Return([]ContractMarketKCandleVo{}, nil).Maybe()

	roundReport, roundError := underTest.ingestionUseCase.RunScheduledRound(t.Context())
	backfillReport, backfillError := underTest.ingestionUseCase.RunBackfill(t.Context())
	catchUpReport, catchUpError := underTest.ingestionUseCase.CatchUpSymbol(t.Context(), "BTCUSDT")

	require.NoError(t, roundError)
	require.NoError(t, backfillError)
	require.NoError(t, catchUpError)
	assert.Len(t, roundReport.SymbolReports, 1)
	assert.Len(t, backfillReport.SymbolReports, 1)
	assert.Len(t, catchUpReport.SymbolReports, 1)
}

func TestContractIngestionApplicationStartsAndReadsAHistorySync(t *testing.T) {
	underTest := newContractApplicationsUnderTest(t)
	underTest.symbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").Return(
		tradingsymbol.ContractTradingSymbol{Symbol: "BTCUSDT", IsWatched: true}, true, nil).Once()
	underTest.syncRunRepository.EXPECT().CountRunning(mock.Anything).Return(0, nil).Once()
	underTest.syncRunRepository.EXPECT().Save(mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ context.Context, syncRun KCandleContractHistorySyncRun,
		) (KCandleContractHistorySyncRun, error) {
			syncRun.ID = 11

			return syncRun, nil
		}).Maybe()
	underTest.candleRepository.EXPECT().
		CountInRange(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(100000, nil).Maybe()
	underTest.syncRunRepository.EXPECT().FindOne(mock.Anything, uint(11)).Return(
		KCandleContractHistorySyncRun{
			ID: 11, Symbol: "BTCUSDT", Status: string(kcandle.KCandleHistorySyncSucceeded),
			StartedAt: contractAt(9, 0),
		}, true, nil).Once()

	startedRun, startError := underTest.ingestionUseCase.StartSymbolHistorySync(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 1}, 3650)
	readRun, readError := underTest.ingestionUseCase.GetSymbolHistorySync(t.Context(), 11)

	require.NoError(t, startError)
	require.NoError(t, readError)
	assert.Equal(t, uint(11), startedRun.ID)
	assert.Equal(t, string(kcandle.KCandleHistorySyncRunning), startedRun.Status)
	assert.Equal(t, string(kcandle.KCandleHistorySyncSucceeded), readRun.Status)
}
