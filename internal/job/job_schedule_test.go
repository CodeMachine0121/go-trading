package job

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/replica"
)

const (
	scheduledInterval = time.Minute
	// oddMoment keeps the end of a round apart from every tick, so no two things happen at one moment.
	oddMoment = 7 * time.Millisecond
)

var errSourceDown = errors.New("the source is down")

// jobDiary writes down, on a clock of its own, when a job calls what and what the job logs.
type jobDiary struct {
	startedAt time.Time
	lines     []string
	// roundsTake is how long each call takes, in order; the last one holds for every later call.
	roundsTake []time.Duration
	callCount  int
	// failing decides which calls fail, by their number from one.
	failing func(call int) bool
	onDuty  func(elapsed time.Duration) bool
}

func (diary *jobDiary) note(format string, values ...any) {
	diary.lines = append(diary.lines, fmt.Sprintf("  %7s %s", time.Since(diary.startedAt), fmt.Sprintf(format, values...)))
}

// call is one call the job makes; a done context cuts it off, a stop does not.
func (diary *jobDiary) call(executionContext context.Context, name string) error {
	diary.callCount++
	call, takes := diary.callCount, diary.roundsTake[min(diary.callCount, len(diary.roundsTake))-1]
	diary.note("%s begins", name)
	if takes > 0 {
		select {
		case <-time.After(takes):
			diary.note("%s ends", name)
		case <-executionContext.Done():
			diary.note("%s is cut off", name)

			return executionContext.Err()
		}
	}
	if diary.failing(call) {
		return errSourceDown
	}

	return nil
}

func (diary *jobDiary) Write(line []byte) (int, error) {
	diary.note("logs %q", strings.TrimSpace(string(line)))

	return len(line), nil
}

func (diary *jobDiary) duty(t *testing.T) *MockJobLeadershipReader {
	duty := NewMockJobLeadershipReader(t)
	duty.EXPECT().IsLeader().RunAndReturn(func() bool {
		return diary.onDuty(time.Since(diary.startedAt))
	}).Maybe()

	return duty
}

func (diary *jobDiary) ingestion(t *testing.T) *MockKCandleIngestionRunner {
	report := kcandle.KCandleIngestionReportDto{SymbolReports: []kcandle.KCandleSymbolIngestionReportDto{{
		Symbol: "BTCUSDT", FetchFailureReason: "no answer",
		SkippedKCandles: []kcandle.SkippedKCandleDto{{OpenTime: time.Date(2026, 9, 7, 2, 0, 0, 0, time.UTC), Reason: "broken"}},
	}}}
	runner := NewMockKCandleIngestionRunner(t)
	runner.EXPECT().RunBackfill(mock.Anything).RunAndReturn(func(executionContext context.Context) (kcandle.KCandleIngestionReportDto, error) {
		return report, diary.call(executionContext, "backfill")
	}).Maybe()
	runner.EXPECT().RunScheduledRound(mock.Anything).RunAndReturn(func(executionContext context.Context) (kcandle.KCandleIngestionReportDto, error) {
		return report, diary.call(executionContext, "scheduled round")
	}).Maybe()

	return runner
}

func (diary *jobDiary) series(t *testing.T) *MockContractSeriesIngestionRunner {
	report := contractmarketdata.ContractSeriesIngestionReportDto{SymbolReports: []contractmarketdata.ContractSeriesSymbolReportDto{{
		Symbol: "BTCUSDT", FetchFailureReason: "no answer",
	}}}
	runner := NewMockContractSeriesIngestionRunner(t)
	runner.EXPECT().RunRound(mock.Anything).RunAndReturn(func(executionContext context.Context) (contractmarketdata.ContractSeriesIngestionReportDto, error) {
		return report, diary.call(executionContext, "round")
	}).Maybe()

	return runner
}

