package persistence

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
)

// preallocationCeiling caps upfront slice capacity, since aggregated read limits can reach hundreds of thousands even over an empty table.
const preallocationCeiling = 1000

// figureColumns are named explicitly so zero figures are written rather than skipped.
var figureColumns = []string{
	"open", "high", "low", "close",
	"volume", "quote_volume", "taker_buy_base_volume", "taker_buy_quote_volume",
}

type KCandleRepository struct {
	database            *gorm.DB
	summaryInvalidation kCandleSummaryInvalidation[entities.KCandleSummaryDay, entities.KCandleSummary]
}

func NewKCandleRepository(database *gorm.DB) *KCandleRepository {
	return &KCandleRepository{database: database}
}

func (kCandleRepository *KCandleRepository) Save(
	executionContext context.Context, kCandle entities.KCandle,
) (entities.KCandle, error) {
	transactionError := kCandleRepository.database.WithContext(executionContext).Transaction(
		func(transaction *gorm.DB) error {
			result := transaction.
				Clauses(clause.OnConflict{
					Columns:   []clause.Column{{Name: "symbol"}, {Name: "open_time"}},
					DoUpdates: clause.AssignmentColumns(figureColumns),
				}).
				Create(&kCandle)
			if result.Error != nil {
				return fmt.Errorf("save k candle: %w", result.Error)
			}

			return kCandleRepository.summaryInvalidation.invalidate(
				transaction, kCandle.Symbol, []time.Time{kCandle.OpenTime})
		})
	if transactionError != nil {
		return entities.KCandle{}, transactionError
	}

	return kCandle, nil
}

// SaveAllIfAbsent inserts new candles in one statement (per-row round trips dominate multi-year backfills) and returns the count stored; an empty input skips the store because the driver rejects empty inserts.
func (kCandleRepository *KCandleRepository) SaveAllIfAbsent(
	executionContext context.Context, kCandles []entities.KCandle,
) (int, error) {
	if len(kCandles) == 0 {
		return 0, nil
	}

	storedCount := 0
	transactionError := kCandleRepository.database.WithContext(executionContext).Transaction(
		func(transaction *gorm.DB) error {
			result := transaction.
				Clauses(clause.OnConflict{
					Columns:   []clause.Column{{Name: "symbol"}, {Name: "open_time"}},
					DoNothing: true,
				}).
				Create(&kCandles)
			if result.Error != nil {
				return fmt.Errorf("save k candles if absent: %w", result.Error)
			}
			storedCount = int(result.RowsAffected)
			if storedCount == 0 {
				return nil
			}

			openTimesBySymbol := make(map[string][]time.Time, 1)
			for _, stored := range kCandles {
				openTimesBySymbol[stored.Symbol] = append(openTimesBySymbol[stored.Symbol], stored.OpenTime)
			}
			for symbol, openTimes := range openTimesBySymbol {
				if invalidationError := kCandleRepository.summaryInvalidation.invalidate(
					transaction, symbol, openTimes); invalidationError != nil {
					return invalidationError
				}
			}

			return nil
		})
	if transactionError != nil {
		return 0, transactionError
	}

	return storedCount, nil
}

// CountInRange counts candles in the inclusive range.
func (kCandleRepository *KCandleRepository) CountInRange(
	executionContext context.Context, symbol string, startTime time.Time, endTime time.Time,
) (int, error) {
	heldCount := int64(0)

	result := kCandleRepository.database.WithContext(executionContext).
		Model(&entities.KCandle{}).
		Where(clause.Eq{Column: "symbol", Value: symbol}).
		Where(clause.Gte{Column: "open_time", Value: startTime.UTC()}).
		Where(clause.Lte{Column: "open_time", Value: endTime.UTC()}).
		Count(&heldCount)
	if result.Error != nil {
		return 0, fmt.Errorf("count k candles: %w", result.Error)
	}

	return int(heldCount), nil
}

