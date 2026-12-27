package job

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/symbolscreening"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

type screeningJobsUnderTest struct {
	runs                 *symbolscreening.SymbolScreeningRunUseCase
	runRepository        *symbolscreening.MockSymbolScreeningRunRepository
	kCandleRepository    *symbolscreening.MockSymbolScreeningKCandleRepository
	settlementRepository *symbolscreening.MockSymbolScreeningFundingRateSettlementRepository
	looking              chan string
	endings              chan symbolscreening.SymbolScreeningRun
}

// newScreeningJobsUnderTest holds one queued run whose only candidate makes the venue wait until the run is cut off.
func newScreeningJobsUnderTest(t *testing.T) screeningJobsUnderTest {
	t.Helper()
	controller := gomock.NewController(t)
	now := func() time.Time { return currentTime }
	transactionRepository := symbolscreening.NewMockTransactionRepository(controller)
	transactionRepository.EXPECT().Atomically(gomock.Any(), gomock.Any()).
		DoAndReturn(func(executionContext context.Context, work func(context.Context) error) error {
			return work(executionContext)
		}).AnyTimes()
	underTest := screeningJobsUnderTest{
		runRepository:        symbolscreening.NewMockSymbolScreeningRunRepository(controller),
		kCandleRepository:    symbolscreening.NewMockSymbolScreeningKCandleRepository(controller),
		settlementRepository: symbolscreening.NewMockSymbolScreeningFundingRateSettlementRepository(controller),
		looking:              make(chan string, 4),
		endings:              make(chan symbolscreening.SymbolScreeningRun, 4),
	}
	candidateRepository := symbolscreening.NewMockSymbolScreeningCandidateRepository(controller)
	candidateRepository.EXPECT().FindByRun(gomock.Any(), gomock.Any()).Return([]symbolscreening.SymbolScreeningCandidate{
		{ID: 1, RunID: 9, Position: 1, Symbol: "LINKUSDT", Status: "waiting"},
	}, nil).AnyTimes()
	candidateRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil).AnyTimes()
	candidateRepository.EXPECT().CancelUnfinished(gomock.Any(), gomock.Any()).Return(nil).AnyTimes()
	symbolLookupProxy := tradingsymbol.NewMockContractSymbolLookupProxy(controller)
	symbolLookupProxy.EXPECT().LookUpSymbol(gomock.Any(), "LINKUSDT").
		DoAndReturn(func(executionContext context.Context, _ string) (tradingsymbol.ContractSymbolListingVo, error) {
			underTest.looking <- "looking"
			<-executionContext.Done()
			return tradingsymbol.ContractSymbolListingVo{}, executionContext.Err()
		}).AnyTimes()
	marginTierProxy := contractmarketdata.NewMockContractMaintenanceMarginTierProxy(controller)
	marginTierProxy.EXPECT().FetchMaintenanceMarginLadders(gomock.Any()).Return(nil, nil).AnyTimes()
	underTest.runRepository.EXPECT().UpdateIfRunning(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, run symbolscreening.SymbolScreeningRun) (bool, error) {
			if run.Status != "running" {
				underTest.endings <- run
			}
			return true, nil
		}).AnyTimes()

	marketDataService := symbolscreening.NewSymbolScreeningMarketDataUseCase(
		underTest.kCandleRepository, underTest.settlementRepository, contractkcandle.NewMockContractMarketDataProxy(controller),
		symbolLookupProxy, contractmarketdata.NewMockContractFundingRateProxy(controller), marginTierProxy, now)
	underTest.runs = symbolscreening.NewSymbolScreeningRunUseCase(
		underTest.runRepository, candidateRepository, transactionRepository, now, testsupport.NeverSleeps(t),
		symbolscreening.NewSymbolScreeningProfileUseCase(symbolscreening.NewMockSymbolScreeningProfileRepository(controller),
			underTest.runRepository, strategyscript.NewStrategyScriptAccessUseCase(strategyscript.NewMockStrategyScriptRepository(controller),
				strategyscript.NewMockPublishedStrategyScriptRepository(controller))),
		marketDataService, nil, symbolscreening.SymbolScreeningRunSettingsDto{
			ReplicaName: "replica-under-test", MaximumCandidateCount: 20,
			RunRetention: 90 * 24 * time.Hour, MarketDataRetention: 30 * 24 * time.Hour,
		})

	return underTest
}

func (underTest screeningJobsUnderTest) queueHoldsOneRun() {
	underTest.runRepository.EXPECT().LockOldestQueued(gomock.Any()).Return(symbolscreening.SymbolScreeningRun{
		ID: 9, OwnerID: 7, Status: "queued", CandidateCount: 1,
		Snapshot: symbolscreening.SymbolScreeningSnapshotDto{AggregationInterval: "1d", HistoryDays: 180, SegmentCount: 3},
	}, true, nil)
	underTest.runRepository.EXPECT().LockOldestQueued(gomock.Any()).Return(symbolscreening.SymbolScreeningRun{}, false, nil).AnyTimes()
	underTest.runRepository.EXPECT().SaveClaim(gomock.Any(), gomock.Any()).Return(nil)
}