// scheduledJobs builds every job there is around a diary, all with the same interval.
var scheduledJobs = []struct {
	name  string
	build func(diary *jobDiary, t *testing.T) IBackgroundJob
}{
	{"BacktestRunRetentionJob", func(diary *jobDiary, t *testing.T) IBackgroundJob {
		runs := NewMockExpiredBacktestRunDeleter(t)
		runs.EXPECT().DeleteExpiredRuns(mock.Anything).RunAndReturn(func(executionContext context.Context) (int, error) {
			return 2, diary.call(executionContext, "delete expired runs")
		}).Maybe()

		return NewBacktestRunRetentionJob(runs, diary.duty(t), scheduledInterval)
	}},
	{"BacktestRunWorkerJob", func(diary *jobDiary, t *testing.T) IBackgroundJob {
		runs := NewMockBacktestRunner(t)
		runs.EXPECT().RunClaimedBacktests(mock.Anything).RunAndReturn(func(executionContext context.Context) (int, error) {
			return 1, diary.call(executionContext, "claim runs")
		}).Maybe()
		runs.EXPECT().StopRunners().Run(func() { diary.note("stop runners") }).Maybe()

		return NewBacktestRunWorkerJob(runs, scheduledInterval)
	}},
	{"ContractAutoOrderExecutionJob", func(diary *jobDiary, t *testing.T) IBackgroundJob {
		orders := NewMockContractAutoOrderExecutor(t)
		orders.EXPECT().ExecuteDueAutoOrders(mock.Anything).RunAndReturn(func(executionContext context.Context) (int, error) {
			return 1, diary.call(executionContext, "execute orders")
		}).Maybe()

		return NewContractAutoOrderExecutionJob(orders, scheduledInterval)
	}},
	{"ContractFundingRateIngestionJob", func(diary *jobDiary, t *testing.T) IBackgroundJob {
		return NewContractFundingRateIngestionJob(diary.series(t), diary.duty(t), scheduledInterval)
	}},
	{"ContractKCandleIngestionJob", func(diary *jobDiary, t *testing.T) IBackgroundJob {
		return NewContractKCandleIngestionJob(diary.ingestion(t), diary.duty(t), scheduledInterval)
	}},
	{"ContractMaintenanceMarginTierRefreshJob", func(diary *jobDiary, t *testing.T) IBackgroundJob {
		tiers := NewMockContractMaintenanceMarginTierRefresher(t)
		tiers.EXPECT().RefreshLadders(mock.Anything).RunAndReturn(
			func(executionContext context.Context) (contractmarketdata.ContractMaintenanceMarginRefreshReportDto, error) {
				return contractmarketdata.ContractMaintenanceMarginRefreshReportDto{RefreshedCount: 3},
					diary.call(executionContext, "refresh ladders")
			}).Maybe()

		return NewContractMaintenanceMarginTierRefreshJob(tiers, diary.duty(t), scheduledInterval)
	}},
	{"ContractPositionStatisticIngestionJob", func(diary *jobDiary, t *testing.T) IBackgroundJob {
		return NewContractPositionStatisticIngestionJob(diary.series(t), diary.duty(t), scheduledInterval)
	}},
	{"ContractTradingSpecificationRefreshJob", func(diary *jobDiary, t *testing.T) IBackgroundJob {
		symbols := NewMockContractTradingSpecificationRefresher(t)
		symbols.EXPECT().RefreshTradingSpecifications(mock.Anything).RunAndReturn(func(executionContext context.Context) (int, error) {
			return 4, diary.call(executionContext, "refresh specifications")
		}).Maybe()

		return NewContractTradingSpecificationRefreshJob(symbols, diary.duty(t), scheduledInterval)
	}},
	{"InterruptedWorkSweepJob", func(diary *jobDiary, t *testing.T) IBackgroundJob {
		work := NewMockInterruptedWorkSweeper(t)
		work.EXPECT().FailWorkOfVanishedReplicas(mock.Anything).RunAndReturn(func(executionContext context.Context) (replica.InterruptedWorkDto, error) {
			return replica.InterruptedWorkDto{Answers: 1, BacktestRuns: 2}, diary.call(executionContext, "sweep")
		}).Maybe()

		return NewInterruptedWorkSweepJob(work, diary.duty(t), scheduledInterval)
	}},
	{"JobLeadershipLeaseJob", func(diary *jobDiary, t *testing.T) IBackgroundJob {
		leadership := NewMockJobLeadershipRenewer(t)
		leadership.EXPECT().RenewLeadership(mock.Anything).RunAndReturn(func(executionContext context.Context) (replica.JobLeadershipChangeDto, error) {
			renewError := diary.call(executionContext, "renew")

			return replica.JobLeadershipChangeDto{Gained: diary.callCount == 1, Lost: renewError != nil}, renewError
		}).Maybe()

		return NewJobLeadershipLeaseJob(leadership, scheduledInterval)
	}},
	{"KCandleIngestionJob", func(diary *jobDiary, t *testing.T) IBackgroundJob {
		return NewKCandleIngestionJob(diary.ingestion(t), diary.duty(t), scheduledInterval)
	}},
	{"KCandleSummaryJob", func(diary *jobDiary, t *testing.T) IBackgroundJob {
		summaries := NewMockKCandleSummaryRunner(t)
		summaries.EXPECT().RunRound(mock.Anything).RunAndReturn(func(executionContext context.Context) error {
			return diary.call(executionContext, "summarize")
		}).Maybe()

		return NewKCandleSummaryJob(summaries, diary.duty(t), scheduledInterval)
	}},
	{"LiveFollowRosterJob", func(diary *jobDiary, t *testing.T) IBackgroundJob {
		follows := NewMockLiveFollowRefresher(t)
		follows.EXPECT().RefreshFixedFollows(mock.Anything).RunAndReturn(func(executionContext context.Context) error {
			return diary.call(executionContext, "follow at the source")
		}).Maybe()
		follows.EXPECT().RefreshRelayedFollows(mock.Anything).RunAndReturn(func(executionContext context.Context) error {
			return diary.call(executionContext, "relay")
		}).Maybe()

		return NewLiveFollowRosterJob(follows, diary.duty(t), scheduledInterval, scheduledInterval/4)
	}},
	{"PendingMessageDispatchJob", func(diary *jobDiary, t *testing.T) IBackgroundJob {
		messages := NewMockPendingMessageDispatcher(t)
		messages.EXPECT().DispatchPendingMessages(mock.Anything).RunAndReturn(func(executionContext context.Context) (int, error) {
			return 1, diary.call(executionContext, "dispatch")
		}).Maybe()

		return NewPendingMessageDispatchJob(messages, scheduledInterval)
	}},
	{"ReplicaHeartbeatJob", func(diary *jobDiary, t *testing.T) IBackgroundJob {
		heartbeat := NewMockReplicaHeartbeatRecorder(t)
		heartbeat.EXPECT().BeatHeartbeat(mock.Anything).RunAndReturn(func(executionContext context.Context) error {
			return diary.call(executionContext, "beat")
		}).Maybe()

		return NewReplicaHeartbeatJob(heartbeat, scheduledInterval)
	}},
	{"StrategyBotScanJob", func(diary *jobDiary, t *testing.T) IBackgroundJob {
		rounds := NewMockStrategyBotRoundRunner(t)
		rounds.EXPECT().RunDueRounds(mock.Anything).RunAndReturn(func(executionContext context.Context) (int, error) {
			return 2, diary.call(executionContext, "scan")
		}).Maybe()

		return NewStrategyBotScanJob(rounds, scheduledInterval)
	}},
	{"SymbolScreeningRetentionJob", func(diary *jobDiary, t *testing.T) IBackgroundJob {
		runs := NewMockExpiredSymbolScreeningDeleter(t)
		runs.EXPECT().DeleteExpired(mock.Anything).RunAndReturn(func(executionContext context.Context) (int, int, error) {
			return 1, 5, diary.call(executionContext, "delete expired")
		}).Maybe()

		return NewSymbolScreeningRetentionJob(runs, diary.duty(t), scheduledInterval)
	}},
	{"SymbolScreeningRunWorkerJob", func(diary *jobDiary, t *testing.T) IBackgroundJob {
		runs := NewMockSymbolScreeningRunner(t)
		runs.EXPECT().RunClaimedScreening(mock.Anything).RunAndReturn(func(executionContext context.Context) (bool, error) {
			return true, diary.call(executionContext, "claim a run")
		}).Maybe()
		runs.EXPECT().StopRunner().Run(func() { diary.note("stop runner") }).Maybe()

		return NewSymbolScreeningRunWorkerJob(runs, diary.duty(t), scheduledInterval)
	}},
}

