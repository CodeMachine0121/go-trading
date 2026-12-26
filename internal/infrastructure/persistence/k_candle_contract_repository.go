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

// KCandleContractRepository uses its own table so contract and spot candles with the same symbol and minute do not overwrite each other.
type KCandleContractRepository struct {
	database            *gorm.DB
	summaryInvalidation kCandleSummaryInvalidation[contractkcandle.KCandleContractSummaryDay, contractkcandle.KCandleContractSummary]
}

func NewKCandleContractRepository(database *gorm.DB) *KCandleContractRepository {
	return &KCandleContractRepository{database: database}
}

func (kCandleContractRepository *KCandleContractRepository) Save(
	executionContext context.Context, kCandleContract contractkcandle.KCandleContract,
) (contractkcandle.KCandleContract, error) {
	transactionError := kCandleContractRepository.database.WithContext(executionContext).Transaction(
		func(transaction *gorm.DB) error {
			result := transaction.
				Clauses(clause.OnConflict{
					Columns:   []clause.Column{{Name: "symbol"}, {Name: "open_time"}},
					DoUpdates: clause.AssignmentColumns(contractFigureColumns),
				}).
				Create(&kCandleContract)
			if result.Error != nil {
				return fmt.Errorf("save contract k candle: %w", result.Error)
			}

			return kCandleContractRepository.summaryInvalidation.invalidate(
				transaction, kCandleContract.Symbol, []time.Time{kCandleContract.OpenTime})
		})
	if transactionError != nil {
		return contractkcandle.KCandleContract{}, transactionError
	}

	return kCandleContract, nil
}

