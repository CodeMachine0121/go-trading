package kcandle

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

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

type serviceUnderTest struct {
	kCandleService          *KCandleService
	kCandleRepository       *MockKCandleRepository
	tradingSymbolRepository *tradingsymbol.MockTradingSymbolRepository
}

func newServiceUnderTest(t *testing.T) serviceUnderTest {
	controller := gomock.NewController(t)
	kCandleRepository := NewMockKCandleRepository(controller)
	now := func() time.Time { return currentTime }
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(controller)
	// 這一份測試裡的每一檔都是全天候交易的，所以一段時間裡每一分鐘都算數。
	tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).
		Return(tradingsymbol.TradingSymbol{Market: string(market.MarketCrypto)}, true, nil).AnyTimes()

	return serviceUnderTest{
		kCandleService: NewKCandleService(
			kCandleRepository, NewMockKCandleSummaryDayRepository(controller), tradingSymbolRepository, tradingSymbolRepository, now, testsupport.MarketCatalog(), queryMaxResults, nil),
		kCandleRepository:       kCandleRepository,
		tradingSymbolRepository: tradingSymbolRepository,
	}
}

func TestGetKCandlesInRange(t *testing.T) {
	t.Run("returns every candle in the range, earliest first", func(t *testing.T) {
		fixture := newServiceUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			FindInRange(gomock.Any(), gomock.Any(), queryMaxResults+1).
			Return([]KCandle{
				kCandleAt(at(9, 0), "100"),
				kCandleAt(at(9, 5), "101"),
				kCandleAt(at(9, 10), "102"),
			}, nil)

		kCandleDtos, err := fixture.kCandleService.GetKCandlesInRange(t.Context(), KCandleQueryDto{
			Symbol: "BTCUSDT", StartTime: at(9, 0), EndTime: at(9, 10),
		})

		assert.NoError(t, err)
		assert.Len(t, kCandleDtos, 3)
		assert.Equal(t, at(9, 0), kCandleDtos[0].OpenTime)
		assert.Equal(t, at(9, 5), kCandleDtos[1].OpenTime)
		assert.Equal(t, at(9, 10), kCandleDtos[2].OpenTime)
	})

	t.Run("returns an empty list rather than an error when nothing falls in the range", func(t *testing.T) {
		fixture := newServiceUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			FindInRange(gomock.Any(), gomock.Any(), queryMaxResults+1).
			Return([]KCandle{}, nil)

		kCandleDtos, err := fixture.kCandleService.GetKCandlesInRange(t.Context(), KCandleQueryDto{
			Symbol: "BTCUSDT", StartTime: at(11, 0), EndTime: at(12, 0),
		})

		assert.NoError(t, err)
		assert.Empty(t, kCandleDtos)
	})

	t.Run("passes the trading symbol and range through to storage", func(t *testing.T) {
		fixture := newServiceUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			FindInRange(gomock.Any(), gomock.Any(), queryMaxResults+1).
			DoAndReturn(func(_ context.Context, query KCandleQueryDomain, limit int) ([]KCandle, error) {
				assert.Equal(t, "ETHUSDT", query.Symbol())
				assert.Equal(t, at(9, 1), query.StartTime())
				assert.Equal(t, at(9, 9), query.EndTime())
				return []KCandle{}, nil
			})

		kCandleDtos, err := fixture.kCandleService.GetKCandlesInRange(t.Context(), KCandleQueryDto{
			Symbol: "ETHUSDT", StartTime: at(9, 1), EndTime: at(9, 9),
		})

		assert.NoError(t, err)
		assert.Empty(t, kCandleDtos)
	})

	t.Run("returns the full page when the range holds exactly the maximum", func(t *testing.T) {
		fixture := newServiceUnderTest(t)
		storedKCandles := make([]KCandle, 0, queryMaxResults)
		for index := range queryMaxResults {
			storedKCandles = append(storedKCandles, kCandleAt(at(9, 0).Add(time.Duration(index)*5*time.Minute), "100"))
		}
		fixture.kCandleRepository.EXPECT().
			FindInRange(gomock.Any(), gomock.Any(), queryMaxResults+1).
			Return(storedKCandles, nil)

		kCandleDtos, err := fixture.kCandleService.GetKCandlesInRange(t.Context(), KCandleQueryDto{
			Symbol: "BTCUSDT", StartTime: at(9, 0), EndTime: at(23, 0),
		})

		assert.NoError(t, err)
		assert.Len(t, kCandleDtos, queryMaxResults)
	})

	t.Run("refuses a range holding more than the maximum", func(t *testing.T) {
		fixture := newServiceUnderTest(t)
		storedKCandles := make([]KCandle, 0, queryMaxResults+1)
		for index := range queryMaxResults + 1 {
			storedKCandles = append(storedKCandles, kCandleAt(at(9, 0).Add(time.Duration(index)*5*time.Minute), "100"))
		}
		fixture.kCandleRepository.EXPECT().
			FindInRange(gomock.Any(), gomock.Any(), queryMaxResults+1).
			Return(storedKCandles, nil)

		kCandleDtos, err := fixture.kCandleService.GetKCandlesInRange(t.Context(), KCandleQueryDto{
			Symbol: "BTCUSDT", StartTime: at(9, 0), EndTime: at(23, 0),
		})

		assert.ErrorIs(t, err, ErrKCandleValidation)
		assert.Contains(t, err.Error(), "時間區間過大")
		assert.Nil(t, kCandleDtos)
	})

	t.Run("never reaches storage when the query breaks a rule", func(t *testing.T) {
		fixture := newServiceUnderTest(t)

		_, err := fixture.kCandleService.GetKCandlesInRange(t.Context(), KCandleQueryDto{
			Symbol: "", StartTime: at(9, 0), EndTime: at(9, 10),
		})

		assert.ErrorIs(t, err, ErrKCandleValidation)
	})

	t.Run("reports a storage failure", func(t *testing.T) {
		fixture := newServiceUnderTest(t)
		storageFailure := errors.New("storage unreachable")
		fixture.kCandleRepository.EXPECT().
			FindInRange(gomock.Any(), gomock.Any(), queryMaxResults+1).
			Return(nil, storageFailure)

		_, err := fixture.kCandleService.GetKCandlesInRange(t.Context(), KCandleQueryDto{
			Symbol: "BTCUSDT", StartTime: at(9, 0), EndTime: at(9, 10),
		})

		assert.ErrorIs(t, err, storageFailure)
	})
}

