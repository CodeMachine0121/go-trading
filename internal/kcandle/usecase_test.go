package kcandle

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

const queryMaxResults = 1000

var currentTime = time.Date(2026, 8, 29, 12, 0, 0, 0, time.UTC)

func at(hour int, minute int) time.Time {
	return time.Date(2026, 8, 29, hour, minute, 0, 0, time.UTC)
}

func kCandleAt(openTime time.Time, closePrice string) KCandle {
	return KCandle{
		Symbol:              "BTCUSDT",
		OpenTime:            openTime,
		Open:                decimal.RequireFromString("100"),
		High:                decimal.RequireFromString("120"),
		Low:                 decimal.RequireFromString("90"),
		Close:               decimal.RequireFromString(closePrice),
		Volume:              decimal.RequireFromString("11"),
		QuoteVolume:         decimal.NewNullDecimal(decimal.RequireFromString("1200")),
		TakerBuyBaseVolume:  decimal.NewNullDecimal(decimal.RequireFromString("5")),
		TakerBuyQuoteVolume: decimal.NewNullDecimal(decimal.RequireFromString("600")),
	}
}

func writeDtoAt(openTime time.Time, closePrice string) KCandleWriteDto {
	kCandle := kCandleAt(openTime, closePrice)
	return KCandleWriteDto{
		Symbol:              kCandle.Symbol,
		OpenTime:            kCandle.OpenTime,
		Open:                kCandle.Open,
		High:                kCandle.High,
		Low:                 kCandle.Low,
		Close:               kCandle.Close,
		Volume:              kCandle.Volume,
		QuoteVolume:         kCandle.QuoteVolume,
		TakerBuyBaseVolume:  kCandle.TakerBuyBaseVolume,
		TakerBuyQuoteVolume: kCandle.TakerBuyQuoteVolume,
	}
}

type useCaseUnderTest struct {
	kCandleUseCase          *KCandleUseCase
	kCandleRepository       *MockKCandleRepository
	tradingSymbolRepository *tradingsymbol.MockTradingSymbolRepository
}

func newUseCaseUnderTest(t *testing.T) useCaseUnderTest {
	kCandleRepository := NewMockKCandleRepository(t)
	now := func() time.Time { return currentTime }
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(t)
	// Every symbol in these tests trades around the clock, so every minute of a stretch counts.
	tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, mock.Anything).
		Return(tradingsymbol.TradingSymbol{Market: string(market.MarketCrypto)}, true, nil).Maybe()

	return useCaseUnderTest{
		kCandleUseCase: NewKCandleUseCase(
			kCandleRepository, NewMockKCandleSummaryDayRepository(t), tradingSymbolRepository, tradingSymbolRepository, now, testsupport.MarketCatalog(), queryMaxResults, nil),
		kCandleRepository:       kCandleRepository,
		tradingSymbolRepository: tradingSymbolRepository,
	}
}

