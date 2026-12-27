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
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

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

func (diary *jobDiary) duty(controller *gomock.Controller) *MockJobLeadershipReader {
	duty := NewMockJobLeadershipReader(controller)
	duty.EXPECT().IsLeader().DoAndReturn(func() bool {
		return diary.onDuty(time.Since(diary.startedAt))
	}).AnyTimes()

	return duty
}

func (diary *jobDiary) ingestion(controller *gomock.Controller) *MockKCandleIngestionRunner {
	report := kcandle.KCandleIngestionReportDto{SymbolReports: []kcandle.KCandleSymbolIngestionReportDto{{
		Symbol: "BTCUSDT", FetchFailureReason: "no answer",
		SkippedKCandles: []kcandle.SkippedKCandleDto{{OpenTime: time.Date(2026, 9, 7, 2, 0, 0, 0, time.UTC), Reason: "broken"}},
	}}}
	runner := NewMockKCandleIngestionRunner(controller)
	runner.EXPECT().RunBackfill(gomock.Any()).DoAndReturn(func(executionContext context.Context) (kcandle.KCandleIngestionReportDto, error) {
		return report, diary.call(executionContext, "backfill")
	}).AnyTimes()
	runner.EXPECT().RunScheduledRound(gomock.Any()).DoAndReturn(func(executionContext context.Context) (kcandle.KCandleIngestionReportDto, error) {
		return report, diary.call(executionContext, "scheduled round")
	}).AnyTimes()

	return runner
}

func (diary *jobDiary) series(controller *gomock.Controller) *MockContractSeriesIngestionRunner {
	report := contractmarketdata.ContractSeriesIngestionReportDto{SymbolReports: []contractmarketdata.ContractSeriesSymbolReportDto{{
		Symbol: "BTCUSDT", FetchFailureReason: "no answer",
	}}}
	runner := NewMockContractSeriesIngestionRunner(controller)
	runner.EXPECT().RunRound(gomock.Any()).DoAndReturn(func(executionContext context.Context) (contractmarketdata.ContractSeriesIngestionReportDto, error) {
		return report, diary.call(executionContext, "round")
	}).AnyTimes()

	return runner
}

