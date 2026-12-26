package job_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	domaininterface "github.com/CodeMachine0121/go-trading/internal/domain/interface"
	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/job"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/symbolscreening"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

type interruptedWorkJobsUnderTest struct {
	application *application.InterruptedWorkApplication
	beats       chan string
	sweeps      chan string
}

func newInterruptedWorkJobsUnderTest(t *testing.T) interruptedWorkJobsUnderTest {
	t.Helper()

	controller := gomock.NewController(t)
	beats := make(chan string, 64)
	sweeps := make(chan string, 64)
	heartbeatRepository := mocks.NewMockIReplicaHeartbeatRepository(controller)
	heartbeatRepository.EXPECT().Beat(gomock.Any(), "replica-a", gomock.Any()).
		DoAndReturn(func(context.Context, string, time.Time) error {
			beats <- "beat"

			return nil
		}).AnyTimes()
	heartbeatRepository.EXPECT().FindSeenSince(gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	conversationRepository := mocks.NewMockIConversationRepository(controller)
	conversationRepository.EXPECT().FailRunningTurnsOutside(gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(context.Context, []string, string) (int, error) {
			sweeps <- "sweep"

			return 1, nil
		}).AnyTimes()
	historySyncRunRepository := kcandle.NewMockKCandleHistorySyncRunRepository(controller)
	historySyncRunRepository.EXPECT().FailRunningOutside(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(2, nil).AnyTimes()
	contractHistorySyncRepository := contractkcandle.NewMockKCandleContractHistorySyncRunRepository(controller)
	contractHistorySyncRepository.EXPECT().FailRunningOutside(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(3, nil).AnyTimes()
	backtestRunRepository := backtest.NewMockBacktestRunRepository(controller)
	backtestRunRepository.EXPECT().FailRunningOutside(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(4, nil).AnyTimes()
	screeningRunRepository := symbolscreening.NewMockSymbolScreeningRunRepository(controller)
	screeningRunRepository.EXPECT().FailRunningOutside(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return([]uint{1, 2, 3, 4, 5}, nil).AnyTimes()
	screeningCandidateRepository := symbolscreening.NewMockSymbolScreeningCandidateRepository(controller)
	screeningCandidateRepository.EXPECT().CancelUnfinishedOfRuns(gomock.Any(), gomock.Any()).Return(nil).AnyTimes()
	screeningTransactionRepository := symbolscreening.NewMockTransactionRepository(controller)
	screeningTransactionRepository.EXPECT().Atomically(gomock.Any(), gomock.Any()).
		DoAndReturn(func(executionContext context.Context, work func(context.Context) error) error {
			return work(executionContext)
		}).AnyTimes()
	clockProxy := mocks.NewMockIClockProxy(controller)
	clockProxy.EXPECT().Now().Return(currentTime).AnyTimes()
	catalog := market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}})

	return interruptedWorkJobsUnderTest{
		application: application.NewInterruptedWorkApplication(
			service.NewReplicaPresenceService(heartbeatRepository, clockProxy, "replica-a", 10*time.Second),
			service.NewAssistantConversationService(conversationRepository, mocks.NewMockIAssistantProxy(controller),
				[]domaininterface.IAssistantQuery{}, clockProxy.Now, 20, 8, 300000, 2000, "replica-a"),
			kcandle.NewKCandleIngestionService(kcandle.NewMockKCandleRepository(controller), historySyncRunRepository,
				tradingsymbol.NewMockTradingSymbolRepository(controller), kcandle.NewMockMarketDataProxy(controller), clockProxy.Now, clockProxy.Sleep,
				catalog, 5, 24*time.Hour, 2, "replica-a"),
			contractkcandle.NewContractKCandleIngestionService(contractkcandle.NewMockKCandleContractRepository(controller),
				contractHistorySyncRepository, tradingsymbol.NewMockContractTradingSymbolRepository(controller),
				contractkcandle.NewMockContractMarketDataProxy(controller), clockProxy.Now, clockProxy.Sleep, catalog, 5, 24*time.Hour, nil, 2, "replica-a"),
			backtest.NewBacktestRunService(backtestRunRepository, backtest.NewMockBacktestRunResultRepository(controller),
				backtest.NewMockTransactionRepository(controller), clockProxy.Now, clockProxy.Sleep, nil, nil, nil,
				nil, nil, backtest.NewBacktestRunAdmissionDomain(3), "replica-a", 30*time.Minute, 0, 100, time.Minute),
			symbolscreening.NewSymbolScreeningRunService(screeningRunRepository,
				screeningCandidateRepository, screeningTransactionRepository,
				clockProxy.Now, clockProxy.Sleep, nil, nil, "replica-a", 20, 2*time.Hour, 200)),
		beats:  beats,
		sweeps: sweeps,
	}
}

func TestReplicaHeartbeatJobBeatsOnStartAndThenEveryInterval(t *testing.T) {
	underTest := newInterruptedWorkJobsUnderTest(t)
	heartbeatJob := job.NewReplicaHeartbeatJob(underTest.application, testInterval)
	t.Cleanup(heartbeatJob.Stop)

	heartbeatJob.Start(t.Context())

	assert.Equal(t, "beat", nextFrom(t, underTest.beats))
	assert.Equal(t, "beat", nextFrom(t, underTest.beats))
}

func TestInterruptedWorkSweepJobSweepsOnlyOnDuty(t *testing.T) {
	underTest := newInterruptedWorkJobsUnderTest(t)
	duty := newDuty(t, false)
	sweepJob := job.NewInterruptedWorkSweepJob(underTest.application, duty.application, testInterval)
	t.Cleanup(sweepJob.Stop)
	sweepJob.Start(t.Context())

	duty.waitForChecks(t, 3)
	assert.Empty(t, underTest.sweeps, "off duty, nothing is swept")

	duty.set(t, true)
	assert.Equal(t, "sweep", nextFrom(t, underTest.sweeps))
}

func TestInterruptedWorkSweepJobRecordsEveryKindOfWorkItSwept(t *testing.T) {
	recorded := captureRecords(t)
	underTest := newInterruptedWorkJobsUnderTest(t)
	sweepJob := job.NewInterruptedWorkSweepJob(underTest.application, onDuty(t), time.Hour)
	t.Cleanup(sweepJob.Stop)

	sweepJob.Start(t.Context())

	assert.Contains(t, recorded.waitFor(t, "swept work of vanished replicas"), "1 answer(s), 2 history sync(s), "+
		"3 contract history sync(s), 4 backtest run(s), 5 symbol screening run(s)")
}