func TestGetKCandleSeries(t *testing.T) {
	t.Run("merges the candles of each bucket into one, earliest first", func(t *testing.T) {
		fixture := newServiceUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			FindInRange(gomock.Any(), gomock.Any(), 3*60).
			Return([]KCandle{
				kCandleAt(at(9, 0), "100"),
				kCandleAt(at(9, 55), "150"),
				kCandleAt(at(11, 0), "200"),
			}, nil)

		seriesDto, err := fixture.kCandleService.GetKCandleSeries(t.Context(), KCandleSeriesQueryDto{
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
		fixture := newServiceUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			FindInRange(gomock.Any(), gomock.Any(), 3*60).
			Return([]KCandle{kCandleAt(at(10, 5), "100"), kCandleAt(at(12, 30), "200")}, nil)

		seriesDto, err := fixture.kCandleService.GetKCandleSeries(t.Context(), KCandleSeriesQueryDto{
			Symbol: "BTCUSDT", StartTime: at(10, 0), EndTime: at(12, 59), Interval: "1h",
		})

		assert.NoError(t, err)
		assert.Len(t, seriesDto.KCandles, 2)
		assert.Equal(t, at(10, 0), seriesDto.KCandles[0].OpenTime)
		assert.Equal(t, at(12, 0), seriesDto.KCandles[1].OpenTime)
	})

	t.Run("returns an empty series rather than an error when nothing falls in the range", func(t *testing.T) {
		fixture := newServiceUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
			Return([]KCandle{}, nil)

		seriesDto, err := fixture.kCandleService.GetKCandleSeries(t.Context(), KCandleSeriesQueryDto{
			Symbol: "BTCUSDT", StartTime: at(9, 0), EndTime: at(10, 0), Interval: "1h",
		})

		assert.NoError(t, err)
		assert.Empty(t, seriesDto.KCandles)
		assert.Equal(t, "BTCUSDT", seriesDto.Symbol)
		assert.Equal(t, "1h", seriesDto.Interval)
	})

	t.Run("aggregating at one minute leaves every candle as it was", func(t *testing.T) {
		fixture := newServiceUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			FindInRange(gomock.Any(), gomock.Any(), 11).
			Return([]KCandle{
				kCandleAt(at(9, 0), "100"),
				kCandleAt(at(9, 5), "101"),
				kCandleAt(at(9, 10), "102"),
			}, nil)

		seriesDto, err := fixture.kCandleService.GetKCandleSeries(t.Context(), KCandleSeriesQueryDto{
			Symbol: "BTCUSDT", StartTime: at(9, 0), EndTime: at(9, 10), Interval: "1m",
		})

		assert.NoError(t, err)
		assert.Len(t, seriesDto.KCandles, 3)
		assert.Equal(t, at(9, 5), seriesDto.KCandles[1].OpenTime)
		assert.True(t, decimal.RequireFromString("101").Equal(seriesDto.KCandles[1].Close))
	})

	t.Run("never reaches storage when the range is cut into too many buckets", func(t *testing.T) {
		fixture := newServiceUnderTest(t)

		_, err := fixture.kCandleService.GetKCandleSeries(t.Context(), KCandleSeriesQueryDto{
			Symbol:    "BTCUSDT",
			StartTime: at(0, 0),
			// 剛好 1000 格還在上限之內，多一格才是「要太多」。
			EndTime:  at(0, 0).Add(time.Duration(queryMaxResults+1) * 5 * time.Minute),
			Interval: "5m",
		})

		assert.ErrorIs(t, err, ErrKCandleValidation)
		assert.Contains(t, err.Error(), "時間區間過大，請縮小區間")
	})

	t.Run("answers the same range at a longer interval", func(t *testing.T) {
		fixture := newServiceUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
			Return([]KCandle{kCandleAt(at(9, 0), "100")}, nil)

		seriesDto, err := fixture.kCandleService.GetKCandleSeries(t.Context(), KCandleSeriesQueryDto{
			Symbol:    "BTCUSDT",
			StartTime: at(0, 0),
			EndTime:   at(0, 0).Add(time.Duration(queryMaxResults) * 5 * time.Minute),
			Interval:  "1d",
		})

		assert.NoError(t, err)
		assert.Len(t, seriesDto.KCandles, 1)
	})

	t.Run("never reaches storage when the interval is one nobody offers", func(t *testing.T) {
		fixture := newServiceUnderTest(t)

		_, err := fixture.kCandleService.GetKCandleSeries(t.Context(), KCandleSeriesQueryDto{
			Symbol: "BTCUSDT", StartTime: at(9, 0), EndTime: at(10, 0), Interval: "7m",
		})

		assert.ErrorIs(t, err, ErrKCandleValidation)
		assert.Contains(t, err.Error(), "彙總刻度只能是")
	})

	t.Run("never reaches storage when the query breaks a range rule", func(t *testing.T) {
		fixture := newServiceUnderTest(t)

		_, err := fixture.kCandleService.GetKCandleSeries(t.Context(), KCandleSeriesQueryDto{
			Symbol: "", StartTime: at(9, 0), EndTime: at(10, 0), Interval: "1h",
		})

		assert.ErrorIs(t, err, ErrKCandleValidation)
		assert.Contains(t, err.Error(), "必須指定交易標的")
	})

	t.Run("reports a storage failure", func(t *testing.T) {
		fixture := newServiceUnderTest(t)
		storageFailure := errors.New("storage unreachable")
		fixture.kCandleRepository.EXPECT().
			FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
			Return(nil, storageFailure)

		_, err := fixture.kCandleService.GetKCandleSeries(t.Context(), KCandleSeriesQueryDto{
			Symbol: "BTCUSDT", StartTime: at(9, 0), EndTime: at(10, 0), Interval: "1h",
		})

		assert.ErrorIs(t, err, storageFailure)
	})
}

func TestSaveKCandle(t *testing.T) {
	t.Run("stores the candle, auto-registers the symbol as unwatched, and returns what was stored", func(t *testing.T) {
		fixture := newServiceUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			Save(gomock.Any(), gomock.Any()).
			Return(kCandleAt(at(9, 0), "120"), nil)
		fixture.tradingSymbolRepository.EXPECT().
			RegisterAll(gomock.Any(), []tradingsymbol.TradingSymbol{{Symbol: "BTCUSDT"}}).
			Return(nil)

		kCandleDto, err := fixture.kCandleService.SaveKCandle(t.Context(), writeDtoAt(at(9, 0), "120"))

		assert.NoError(t, err)
		assert.Equal(t, "BTCUSDT", kCandleDto.Symbol)
		assert.Equal(t, at(9, 0), kCandleDto.OpenTime)
		assert.True(t, decimal.RequireFromString("120").Equal(kCandleDto.Close))
	})

	t.Run("reports a failure auto-registering the symbol", func(t *testing.T) {
		fixture := newServiceUnderTest(t)
		storageFailure := errors.New("registry unreachable")
		fixture.kCandleRepository.EXPECT().
			Save(gomock.Any(), gomock.Any()).
			Return(kCandleAt(at(9, 0), "120"), nil)
		fixture.tradingSymbolRepository.EXPECT().
			RegisterAll(gomock.Any(), []tradingsymbol.TradingSymbol{{Symbol: "BTCUSDT"}}).
			Return(storageFailure)

		_, err := fixture.kCandleService.SaveKCandle(t.Context(), writeDtoAt(at(9, 0), "120"))

		assert.ErrorIs(t, err, storageFailure)
	})

	t.Run("never reaches storage when the candle breaks a rule", func(t *testing.T) {
		fixture := newServiceUnderTest(t)

		_, err := fixture.kCandleService.SaveKCandle(
			t.Context(), writeDtoAt(at(9, 3).Add(30*time.Second), "120"))

		assert.ErrorIs(t, err, ErrKCandleValidation)
	})

	t.Run("reports a storage failure", func(t *testing.T) {
		fixture := newServiceUnderTest(t)
		storageFailure := errors.New("storage unreachable")
		fixture.kCandleRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Return(KCandle{}, storageFailure)

		_, err := fixture.kCandleService.SaveKCandle(t.Context(), writeDtoAt(at(9, 0), "120"))

		assert.ErrorIs(t, err, storageFailure)
	})
}

func TestGetKCandle(t *testing.T) {
	t.Run("returns the named candle", func(t *testing.T) {
		fixture := newServiceUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			FindOne(gomock.Any(), "BTCUSDT", at(9, 0)).
			Return(kCandleAt(at(9, 0), "110"), nil)

		kCandleDto, err := fixture.kCandleService.GetKCandle(t.Context(), "BTCUSDT", at(9, 0))

		assert.NoError(t, err)
		assert.Equal(t, at(9, 0), kCandleDto.OpenTime)
		assert.True(t, decimal.RequireFromString("110").Equal(kCandleDto.Close))
	})

	t.Run("reports that a candle which does not exist was not found", func(t *testing.T) {
		fixture := newServiceUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			FindOne(gomock.Any(), "BTCUSDT", at(9, 0)).
			Return(KCandle{}, ErrKCandleNotFound)

		_, err := fixture.kCandleService.GetKCandle(t.Context(), "BTCUSDT", at(9, 0))

		assert.ErrorIs(t, err, ErrKCandleNotFound)
	})
}

func TestUpdateKCandle(t *testing.T) {
	t.Run("replaces the figures of an existing candle", func(t *testing.T) {
		fixture := newServiceUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			Update(gomock.Any(), gomock.Any()).
			Return(kCandleAt(at(9, 0), "120"), nil)

		kCandleDto, err := fixture.kCandleService.UpdateKCandle(t.Context(), writeDtoAt(at(9, 0), "120"))

		assert.NoError(t, err)
		assert.True(t, decimal.RequireFromString("120").Equal(kCandleDto.Close))
	})

	t.Run("reports that a candle which does not exist was not found", func(t *testing.T) {
		fixture := newServiceUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			Update(gomock.Any(), gomock.Any()).
			Return(KCandle{}, ErrKCandleNotFound)

		_, err := fixture.kCandleService.UpdateKCandle(t.Context(), writeDtoAt(at(9, 0), "120"))

		assert.ErrorIs(t, err, ErrKCandleNotFound)
	})

	t.Run("leaves the stored candle untouched when the new figures break a rule", func(t *testing.T) {
		fixture := newServiceUnderTest(t)
		brokenWriteDto := writeDtoAt(at(9, 0), "120")
		brokenWriteDto.High = decimal.RequireFromString("90")
		brokenWriteDto.Low = decimal.RequireFromString("100")

		_, err := fixture.kCandleService.UpdateKCandle(t.Context(), brokenWriteDto)

		assert.ErrorIs(t, err, ErrKCandleValidation)
		assert.Contains(t, err.Error(), "最高價不得低於最低價")
	})
}

func TestDeleteKCandle(t *testing.T) {
	t.Run("removes the named candle", func(t *testing.T) {
		fixture := newServiceUnderTest(t)
		fixture.kCandleRepository.EXPECT().Delete(gomock.Any(), "BTCUSDT", at(9, 0)).Return(nil)

		err := fixture.kCandleService.DeleteKCandle(t.Context(), "BTCUSDT", at(9, 0))

		assert.NoError(t, err)
	})

	t.Run("reports that a candle which does not exist was not found", func(t *testing.T) {
		fixture := newServiceUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			Delete(gomock.Any(), "BTCUSDT", at(9, 0)).
			Return(ErrKCandleNotFound)

		err := fixture.kCandleService.DeleteKCandle(t.Context(), "BTCUSDT", at(9, 0))

		assert.ErrorIs(t, err, ErrKCandleNotFound)
	})
}

// 服務把交易標的換成它所屬的市場，序列查詢才問得出「這一段裡有幾根」。
func TestGetKCandleSeriesPicksTheIntervalByTheSymbolsOwnMarket(t *testing.T) {
	// 台北 09:00–13:30 換算成世界標準時間是 01:00–05:30；2026-09-07 是週一。
	dayStart := time.Date(2026, 9, 7, 3, 0, 0, 0, time.UTC)
	dayEnd := dayStart.Add(24 * time.Hour)
	displayableCandleCount := 400

	buildService := func(t *testing.T, market market.MarketVo) (*KCandleService, *MockKCandleRepository) {
		t.Helper()

		controller := gomock.NewController(t)
		kCandleRepository := NewMockKCandleRepository(controller)
		tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(controller)
		tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "2330").
			Return(tradingsymbol.TradingSymbol{Symbol: "2330", Market: string(market)}, true, nil)
		now := func() time.Time { return currentTime }

		return NewKCandleService(
			kCandleRepository, NewMockKCandleSummaryDayRepository(controller), tradingSymbolRepository, tradingSymbolRepository, now, testsupport.MarketCatalog(), queryMaxResults, nil,
		), kCandleRepository
	}

	t.Run("會收盤的市場：一整天只有一個交易時段那麼多根，挑得到一分鐘", func(t *testing.T) {
		kCandleService, kCandleRepository := buildService(t, market.MarketTaiwanStock)
		// 一整天涵蓋一個交易時段共 271 格，加上多留的一格；一分鐘刻度下一格就是一根。
		kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), 272).
			Return([]KCandle{}, nil)

		seriesDto, err := kCandleService.GetKCandleSeries(t.Context(), KCandleSeriesQueryDto{
			Symbol: "2330", StartTime: dayStart, EndTime: dayEnd,
			DisplayableCandleCount: &displayableCandleCount,
		})

		require.NoError(t, err)
		assert.Equal(t, "1m", seriesDto.Interval)
	})

	t.Run("全天候市場：同一段一分鐘要 1440 根，退到五分鐘", func(t *testing.T) {
		kCandleService, kCandleRepository := buildService(t, market.MarketCrypto)
		// 288 根加上多留的一格，五分鐘刻度下一格是五根。
		kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), (288+1)*5).
			Return([]KCandle{}, nil)

		seriesDto, err := kCandleService.GetKCandleSeries(t.Context(), KCandleSeriesQueryDto{
			Symbol: "2330", StartTime: dayStart, EndTime: dayEnd,
			DisplayableCandleCount: &displayableCandleCount,
		})

		require.NoError(t, err)
		assert.Equal(t, "5m", seriesDto.Interval)
	})

	t.Run("讀不到交易標的就不往下走", func(t *testing.T) {
		controller := gomock.NewController(t)
		tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(controller)
		tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "2330").
			Return(tradingsymbol.TradingSymbol{}, false, errors.New("資料庫讀不到"))
		now := func() time.Time { return currentTime }

		kCandleService := NewKCandleService(
			NewMockKCandleRepository(controller), NewMockKCandleSummaryDayRepository(controller), tradingSymbolRepository, tradingSymbolRepository, now,
			testsupport.MarketCatalog(), queryMaxResults, nil)

		_, err := kCandleService.GetKCandleSeries(t.Context(), KCandleSeriesQueryDto{
			Symbol: "2330", StartTime: dayStart, EndTime: dayEnd,
			DisplayableCandleCount: &displayableCandleCount,
		})

		assert.ErrorContains(t, err, "資料庫讀不到")
	})
}