// SaveAllIfAbsent inserts new candles in one statement and fills in index and premium lines on old candles that lack them without touching other figures, counting both; an empty input skips the store because the driver rejects empty inserts.
func (kCandleContractRepository *KCandleContractRepository) SaveAllIfAbsent(
	executionContext context.Context, kCandleContracts []contractkcandle.KCandleContract,
) (int, error) {
	if len(kCandleContracts) == 0 {
		return 0, nil
	}

	storedCount := 0
	transactionError := kCandleContractRepository.database.WithContext(executionContext).Transaction(
		func(transaction *gorm.DB) error {
			result := transaction.
				Clauses(clause.OnConflict{
					Columns:   []clause.Column{{Name: "symbol"}, {Name: "open_time"}},
					DoUpdates: clause.AssignmentColumns(laterLineColumns),
					Where: clause.Where{Exprs: []clause.Expression{clause.Or(
						clause.Eq{Column: clause.Column{
							Table: contractkcandle.KCandleContract{}.TableName(), Name: "index_open"}, Value: nil},
						clause.Eq{Column: clause.Column{
							Table: contractkcandle.KCandleContract{}.TableName(), Name: "premium_index_open"}, Value: nil},
					)}},
				}).
				Create(&kCandleContracts)
			if result.Error != nil {
				return fmt.Errorf("save contract k candles if absent: %w", result.Error)
			}
			storedCount = int(result.RowsAffected)
			if storedCount == 0 {
				return nil
			}

			openTimesBySymbol := make(map[string][]time.Time, 1)
			for _, stored := range kCandleContracts {
				openTimesBySymbol[stored.Symbol] = append(openTimesBySymbol[stored.Symbol], stored.OpenTime)
			}
			for symbol, openTimes := range openTimesBySymbol {
				if invalidationError := kCandleContractRepository.summaryInvalidation.invalidate(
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
func (kCandleContractRepository *KCandleContractRepository) CountInRange(
	executionContext context.Context, symbol string, startTime time.Time, endTime time.Time,
) (int, error) {
	heldCount := int64(0)

	result := kCandleContractRepository.database.WithContext(executionContext).
		Model(&contractkcandle.KCandleContract{}).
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

func (kCandleContractRepository *KCandleContractRepository) Update(
	executionContext context.Context, kCandleContract contractkcandle.KCandleContract,
) (contractkcandle.KCandleContract, error) {
	transactionError := kCandleContractRepository.database.WithContext(executionContext).Transaction(
		func(transaction *gorm.DB) error {
			result := transaction.
				Model(&contractkcandle.KCandleContract{}).
				Where(&contractkcandle.KCandleContract{
					Symbol: kCandleContract.Symbol, OpenTime: kCandleContract.OpenTime,
				}).
				Select(contractFigureColumns).
				Updates(kCandleContract)
			if result.Error != nil {
				return fmt.Errorf("update contract k candle: %w", result.Error)
			}
			if result.RowsAffected == 0 {
				return contractkcandle.ErrKCandleContractNotFound
			}

			return kCandleContractRepository.summaryInvalidation.invalidate(
				transaction, kCandleContract.Symbol, []time.Time{kCandleContract.OpenTime})
		})
	if transactionError != nil {
		return contractkcandle.KCandleContract{}, transactionError
	}

	return kCandleContract, nil
}

func (kCandleContractRepository *KCandleContractRepository) FindOne(
	executionContext context.Context, symbol string, openTime time.Time,
) (contractkcandle.KCandleContract, error) {
	var kCandleContract contractkcandle.KCandleContract

	result := kCandleContractRepository.database.WithContext(executionContext).
		Where(&contractkcandle.KCandleContract{Symbol: symbol, OpenTime: openTime}).
		First(&kCandleContract)
	if errors.Is(result.Error, gorm.ErrRecordNotFound) {
		return contractkcandle.KCandleContract{}, contractkcandle.ErrKCandleContractNotFound
	}
	if result.Error != nil {
		return contractkcandle.KCandleContract{}, fmt.Errorf("find contract k candle: %w", result.Error)
	}

	return kCandleContract, nil
}

// FindInRange returns at most limit candles in the inclusive range, earliest first.
func (kCandleContractRepository *KCandleContractRepository) FindInRange(
	executionContext context.Context, query kcandle.KCandleQueryDomain, limit int,
) ([]contractkcandle.KCandleContract, error) {
	kCandleContracts := make([]contractkcandle.KCandleContract, 0, min(limit, preallocationCeiling))

	result := kCandleContractRepository.database.WithContext(executionContext).
		Clauses(clause.Where{Exprs: []clause.Expression{
			clause.Eq{Column: clause.Column{Name: "symbol"}, Value: query.Symbol()},
			clause.Gte{Column: clause.Column{Name: "open_time"}, Value: query.StartTime()},
			clause.Lte{Column: clause.Column{Name: "open_time"}, Value: query.EndTime()},
		}}).
		Order(clause.OrderByColumn{Column: clause.Column{Name: "open_time"}}).
		Limit(limit).
		Find(&kCandleContracts)
	if result.Error != nil {
		return nil, fmt.Errorf("find contract k candles in range: %w", result.Error)
	}

	return kCandleContracts, nil
}

func (kCandleContractRepository *KCandleContractRepository) FindDistinctSymbols(
	executionContext context.Context,
) ([]string, error) {
	symbols := make([]string, 0)

	result := kCandleContractRepository.database.WithContext(executionContext).
		Model(&contractkcandle.KCandleContract{}).
		Distinct().
		Order(clause.OrderByColumn{Column: clause.Column{Name: "symbol"}}).
		Pluck("symbol", &symbols)
	if result.Error != nil {
		return nil, fmt.Errorf("find distinct contract k candle symbols: %w", result.Error)
	}

	return symbols, nil
}

// FindLatest returns at most limit candles, newest first.
func (kCandleContractRepository *KCandleContractRepository) FindLatest(
	executionContext context.Context, symbol string, limit int,
) ([]contractkcandle.KCandleContract, error) {
	kCandleContracts := make([]contractkcandle.KCandleContract, 0, min(limit, preallocationCeiling))

	result := kCandleContractRepository.database.WithContext(executionContext).
		Where(&contractkcandle.KCandleContract{Symbol: symbol}).
		Order(clause.OrderByColumn{Column: clause.Column{Name: "open_time"}, Desc: true}).
		Limit(limit).
		Find(&kCandleContracts)
	if result.Error != nil {
		return nil, fmt.Errorf("find latest contract k candles: %w", result.Error)
	}

	return kCandleContracts, nil
}

// FindLatestBefore returns at most limit candles strictly before the cut-off, newest first.
func (kCandleContractRepository *KCandleContractRepository) FindLatestBefore(
	executionContext context.Context, symbol string, cutoffTime time.Time, limit int,
) ([]contractkcandle.KCandleContract, error) {
	kCandleContracts := make([]contractkcandle.KCandleContract, 0, min(limit, preallocationCeiling))

	result := kCandleContractRepository.database.WithContext(executionContext).
		Clauses(clause.Where{Exprs: []clause.Expression{
			clause.Eq{Column: clause.Column{Name: "symbol"}, Value: symbol},
			clause.Lt{Column: clause.Column{Name: "open_time"}, Value: cutoffTime},
		}}).
		Order(clause.OrderByColumn{Column: clause.Column{Name: "open_time"}, Desc: true}).
		Limit(limit).
		Find(&kCandleContracts)
	if result.Error != nil {
		return nil, fmt.Errorf("find latest contract k candles before cutoff: %w", result.Error)
	}

	return kCandleContracts, nil
}

func (kCandleContractRepository *KCandleContractRepository) Delete(
	executionContext context.Context, symbol string, openTime time.Time,
) error {
	return kCandleContractRepository.database.WithContext(executionContext).Transaction(
		func(transaction *gorm.DB) error {
			result := transaction.
				Where(&contractkcandle.KCandleContract{Symbol: symbol, OpenTime: openTime}).
				Delete(&contractkcandle.KCandleContract{})
			if result.Error != nil {
				return fmt.Errorf("delete contract k candle: %w", result.Error)
			}
			if result.RowsAffected == 0 {
				return contractkcandle.ErrKCandleContractNotFound
			}

			return kCandleContractRepository.summaryInvalidation.invalidate(transaction, symbol, []time.Time{openTime})
		})
}

// FindPriceExtremesInRange aggregates in the database because a week's holding is ten thousand one-minute candles.
func (kCandleContractRepository *KCandleContractRepository) FindPriceExtremesInRange(
	executionContext context.Context, symbol string, startTime time.Time, endTime time.Time,
) (kcandle.PriceExtremesVo, error) {
	extremes := struct {
		HighestPrice decimal.NullDecimal
		LowestPrice  decimal.NullDecimal
	}{}

	result := kCandleContractRepository.database.WithContext(executionContext).
		Model(&contractkcandle.KCandleContract{}).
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

func (kCandleContractRepository *KCandleContractRepository) FindLatestBySymbols(
	executionContext context.Context, symbols []string,
) ([]contractkcandle.KCandleContract, error) {
	requestedSymbols := slices.Clone(symbols)
	slices.Sort(requestedSymbols)
	requestedSymbols = slices.Compact(requestedSymbols)

	latestKCandleContracts := []contractkcandle.KCandleContract{}
	if len(requestedSymbols) == 0 {
		return latestKCandleContracts, nil
	}

	// GORM expands a Go slice into a parenthesised list, which cannot become one array parameter, so the symbols travel as one JSON array.
	encodedSymbols, encodeError := json.Marshal(requestedSymbols)
	if encodeError != nil {
		return nil, fmt.Errorf("encode symbols: %w", encodeError)
	}

	// Raw SQL because GORM cannot express a lateral join: DISTINCT ON or GROUP BY would read every candle of each symbol,
	// as PostgreSQL has no index skip-scan, while one backward probe of the symbol/open-time index per symbol reads one row each.
	result := kCandleContractRepository.database.WithContext(executionContext).
		Raw("SELECT latest.* FROM jsonb_array_elements_text(?::jsonb) AS requested(symbol) "+
			"CROSS JOIN LATERAL (SELECT * FROM ? WHERE symbol = requested.symbol ORDER BY open_time DESC LIMIT 1) AS latest "+
			"ORDER BY latest.symbol ASC",
			string(encodedSymbols), clause.Table{Name: contractkcandle.KCandleContract{}.TableName()}).
		Scan(&latestKCandleContracts)
	if result.Error != nil {
		return nil, fmt.Errorf("find latest contract K candles of several symbols: %w", result.Error)
	}

	return latestKCandleContracts, nil
}
