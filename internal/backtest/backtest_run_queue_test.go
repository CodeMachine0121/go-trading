package backtest

import (
	"context"
	"testing"
	"time"

	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/testsupport"
)

const backtestRunOwnerActiveLimit = 3

// backtestRunQueue lets each case state what it expects of the queue: one run saved, a refusal at the limit, or nothing at all.
type backtestRunQueue struct {
	runRepository    *MockBacktestRunRepository
	resultRepository *MockBacktestRunResultRepository
}

func newBacktestRunQueue(controller *gomock.Controller) backtestRunQueue {
	return backtestRunQueue{
		runRepository:    NewMockBacktestRunRepository(controller),
		resultRepository: NewMockBacktestRunResultRepository(controller),
	}
}

// acceptsOneRun expects the owner, holding activeCount runs, to have exactly one run saved, and hands back the run as saved.
func (queue backtestRunQueue) acceptsOneRun(activeCount int) *BacktestRun {
	saved := &BacktestRun{}
	queue.runRepository.EXPECT().CountActiveByOwner(gomock.Any(), gomock.Any()).Return(activeCount, nil)
	queue.runRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, backtestRun BacktestRun) (BacktestRun, error) {
			backtestRun.ID = 1
			*saved = backtestRun
			return backtestRun, nil
		})

	return saved
}

func (queue backtestRunQueue) refusesAtTheLimit() {
	queue.runRepository.EXPECT().CountActiveByOwner(gomock.Any(), gomock.Any()).Return(backtestRunOwnerActiveLimit, nil)
	queue.runRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Times(0)
}

func (queue backtestRunQueue) queuesNothing() {
	queue.runRepository.EXPECT().CountActiveByOwner(gomock.Any(), gomock.Any()).Times(0)
	queue.runRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Times(0)
}

// newQueueingBacktestRunService builds the queue over the mocks with a transaction that simply runs its work.
func newQueueingBacktestRunService(
	t *testing.T,
	controller *gomock.Controller,
	queue backtestRunQueue,
	backtestService *BacktestService,
	contractBacktestService *ContractBacktestService,
) *BacktestRunService {
	t.Helper()
	transactionRepository := NewMockTransactionRepository(controller)
	transactionRepository.EXPECT().Atomically(gomock.Any(), gomock.Any()).
		DoAndReturn(func(executionContext context.Context, work func(context.Context) error) error {
			return work(executionContext)
		}).AnyTimes()
	now := func() time.Time { return backtestNow }

	return NewBacktestRunService(
		queue.runRepository, queue.resultRepository, transactionRepository, now, testsupport.NeverSleeps(t),
		backtestService, contractBacktestService, nil,
		nil, nil, NewBacktestRunAdmissionDomain(backtestRunOwnerActiveLimit),
		"replica-test", 30*time.Minute, 0, 100, time.Minute)
}
