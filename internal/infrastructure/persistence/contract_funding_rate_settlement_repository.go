package persistence

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

type ContractFundingRateSettlementRepository struct {
	database *gorm.DB
}

func NewContractFundingRateSettlementRepository(database *gorm.DB) *ContractFundingRateSettlementRepository {
	return &ContractFundingRateSettlementRepository{database: database}
}

// fundingRateSettlementSaveBatchSize keeps each insert under PostgreSQL's 65,535-parameter limit.
const fundingRateSettlementSaveBatchSize = 1000

// SaveAllIfAbsent inserts new settlements in batches and returns the count stored; an empty input skips the store because the driver rejects empty inserts.
func (settlementRepository *ContractFundingRateSettlementRepository) SaveAllIfAbsent(
	executionContext context.Context, settlements []contractmarketdata.ContractFundingRateSettlement,
) (int, error) {
	if len(settlements) == 0 {
		return 0, nil
	}

	result := settlementRepository.database.WithContext(executionContext).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "symbol"}, {Name: "settlement_time"}},
			DoNothing: true,
		}).
		CreateInBatches(&settlements, fundingRateSettlementSaveBatchSize)
	if result.Error != nil {
		return 0, fmt.Errorf("save contract funding rate settlements: %w", result.Error)
	}

	return int(result.RowsAffected), nil
}

func (settlementRepository *ContractFundingRateSettlementRepository) FindLatest(
	executionContext context.Context, symbol string,
) (contractmarketdata.ContractFundingRateSettlement, bool, error) {
	latestSettlement := contractmarketdata.ContractFundingRateSettlement{}

	result := settlementRepository.database.WithContext(executionContext).
		Where(&contractmarketdata.ContractFundingRateSettlement{Symbol: symbol}).
		Order(clause.OrderByColumn{Column: clause.Column{Name: "settlement_time"}, Desc: true}).
		First(&latestSettlement)
	if errors.Is(result.Error, gorm.ErrRecordNotFound) {
		return contractmarketdata.ContractFundingRateSettlement{}, false, nil
	}
	if result.Error != nil {
		return contractmarketdata.ContractFundingRateSettlement{}, false,
			fmt.Errorf("find latest contract funding rate settlement: %w", result.Error)
	}

	return latestSettlement, true, nil
}

func (settlementRepository *ContractFundingRateSettlementRepository) FindLatestBefore(
	executionContext context.Context, symbol string, cutoffTime time.Time,
) (contractmarketdata.ContractFundingRateSettlement, bool, error) {
	latestSettlement := contractmarketdata.ContractFundingRateSettlement{}

	result := settlementRepository.database.WithContext(executionContext).
		Clauses(clause.Where{Exprs: []clause.Expression{
			clause.Eq{Column: clause.Column{Name: "symbol"}, Value: symbol},
			clause.Lt{Column: clause.Column{Name: "settlement_time"}, Value: cutoffTime},
		}}).
		Order(clause.OrderByColumn{Column: clause.Column{Name: "settlement_time"}, Desc: true}).
		First(&latestSettlement)
	if errors.Is(result.Error, gorm.ErrRecordNotFound) {
		return contractmarketdata.ContractFundingRateSettlement{}, false, nil
	}
	if result.Error != nil {
		return contractmarketdata.ContractFundingRateSettlement{}, false,
			fmt.Errorf("find latest contract funding rate settlement before cutoff: %w", result.Error)
	}

	return latestSettlement, true, nil
}

func (settlementRepository *ContractFundingRateSettlementRepository) FindInRange(
	executionContext context.Context, query kcandle.KCandleQueryDomain, limit int,
) ([]contractmarketdata.ContractFundingRateSettlement, error) {
	settlements := make([]contractmarketdata.ContractFundingRateSettlement, 0, min(limit, preallocationCeiling))

	result := settlementRepository.database.WithContext(executionContext).
		Clauses(clause.Where{Exprs: []clause.Expression{
			clause.Eq{Column: clause.Column{Name: "symbol"}, Value: query.Symbol()},
			clause.Gte{Column: clause.Column{Name: "settlement_time"}, Value: query.StartTime()},
			clause.Lte{Column: clause.Column{Name: "settlement_time"}, Value: query.EndTime()},
		}}).
		Order(clause.OrderByColumn{Column: clause.Column{Name: "settlement_time"}}).
		Limit(limit).
		Find(&settlements)
	if result.Error != nil {
		return nil, fmt.Errorf("find contract funding rate settlements in range: %w", result.Error)
	}

	return settlements, nil
}

func (settlementRepository *ContractFundingRateSettlementRepository) FindInSymbolWindows(
	executionContext context.Context, windows []kcandle.SymbolTimeWindowVo,
) ([]contractmarketdata.ContractFundingRateSettlement, error) {
	// Each window costs three parameters, so windows go fifty to a query to keep the statement small.
	const windowsPerQuery = 50

	settlements := []contractmarketdata.ContractFundingRateSettlement{}
	for chunk := range slices.Chunk(windows, windowsPerQuery) {
		windowConditions := make([]clause.Expression, 0, len(chunk))
		for _, window := range chunk {
			windowConditions = append(windowConditions, clause.And(
				clause.Eq{Column: clause.Column{Name: "symbol"}, Value: window.Symbol},
				clause.Gte{Column: clause.Column{Name: "settlement_time"}, Value: window.StartTime.UTC()},
				clause.Lte{Column: clause.Column{Name: "settlement_time"}, Value: window.EndTime.UTC()},
			))
		}

		chunkSettlements := []contractmarketdata.ContractFundingRateSettlement{}
		result := settlementRepository.database.WithContext(executionContext).
			Where(clause.Or(windowConditions...)).
			Order(clause.OrderByColumn{Column: clause.Column{Name: "symbol"}}).
			Order(clause.OrderByColumn{Column: clause.Column{Name: "settlement_time"}}).
			Find(&chunkSettlements)
		if result.Error != nil {
			return nil, fmt.Errorf("find contract funding rate settlements in symbol windows: %w", result.Error)
		}
		settlements = append(settlements, chunkSettlements...)
	}

	return settlements, nil
}