func TestKCandleUseCase_GetKCandlesInRange(t *testing.T) {
	t.Run("returns every candle in the range, earliest first", func(t *testing.T) {
		fixture := newUseCaseUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			ListInRange(mock.Anything, mock.Anything, queryMaxResults+1).
			Return([]KCandle{
				kCandleAt(at(9, 0), "100"),
				kCandleAt(at(9, 5), "101"),
				kCandleAt(at(9, 10), "102"),
			}, nil).Once()

		kCandleDtos, err := fixture.kCandleUseCase.ListInRange(t.Context(), KCandleQueryDto{
			Symbol: "BTCUSDT", StartTime: at(9, 0), EndTime: at(9, 10),
		})

		assert.NoError(t, err)
		assert.Len(t, kCandleDtos, 3)
		assert.Equal(t, at(9, 0), kCandleDtos[0].OpenTime)
		assert.Equal(t, at(9, 5), kCandleDtos[1].OpenTime)
		assert.Equal(t, at(9, 10), kCandleDtos[2].OpenTime)
	})

	t.Run("returns an empty list rather than an error when nothing falls in the range", func(t *testing.T) {
		fixture := newUseCaseUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			ListInRange(mock.Anything, mock.Anything, queryMaxResults+1).
			Return([]KCandle{}, nil).Once()

		kCandleDtos, err := fixture.kCandleUseCase.ListInRange(t.Context(), KCandleQueryDto{
			Symbol: "BTCUSDT", StartTime: at(11, 0), EndTime: at(12, 0),
		})

		assert.NoError(t, err)
		assert.Empty(t, kCandleDtos)
	})

	t.Run("passes the trading symbol and range through to storage", func(t *testing.T) {
		fixture := newUseCaseUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			ListInRange(mock.Anything, mock.Anything, queryMaxResults+1).
			RunAndReturn(func(_ context.Context, query KCandleQueryDomain, limit int) ([]KCandle, error) {
				assert.Equal(t, "ETHUSDT", query.Symbol())
				assert.Equal(t, at(9, 1), query.StartTime())
				assert.Equal(t, at(9, 9), query.EndTime())
				return []KCandle{}, nil
			}).Once()

		kCandleDtos, err := fixture.kCandleUseCase.ListInRange(t.Context(), KCandleQueryDto{
			Symbol: "ETHUSDT", StartTime: at(9, 1), EndTime: at(9, 9),
		})

		assert.NoError(t, err)
		assert.Empty(t, kCandleDtos)
	})

	t.Run("returns the full page when the range holds exactly the maximum", func(t *testing.T) {
		fixture := newUseCaseUnderTest(t)
		storedKCandles := make([]KCandle, 0, queryMaxResults)
		for index := range queryMaxResults {
			storedKCandles = append(storedKCandles, kCandleAt(at(9, 0).Add(time.Duration(index)*5*time.Minute), "100"))
		}
		fixture.kCandleRepository.EXPECT().
			ListInRange(mock.Anything, mock.Anything, queryMaxResults+1).
			Return(storedKCandles, nil).Once()

		kCandleDtos, err := fixture.kCandleUseCase.ListInRange(t.Context(), KCandleQueryDto{
			Symbol: "BTCUSDT", StartTime: at(9, 0), EndTime: at(23, 0),
		})

		assert.NoError(t, err)
		assert.Len(t, kCandleDtos, queryMaxResults)
	})

	t.Run("refuses a range holding more than the maximum", func(t *testing.T) {
		fixture := newUseCaseUnderTest(t)
		storedKCandles := make([]KCandle, 0, queryMaxResults+1)
		for index := range queryMaxResults + 1 {
			storedKCandles = append(storedKCandles, kCandleAt(at(9, 0).Add(time.Duration(index)*5*time.Minute), "100"))
		}
		fixture.kCandleRepository.EXPECT().
			ListInRange(mock.Anything, mock.Anything, queryMaxResults+1).
			Return(storedKCandles, nil).Once()

		kCandleDtos, err := fixture.kCandleUseCase.ListInRange(t.Context(), KCandleQueryDto{
			Symbol: "BTCUSDT", StartTime: at(9, 0), EndTime: at(23, 0),
		})

		assert.ErrorIs(t, err, ErrKCandleValidation)
		assert.Contains(t, err.Error(), "時間區間過大")
		assert.Nil(t, kCandleDtos)
	})

	t.Run("never reaches storage when the query breaks a rule", func(t *testing.T) {
		fixture := newUseCaseUnderTest(t)

		_, err := fixture.kCandleUseCase.ListInRange(t.Context(), KCandleQueryDto{
			Symbol: "", StartTime: at(9, 0), EndTime: at(9, 10),
		})

		assert.ErrorIs(t, err, ErrKCandleValidation)
	})

	t.Run("reports a storage failure", func(t *testing.T) {
		fixture := newUseCaseUnderTest(t)
		storageFailure := errors.New("storage unreachable")
		fixture.kCandleRepository.EXPECT().
			ListInRange(mock.Anything, mock.Anything, queryMaxResults+1).
			Return(nil, storageFailure).Once()

		_, err := fixture.kCandleUseCase.ListInRange(t.Context(), KCandleQueryDto{
			Symbol: "BTCUSDT", StartTime: at(9, 0), EndTime: at(9, 10),
		})

		assert.ErrorIs(t, err, storageFailure)
	})
}