func handWrittenKCandleAt(openTime time.Time, closePrice string) KCandleWriteDto {
	kCandle := kCandleAt(openTime, closePrice)
	return KCandleWriteDto{
		Symbol: kCandle.Symbol, OpenTime: kCandle.OpenTime,
		Open: kCandle.Open, High: kCandle.High, Low: kCandle.Low, Close: kCandle.Close,
		Volume: kCandle.Volume, QuoteVolume: kCandle.QuoteVolume,
		TakerBuyBaseVolume: kCandle.TakerBuyBaseVolume, TakerBuyQuoteVolume: kCandle.TakerBuyQuoteVolume,
	}
}

type applicationUnderTest struct {
	kCandleApplication *KCandleApplication
	kCandleRepository  *MockKCandleRepository
}

// newApplicationUnderTest wires the real domain service and models, mocking only storage and the
// clock.
func newApplicationUnderTest(t *testing.T) applicationUnderTest {
	controller := gomock.NewController(t)
	kCandleRepository := NewMockKCandleRepository(controller)
	now := func() time.Time { return at(12, 0) }
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(controller)
	// 這一份測試裡的每一檔都是全天候交易的，所以一段時間裡每一分鐘都算數。
	tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).
		Return(tradingsymbol.TradingSymbol{Market: string(market.MarketCrypto)}, true, nil).AnyTimes()
	tradingSymbolRepository.EXPECT().RegisterAll(gomock.Any(), gomock.Any()).
		Return(nil).AnyTimes()

	kCandleService := NewKCandleService(
		kCandleRepository, NewMockKCandleSummaryDayRepository(controller), tradingSymbolRepository, tradingSymbolRepository, now, testsupport.CryptoOnlyMarketCatalog(), queryMaxResults, nil)

	return applicationUnderTest{
		kCandleApplication: NewKCandleApplication(kCandleService),
		kCandleRepository:  kCandleRepository,
	}
}