func (underTest screeningJobsUnderTest) lastEnding(t *testing.T) symbolscreening.SymbolScreeningRun {
	t.Helper()
	select {
	case ending := <-underTest.endings:
		return ending
	case <-time.After(2 * time.Second):
		t.Fatal("the run never ended")
		return symbolscreening.SymbolScreeningRun{}
	}
}

func TestSymbolScreeningWorkerJobScreensOnDutyAndLetsGoWhenItStops(t *testing.T) {
	underTest := newScreeningJobsUnderTest(t)
	underTest.queueHoldsOneRun()
	workerJob := NewSymbolScreeningRunWorkerJob(underTest.runs, onDuty(t), time.Hour)
	workerJob.Start(t.Context())
	nextFrom(t, underTest.looking)

	workerJob.Stop()

	waitForFinished(t, workerJob.Finished())
	ending := underTest.lastEnding(t)
	assert.Equal(t, "failed", ending.Status)
	assert.Equal(t, "被重新啟動打斷", ending.FailureReason)
}

func TestSymbolScreeningWorkerJobLetsGoWhenItLosesDuty(t *testing.T) {
	underTest := newScreeningJobsUnderTest(t)
	underTest.queueHoldsOneRun()
	duty := newDuty(t, true)
	workerJob := NewSymbolScreeningRunWorkerJob(underTest.runs, duty.application, 10*time.Millisecond)
	t.Cleanup(workerJob.Stop)
	workerJob.Start(t.Context())
	nextFrom(t, underTest.looking)

	duty.set(t, false)

	assert.Equal(t, "被重新啟動打斷", underTest.lastEnding(t).FailureReason)
}

func TestSymbolScreeningWorkerJobLeavesTheQueueAloneOffDuty(t *testing.T) {
	underTest := newScreeningJobsUnderTest(t)
	workerJob := NewSymbolScreeningRunWorkerJob(underTest.runs, newDuty(t, false).application, time.Hour)

	workerJob.Start(t.Context())
	workerJob.Stop()

	waitForFinished(t, workerJob.Finished())
}

func TestSymbolScreeningWorkerJobCarriesOnWhenTheQueueCannotBeRead(t *testing.T) {
	underTest := newScreeningJobsUnderTest(t)
	read := make(chan string, 4)
	underTest.runRepository.EXPECT().LockOldestQueued(gomock.Any()).
		DoAndReturn(func(context.Context) (symbolscreening.SymbolScreeningRun, bool, error) {
			read <- "read"
			return symbolscreening.SymbolScreeningRun{}, false, errors.New("storage unavailable")
		}).AnyTimes()
	workerJob := NewSymbolScreeningRunWorkerJob(underTest.runs, onDuty(t), 10*time.Millisecond)
	t.Cleanup(workerJob.Stop)

	workerJob.Start(t.Context())

	nextFrom(t, read)
	nextFrom(t, read)
}

func TestSymbolScreeningRetentionJobClearsOutOnlyOnDuty(t *testing.T) {
	t.Run("on duty", func(t *testing.T) {
		underTest := newScreeningJobsUnderTest(t)
		deleted := make(chan string, 4)
		underTest.runRepository.EXPECT().DeleteFinishedBefore(gomock.Any(), currentTime.Add(-90*24*time.Hour)).Return(1, nil)
		underTest.kCandleRepository.EXPECT().DeleteFetchedBefore(gomock.Any(), currentTime.Add(-30*24*time.Hour)).Return(5, nil)
		underTest.settlementRepository.EXPECT().DeleteFetchedBefore(gomock.Any(), currentTime.Add(-30*24*time.Hour)).
			DoAndReturn(func(context.Context, time.Time) (int, error) {
				deleted <- "deleted"
				return 2, nil
			})
		retentionJob := NewSymbolScreeningRetentionJob(underTest.runs, onDuty(t), time.Hour)
		t.Cleanup(retentionJob.Stop)

		retentionJob.Start(t.Context())

		assert.Equal(t, "deleted", nextFrom(t, deleted))
	})

	t.Run("on duty but the store fails", func(t *testing.T) {
		underTest := newScreeningJobsUnderTest(t)
		tried := make(chan string, 4)
		underTest.runRepository.EXPECT().DeleteFinishedBefore(gomock.Any(), gomock.Any()).
			DoAndReturn(func(context.Context, time.Time) (int, error) {
				tried <- "tried"
				return 0, errors.New("storage unavailable")
			})
		retentionJob := NewSymbolScreeningRetentionJob(underTest.runs, onDuty(t), time.Hour)
		t.Cleanup(retentionJob.Stop)

		retentionJob.Start(t.Context())

		assert.Equal(t, "tried", nextFrom(t, tried))
	})

	t.Run("off duty", func(t *testing.T) {
		underTest := newScreeningJobsUnderTest(t)
		retentionJob := NewSymbolScreeningRetentionJob(underTest.runs, newDuty(t, false).application, time.Hour)

		retentionJob.Start(t.Context())
		retentionJob.Stop()

		waitForFinished(t, retentionJob.Finished())
	})
}