func TestKCandleUseCase_GetKCandleSeries(t *testing.T) {
	t.Run("merges the candles of each bucket into one, earliest first", func(t *testing.T) {
		fixture := newUseCaseUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			ListInRange(mock.Anything, mock.Anything, 3*60).
			Return([]KCandle{
				kCandleAt(at(9, 0), "100"),
				kCandleAt(at(9, 55), "150"),
				kCandleAt(at(11, 0), "200"),
			}, nil).Once()

		seriesDto, err := fixture.kCandleUseCase.GetSeries(t.Context(), KCandleSeriesQueryDto{
			Symbol: "BTCUSDT", StartTime: at(9, 0), EndTime: at(11, 30), Interval: "1h",
		})

		assert.NoError(t, err)
		assert.Equal(t, "BTCUSDT", seriesDto.Symbol)
		assert.Equal(t, "1h", seriesDto.Interval)
		assert.Len(t, seriesDto.KCandles, 2)
		assert.Equal(t, at(9, 0), seriesDto.KCandles[0].OpenTime)
		assert.True(t, decimal.RequireFromString("150").Equal(seriesDto.KCandles[0].Close))
		assert.Equal(t, at(11, 0), seriesDto.KCandles[1].OpenTime)
		assert.True(t, decimal.RequireFromString("200").Equal(seriesDto.KCandles[1].Close))
	})

	t.Run("leaves out a bucket nothing fell into", func(t *testing.T) {
		fixture := newUseCaseUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			ListInRange(mock.Anything, mock.Anything, 3*60).
			Return([]KCandle{kCandleAt(at(10, 5), "100"), kCandleAt(at(12, 30), "200")}, nil).Once()

		seriesDto, err := fixture.kCandleUseCase.GetSeries(t.Context(), KCandleSeriesQueryDto{
			Symbol: "BTCUSDT", StartTime: at(10, 0), EndTime: at(12, 59), Interval: "1h",
		})

		assert.NoError(t, err)
		assert.Len(t, seriesDto.KCandles, 2)
		assert.Equal(t, at(10, 0), seriesDto.KCandles[0].OpenTime)
		assert.Equal(t, at(12, 0), seriesDto.KCandles[1].OpenTime)
	})

	t.Run("returns an empty series rather than an error when nothing falls in the range", func(t *testing.T) {
		fixture := newUseCaseUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			ListInRange(mock.Anything, mock.Anything, mock.Anything).
			Return([]KCandle{}, nil).Once()

		seriesDto, err := fixture.kCandleUseCase.GetSeries(t.Context(), KCandleSeriesQueryDto{
			Symbol: "BTCUSDT", StartTime: at(9, 0), EndTime: at(10, 0), Interval: "1h",
		})

		assert.NoError(t, err)
		assert.Empty(t, seriesDto.KCandles)
		assert.Equal(t, "BTCUSDT", seriesDto.Symbol)
		assert.Equal(t, "1h", seriesDto.Interval)
	})

	t.Run("aggregating at one minute leaves every candle as it was", func(t *testing.T) {
		fixture := newUseCaseUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			ListInRange(mock.Anything, mock.Anything, 11).
			Return([]KCandle{
				kCandleAt(at(9, 0), "100"),
				kCandleAt(at(9, 5), "101"),
				kCandleAt(at(9, 10), "102"),
			}, nil).Once()

		seriesDto, err := fixture.kCandleUseCase.GetSeries(t.Context(), KCandleSeriesQueryDto{
			Symbol: "BTCUSDT", StartTime: at(9, 0), EndTime: at(9, 10), Interval: "1m",
		})

		assert.NoError(t, err)
		assert.Len(t, seriesDto.KCandles, 3)
		assert.Equal(t, at(9, 5), seriesDto.KCandles[1].OpenTime)
		assert.True(t, decimal.RequireFromString("101").Equal(seriesDto.KCandles[1].Close))
	})

	t.Run("never reaches storage when the range is cut into too many buckets", func(t *testing.T) {
		fixture := newUseCaseUnderTest(t)

		_, err := fixture.kCandleUseCase.GetSeries(t.Context(), KCandleSeriesQueryDto{
			Symbol:    "BTCUSDT",
			StartTime: at(0, 0),
			// Exactly 1000 buckets are within the limit; one more is too many.
			EndTime:  at(0, 0).Add(time.Duration(queryMaxResults+1) * 5 * time.Minute),
			Interval: "5m",
		})

		assert.ErrorIs(t, err, ErrKCandleValidation)
		assert.Contains(t, err.Error(), "時間區間過大，請縮小區間")
	})

	t.Run("answers the same range at a longer interval", func(t *testing.T) {
		fixture := newUseCaseUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			ListInRange(mock.Anything, mock.Anything, mock.Anything).
			Return([]KCandle{kCandleAt(at(9, 0), "100")}, nil).Once()

		seriesDto, err := fixture.kCandleUseCase.GetSeries(t.Context(), KCandleSeriesQueryDto{
			Symbol:    "BTCUSDT",
			StartTime: at(0, 0),
			EndTime:   at(0, 0).Add(time.Duration(queryMaxResults) * 5 * time.Minute),
			Interval:  "1d",
		})

		assert.NoError(t, err)
		assert.Len(t, seriesDto.KCandles, 1)
	})

	t.Run("never reaches storage when the interval is one nobody offers", func(t *testing.T) {
		fixture := newUseCaseUnderTest(t)

		_, err := fixture.kCandleUseCase.GetSeries(t.Context(), KCandleSeriesQueryDto{
			Symbol: "BTCUSDT", StartTime: at(9, 0), EndTime: at(10, 0), Interval: "7m",
		})

		assert.ErrorIs(t, err, ErrKCandleValidation)
		assert.Contains(t, err.Error(), "彙總刻度只能是")
	})

	t.Run("never reaches storage when the query breaks a range rule", func(t *testing.T) {
		fixture := newUseCaseUnderTest(t)

		_, err := fixture.kCandleUseCase.GetSeries(t.Context(), KCandleSeriesQueryDto{
			Symbol: "", StartTime: at(9, 0), EndTime: at(10, 0), Interval: "1h",
		})

		assert.ErrorIs(t, err, ErrKCandleValidation)
		assert.Contains(t, err.Error(), "必須指定交易標的")
	})

	t.Run("reports a storage failure", func(t *testing.T) {
		fixture := newUseCaseUnderTest(t)
		storageFailure := errors.New("storage unreachable")
		fixture.kCandleRepository.EXPECT().
			ListInRange(mock.Anything, mock.Anything, mock.Anything).
			Return(nil, storageFailure).Once()

		_, err := fixture.kCandleUseCase.GetSeries(t.Context(), KCandleSeriesQueryDto{
			Symbol: "BTCUSDT", StartTime: at(9, 0), EndTime: at(10, 0), Interval: "1h",
		})

		assert.ErrorIs(t, err, storageFailure)
	})
}

