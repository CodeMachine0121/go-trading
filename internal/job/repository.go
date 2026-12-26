package job

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/replica"
)

//go:generate go tool mockgen -source=repository.go -destination=repository_mock.go -package=job -self_package=github.com/CodeMachine0121/go-trading/internal/job -mock_names=IBackgroundJob=MockBackgroundJob,IJobLeadershipReader=MockJobLeadershipReader,IJobLeadershipRenewer=MockJobLeadershipRenewer,IReplicaHeartbeatRecorder=MockReplicaHeartbeatRecorder,IInterruptedWorkSweeper=MockInterruptedWorkSweeper,IKCandleIngestionRunner=MockKCandleIngestionRunner,IKCandleSummaryRunner=MockKCandleSummaryRunner,IContractSeriesIngestionRunner=MockContractSeriesIngestionRunner,IContractMaintenanceMarginTierRefresher=MockContractMaintenanceMarginTierRefresher,IContractTradingSpecificationRefresher=MockContractTradingSpecificationRefresher,ILiveFollowRefresher=MockLiveFollowRefresher,IStrategyBotRoundRunner=MockStrategyBotRoundRunner,IPendingMessageDispatcher=MockPendingMessageDispatcher,IContractAutoOrderExecutor=MockContractAutoOrderExecutor,IBacktestRunner=MockBacktestRunner,IExpiredBacktestRunDeleter=MockExpiredBacktestRunDeleter,ISymbolScreeningRunner=MockSymbolScreeningRunner,IExpiredSymbolScreeningDeleter=MockExpiredSymbolScreeningDeleter

// IBackgroundJob must not block in Start; Stop means finish in-hand work, while a done context abandons in-flight calls.
type IBackgroundJob interface {
	Start(executionContext context.Context)
	Stop()
	// Finished closes once the job has stopped, by Stop or by its context, and its in-flight round has ended.
	Finished() <-chan struct{}
}

// IJobLeadershipReader says whether this replica is on duty, so that a once-per-system job runs on one replica only.
type IJobLeadershipReader interface {
	IsLeader() bool
}

// IJobLeadershipRenewer takes or keeps the duty for this replica, and says what changed.
type IJobLeadershipRenewer interface {
	RenewLeadership(executionContext context.Context) (replica.JobLeadershipChangeDto, error)
}

// IReplicaHeartbeatRecorder records that this replica is alive.
type IReplicaHeartbeatRecorder interface {
	BeatHeartbeat(executionContext context.Context) error
}

// IInterruptedWorkSweeper marks as failed what vanished replicas left running, and counts it by kind.
type IInterruptedWorkSweeper interface {
	FailWorkOfVanishedReplicas(executionContext context.Context) (replica.InterruptedWorkDto, error)
}

// IKCandleIngestionRunner fetches candles of the watched symbols: spot from one provider, contracts from another.
type IKCandleIngestionRunner interface {
	// RunBackfill closes the gap since the last stored candle of each symbol.
	RunBackfill(executionContext context.Context) (kcandle.KCandleIngestionReportDto, error)
	// RunScheduledRound fetches the newest candles only.
	RunScheduledRound(executionContext context.Context) (kcandle.KCandleIngestionReportDto, error)
}

// IKCandleSummaryRunner summarizes the recently finished days of the watched symbols.
type IKCandleSummaryRunner interface {
	RunRound(executionContext context.Context) error
}

// IContractSeriesIngestionRunner stores the newest records of one contract series: funding rates from one provider,
// position statistics from another.
type IContractSeriesIngestionRunner interface {
	RunRound(executionContext context.Context) (contractmarketdata.ContractSeriesIngestionReportDto, error)
}

// IContractMaintenanceMarginTierRefresher fetches the maintenance margin ladder of every contract.
type IContractMaintenanceMarginTierRefresher interface {
	RefreshLadders(executionContext context.Context) (contractmarketdata.ContractMaintenanceMarginRefreshReportDto, error)
}

// IContractTradingSpecificationRefresher fetches the trading rules of the watched contracts, and counts the
// refreshed ones.
type IContractTradingSpecificationRefresher interface {
	RefreshTradingSpecifications(executionContext context.Context) (int, error)
}

// ILiveFollowRefresher brings the live follows in line with the watched symbols.
type ILiveFollowRefresher interface {
	// RefreshFixedFollows follows them at the source, which only the replica on duty may do.
	RefreshFixedFollows(executionContext context.Context) error
	// RefreshRelayedFollows passes on what the replica on duty saw.
	RefreshRelayedFollows(executionContext context.Context) error
}

// IStrategyBotRoundRunner runs the rounds of the bots that are due, and counts them.
type IStrategyBotRoundRunner interface {
	RunDueRounds(executionContext context.Context) (int, error)
}

// IPendingMessageDispatcher sends the queued messages, and counts them.
type IPendingMessageDispatcher interface {
	DispatchPendingMessages(executionContext context.Context) (int, error)
}

// IContractAutoOrderExecutor carries out the queued auto orders, and counts them.
type IContractAutoOrderExecutor interface {
	ExecuteDueAutoOrders(executionContext context.Context) (int, error)
}

// IBacktestRunner replays queued backtest runs in the background.
type IBacktestRunner interface {
	// RunClaimedBacktests starts as many queued runs as there are free places, and counts them.
	RunClaimedBacktests(executionContext context.Context) (int, error)
	// StopRunners cuts off the runs in flight and returns once they have ended.
	StopRunners()
}

// IExpiredBacktestRunDeleter deletes the runs that ended longer ago than they are kept, and counts them.
type IExpiredBacktestRunDeleter interface {
	DeleteExpiredRuns(executionContext context.Context) (int, error)
}

// ISymbolScreeningRunner screens symbols in the background, one run at a time.
type ISymbolScreeningRunner interface {
	// RunClaimedScreening says whether it started a queued run.
	RunClaimedScreening(executionContext context.Context) (bool, error)
	// StopRunner cuts off the run in flight and returns once it is marked interrupted.
	StopRunner()
}

// IExpiredSymbolScreeningDeleter deletes what is past its retention, and counts the runs and the market data rows.
type IExpiredSymbolScreeningDeleter interface {
	DeleteExpired(executionContext context.Context) (int, int, error)
}
