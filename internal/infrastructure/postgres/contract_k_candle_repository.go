package postgres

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

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

// contractFigureColumns are named explicitly so zero volume and trade count are written rather than skipped.
var contractFigureColumns = []string{
	"open", "high", "low", "close",
	"volume", "quote_volume", "taker_buy_base_volume", "taker_buy_quote_volume",
	"trade_count",
	"mark_open", "mark_high", "mark_low", "mark_close",
	"index_open", "index_high", "index_low", "index_close",
	"premium_index_open", "premium_index_high", "premium_index_low", "premium_index_close",
}

// laterLineColumns were added after candles were already stored, so they are the only columns a write may fill on an existing candle.
var laterLineColumns = []string{
	"index_open", "index_high", "index_low", "index_close",
	"premium_index_open", "premium_index_high", "premium_index_low", "premium_index_close",
}

// ContractKCandleRepository uses its own table so contract and spot candles with the same symbol and minute do not overwrite each other.
type ContractKCandleRepository struct {
	database            *gorm.DB
	summaryInvalidation kCandleSummaryInvalidation[contractkcandle.ContractKCandleSummaryDay, contractkcandle.ContractKCandleSummary]
}

func NewContractKCandleRepository(database *gorm.DB) *ContractKCandleRepository {
	return &ContractKCandleRepository{database: database}
}

func (contractKCandleRepository *ContractKCandleRepository) Save(
	executionContext context.Context, contractKCandle contractkcandle.ContractKCandle,
) (contractkcandle.ContractKCandle, error) {
	transactionError := contractKCandleRepository.database.WithContext(executionContext).Transaction(
		func(transaction *gorm.DB) error {
			result := transaction.
				Clauses(clause.OnConflict{
					Columns:   []clause.Column{{Name: "symbol"}, {Name: "open_time"}},
					DoUpdates: clause.AssignmentColumns(contractFigureColumns),
				}).
				Create(&contractKCandle)
			if result.Error != nil {
				return fmt.Errorf("save contract k candle: %w", result.Error)
			}

			return contractKCandleRepository.summaryInvalidation.invalidate(
				transaction, contractKCandle.Symbol, []time.Time{contractKCandle.OpenTime})
		})
	if transactionError != nil {
		return contractkcandle.ContractKCandle{}, transactionError
	}

	return contractKCandle, nil
}