func TestKCandleUseCase_SaveKCandle(t *testing.T) {
	t.Run("stores the candle, auto-registers the symbol as unwatched, and returns what was stored", func(t *testing.T) {
		fixture := newUseCaseUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			Save(mock.Anything, mock.Anything).
			Return(kCandleAt(at(9, 0), "120"), nil).Once()
		fixture.tradingSymbolRepository.EXPECT().
			RegisterAll(mock.Anything, []tradingsymbol.TradingSymbol{{Symbol: "BTCUSDT"}}).
			Return(nil).Once()

		kCandleDto, err := fixture.kCandleUseCase.Save(t.Context(), writeDtoAt(at(9, 0), "120"))

		assert.NoError(t, err)
		assert.Equal(t, "BTCUSDT", kCandleDto.Symbol)
		assert.Equal(t, at(9, 0), kCandleDto.OpenTime)
		assert.True(t, decimal.RequireFromString("120").Equal(kCandleDto.Close))
	})

	t.Run("reports a failure auto-registering the symbol", func(t *testing.T) {
		fixture := newUseCaseUnderTest(t)
		storageFailure := errors.New("registry unreachable")
		fixture.kCandleRepository.EXPECT().
			Save(mock.Anything, mock.Anything).
			Return(kCandleAt(at(9, 0), "120"), nil).Once()
		fixture.tradingSymbolRepository.EXPECT().
			RegisterAll(mock.Anything, []tradingsymbol.TradingSymbol{{Symbol: "BTCUSDT"}}).
			Return(storageFailure).Once()

		_, err := fixture.kCandleUseCase.Save(t.Context(), writeDtoAt(at(9, 0), "120"))

		assert.ErrorIs(t, err, storageFailure)
	})

	t.Run("never reaches storage when the candle breaks a rule", func(t *testing.T) {
		fixture := newUseCaseUnderTest(t)

		_, err := fixture.kCandleUseCase.Save(
			t.Context(), writeDtoAt(at(9, 3).Add(30*time.Second), "120"))

		assert.ErrorIs(t, err, ErrKCandleValidation)
	})

	t.Run("reports a storage failure", func(t *testing.T) {
		fixture := newUseCaseUnderTest(t)
		storageFailure := errors.New("storage unreachable")
		fixture.kCandleRepository.EXPECT().Save(mock.Anything, mock.Anything).Return(KCandle{}, storageFailure).Once()

		_, err := fixture.kCandleUseCase.Save(t.Context(), writeDtoAt(at(9, 0), "120"))

		assert.ErrorIs(t, err, storageFailure)
	})
}

