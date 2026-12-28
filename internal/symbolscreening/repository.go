package symbolscreening

import (
	"context"
	"time"
)

type ISymbolScreeningCandidateRepository interface {
	ListByRun(executionContext context.Context, runID uint) ([]SymbolScreeningCandidate, error)
	Save(executionContext context.Context, candidate SymbolScreeningCandidate) error
	// CancelUnfinished marks every candidate still waiting or being screened as cancelled.
	CancelUnfinished(executionContext context.Context, runID uint) error
	CancelUnfinishedOfRuns(executionContext context.Context, runIDs []uint) error
}

type ISymbolScreeningFundingRateSettlementRepository interface {
	// ListInRange includes the start and excludes the end, oldest first.
	ListInRange(
		executionContext context.Context, symbol string, startTime time.Time, endTime time.Time,
	) ([]SymbolScreeningFundingRateSettlement, error)
	SaveAll(executionContext context.Context, settlements []SymbolScreeningFundingRateSettlement) error
	DeleteFetchedBefore(executionContext context.Context, cutoff time.Time) (int, error)
}

type ISymbolScreeningKCandleRepository interface {
	// ListInRange includes the start and excludes the end, oldest first.
	ListInRange(
		executionContext context.Context, symbol string, interval string, startTime time.Time, endTime time.Time,
	) ([]SymbolScreeningKCandle, error)
	// SaveAll replaces candles already kept for the same symbol, interval and open time.
	SaveAll(executionContext context.Context, kCandles []SymbolScreeningKCandle) error
	DeleteFetchedBefore(executionContext context.Context, cutoff time.Time) (int, error)
}

type ISymbolScreeningProfileRepository interface {
	// Save creates a profile without an ID and rewrites the one with it.
	Save(executionContext context.Context, profile SymbolScreeningProfile) (SymbolScreeningProfile, error)
	FindByOwnerAndID(executionContext context.Context, ownerID uint, id uint) (SymbolScreeningProfile, bool, error)
	ListByOwner(executionContext context.Context, ownerID uint) ([]SymbolScreeningProfile, error)
	// ExistsName ignores the profile being rewritten, so keeping one's own name is not a clash.
	ExistsName(executionContext context.Context, ownerID uint, name string, exceptID uint) (bool, error)
	DeleteOwned(executionContext context.Context, ownerID uint, id uint) error
	// ListNamesByStrategyScript names, in name order, the profiles screening with the script.
	ListNamesByStrategyScript(executionContext context.Context, strategyScriptID uint) ([]string, error)
}

// ISymbolScreeningRunRepository guards writes from a runner with the run still running under its replica, so a cancel or a sweep is never overwritten.
type ISymbolScreeningRunRepository interface {
	// Save writes a new run together with its candidates.
	Save(executionContext context.Context, run SymbolScreeningRun) (SymbolScreeningRun, error)
	FindByOwnerAndID(executionContext context.Context, ownerID uint, id uint) (SymbolScreeningRun, bool, error)
	ListPageByOwner(
		executionContext context.Context, ownerID uint, query SymbolScreeningRunListQueryDto,
	) ([]SymbolScreeningRun, int64, error)
	CountActiveByOwner(executionContext context.Context, ownerID uint) (int, error)
	CountActiveByProfile(executionContext context.Context, profileID uint) (int, error)
	// LockOldestQueued must run inside a transaction, which holds the row lock until the claim is saved.
	LockOldestQueued(executionContext context.Context) (SymbolScreeningRun, bool, error)
	SaveClaim(executionContext context.Context, run SymbolScreeningRun) error
	UpdateIfRunning(executionContext context.Context, run SymbolScreeningRun) (bool, error)
	CancelIfActive(executionContext context.Context, run SymbolScreeningRun) (bool, error)
	// FailRunningOutside answers the identifiers of the runs it failed.
	FailRunningOutside(
		executionContext context.Context, liveReplicaNames []string, reason string, finishedAt time.Time,
	) ([]uint, error)
	DeleteFinishedBefore(executionContext context.Context, cutoff time.Time) (int, error)
}

// ITransactionRepository makes writes to several repositories land together or not at all; the work receives a context that carries the transaction, and only repositories reading it take part.
type ITransactionRepository interface {
	// Atomically runs work in one transaction, rolled back when work returns an error; inside another, it joins that one.
	Atomically(executionContext context.Context, work func(transactionContext context.Context) error) error
}
