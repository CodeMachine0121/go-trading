package job

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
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
	transactionRepository := symbolscreening.NewMockTransactionRepository(t)
	transactionRepository.EXPECT().Atomically(mock.Anything, mock.Anything).
		RunAndReturn(func(executionContext context.Context, work func(context.Context) error) error {
			return work(executionContext)
		}).Maybe()
	underTest := screeningJobsUnderTest{
		runRepository:        symbolscreening.NewMockSymbolScreeningRunRepository(t),
		kCandleRepository:    symbolscreening.NewMockSymbolScreeningKCandleRepository(t),
		settlementRepository: symbolscreening.NewMockSymbolScreeningFundingRateSettlementRepository(t),
		looking:              make(chan string, 4),
		endings:              make(chan symbolscreening.SymbolScreeningRun, 4),
	}
	candidateRepository := symbolscreening.NewMockSymbolScreeningCandidateRepository(t)
	candidateRepository.EXPECT().FindByRun(mock.Anything, mock.Anything).Return([]symbolscreening.SymbolScreeningCandidate{
		{ID: 1, RunID: 9, Position: 1, Symbol: "LINKUSDT", Status: "waiting"},
	}, nil).Maybe()
	candidateRepository.EXPECT().Save(mock.Anything, mock.Anything).Return(nil).Maybe()
	candidateRepository.EXPECT().CancelUnfinished(mock.Anything, mock.Anything).Return(nil).Maybe()
	symbolLookupProxy := tradingsymbol.NewMockContractSymbolLookupProxy(controller)
	symbolLookupProxy.EXPECT().LookUpSymbol(gomock.Any(), "LINKUSDT").
		DoAndReturn(func(executionContext context.Context, _ string) (tradingsymbol.ContractSymbolListingVo, error) {
			underTest.looking <- "looking"
			<-executionContext.Done()
			return tradingsymbol.ContractSymbolListingVo{}, executionContext.Err()
		}).AnyTimes()
	marginTierProxy := contractmarketdata.NewMockContractMaintenanceMarginTierProxy(controller)
	marginTierProxy.EXPECT().FetchMaintenanceMarginLadders(gomock.Any()).Return(nil, nil).AnyTimes()
	underTest.runRepository.EXPECT().UpdateIfRunning(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, run symbolscreening.SymbolScreeningRun) (bool, error) {
			if run.Status != "running" {
				underTest.endings <- run
			}
			return true, nil
		}).Maybe()

	marketDataService := symbolscreening.NewSymbolScreeningMarketDataUseCase(
		underTest.kCandleRepository, underTest.settlementRepository, contractkcandle.NewMockContractMarketDataProxy(controller),
		symbolLookupProxy, contractmarketdata.NewMockContractFundingRateProxy(controller), marginTierProxy, now)
	underTest.runs = symbolscreening.NewSymbolScreeningRunUseCase(
		underTest.runRepository, candidateRepository, transactionRepository, now, testsupport.NeverSleeps(t),
		symbolscreening.NewSymbolScreeningProfileUseCase(symbolscreening.NewMockSymbolScreeningProfileRepository(t),
			underTest.runRepository, strategyscript.NewStrategyScriptAccessUseCase(strategyscript.NewMockStrategyScriptRepository(t),
				strategyscript.NewMockPublishedStrategyScriptRepository(t))),
		marketDataService, nil, symbolscreening.SymbolScreeningRunSettingsDto{
			ReplicaName: "replica-under-test", MaximumCandidateCount: 20,
			RunRetention: 90 * 24 * time.Hour, MarketDataRetention: 30 * 24 * time.Hour,
		})

	return underTest
}

func (underTest screeningJobsUnderTest) queueHoldsOneRun() {
	underTest.runRepository.EXPECT().LockOldestQueued(mock.Anything).Return(symbolscreening.SymbolScreeningRun{
		ID: 9, OwnerID: 7, Status: "queued", CandidateCount: 1,
		Snapshot: symbolscreening.SymbolScreeningSnapshotDto{AggregationInterval: "1d", HistoryDays: 180, SegmentCount: 3},
	}, true, nil).Once()
	underTest.runRepository.EXPECT().LockOldestQueued(mock.Anything).Return(symbolscreening.SymbolScreeningRun{}, false, nil).Maybe()
	underTest.runRepository.EXPECT().SaveClaim(mock.Anything, mock.Anything).Return(nil).Once()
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
	underTest.runRepository.EXPECT().LockOldestQueued(mock.Anything).
		RunAndReturn(func(context.Context) (symbolscreening.SymbolScreeningRun, bool, error) {
			read <- "read"
			return symbolscreening.SymbolScreeningRun{}, false, errors.New("storage unavailable")
		}).Maybe()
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
		underTest.runRepository.EXPECT().DeleteFinishedBefore(mock.Anything, currentTime.Add(-90*24*time.Hour)).Return(1, nil).Once()
		underTest.kCandleRepository.EXPECT().DeleteFetchedBefore(mock.Anything, currentTime.Add(-30*24*time.Hour)).Return(5, nil).Once()
		underTest.settlementRepository.EXPECT().DeleteFetchedBefore(mock.Anything, currentTime.Add(-30*24*time.Hour)).
			RunAndReturn(func(context.Context, time.Time) (int, error) {
				deleted <- "deleted"
				return 2, nil
			}).Once()
		retentionJob := NewSymbolScreeningRetentionJob(underTest.runs, onDuty(t), time.Hour)
		t.Cleanup(retentionJob.Stop)

		retentionJob.Start(t.Context())

		assert.Equal(t, "deleted", nextFrom(t, deleted))
	})

	t.Run("on duty but the store fails", func(t *testing.T) {
		underTest := newScreeningJobsUnderTest(t)
		tried := make(chan string, 4)
		underTest.runRepository.EXPECT().DeleteFinishedBefore(mock.Anything, mock.Anything).
			RunAndReturn(func(context.Context, time.Time) (int, error) {
				tried <- "tried"
				return 0, errors.New("storage unavailable")
			}).Once()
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