func TestKCandleUseCase_GetKCandle(t *testing.T) {
	t.Run("returns the named candle", func(t *testing.T) {
		fixture := newUseCaseUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			FindBySymbolAndOpenTime(mock.Anything, "BTCUSDT", at(9, 0)).
			Return(kCandleAt(at(9, 0), "110"), nil).Once()

		kCandleDto, err := fixture.kCandleUseCase.Get(t.Context(), "BTCUSDT", at(9, 0))

		assert.NoError(t, err)
		assert.Equal(t, at(9, 0), kCandleDto.OpenTime)
		assert.True(t, decimal.RequireFromString("110").Equal(kCandleDto.Close))
	})

	t.Run("reports that a candle which does not exist was not found", func(t *testing.T) {
		fixture := newUseCaseUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			FindBySymbolAndOpenTime(mock.Anything, "BTCUSDT", at(9, 0)).
			Return(KCandle{}, ErrKCandleNotFound).Once()

		_, err := fixture.kCandleUseCase.Get(t.Context(), "BTCUSDT", at(9, 0))

		assert.ErrorIs(t, err, ErrKCandleNotFound)
	})
}

func TestKCandleUseCase_UpdateKCandle(t *testing.T) {
	t.Run("replaces the figures of an existing candle", func(t *testing.T) {
		fixture := newUseCaseUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			Update(mock.Anything, mock.Anything).
			Return(kCandleAt(at(9, 0), "120"), nil).Once()

		kCandleDto, err := fixture.kCandleUseCase.Update(t.Context(), writeDtoAt(at(9, 0), "120"))

		assert.NoError(t, err)
		assert.True(t, decimal.RequireFromString("120").Equal(kCandleDto.Close))
	})

	t.Run("reports that a candle which does not exist was not found", func(t *testing.T) {
		fixture := newUseCaseUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			Update(mock.Anything, mock.Anything).
			Return(KCandle{}, ErrKCandleNotFound).Once()

		_, err := fixture.kCandleUseCase.Update(t.Context(), writeDtoAt(at(9, 0), "120"))

		assert.ErrorIs(t, err, ErrKCandleNotFound)
	})

	t.Run("leaves the stored candle untouched when the new figures break a rule", func(t *testing.T) {
		fixture := newUseCaseUnderTest(t)
		brokenWriteDto := writeDtoAt(at(9, 0), "120")
		brokenWriteDto.High = decimal.RequireFromString("90")
		brokenWriteDto.Low = decimal.RequireFromString("100")

		_, err := fixture.kCandleUseCase.Update(t.Context(), brokenWriteDto)

		assert.ErrorIs(t, err, ErrKCandleValidation)
		assert.Contains(t, err.Error(), "最高價不得低於最低價")
	})
}

