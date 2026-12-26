package contractmarketdata

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

//go:generate go tool mockgen -source=repository.go -destination=repository_mock.go -package=contractmarketdata -self_package=github.com/CodeMachine0121/go-trading/internal/contractmarketdata -mock_names=IContractFundingRateProxy=MockContractFundingRateProxy,IContractFundingRateSettlementRepository=MockContractFundingRateSettlementRepository,IContractMaintenanceMarginTierProxy=MockContractMaintenanceMarginTierProxy,IContractMaintenanceMarginTierRepository=MockContractMaintenanceMarginTierRepository,IContractPositionStatisticArchiveProxy=MockContractPositionStatisticArchiveProxy,IContractPositionStatisticProxy=MockContractPositionStatisticProxy,IContractPositionStatisticRepository=MockContractPositionStatisticRepository,IContractTradingSymbolReader=MockContractTradingSymbolReader

// IContractFundingRateProxy returns every settlement strictly after the given moment (zero means from the first ever), oldest first, hiding venue paging.
// A settlement with no recorded mark price comes back with it absent; judging that is the domain's job.
type IContractFundingRateProxy interface {
	FetchFundingRateSettlements(
		executionContext context.Context, symbol string, after time.Time,
	) ([]ContractFundingRateSettlementVo, error)
}

type IContractFundingRateSettlementRepository interface {
	// SaveAllIfAbsent returns how many were stored; an already-held settlement is left unchanged because the venue never revises one.
	SaveAllIfAbsent(
		executionContext context.Context, settlements []ContractFundingRateSettlement,
	) (int, error)
	FindLatest(
		executionContext context.Context, symbol string,
	) (ContractFundingRateSettlement, bool, error)
	// FindLatestBefore returns the latest settlement strictly before cutoffTime, i.e. the rate already in force when a stretch of bars opens.
	FindLatestBefore(
		executionContext context.Context, symbol string, cutoffTime time.Time,
	) (ContractFundingRateSettlement, bool, error)
	// FindInRange includes both ends, earliest first, at most limit.
	FindInRange(
		executionContext context.Context, query kcandle.KCandleQueryDomain, limit int,
	) ([]ContractFundingRateSettlement, error)
	// FindInSymbolWindows returns every settlement inside each symbol's own window, both ends included, ordered by symbol then time, with no cap.
	FindInSymbolWindows(
		executionContext context.Context, windows []kcandle.SymbolTimeWindowVo,
	) ([]ContractFundingRateSettlement, error)
}

// IContractMaintenanceMarginTierProxy fetches every contract's ladder using account credentials: ErrContractAccountCredentialsMissing if none are configured, ErrContractAccountCredentialsRefused if the venue rejects them.
type IContractMaintenanceMarginTierProxy interface {
	FetchMaintenanceMarginLadders(executionContext context.Context) ([]ContractMaintenanceMarginLadderVo, error)
}

type IContractMaintenanceMarginTierRepository interface {
	// ReplaceLadders atomically replaces each named contract's whole ladder; contracts not named keep theirs.
	ReplaceLadders(
		executionContext context.Context, laddersBySymbol map[string][]ContractMaintenanceMarginTier,
	) error
	// FindBySymbol returns the ladder first tier first, empty when none is held.
	FindBySymbol(executionContext context.Context, symbol string) ([]ContractMaintenanceMarginTier, error)
}

// IContractPositionStatisticArchiveProxy reads one UTC day's archive file per call, returned raw (ratios, blanks absent) for the domain to interpret.
// A missing file returns found = false with no error; an error means the archive failed or was unreadable.
type IContractPositionStatisticArchiveProxy interface {
	FetchDailyPositionStatistics(
		executionContext context.Context, symbol string, day time.Time,
	) (statistics []ContractPositionStatisticArchiveVo, found bool, fetchError error)
}

// IContractPositionStatisticProxy returns five-minute statistics from startTime to endTime inclusive, oldest first, merged from three venue endpoints.
// A moment missing one of the long-short splits comes back with it absent; whether to store it is the domain's rule.
type IContractPositionStatisticProxy interface {
	FetchPositionStatistics(
		executionContext context.Context, symbol string, startTime time.Time, endTime time.Time,
	) ([]ContractPositionStatisticVo, error)
}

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

// IContractTradingSymbolReader tells the contract market data which contracts are registered and which are followed.
type IContractTradingSymbolReader interface {
	FindAll(executionContext context.Context) ([]tradingsymbol.ContractTradingSymbol, error)
	FindWatched(executionContext context.Context) ([]tradingsymbol.ContractTradingSymbol, error)
	// FindBySymbol returns false when nobody registered the contract.
	FindBySymbol(executionContext context.Context, symbol string) (tradingsymbol.ContractTradingSymbol, bool, error)
}
