package persistence

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

type ContractPositionStatisticRepository struct {
	database *gorm.DB
}

func NewContractPositionStatisticRepository(database *gorm.DB) *ContractPositionStatisticRepository {
	return &ContractPositionStatisticRepository{database: database}
}

// positionStatisticSaveBatchSize keeps each insert under PostgreSQL's 65,535-parameter limit.
const positionStatisticSaveBatchSize = 1000

// SaveAllIfAbsent inserts new statistics in batches and returns the count stored; an empty input skips the store because the driver rejects empty inserts.
func (statisticRepository *ContractPositionStatisticRepository) SaveAllIfAbsent(
	executionContext context.Context, statistics []contractmarketdata.ContractPositionStatistic,
) (int, error) {
	if len(statistics) == 0 {
		return 0, nil
	}

	result := statisticRepository.database.WithContext(executionContext).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "symbol"}, {Name: "statistic_time"}},
			DoNothing: true,
		}).
		CreateInBatches(&statistics, positionStatisticSaveBatchSize)
	if result.Error != nil {
		return 0, fmt.Errorf("save contract position statistics: %w", result.Error)
	}

	return int(result.RowsAffected), nil
}

func (statisticRepository *ContractPositionStatisticRepository) FindLatest(
	executionContext context.Context, symbol string,
) (contractmarketdata.ContractPositionStatistic, bool, error) {
	latestStatistic := contractmarketdata.ContractPositionStatistic{}

	result := statisticRepository.database.WithContext(executionContext).
		Where(&contractmarketdata.ContractPositionStatistic{Symbol: symbol}).
		Order(clause.OrderByColumn{Column: clause.Column{Name: "statistic_time"}, Desc: true}).
		First(&latestStatistic)
	if errors.Is(result.Error, gorm.ErrRecordNotFound) {
		return contractmarketdata.ContractPositionStatistic{}, false, nil
	}
	if result.Error != nil {
		return contractmarketdata.ContractPositionStatistic{}, false,
			fmt.Errorf("find latest contract position statistic: %w", result.Error)
	}

	return latestStatistic, true, nil
}

// CountInRange counts statistics between the two times, both ends inclusive.
func (statisticRepository *ContractPositionStatisticRepository) CountInRange(
	executionContext context.Context, symbol string, startTime time.Time, endTime time.Time,
) (int, error) {
	heldCount := int64(0)

	result := statisticRepository.database.WithContext(executionContext).
		Model(&contractmarketdata.ContractPositionStatistic{}).
		Where(clause.Eq{Column: "symbol", Value: symbol}).
		Where(clause.Gte{Column: "statistic_time", Value: startTime.UTC()}).
		Where(clause.Lte{Column: "statistic_time", Value: endTime.UTC()}).
		Count(&heldCount)
	if result.Error != nil {
		return 0, fmt.Errorf("count contract position statistics: %w", result.Error)
	}

	return int(heldCount), nil
}

func (statisticRepository *ContractPositionStatisticRepository) FindInRange(
	executionContext context.Context, query kcandle.KCandleQueryDomain, limit int,
) ([]contractmarketdata.ContractPositionStatistic, error) {
	statistics := make([]contractmarketdata.ContractPositionStatistic, 0, min(limit, preallocationCeiling))

	result := statisticRepository.database.WithContext(executionContext).
		Clauses(clause.Where{Exprs: []clause.Expression{
			clause.Eq{Column: clause.Column{Name: "symbol"}, Value: query.Symbol()},
			clause.Gte{Column: clause.Column{Name: "statistic_time"}, Value: query.StartTime()},
			clause.Lte{Column: clause.Column{Name: "statistic_time"}, Value: query.EndTime()},
		}}).
		Order(clause.OrderByColumn{Column: clause.Column{Name: "statistic_time"}}).
		Limit(limit).
		Find(&statistics)
	if result.Error != nil {
		return nil, fmt.Errorf("find contract position statistics in range: %w", result.Error)
	}

	return statistics, nil
}

func (statisticRepository *ContractPositionStatisticRepository) FindStatisticTimesInRange(
	executionContext context.Context, query kcandle.KCandleQueryDomain, limit int,
) ([]time.Time, error) {
	statisticTimes := make([]time.Time, 0, min(limit, preallocationCeiling))

	result := statisticRepository.database.WithContext(executionContext).
		Model(&contractmarketdata.ContractPositionStatistic{}).
		Clauses(clause.Where{Exprs: []clause.Expression{
			clause.Eq{Column: clause.Column{Name: "symbol"}, Value: query.Symbol()},
			clause.Gte{Column: clause.Column{Name: "statistic_time"}, Value: query.StartTime()},
			clause.Lte{Column: clause.Column{Name: "statistic_time"}, Value: query.EndTime()},
		}}).
		Order(clause.OrderByColumn{Column: clause.Column{Name: "statistic_time"}}).
		Limit(limit).
		Pluck("statistic_time", &statisticTimes)
	if result.Error != nil {
		return nil, fmt.Errorf("find contract position statistic times in range: %w", result.Error)
	}

	for index := range statisticTimes {
		statisticTimes[index] = statisticTimes[index].UTC()
	}

	return statisticTimes, nil
}

// FindAtTimes skips the query for no times, since an empty IN list matches nothing anyway.
func (statisticRepository *ContractPositionStatisticRepository) FindAtTimes(
	executionContext context.Context, symbol string, statisticTimes []time.Time,
) ([]contractmarketdata.ContractPositionStatistic, error) {
	statistics := make([]contractmarketdata.ContractPositionStatistic, 0, len(statisticTimes))
	if len(statisticTimes) == 0 {
		return statistics, nil
	}

	statisticTimeValues := make([]any, 0, len(statisticTimes))
	for _, statisticTime := range statisticTimes {
		statisticTimeValues = append(statisticTimeValues, statisticTime.UTC())
	}

	result := statisticRepository.database.WithContext(executionContext).
		Clauses(clause.Where{Exprs: []clause.Expression{
			clause.Eq{Column: clause.Column{Name: "symbol"}, Value: symbol},
			clause.IN{Column: clause.Column{Name: "statistic_time"}, Values: statisticTimeValues},
		}}).
		Order(clause.OrderByColumn{Column: clause.Column{Name: "statistic_time"}}).
		Find(&statistics)
	if result.Error != nil {
		return nil, fmt.Errorf("find contract position statistics at times: %w", result.Error)
	}

	return statistics, nil
}
