package backtest

import (
	"context"
	"testing"
	"time"

	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/testsupport"
)

const (
	routerBacktestRunOwnerActiveLimit = 3
	queuedBacktestRunID               = uint(31)
)

// routerBacktestRuns is the real run service over mocked storage; a submit that should leave nothing behind simply never expects a save.
type routerBacktestRuns struct {
	backtestRunService *BacktestRunService
	runRepository      *MockBacktestRunRepository
	resultRepository   *MockBacktestRunResultRepository
}

func newRouterBacktestRuns(
	t *testing.T,
	mockController *gomock.Controller,
	now func() time.Time,
	sleep func(time.Duration),
	backtestService *BacktestService,
	contractBacktestService *ContractBacktestService,
) routerBacktestRuns {
	t.Helper()
	runRepository := NewMockBacktestRunRepository(mockController)
	resultRepository := NewMockBacktestRunResultRepository(mockController)
	transactionRepository := NewMockTransactionRepository(mockController)
	transactionRepository.EXPECT().Atomically(gomock.Any(), gomock.Any()).
		DoAndReturn(func(executionContext context.Context, work func(context.Context) error) error {
			return work(executionContext)
		}).AnyTimes()

	return routerBacktestRuns{
		backtestRunService: NewBacktestRunService(
			runRepository, resultRepository, transactionRepository, now, sleep,
			backtestService, contractBacktestService, nil,
			nil, nil, NewBacktestRunAdmissionDomain(routerBacktestRunOwnerActiveLimit),
			"replica-a", 30*time.Minute, 0, 100, time.Minute),
		runRepository:    runRepository,
		resultRepository: resultRepository,
	}
}

// ownerHasActive answers the per-owner count the submit checks against the limit.
func (runs routerBacktestRuns) ownerHasActive(activeCount int) {
	runs.runRepository.EXPECT().CountActiveByOwner(gomock.Any(), testsupport.SignedInViewerID).
		Return(activeCount, nil).AnyTimes()
}

// expectQueued accepts exactly one save and hands back what was saved.
func (runs routerBacktestRuns) expectQueued() *BacktestRun {
	runs.ownerHasActive(0)
	saved := &BacktestRun{}
	runs.runRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, backtestRun BacktestRun) (BacktestRun, error) {
			backtestRun.ID = queuedBacktestRunID
			*saved = backtestRun

			return backtestRun, nil
		})

	return saved
}