func TestKCandleUseCase_DeleteKCandle(t *testing.T) {
	t.Run("removes the named candle", func(t *testing.T) {
		fixture := newUseCaseUnderTest(t)
		fixture.kCandleRepository.EXPECT().Delete(mock.Anything, "BTCUSDT", at(9, 0)).Return(nil).Once()

		err := fixture.kCandleUseCase.Delete(t.Context(), "BTCUSDT", at(9, 0))

		assert.NoError(t, err)
	})

	t.Run("reports that a candle which does not exist was not found", func(t *testing.T) {
		fixture := newUseCaseUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			Delete(mock.Anything, "BTCUSDT", at(9, 0)).
			Return(ErrKCandleNotFound).Once()

		err := fixture.kCandleUseCase.Delete(t.Context(), "BTCUSDT", at(9, 0))

		assert.ErrorIs(t, err, ErrKCandleNotFound)
	})
}

// The use case turns the symbol into its market, which is what lets the series query know how many candles a stretch
// holds.
func TestKCandleUseCase_GetKCandleSeriesPicksTheIntervalByTheSymbolsOwnMarket(t *testing.T) {
	// 09:00–13:30 in Taipei is 01:00–05:30 UTC; 2026-09-07 is a Monday.
	dayStart := time.Date(2026, 9, 7, 3, 0, 0, 0, time.UTC)
	dayEnd := dayStart.Add(24 * time.Hour)
	displayableCandleCount := 400

	buildUseCase := func(t *testing.T, market market.MarketVo) (*KCandleUseCase, *MockKCandleRepository) {
		t.Helper()

		kCandleRepository := NewMockKCandleRepository(t)
		tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(t)
		tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, "2330").
			Return(tradingsymbol.TradingSymbol{Symbol: "2330", Market: string(market)}, true, nil).Once()
		now := func() time.Time { return currentTime }

		return NewKCandleUseCase(
			kCandleRepository, NewMockKCandleSummaryDayRepository(t), tradingSymbolRepository, tradingSymbolRepository, now, testsupport.MarketCatalog(), queryMaxResults, nil,
		), kCandleRepository
	}

	t.Run("會收盤的市場：一整天只有一個交易時段那麼多根，挑得到一分鐘", func(t *testing.T) {
		kCandleUseCase, kCandleRepository := buildUseCase(t, market.MarketTaiwanStock)
		// A whole day covers one session, 271 buckets, plus the one in reserve; at one minute a bucket is one candle.
		kCandleRepository.EXPECT().ListInRange(mock.Anything, mock.Anything, 272).
			Return([]KCandle{}, nil).Once()

		seriesDto, err := kCandleUseCase.GetSeries(t.Context(), KCandleSeriesQueryDto{
			Symbol: "2330", StartTime: dayStart, EndTime: dayEnd,
			DisplayableCandleCount: &displayableCandleCount,
		})

		require.NoError(t, err)
		assert.Equal(t, "1m", seriesDto.Interval)
	})

	t.Run("全天候市場：同一段一分鐘要 1440 根，退到五分鐘", func(t *testing.T) {
		kCandleUseCase, kCandleRepository := buildUseCase(t, market.MarketCrypto)
		// 288 buckets plus the one in reserve; at five minutes a bucket is five candles.
		kCandleRepository.EXPECT().ListInRange(mock.Anything, mock.Anything, (288+1)*5).
			Return([]KCandle{}, nil).Once()

		seriesDto, err := kCandleUseCase.GetSeries(t.Context(), KCandleSeriesQueryDto{
			Symbol: "2330", StartTime: dayStart, EndTime: dayEnd,
			DisplayableCandleCount: &displayableCandleCount,
		})

		require.NoError(t, err)
		assert.Equal(t, "5m", seriesDto.Interval)
	})

	t.Run("讀不到交易標的就不往下走", func(t *testing.T) {
		tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(t)
		tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, "2330").
			Return(tradingsymbol.TradingSymbol{}, false, errors.New("資料庫讀不到")).Once()
		now := func() time.Time { return currentTime }

		kCandleUseCase := NewKCandleUseCase(
			NewMockKCandleRepository(t), NewMockKCandleSummaryDayRepository(t), tradingSymbolRepository, tradingSymbolRepository, now,
			testsupport.MarketCatalog(), queryMaxResults, nil)

		_, err := kCandleUseCase.GetSeries(t.Context(), KCandleSeriesQueryDto{
			Symbol: "2330", StartTime: dayStart, EndTime: dayEnd,
			DisplayableCandleCount: &displayableCandleCount,
		})

		assert.ErrorContains(t, err, "資料庫讀不到")
	})
}