// scheduledJobs builds every job there is around a diary, all with the same interval.
var scheduledJobs = []struct {
	name  string
	build func(diary *jobDiary, controller *gomock.Controller) IBackgroundJob
}{
	{"BacktestRunRetentionJob", func(diary *jobDiary, controller *gomock.Controller) IBackgroundJob {
		runs := NewMockExpiredBacktestRunDeleter(controller)
		runs.EXPECT().DeleteExpiredRuns(gomock.Any()).DoAndReturn(func(executionContext context.Context) (int, error) {
			return 2, diary.call(executionContext, "delete expired runs")
		}).AnyTimes()

		return NewBacktestRunRetentionJob(runs, diary.duty(controller), scheduledInterval)
	}},
	{"BacktestRunWorkerJob", func(diary *jobDiary, controller *gomock.Controller) IBackgroundJob {
		runs := NewMockBacktestRunner(controller)
		runs.EXPECT().RunClaimedBacktests(gomock.Any()).DoAndReturn(func(executionContext context.Context) (int, error) {
			return 1, diary.call(executionContext, "claim runs")
		}).AnyTimes()
		runs.EXPECT().StopRunners().Do(func() { diary.note("stop runners") }).AnyTimes()

		return NewBacktestRunWorkerJob(runs, scheduledInterval)
	}},
	{"ContractAutoOrderExecutionJob", func(diary *jobDiary, controller *gomock.Controller) IBackgroundJob {
		orders := NewMockContractAutoOrderExecutor(controller)
		orders.EXPECT().ExecuteDueAutoOrders(gomock.Any()).DoAndReturn(func(executionContext context.Context) (int, error) {
			return 1, diary.call(executionContext, "execute orders")
		}).AnyTimes()

		return NewContractAutoOrderExecutionJob(orders, scheduledInterval)
	}},
	{"ContractFundingRateIngestionJob", func(diary *jobDiary, controller *gomock.Controller) IBackgroundJob {
		return NewContractFundingRateIngestionJob(diary.series(controller), diary.duty(controller), scheduledInterval)
	}},
	{"ContractKCandleIngestionJob", func(diary *jobDiary, controller *gomock.Controller) IBackgroundJob {
		return NewContractKCandleIngestionJob(diary.ingestion(controller), diary.duty(controller), scheduledInterval)
	}},
	{"ContractMaintenanceMarginTierRefreshJob", func(diary *jobDiary, controller *gomock.Controller) IBackgroundJob {
		tiers := NewMockContractMaintenanceMarginTierRefresher(controller)
		tiers.EXPECT().RefreshLadders(gomock.Any()).DoAndReturn(
			func(executionContext context.Context) (contractmarketdata.ContractMaintenanceMarginRefreshReportDto, error) {
				return contractmarketdata.ContractMaintenanceMarginRefreshReportDto{RefreshedCount: 3},
					diary.call(executionContext, "refresh ladders")
			}).AnyTimes()

		return NewContractMaintenanceMarginTierRefreshJob(tiers, diary.duty(controller), scheduledInterval)
	}},
	{"ContractPositionStatisticIngestionJob", func(diary *jobDiary, controller *gomock.Controller) IBackgroundJob {
		return NewContractPositionStatisticIngestionJob(diary.series(controller), diary.duty(controller), scheduledInterval)
	}},
	{"ContractTradingSpecificationRefreshJob", func(diary *jobDiary, controller *gomock.Controller) IBackgroundJob {
		symbols := NewMockContractTradingSpecificationRefresher(controller)
		symbols.EXPECT().RefreshTradingSpecifications(gomock.Any()).DoAndReturn(func(executionContext context.Context) (int, error) {
			return 4, diary.call(executionContext, "refresh specifications")
		}).AnyTimes()

		return NewContractTradingSpecificationRefreshJob(symbols, diary.duty(controller), scheduledInterval)
	}},
	{"InterruptedWorkSweepJob", func(diary *jobDiary, controller *gomock.Controller) IBackgroundJob {
		work := NewMockInterruptedWorkSweeper(controller)
		work.EXPECT().FailWorkOfVanishedReplicas(gomock.Any()).DoAndReturn(func(executionContext context.Context) (replica.InterruptedWorkDto, error) {
			return replica.InterruptedWorkDto{Answers: 1, BacktestRuns: 2}, diary.call(executionContext, "sweep")
		}).AnyTimes()

		return NewInterruptedWorkSweepJob(work, diary.duty(controller), scheduledInterval)
	}},
	{"JobLeadershipLeaseJob", func(diary *jobDiary, controller *gomock.Controller) IBackgroundJob {
		leadership := NewMockJobLeadershipRenewer(controller)
		leadership.EXPECT().RenewLeadership(gomock.Any()).DoAndReturn(func(executionContext context.Context) (replica.JobLeadershipChangeDto, error) {
			renewError := diary.call(executionContext, "renew")

			return replica.JobLeadershipChangeDto{Gained: diary.callCount == 1, Lost: renewError != nil}, renewError
		}).AnyTimes()

		return NewJobLeadershipLeaseJob(leadership, scheduledInterval)
	}},
	{"KCandleIngestionJob", func(diary *jobDiary, controller *gomock.Controller) IBackgroundJob {
		return NewKCandleIngestionJob(diary.ingestion(controller), diary.duty(controller), scheduledInterval)
	}},
	{"KCandleSummaryJob", func(diary *jobDiary, controller *gomock.Controller) IBackgroundJob {
		summaries := NewMockKCandleSummaryRunner(controller)
		summaries.EXPECT().RunRound(gomock.Any()).DoAndReturn(func(executionContext context.Context) error {
			return diary.call(executionContext, "summarize")
		}).AnyTimes()

		return NewKCandleSummaryJob(summaries, diary.duty(controller), scheduledInterval)
	}},
	{"LiveFollowRosterJob", func(diary *jobDiary, controller *gomock.Controller) IBackgroundJob {
		follows := NewMockLiveFollowRefresher(controller)
		follows.EXPECT().RefreshFixedFollows(gomock.Any()).DoAndReturn(func(executionContext context.Context) error {
			return diary.call(executionContext, "follow at the source")
		}).AnyTimes()
		follows.EXPECT().RefreshRelayedFollows(gomock.Any()).DoAndReturn(func(executionContext context.Context) error {
			return diary.call(executionContext, "relay")
		}).AnyTimes()

		return NewLiveFollowRosterJob(follows, diary.duty(controller), scheduledInterval, scheduledInterval/4)
	}},
	{"PendingMessageDispatchJob", func(diary *jobDiary, controller *gomock.Controller) IBackgroundJob {
		messages := NewMockPendingMessageDispatcher(controller)
		messages.EXPECT().DispatchPendingMessages(gomock.Any()).DoAndReturn(func(executionContext context.Context) (int, error) {
			return 1, diary.call(executionContext, "dispatch")
		}).AnyTimes()

		return NewPendingMessageDispatchJob(messages, scheduledInterval)
	}},
	{"ReplicaHeartbeatJob", func(diary *jobDiary, controller *gomock.Controller) IBackgroundJob {
		heartbeat := NewMockReplicaHeartbeatRecorder(controller)
		heartbeat.EXPECT().BeatHeartbeat(gomock.Any()).DoAndReturn(func(executionContext context.Context) error {
			return diary.call(executionContext, "beat")
		}).AnyTimes()

		return NewReplicaHeartbeatJob(heartbeat, scheduledInterval)
	}},
	{"StrategyBotScanJob", func(diary *jobDiary, controller *gomock.Controller) IBackgroundJob {
		rounds := NewMockStrategyBotRoundRunner(controller)
		rounds.EXPECT().RunDueRounds(gomock.Any()).DoAndReturn(func(executionContext context.Context) (int, error) {
			return 2, diary.call(executionContext, "scan")
		}).AnyTimes()

		return NewStrategyBotScanJob(rounds, scheduledInterval)
	}},
	{"SymbolScreeningRetentionJob", func(diary *jobDiary, controller *gomock.Controller) IBackgroundJob {
		runs := NewMockExpiredSymbolScreeningDeleter(controller)
		runs.EXPECT().DeleteExpired(gomock.Any()).DoAndReturn(func(executionContext context.Context) (int, int, error) {
			return 1, 5, diary.call(executionContext, "delete expired")
		}).AnyTimes()

		return NewSymbolScreeningRetentionJob(runs, diary.duty(controller), scheduledInterval)
	}},
	{"SymbolScreeningRunWorkerJob", func(diary *jobDiary, controller *gomock.Controller) IBackgroundJob {
		runs := NewMockSymbolScreeningRunner(controller)
		runs.EXPECT().RunClaimedScreening(gomock.Any()).DoAndReturn(func(executionContext context.Context) (bool, error) {
			return true, diary.call(executionContext, "claim a run")
		}).AnyTimes()
		runs.EXPECT().StopRunner().Do(func() { diary.note("stop runner") }).AnyTimes()

		return NewSymbolScreeningRunWorkerJob(runs, diary.duty(controller), scheduledInterval)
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
					backgroundJob := scheduled.build(diary, gomock.NewController(t))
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