func TestKCandleApplicationSave(t *testing.T) {
	t.Run("stores a valid candle and hands back what was stored", func(t *testing.T) {
		fixture := newApplicationUnderTest(t)
		fixture.kCandleRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Return(kCandleAt(at(9, 0), "120"), nil)

		kCandleDto, err := fixture.kCandleApplication.SaveKCandle(t.Context(), handWrittenKCandleAt(at(9, 0), "120"))

		assert.NoError(t, err)
		assert.Equal(t, "BTCUSDT", kCandleDto.Symbol)
		assert.True(t, decimal.RequireFromString("120").Equal(kCandleDto.Close))
	})

	t.Run("refuses a candle whose open time is off the one minute mark", func(t *testing.T) {
		fixture := newApplicationUnderTest(t)

		_, err := fixture.kCandleApplication.SaveKCandle(
			t.Context(), handWrittenKCandleAt(at(9, 3).Add(30*time.Second), "120"))

		assert.ErrorIs(t, err, ErrKCandleValidation)
		assert.Contains(t, err.Error(), "起始時間必須落在1分鐘刻度上")
	})

	t.Run("refuses a candle whose open time points into the future", func(t *testing.T) {
		fixture := newApplicationUnderTest(t)

		_, err := fixture.kCandleApplication.SaveKCandle(t.Context(), handWrittenKCandleAt(at(12, 5), "120"))

		assert.ErrorIs(t, err, ErrKCandleValidation)
		assert.Contains(t, err.Error(), "起始時間不得指向未來")
	})
}

