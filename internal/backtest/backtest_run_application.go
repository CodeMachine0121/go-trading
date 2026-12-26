package backtest

import (
	"context"
	"time"
)

type BacktestRunApplication struct {
	backtestRunService *BacktestRunService
	workerCount        int
	retention          time.Duration
}

func NewBacktestRunApplication(
	backtestRunService *BacktestRunService, workerCount int, retention time.Duration,
) *BacktestRunApplication {
	return &BacktestRunApplication{
		backtestRunService: backtestRunService,
		workerCount:        max(workerCount, 1),
		retention:          retention,
	}
}

func (backtestRunApplication *BacktestRunApplication) ListRuns(
	executionContext context.Context, viewerID uint, query BacktestRunListQueryDto,
) (BacktestRunPageDto, error) {
	return backtestRunApplication.backtestRunService.List(executionContext, viewerID, query)
}

func (backtestRunApplication *BacktestRunApplication) GetRun(
	executionContext context.Context, viewerID uint, id uint, wait time.Duration,
) (BacktestRunDetailDto, error) {
	return backtestRunApplication.backtestRunService.Get(executionContext, viewerID, id, wait)
}

func (backtestRunApplication *BacktestRunApplication) CancelRun(
	executionContext context.Context, viewerID uint, id uint,
) (BacktestRunDto, error) {
	return backtestRunApplication.backtestRunService.Cancel(executionContext, viewerID, id)
}

func (backtestRunApplication *BacktestRunApplication) RunClaimedBacktests(
	executionContext context.Context,
) (int, error) {
	startedCount := 0
	for backtestRunApplication.backtestRunService.RunningCount() < backtestRunApplication.workerCount {
		started, claimError := backtestRunApplication.backtestRunService.ClaimAndRun(executionContext)
		if claimError != nil || !started {
			return startedCount, claimError
		}
		startedCount++
	}

	return startedCount, nil
}

func (backtestRunApplication *BacktestRunApplication) StopWaiting() {
	backtestRunApplication.backtestRunService.StopWaiting()
}

func (backtestRunApplication *BacktestRunApplication) StopRunners() {
	backtestRunApplication.backtestRunService.StopRunners()
}

func (backtestRunApplication *BacktestRunApplication) DeleteExpiredRuns(executionContext context.Context) (int, error) {
	return backtestRunApplication.backtestRunService.DeleteExpiredRuns(executionContext, backtestRunApplication.retention)
}