// jobDays are the days a job can have: how long its calls take, when they fail, when it is on duty and how it ends.
var jobDays = []struct {
	name       string
	roundsTake []time.Duration
	failing    func(call int) bool
	onDuty     func(elapsed time.Duration) bool
	stopAfter  time.Duration
	// cutOffAfter is when the context is done; zero is never within the day.
	cutOffAfter time.Duration
}{
	{name: "quick rounds", roundsTake: []time.Duration{0}, stopAfter: 3*time.Minute + 30*time.Second},
	{name: "every round takes a second", roundsTake: []time.Duration{time.Second + oddMoment}, stopAfter: 3*time.Minute + 30*time.Second},
	{name: "the first round outlasts two intervals", roundsTake: []time.Duration{130*time.Second + oddMoment, 0}, stopAfter: 6 * time.Minute},
	{name: "the second round outlasts an interval", roundsTake: []time.Duration{0, 90*time.Second + oddMoment, 0}, stopAfter: 5*time.Minute + 15*time.Second},
	{name: "a stop during the first round lets it finish", roundsTake: []time.Duration{90*time.Second + oddMoment, 0}, stopAfter: 10 * time.Second},
	{name: "a stop during a later round lets it finish and takes no waiting tick",
		roundsTake: []time.Duration{0, 90*time.Second + oddMoment}, stopAfter: 125 * time.Second},
	{name: "a done context cuts the round off", roundsTake: []time.Duration{0, 90*time.Second + oddMoment}, cutOffAfter: 70 * time.Second, stopAfter: 5 * time.Minute},
	{name: "a done context between rounds ends the job", roundsTake: []time.Duration{0}, cutOffAfter: 90 * time.Second, stopAfter: 5 * time.Minute},
	{name: "a stop and then a done context cut the last round off",
		roundsTake: []time.Duration{0, 90*time.Second + oddMoment}, stopAfter: 65 * time.Second, cutOffAfter: 75 * time.Second},
	{name: "the first two rounds fail", roundsTake: []time.Duration{0}, failing: func(call int) bool { return call <= 2 }, stopAfter: 4 * time.Minute},
	{name: "off duty at first, between and at the end", roundsTake: []time.Duration{0}, stopAfter: 6*time.Minute + 30*time.Second,
		onDuty: func(elapsed time.Duration) bool {
			return (elapsed >= 70*time.Second && elapsed < 190*time.Second) || (elapsed >= 250*time.Second && elapsed < 6*time.Minute)
		}},
}