func (kCandleRepository *KCandleRepository) Update(
	executionContext context.Context, kCandle entities.KCandle,
) (entities.KCandle, error) {
	transactionError := kCandleRepository.database.WithContext(executionContext).Transaction(
		func(transaction *gorm.DB) error {
			result := transaction.
				Model(&entities.KCandle{}).
				Where(&entities.KCandle{Symbol: kCandle.Symbol, OpenTime: kCandle.OpenTime}).
				Select(figureColumns).
				Updates(kCandle)
			if result.Error != nil {
				return fmt.Errorf("update k candle: %w", result.Error)
			}
			if result.RowsAffected == 0 {
				return domains.ErrKCandleNotFound
			}

			return kCandleRepository.summaryInvalidation.invalidate(
				transaction, kCandle.Symbol, []time.Time{kCandle.OpenTime})
		})
	if transactionError != nil {
		return entities.KCandle{}, transactionError
	}

	return kCandle, nil
}

func (kCandleRepository *KCandleRepository) FindOne(
	executionContext context.Context, symbol string, openTime time.Time,
) (entities.KCandle, error) {
	var kCandle entities.KCandle

	result := kCandleRepository.database.WithContext(executionContext).
		Where(&entities.KCandle{Symbol: symbol, OpenTime: openTime}).
		First(&kCandle)
	if errors.Is(result.Error, gorm.ErrRecordNotFound) {
		return entities.KCandle{}, domains.ErrKCandleNotFound
	}
	if result.Error != nil {
		return entities.KCandle{}, fmt.Errorf("find k candle: %w", result.Error)
	}

	return kCandle, nil
}

// FindInRange returns at most limit candles in the inclusive range, earliest first.
func (kCandleRepository *KCandleRepository) FindInRange(
	executionContext context.Context, query domains.KCandleQueryDomain, limit int,
) ([]entities.KCandle, error) {
	kCandles := make([]entities.KCandle, 0, min(limit, preallocationCeiling))

	result := kCandleRepository.database.WithContext(executionContext).
		Clauses(clause.Where{Exprs: []clause.Expression{
			clause.Eq{Column: clause.Column{Name: "symbol"}, Value: query.Symbol()},
			clause.Gte{Column: clause.Column{Name: "open_time"}, Value: query.StartTime()},
			clause.Lte{Column: clause.Column{Name: "open_time"}, Value: query.EndTime()},
		}}).
		Order(clause.OrderByColumn{Column: clause.Column{Name: "open_time"}}).
		Limit(limit).
		Find(&kCandles)
	if result.Error != nil {
		return nil, fmt.Errorf("find k candles in range: %w", result.Error)
	}

	return kCandles, nil
}

// FindDistinctSymbols lets the database both de-duplicate and order.
func (kCandleRepository *KCandleRepository) FindDistinctSymbols(executionContext context.Context) ([]string, error) {
	symbols := make([]string, 0)

	result := kCandleRepository.database.WithContext(executionContext).
		Model(&entities.KCandle{}).
		Distinct().
		Order(clause.OrderByColumn{Column: clause.Column{Name: "symbol"}}).
		Pluck("symbol", &symbols)
	if result.Error != nil {
		return nil, fmt.Errorf("find distinct k candle symbols: %w", result.Error)
	}

	return symbols, nil
}

// FindLatest returns at most limit candles, newest first; reversing is the caller's concern.
func (kCandleRepository *KCandleRepository) FindLatest(
	executionContext context.Context, symbol string, limit int,
) ([]entities.KCandle, error) {
	kCandles := make([]entities.KCandle, 0, min(limit, preallocationCeiling))

	result := kCandleRepository.database.WithContext(executionContext).
		Where(&entities.KCandle{Symbol: symbol}).
		Order(clause.OrderByColumn{Column: clause.Column{Name: "open_time"}, Desc: true}).
		Limit(limit).
		Find(&kCandles)
	if result.Error != nil {
		return nil, fmt.Errorf("find latest k candles: %w", result.Error)
	}

	return kCandles, nil
}

// FindLatestBefore returns at most limit candles strictly before the cut-off, newest first, so a cut-off on a bucket edge reads the bucket ending there.
func (kCandleRepository *KCandleRepository) FindLatestBefore(
	executionContext context.Context, symbol string, cutoffTime time.Time, limit int,
) ([]entities.KCandle, error) {
	kCandles := make([]entities.KCandle, 0, min(limit, preallocationCeiling))

	result := kCandleRepository.database.WithContext(executionContext).
		Clauses(clause.Where{Exprs: []clause.Expression{
			clause.Eq{Column: clause.Column{Name: "symbol"}, Value: symbol},
			clause.Lt{Column: clause.Column{Name: "open_time"}, Value: cutoffTime},
		}}).
		Order(clause.OrderByColumn{Column: clause.Column{Name: "open_time"}, Desc: true}).
		Limit(limit).
		Find(&kCandles)
	if result.Error != nil {
		return nil, fmt.Errorf("find latest k candles before cutoff: %w", result.Error)
	}

	return kCandles, nil
}

