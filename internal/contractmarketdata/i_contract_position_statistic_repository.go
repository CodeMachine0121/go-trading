package contractmarketdata

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

//go:generate go tool mockgen -source=i_contract_position_statistic_repository.go -destination=i_contract_position_statistic_repository_mock.go -package=contractmarketdata -self_package=github.com/CodeMachine0121/go-trading/internal/contractmarketdata -mock_names=IContractPositionStatisticRepository=MockContractPositionStatisticRepository

// IContractPositionStatisticRepository stores perpetual contract position statistics.
type IContractPositionStatisticRepository interface {
	// SaveAllIfAbsent returns how many were stored, leaving already-held statistics unchanged.
	SaveAllIfAbsent(
		executionContext context.Context, statistics []ContractPositionStatistic,
	) (int, error)
	FindLatest(
		executionContext context.Context, symbol string,
	) (ContractPositionStatistic, bool, error)
	// CountInRange includes both ends; a history sync uses it to decide whether a day is worth fetching.
	CountInRange(
		executionContext context.Context, symbol string, startTime time.Time, endTime time.Time,
	) (int, error)
	// FindInRange includes both ends, earliest first, at most limit.
	FindInRange(
		executionContext context.Context, query kcandle.KCandleQueryDomain, limit int,
	) ([]ContractPositionStatistic, error)
	// FindStatisticTimesInRange includes both ends, earliest first, at most limit, reading only the times so a caller can pick the few it needs.
	FindStatisticTimesInRange(
		executionContext context.Context, query kcandle.KCandleQueryDomain, limit int,
	) ([]time.Time, error)
	// FindAtTimes returns the symbol's statistics stamped at exactly these times, earliest first; times with none are skipped.
	FindAtTimes(
		executionContext context.Context, symbol string, statisticTimes []time.Time,
	) ([]ContractPositionStatistic, error)
}
