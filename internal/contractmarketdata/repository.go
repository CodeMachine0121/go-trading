package contractmarketdata

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// IContractFundingRateProxy returns every settlement strictly after the given moment (zero means from the first ever),
// oldest first, hiding venue paging. A settlement with no recorded mark price comes back with it absent; judging that
// is the domain's job.
type IContractFundingRateProxy interface {
	FetchFundingRateSettlements(
		ctx context.Context, symbol string, after time.Time,
	) ([]ContractFundingRateSettlementVo, error)
}

// IContractFundingRateSettlementRepository keeps what the venue settled, which it never revises.
type IContractFundingRateSettlementRepository interface {
	// SaveAllIfAbsent returns how many were stored; an already-held settlement is left unchanged because the venue
	// never revises one.
	SaveAllIfAbsent(
		ctx context.Context, settlements []ContractFundingRateSettlement,
	) (int, error)
	// FindLatest returns false when none is stored.
	FindLatest(
		ctx context.Context, symbol string,
	) (ContractFundingRateSettlement, bool, error)
	// FindLatestBefore returns the latest settlement strictly before cutoffTime, i.e. the rate already in force when a
	// stretch of bars opens.
	FindLatestBefore(
		ctx context.Context, symbol string, cutoffTime time.Time,
	) (ContractFundingRateSettlement, bool, error)
	// ListInRange includes both ends, earliest first, at most limit.
	ListInRange(
		ctx context.Context, query kcandle.KCandleQueryDomain, limit int,
	) ([]ContractFundingRateSettlement, error)
	// ListInSymbolWindows returns every settlement inside each symbol's own window, both ends included, ordered by
	// symbol then time, with no cap.
	ListInSymbolWindows(
		ctx context.Context, windows []kcandle.SymbolTimeWindowVo,
	) ([]ContractFundingRateSettlement, error)
}

// IContractMaintenanceMarginTierProxy fetches every contract's ladder using account credentials:
// ErrContractAccountCredentialsMissing if none are configured, ErrContractAccountCredentialsRefused if the venue
// rejects them.
type IContractMaintenanceMarginTierProxy interface {
	FetchMaintenanceMarginLadders(ctx context.Context) ([]ContractMaintenanceMarginLadderVo, error)
}

// IContractMaintenanceMarginTierRepository keeps each contract's current ladder; earlier ones are not kept.
type IContractMaintenanceMarginTierRepository interface {
	// ReplaceLadders atomically replaces each named contract's whole ladder; contracts not named keep theirs.
	ReplaceLadders(
		ctx context.Context, laddersBySymbol map[string][]ContractMaintenanceMarginTier,
	) error
	// ListBySymbol returns the ladder first tier first, empty when none is held.
	ListBySymbol(ctx context.Context, symbol string) ([]ContractMaintenanceMarginTier, error)
}

// IContractPositionStatisticArchiveProxy reads one UTC day's archive file per call, returned raw (ratios, blanks
// absent) for the domain to interpret. A missing file returns found = false with no error; an error means the archive
// failed or was unreadable.
type IContractPositionStatisticArchiveProxy interface {
	FetchDailyPositionStatistics(
		ctx context.Context, symbol string, day time.Time,
	) (statistics []ContractPositionStatisticArchiveVo, found bool, err error)
}

// IContractPositionStatisticProxy returns five-minute statistics from startTime to endTime inclusive, oldest first,
// merged from three venue endpoints. A moment missing one of the long-short splits comes back with it absent; whether
// to store it is the domain's rule.
type IContractPositionStatisticProxy interface {
	FetchPositionStatistics(
		ctx context.Context, symbol string, startTime time.Time, endTime time.Time,
	) ([]ContractPositionStatisticVo, error)
}

// IContractPositionStatisticRepository stores perpetual contract position statistics.
type IContractPositionStatisticRepository interface {
	// SaveAllIfAbsent returns how many were stored, leaving already-held statistics unchanged.
	SaveAllIfAbsent(
		ctx context.Context, statistics []ContractPositionStatistic,
	) (int, error)
	// FindLatest returns false when none is stored.
	FindLatest(
		ctx context.Context, symbol string,
	) (ContractPositionStatistic, bool, error)
	// CountInRange includes both ends; a history sync uses it to decide whether a day is worth fetching.
	CountInRange(
		ctx context.Context, symbol string, startTime time.Time, endTime time.Time,
	) (int, error)
	// ListInRange includes both ends, earliest first, at most limit.
	ListInRange(
		ctx context.Context, query kcandle.KCandleQueryDomain, limit int,
	) ([]ContractPositionStatistic, error)
	// ListStatisticTimesInRange includes both ends, earliest first, at most limit, reading only the times so a caller
	// can pick the few it needs.
	ListStatisticTimesInRange(
		ctx context.Context, query kcandle.KCandleQueryDomain, limit int,
	) ([]time.Time, error)
	// ListAtTimes returns the symbol's statistics stamped at exactly these times, earliest first; times with none are
	// skipped.
	ListAtTimes(
		ctx context.Context, symbol string, statisticTimes []time.Time,
	) ([]ContractPositionStatistic, error)
}

// IContractTradingSymbolReader tells the contract market data which contracts are registered and which are followed.
type IContractTradingSymbolReader interface {
	List(ctx context.Context) ([]tradingsymbol.ContractTradingSymbol, error)
	ListWatched(ctx context.Context) ([]tradingsymbol.ContractTradingSymbol, error)
	// FindBySymbol returns false when nobody registered the contract.
	FindBySymbol(ctx context.Context, symbol string) (tradingsymbol.ContractTradingSymbol, bool, error)
}