func (kCandleRepository *KCandleRepository) Delete(
	executionContext context.Context, symbol string, openTime time.Time,
) error {
	return kCandleRepository.database.WithContext(executionContext).Transaction(
		func(transaction *gorm.DB) error {
			result := transaction.
				Where(&entities.KCandle{Symbol: symbol, OpenTime: openTime}).
				Delete(&entities.KCandle{})
			if result.Error != nil {
				return fmt.Errorf("delete k candle: %w", result.Error)
			}
			if result.RowsAffected == 0 {
				return domains.ErrKCandleNotFound
			}

			return kCandleRepository.summaryInvalidation.invalidate(transaction, symbol, []time.Time{openTime})
		})
}

// FindPriceExtremesInRange aggregates in the database because a week's holding is ten thousand one-minute candles, as on the contract side.
func (kCandleRepository *KCandleRepository) FindPriceExtremesInRange(
	executionContext context.Context, symbol string, startTime time.Time, endTime time.Time,
) (vo.PriceExtremesVo, error) {
	extremes := struct {
		HighestPrice decimal.NullDecimal
		LowestPrice  decimal.NullDecimal
	}{}

	result := kCandleRepository.database.WithContext(executionContext).
		Model(&entities.KCandle{}).
		Select("MAX(high) AS highest_price, MIN(low) AS lowest_price").
		Where(clause.Eq{Column: "symbol", Value: symbol}).
		Where(clause.Gte{Column: "open_time", Value: startTime.UTC()}).
		Where(clause.Lte{Column: "open_time", Value: endTime.UTC()}).
		Scan(&extremes)
	if result.Error != nil {
		return vo.PriceExtremesVo{}, fmt.Errorf("find price extremes: %w", result.Error)
	}
	if !extremes.HighestPrice.Valid || !extremes.LowestPrice.Valid {
		return vo.PriceExtremesVo{}, nil
	}

	return vo.PriceExtremesVo{
		HighestPrice: extremes.HighestPrice.Decimal,
		LowestPrice:  extremes.LowestPrice.Decimal,
		Has:          true,
	}, nil
}

func (kCandleRepository *KCandleRepository) FindLatestBySymbols(
	executionContext context.Context, symbols []string,
) ([]entities.KCandle, error) {
	requestedSymbols := slices.Clone(symbols)
	slices.Sort(requestedSymbols)
	requestedSymbols = slices.Compact(requestedSymbols)

	latestKCandles := []entities.KCandle{}
	if len(requestedSymbols) == 0 {
		return latestKCandles, nil
	}

	// GORM expands a Go slice into a parenthesised list, which cannot become one array parameter, so the symbols travel as one JSON array.
	encodedSymbols, encodeError := json.Marshal(requestedSymbols)
	if encodeError != nil {
		return nil, fmt.Errorf("encode symbols: %w", encodeError)
	}

	// Raw SQL because GORM cannot express a lateral join: DISTINCT ON or GROUP BY would read every candle of each symbol,
	// as PostgreSQL has no index skip-scan, while one backward probe of the symbol/open-time index per symbol reads one row each.
	result := kCandleRepository.database.WithContext(executionContext).
		Raw("SELECT latest.* FROM jsonb_array_elements_text(?::jsonb) AS requested(symbol) "+
			"CROSS JOIN LATERAL (SELECT * FROM ? WHERE symbol = requested.symbol ORDER BY open_time DESC LIMIT 1) AS latest "+
			"ORDER BY latest.symbol ASC",
			string(encodedSymbols), clause.Table{Name: entities.KCandle{}.TableName()}).
		Scan(&latestKCandles)
	if result.Error != nil {
		return nil, fmt.Errorf("find latest K candles of several symbols: %w", result.Error)
	}

	return latestKCandles, nil
}