type roundTheClockUseCaseUnderTest struct {
	kCandleUseCase    *KCandleUseCase
	kCandleRepository *MockKCandleRepository
}

// newRoundTheClockUseCaseUnderTest wires the real use case and models, mocking only storage and the
// clock.
func newRoundTheClockUseCaseUnderTest(t *testing.T) roundTheClockUseCaseUnderTest {
	kCandleRepository := NewMockKCandleRepository(t)
	now := func() time.Time { return at(12, 0) }
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(t)
	// Every symbol in these tests trades around the clock, so every minute of a stretch counts.
	tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, mock.Anything).
		Return(tradingsymbol.TradingSymbol{Market: string(market.MarketCrypto)}, true, nil).Maybe()
	tradingSymbolRepository.EXPECT().RegisterAll(mock.Anything, mock.Anything).
		Return(nil).Maybe()

	kCandleUseCase := NewKCandleUseCase(
		kCandleRepository, NewMockKCandleSummaryDayRepository(t), tradingSymbolRepository, tradingSymbolRepository, now, testsupport.CryptoOnlyMarketCatalog(), queryMaxResults, nil)

	return roundTheClockUseCaseUnderTest{
		kCandleUseCase:    kCandleUseCase,
		kCandleRepository: kCandleRepository,
	}
}

func TestKCandleUseCase_Save(t *testing.T) {
	t.Run("stores a valid candle and hands back what was stored", func(t *testing.T) {
		fixture := newRoundTheClockUseCaseUnderTest(t)
		fixture.kCandleRepository.EXPECT().Save(mock.Anything, mock.Anything).Return(kCandleAt(at(9, 0), "120"), nil).Once()

		kCandleDto, err := fixture.kCandleUseCase.Save(t.Context(), writeDtoAt(at(9, 0), "120"))

		assert.NoError(t, err)
		assert.Equal(t, "BTCUSDT", kCandleDto.Symbol)
		assert.True(t, decimal.RequireFromString("120").Equal(kCandleDto.Close))
	})

	t.Run("refuses a candle whose open time is off the one minute mark", func(t *testing.T) {
		fixture := newRoundTheClockUseCaseUnderTest(t)

		_, err := fixture.kCandleUseCase.Save(
			t.Context(), writeDtoAt(at(9, 3).Add(30*time.Second), "120"))

		assert.ErrorIs(t, err, ErrKCandleValidation)
		assert.Contains(t, err.Error(), "起始時間必須落在1分鐘刻度上")
	})

	t.Run("refuses a candle whose open time points into the future", func(t *testing.T) {
		fixture := newRoundTheClockUseCaseUnderTest(t)

		_, err := fixture.kCandleUseCase.Save(t.Context(), writeDtoAt(at(12, 5), "120"))

		assert.ErrorIs(t, err, ErrKCandleValidation)
		assert.Contains(t, err.Error(), "起始時間不得指向未來")
	})
}

func TestKCandleUseCase_GetInRange(t *testing.T) {
	t.Run("hands back the candles earliest first", func(t *testing.T) {
		fixture := newRoundTheClockUseCaseUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			ListInRange(mock.Anything, mock.Anything, queryMaxResults+1).
			Return([]KCandle{kCandleAt(at(9, 0), "100"), kCandleAt(at(9, 5), "101")}, nil).Once()

		kCandleDtos, err := fixture.kCandleUseCase.ListInRange(t.Context(), KCandleQueryDto{
			Symbol: "BTCUSDT", StartTime: at(9, 0), EndTime: at(9, 10),
		})

		assert.NoError(t, err)
		assert.Len(t, kCandleDtos, 2)
		assert.Equal(t, at(9, 0), kCandleDtos[0].OpenTime)
	})

	t.Run("refuses a query with no trading symbol", func(t *testing.T) {
		fixture := newRoundTheClockUseCaseUnderTest(t)

		_, err := fixture.kCandleUseCase.ListInRange(t.Context(), KCandleQueryDto{
			Symbol: "", StartTime: at(9, 0), EndTime: at(9, 10),
		})

		assert.ErrorIs(t, err, ErrKCandleValidation)
		assert.Contains(t, err.Error(), "必須指定交易標的")
	})
}