// TestEveryJobKeepsItsSchedule runs every job through every day on a clock that only moves when all wait.
func TestEveryJobKeepsItsSchedule(t *testing.T) {
	written := bytes.Buffer{}
	outputBefore, flagsBefore := log.Writer(), log.Flags()
	log.SetFlags(0)
	t.Cleanup(func() {
		log.SetOutput(outputBefore)
		log.SetFlags(flagsBefore)
	})

	for _, scheduled := range scheduledJobs {
		for _, day := range jobDays {
			t.Run(scheduled.name+"/"+day.name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					diary := &jobDiary{startedAt: time.Now(), roundsTake: day.roundsTake, failing: day.failing, onDuty: day.onDuty}
					if diary.failing == nil {
						diary.failing = func(int) bool { return false }
					}
					if diary.onDuty == nil {
						diary.onDuty = func(time.Duration) bool { return true }
					}
					log.SetOutput(diary)
					backgroundJob := scheduled.build(diary, t)
					executionContext, cutOff := context.WithCancel(t.Context())
					defer cutOff()
					if day.cutOffAfter > 0 {
						time.AfterFunc(day.cutOffAfter+oddMoment/2, cutOff)
					}

					backgroundJob.Start(executionContext)
					assert.Zero(t, time.Since(diary.startedAt), "Start waits for nothing")
					time.AfterFunc(day.stopAfter+oddMoment/2, func() {
						backgroundJob.Stop()
						backgroundJob.Stop()
					})
					<-backgroundJob.Finished()
					synctest.Wait()
					diary.note("finished")
					time.Sleep(5 * scheduledInterval)

					fmt.Fprintf(&written, "%s: %s\n%s\n", scheduled.name, day.name, strings.Join(diary.lines, "\n"))
				})
			})
		}
	}

	goldenPath := filepath.Join("testdata", "job_schedule.golden.txt")
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		require.NoError(t, os.MkdirAll(filepath.Dir(goldenPath), 0o755))
		require.NoError(t, os.WriteFile(goldenPath, written.Bytes(), 0o644))
	}
	golden, readError := os.ReadFile(goldenPath)
	require.NoError(t, readError)
	assert.Equal(t, string(golden), written.String())
}