func TestKCandleApplicationGetInRange(t *testing.T) {
	t.Run("hands back the candles earliest first", func(t *testing.T) {
		fixture := newApplicationUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			FindInRange(gomock.Any(), gomock.Any(), queryMaxResults+1).
			Return([]KCandle{kCandleAt(at(9, 0), "100"), kCandleAt(at(9, 5), "101")}, nil)

		kCandleDtos, err := fixture.kCandleApplication.GetKCandlesInRange(t.Context(), KCandleQueryDto{
			Symbol: "BTCUSDT", StartTime: at(9, 0), EndTime: at(9, 10),
		})

		assert.NoError(t, err)
		assert.Len(t, kCandleDtos, 2)
		assert.Equal(t, at(9, 0), kCandleDtos[0].OpenTime)
	})

	t.Run("refuses a query with no trading symbol", func(t *testing.T) {
		fixture := newApplicationUnderTest(t)

		_, err := fixture.kCandleApplication.GetKCandlesInRange(t.Context(), KCandleQueryDto{
			Symbol: "", StartTime: at(9, 0), EndTime: at(9, 10),
		})

		assert.ErrorIs(t, err, ErrKCandleValidation)
		assert.Contains(t, err.Error(), "必須指定交易標的")
	})
}

func TestKCandleApplicationGetSeries(t *testing.T) {
	t.Run("hands back one candle per bucket, earliest first", func(t *testing.T) {
		fixture := newApplicationUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			FindInRange(gomock.Any(), gomock.Any(), 2*60).
			Return([]KCandle{
				kCandleAt(at(9, 55), "150"),
				kCandleAt(at(9, 0), "100"),
				kCandleAt(at(10, 0), "200"),
			}, nil)

		seriesDto, err := fixture.kCandleApplication.GetKCandleSeries(t.Context(), KCandleSeriesQueryDto{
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
		fixture := newApplicationUnderTest(t)

		_, err := fixture.kCandleApplication.GetKCandleSeries(t.Context(), KCandleSeriesQueryDto{
			Symbol:    "BTCUSDT",
			StartTime: at(0, 0),
			// 剛好 1000 格還在上限之內，多一格才是「要太多」。
			EndTime:  at(0, 0).Add(time.Duration(queryMaxResults+1) * 5 * time.Minute),
			Interval: "5m",
		})

		assert.ErrorIs(t, err, ErrKCandleValidation)
		assert.Contains(t, err.Error(), "時間區間過大，請縮小區間")
	})
}

func TestKCandleApplicationGetUpdateDelete(t *testing.T) {
	t.Run("hands back the named candle", func(t *testing.T) {
		fixture := newApplicationUnderTest(t)
		fixture.kCandleRepository.EXPECT().FindOne(gomock.Any(), "BTCUSDT", at(9, 0)).Return(kCandleAt(at(9, 0), "110"), nil)

		kCandleDto, err := fixture.kCandleApplication.GetKCandle(t.Context(), "BTCUSDT", at(9, 0))

		assert.NoError(t, err)
		assert.True(t, decimal.RequireFromString("110").Equal(kCandleDto.Close))
	})

	t.Run("hands back the updated figures", func(t *testing.T) {
		fixture := newApplicationUnderTest(t)
		fixture.kCandleRepository.EXPECT().Update(gomock.Any(), gomock.Any()).Return(kCandleAt(at(9, 0), "120"), nil)

		kCandleDto, err := fixture.kCandleApplication.UpdateKCandle(t.Context(), handWrittenKCandleAt(at(9, 0), "120"))

		assert.NoError(t, err)
		assert.True(t, decimal.RequireFromString("120").Equal(kCandleDto.Close))
	})

	t.Run("reports a candle that does not exist as not found", func(t *testing.T) {
		fixture := newApplicationUnderTest(t)
		fixture.kCandleRepository.EXPECT().Delete(gomock.Any(), "BTCUSDT", at(9, 0)).Return(ErrKCandleNotFound)

		err := fixture.kCandleApplication.DeleteKCandle(t.Context(), "BTCUSDT", at(9, 0))

		assert.ErrorIs(t, err, ErrKCandleNotFound)
	})

	t.Run("removes the named candle", func(t *testing.T) {
		fixture := newApplicationUnderTest(t)
		fixture.kCandleRepository.EXPECT().Delete(gomock.Any(), "BTCUSDT", at(9, 0)).Return(nil)

		err := fixture.kCandleApplication.DeleteKCandle(t.Context(), "BTCUSDT", at(9, 0))

		assert.NoError(t, err)
	})
}