// SaveAllIfAbsent inserts new candles in one statement and fills in index and premium lines on old candles that lack them without touching other figures, counting both; an empty input skips the store because the driver rejects empty inserts.
func (contractKCandleRepository *ContractKCandleRepository) SaveAllIfAbsent(
	executionContext context.Context, contractKCandles []contractkcandle.ContractKCandle,
) (int, error) {
	if len(contractKCandles) == 0 {
		return 0, nil
	}

	storedCount := 0
	transactionError := contractKCandleRepository.database.WithContext(executionContext).Transaction(
		func(transaction *gorm.DB) error {
			result := transaction.
				Clauses(clause.OnConflict{
					Columns:   []clause.Column{{Name: "symbol"}, {Name: "open_time"}},
					DoUpdates: clause.AssignmentColumns(laterLineColumns),
					Where: clause.Where{Exprs: []clause.Expression{clause.Or(
						clause.Eq{Column: clause.Column{
							Table: contractkcandle.ContractKCandle{}.TableName(), Name: "index_open"}, Value: nil},
						clause.Eq{Column: clause.Column{
							Table: contractkcandle.ContractKCandle{}.TableName(), Name: "premium_index_open"}, Value: nil},
					)}},
				}).
				Create(&contractKCandles)
			if result.Error != nil {
				return fmt.Errorf("save contract k candles if absent: %w", result.Error)
			}
			storedCount = int(result.RowsAffected)
			if storedCount == 0 {
				return nil
			}

			openTimesBySymbol := make(map[string][]time.Time, 1)
			for _, stored := range contractKCandles {
				openTimesBySymbol[stored.Symbol] = append(openTimesBySymbol[stored.Symbol], stored.OpenTime)
			}
			for symbol, openTimes := range openTimesBySymbol {
				if invalidationError := contractKCandleRepository.summaryInvalidation.invalidate(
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

// CountInRange counts complete candles in the inclusive range, excluding old ones missing the index and premium lines, since it decides whether a day is complete.
func (contractKCandleRepository *ContractKCandleRepository) CountInRange(
	executionContext context.Context, symbol string, startTime time.Time, endTime time.Time,
) (int, error) {
	heldCount := int64(0)

	result := contractKCandleRepository.database.WithContext(executionContext).
		Model(&contractkcandle.ContractKCandle{}).
		Where(clause.Eq{Column: "symbol", Value: symbol}).
		Where(clause.Gte{Column: "open_time", Value: startTime.UTC()}).
		Where(clause.Lte{Column: "open_time", Value: endTime.UTC()}).
		Where(clause.Neq{Column: "index_open", Value: nil}).
		Where(clause.Neq{Column: "premium_index_open", Value: nil}).
		Count(&heldCount)
	if result.Error != nil {
		return 0, fmt.Errorf("count contract k candles: %w", result.Error)
	}

	return int(heldCount), nil
}

func (contractKCandleRepository *ContractKCandleRepository) Update(
	executionContext context.Context, contractKCandle contractkcandle.ContractKCandle,
) (contractkcandle.ContractKCandle, error) {
	transactionError := contractKCandleRepository.database.WithContext(executionContext).Transaction(
		func(transaction *gorm.DB) error {
			result := transaction.
				Model(&contractkcandle.ContractKCandle{}).
				Where(&contractkcandle.ContractKCandle{
					Symbol: contractKCandle.Symbol, OpenTime: contractKCandle.OpenTime,
				}).
				Select(contractFigureColumns).
				Updates(contractKCandle)
			if result.Error != nil {
				return fmt.Errorf("update contract k candle: %w", result.Error)
			}
			if result.RowsAffected == 0 {
				return contractkcandle.ErrContractKCandleNotFound
			}

			return contractKCandleRepository.summaryInvalidation.invalidate(
				transaction, contractKCandle.Symbol, []time.Time{contractKCandle.OpenTime})
		})
	if transactionError != nil {
		return contractkcandle.ContractKCandle{}, transactionError
	}

	return contractKCandle, nil
}

func (contractKCandleRepository *ContractKCandleRepository) FindBySymbolAndOpenTime(
	executionContext context.Context, symbol string, openTime time.Time,
) (contractkcandle.ContractKCandle, error) {
	var contractKCandle contractkcandle.ContractKCandle

	result := contractKCandleRepository.database.WithContext(executionContext).
		Where(&contractkcandle.ContractKCandle{Symbol: symbol, OpenTime: openTime}).
		First(&contractKCandle)
	if errors.Is(result.Error, gorm.ErrRecordNotFound) {
		return contractkcandle.ContractKCandle{}, contractkcandle.ErrContractKCandleNotFound
	}
	if result.Error != nil {
		return contractkcandle.ContractKCandle{}, fmt.Errorf("find contract k candle: %w", result.Error)
	}

	return contractKCandle, nil
}

// ListInRange returns at most limit candles in the inclusive range, earliest first.
func (contractKCandleRepository *ContractKCandleRepository) ListInRange(
	executionContext context.Context, query kcandle.KCandleQueryDomain, limit int,
) ([]contractkcandle.ContractKCandle, error) {
	contractKCandles := make([]contractkcandle.ContractKCandle, 0, min(limit, preallocationCeiling))

	result := contractKCandleRepository.database.WithContext(executionContext).
		Clauses(clause.Where{Exprs: []clause.Expression{
			clause.Eq{Column: clause.Column{Name: "symbol"}, Value: query.Symbol()},
			clause.Gte{Column: clause.Column{Name: "open_time"}, Value: query.StartTime()},
			clause.Lte{Column: clause.Column{Name: "open_time"}, Value: query.EndTime()},
		}}).
		Order(clause.OrderByColumn{Column: clause.Column{Name: "open_time"}}).
		Limit(limit).
		Find(&contractKCandles)
	if result.Error != nil {
		return nil, fmt.Errorf("find contract k candles in range: %w", result.Error)
	}

	return contractKCandles, nil
}

func (contractKCandleRepository *ContractKCandleRepository) ListDistinctSymbols(
	executionContext context.Context,
) ([]string, error) {
	symbols := make([]string, 0)

	result := contractKCandleRepository.database.WithContext(executionContext).
		Model(&contractkcandle.ContractKCandle{}).
		Distinct().
		Order(clause.OrderByColumn{Column: clause.Column{Name: "symbol"}}).
		Pluck("symbol", &symbols)
	if result.Error != nil {
		return nil, fmt.Errorf("find distinct contract k candle symbols: %w", result.Error)
	}

	return symbols, nil
}

// ListLatest returns at most limit candles, newest first.
func (contractKCandleRepository *ContractKCandleRepository) ListLatest(
	executionContext context.Context, symbol string, limit int,
) ([]contractkcandle.ContractKCandle, error) {
	contractKCandles := make([]contractkcandle.ContractKCandle, 0, min(limit, preallocationCeiling))

	result := contractKCandleRepository.database.WithContext(executionContext).
		Where(&contractkcandle.ContractKCandle{Symbol: symbol}).
		Order(clause.OrderByColumn{Column: clause.Column{Name: "open_time"}, Desc: true}).
		Limit(limit).
		Find(&contractKCandles)
	if result.Error != nil {
		return nil, fmt.Errorf("find latest contract k candles: %w", result.Error)
	}

	return contractKCandles, nil
}

// ListLatestBefore returns at most limit candles strictly before the cut-off, newest first.
func (contractKCandleRepository *ContractKCandleRepository) ListLatestBefore(
	executionContext context.Context, symbol string, cutoffTime time.Time, limit int,
) ([]contractkcandle.ContractKCandle, error) {
	contractKCandles := make([]contractkcandle.ContractKCandle, 0, min(limit, preallocationCeiling))

	result := contractKCandleRepository.database.WithContext(executionContext).
		Clauses(clause.Where{Exprs: []clause.Expression{
			clause.Eq{Column: clause.Column{Name: "symbol"}, Value: symbol},
			clause.Lt{Column: clause.Column{Name: "open_time"}, Value: cutoffTime},
		}}).
		Order(clause.OrderByColumn{Column: clause.Column{Name: "open_time"}, Desc: true}).
		Limit(limit).
		Find(&contractKCandles)
	if result.Error != nil {
		return nil, fmt.Errorf("find latest contract k candles before cutoff: %w", result.Error)
	}

	return contractKCandles, nil
}

func (contractKCandleRepository *ContractKCandleRepository) Delete(
	executionContext context.Context, symbol string, openTime time.Time,
) error {
	return contractKCandleRepository.database.WithContext(executionContext).Transaction(
		func(transaction *gorm.DB) error {
			result := transaction.
				Where(&contractkcandle.ContractKCandle{Symbol: symbol, OpenTime: openTime}).
				Delete(&contractkcandle.ContractKCandle{})
			if result.Error != nil {
				return fmt.Errorf("delete contract k candle: %w", result.Error)
			}
			if result.RowsAffected == 0 {
				return contractkcandle.ErrContractKCandleNotFound
			}

			return contractKCandleRepository.summaryInvalidation.invalidate(transaction, symbol, []time.Time{openTime})
		})
}

// FindPriceExtremesInRange aggregates in the database because a week's holding is ten thousand one-minute candles.
func (contractKCandleRepository *ContractKCandleRepository) FindPriceExtremesInRange(
	executionContext context.Context, symbol string, startTime time.Time, endTime time.Time,
) (kcandle.PriceExtremesVo, error) {
	extremes := struct {
		HighestPrice decimal.NullDecimal
		LowestPrice  decimal.NullDecimal
	}{}

	result := contractKCandleRepository.database.WithContext(executionContext).
		Model(&contractkcandle.ContractKCandle{}).
		Select("MAX(high) AS highest_price, MIN(low) AS lowest_price").
		Where(clause.Eq{Column: "symbol", Value: symbol}).
		Where(clause.Gte{Column: "open_time", Value: startTime.UTC()}).
		Where(clause.Lte{Column: "open_time", Value: endTime.UTC()}).
		Scan(&extremes)
	if result.Error != nil {
		return kcandle.PriceExtremesVo{}, fmt.Errorf("find contract price extremes: %w", result.Error)
	}
	if !extremes.HighestPrice.Valid || !extremes.LowestPrice.Valid {
		return kcandle.PriceExtremesVo{}, nil
	}

	return kcandle.PriceExtremesVo{
		HighestPrice: extremes.HighestPrice.Decimal,
		LowestPrice:  extremes.LowestPrice.Decimal,
		Has:          true,
	}, nil
}

func (contractKCandleRepository *ContractKCandleRepository) ListLatestBySymbols(
	executionContext context.Context, symbols []string,
) ([]contractkcandle.ContractKCandle, error) {
	requestedSymbols := slices.Clone(symbols)
	slices.Sort(requestedSymbols)
	requestedSymbols = slices.Compact(requestedSymbols)

	latestContractKCandles := []contractkcandle.ContractKCandle{}
	if len(requestedSymbols) == 0 {
		return latestContractKCandles, nil
	}

	// GORM expands a Go slice into a parenthesised list, which cannot become one array parameter, so the symbols travel as one JSON array.
	encodedSymbols, encodeError := json.Marshal(requestedSymbols)
	if encodeError != nil {
		return nil, fmt.Errorf("encode symbols: %w", encodeError)
	}

	// Raw SQL because GORM cannot express a lateral join: DISTINCT ON or GROUP BY would read every candle of each symbol,
	// as PostgreSQL has no index skip-scan, while one backward probe of the symbol/open-time index per symbol reads one row each.
	result := contractKCandleRepository.database.WithContext(executionContext).
		Raw("SELECT latest.* FROM jsonb_array_elements_text(?::jsonb) AS requested(symbol) "+
			"CROSS JOIN LATERAL (SELECT * FROM ? WHERE symbol = requested.symbol ORDER BY open_time DESC LIMIT 1) AS latest "+
			"ORDER BY latest.symbol ASC",
			string(encodedSymbols), clause.Table{Name: contractkcandle.ContractKCandle{}.TableName()}).
		Scan(&latestContractKCandles)
	if result.Error != nil {
		return nil, fmt.Errorf("find latest contract K candles of several symbols: %w", result.Error)
	}

	return latestContractKCandles, nil
}
