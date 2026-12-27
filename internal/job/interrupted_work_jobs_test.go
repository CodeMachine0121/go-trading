package job

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/assistant"
	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/replica"
	"github.com/CodeMachine0121/go-trading/internal/symbolscreening"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

type interruptedWorkJobsUnderTest struct {
	application *replica.InterruptedWorkUseCase
	beats       chan string
	sweeps      chan string
}

func newInterruptedWorkJobsUnderTest(t *testing.T) interruptedWorkJobsUnderTest {
	t.Helper()

	controller := gomock.NewController(t)
	beats := make(chan string, 64)
	sweeps := make(chan string, 64)
	heartbeatRepository := replica.NewMockReplicaHeartbeatRepository(t)
	heartbeatRepository.EXPECT().Beat(mock.Anything, "replica-a", mock.Anything).
		RunAndReturn(func(context.Context, string, time.Time) error {
			beats <- "beat"

			return nil
		}).Maybe()
	heartbeatRepository.EXPECT().FindSeenSince(mock.Anything, mock.Anything).Return(nil, nil).Maybe()
	conversationRepository := assistant.NewMockConversationRepository(controller)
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
	now := func() time.Time { return currentTime }
	catalog := market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}})

	return interruptedWorkJobsUnderTest{
		application: replica.NewInterruptedWorkUseCase(
			replica.NewReplicaPresenceUseCase(heartbeatRepository, now, "replica-a", 10*time.Second),
			assistant.NewAssistantConversationUseCase(conversationRepository, assistant.NewMockAssistantProxy(controller),
				[]assistant.IAssistantQuery{}, now, 20, 8, 300000, 2000, "replica-a"),
			kcandle.NewKCandleIngestionUseCase(kcandle.NewMockKCandleRepository(controller), historySyncRunRepository,
				tradingsymbol.NewMockTradingSymbolRepository(controller), kcandle.NewMockMarketDataProxy(controller), now, testsupport.NeverSleeps(t),
				catalog, 5, 24*time.Hour, 2, "replica-a"),
			contractkcandle.NewContractKCandleIngestionUseCase(contractkcandle.NewMockKCandleContractRepository(controller),
				contractHistorySyncRepository, tradingsymbol.NewMockContractTradingSymbolRepository(controller),
				contractkcandle.NewMockContractMarketDataProxy(controller), now, testsupport.NeverSleeps(t), catalog, 5, 24*time.Hour, nil, 2, "replica-a"),
			backtest.NewBacktestRunUseCase(
				backtestRunRepository, backtest.NewMockBacktestRunResultRepository(controller), backtest.NewMockTransactionRepository(controller), now, testsupport.NeverSleeps(t),
				nil, nil, nil, nil, nil,
				backtest.NewBacktestRunAdmissionDomain(3), backtest.BacktestRunSettingsDto{
					ReplicaName: "replica-a", TimeAllowance: 30 * time.Minute, ProgressWriteEveryBars: 100,
					StatusCheckInterval: time.Minute,
				}),
			symbolscreening.NewSymbolScreeningRunUseCase(screeningRunRepository,
				screeningCandidateRepository, screeningTransactionRepository,
				now, testsupport.NeverSleeps(t), nil, nil, nil, symbolscreening.SymbolScreeningRunSettingsDto{
					ReplicaName: "replica-a", MaximumCandidateCount: 20, TimeAllowance: 2 * time.Hour, DefaultWarmupBarCount: 200,
				})),
		beats:  beats,
		sweeps: sweeps,
	}
}

func TestReplicaHeartbeatJobBeatsOnStartAndThenEveryInterval(t *testing.T) {
	underTest := newInterruptedWorkJobsUnderTest(t)
	heartbeatJob := NewReplicaHeartbeatJob(underTest.application, testInterval)
	t.Cleanup(heartbeatJob.Stop)

	heartbeatJob.Start(t.Context())

	assert.Equal(t, "beat", nextFrom(t, underTest.beats))
	assert.Equal(t, "beat", nextFrom(t, underTest.beats))
}

func TestInterruptedWorkSweepJobSweepsOnlyOnDuty(t *testing.T) {
	underTest := newInterruptedWorkJobsUnderTest(t)
	duty := newDuty(t, false)
	sweepJob := NewInterruptedWorkSweepJob(underTest.application, duty.application, testInterval)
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
	sweepJob := NewInterruptedWorkSweepJob(underTest.application, onDuty(t), time.Hour)
	t.Cleanup(sweepJob.Stop)

	sweepJob.Start(t.Context())

	assert.Contains(t, recorded.waitFor(t, "swept work of vanished replicas"), "1 answer(s), 2 history sync(s), "+
		"3 contract history sync(s), 4 backtest run(s), 5 symbol screening run(s)")
}