func TestKCandleUseCase_GetSeries(t *testing.T) {
	t.Run("hands back one candle per bucket, earliest first", func(t *testing.T) {
		fixture := newRoundTheClockUseCaseUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			ListInRange(mock.Anything, mock.Anything, 2*60).
			Return([]KCandle{
				kCandleAt(at(9, 55), "150"),
				kCandleAt(at(9, 0), "100"),
				kCandleAt(at(10, 0), "200"),
			}, nil).Once()

		seriesDto, err := fixture.kCandleUseCase.GetSeries(t.Context(), KCandleSeriesQueryDto{
			Symbol: "BTCUSDT", StartTime: at(9, 0), EndTime: at(10, 30), Interval: "1h",
		})

		assert.NoError(t, err)
		assert.Equal(t, "1h", seriesDto.Interval)
		assert.Len(t, seriesDto.KCandles, 2)
		assert.Equal(t, at(9, 0), seriesDto.KCandles[0].OpenTime)
		assert.True(t, decimal.RequireFromString("150").Equal(seriesDto.KCandles[0].Close))
		assert.Equal(t, at(10, 0), seriesDto.KCandles[1].OpenTime)
	})

	t.Run("refuses a range cut into more buckets than one query may answer with", func(t *testing.T) {
		fixture := newRoundTheClockUseCaseUnderTest(t)

		_, err := fixture.kCandleUseCase.GetSeries(t.Context(), KCandleSeriesQueryDto{
			Symbol:    "BTCUSDT",
			StartTime: at(0, 0),
			// Exactly 1000 buckets are within the limit; one more is too many.
			EndTime:  at(0, 0).Add(time.Duration(queryMaxResults+1) * 5 * time.Minute),
			Interval: "5m",
		})

		assert.ErrorIs(t, err, ErrKCandleValidation)
		assert.Contains(t, err.Error(), "時間區間過大，請縮小區間")
	})
}

func TestKCandleUseCase_GetUpdateDelete(t *testing.T) {
	t.Run("hands back the named candle", func(t *testing.T) {
		fixture := newRoundTheClockUseCaseUnderTest(t)
		fixture.kCandleRepository.EXPECT().FindBySymbolAndOpenTime(mock.Anything, "BTCUSDT", at(9, 0)).Return(kCandleAt(at(9, 0), "110"), nil).Once()

		kCandleDto, err := fixture.kCandleUseCase.Get(t.Context(), "BTCUSDT", at(9, 0))

		assert.NoError(t, err)
		assert.True(t, decimal.RequireFromString("110").Equal(kCandleDto.Close))
	})

	t.Run("hands back the updated figures", func(t *testing.T) {
		fixture := newRoundTheClockUseCaseUnderTest(t)
		fixture.kCandleRepository.EXPECT().Update(mock.Anything, mock.Anything).Return(kCandleAt(at(9, 0), "120"), nil).Once()

		kCandleDto, err := fixture.kCandleUseCase.Update(t.Context(), writeDtoAt(at(9, 0), "120"))

		assert.NoError(t, err)
		assert.True(t, decimal.RequireFromString("120").Equal(kCandleDto.Close))
	})

	t.Run("reports a candle that does not exist as not found", func(t *testing.T) {
		fixture := newRoundTheClockUseCaseUnderTest(t)
		fixture.kCandleRepository.EXPECT().Delete(mock.Anything, "BTCUSDT", at(9, 0)).Return(ErrKCandleNotFound).Once()

		err := fixture.kCandleUseCase.Delete(t.Context(), "BTCUSDT", at(9, 0))

		assert.ErrorIs(t, err, ErrKCandleNotFound)
	})

	t.Run("removes the named candle", func(t *testing.T) {
		fixture := newRoundTheClockUseCaseUnderTest(t)
		fixture.kCandleRepository.EXPECT().Delete(mock.Anything, "BTCUSDT", at(9, 0)).Return(nil).Once()

		err := fixture.kCandleUseCase.Delete(t.Context(), "BTCUSDT", at(9, 0))

		assert.NoError(t, err)
	})
}
