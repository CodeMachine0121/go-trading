package backtest

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/tradingsymboltest"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

const claimedBacktestRunID = uint(23)

var backtestRunUseCaseNow = contractBacktestUseCaseStart.Add(24 * time.Hour)

// scriptReplay stands in for the script proxy: given the replay's context and progress sink, it answers per-bar values.
type scriptReplay func(
	executionContext context.Context, kCandles []kcandle.KCandleVo, progress indicator.IReplayProgressSink,
) ([]map[string]indicator.IndicatorValueVo, error)

// String names the runner by its run. A mock prints every argument it is called with; without this it would read the
// fields of a runner whose cancel or progress another goroutine is writing at that moment.
func (backtestRunner *backtestRunner) String() string {
	return fmt.Sprintf("the runner of backtest run %d", backtestRunner.backtestRunID)
}

type backtestRunUseCaseUnderTest struct {
	backtestRunUseCase *BacktestRunUseCase
	// sleep stands in for the wait between two looks at a run; nothing waits unless the test says so.
	sleep            func(time.Duration)
	runRepository    *MockBacktestRunRepository
	resultRepository *MockBacktestRunResultRepository
	writesMutex      sync.Mutex
	writes           []BacktestRun
	// stillRunning answers each conditional write; false is a run cancelled or swept meanwhile.
	stillRunning func(write BacktestRun) bool
}

func newBacktestRunUseCaseUnderTest(
	t *testing.T, timeAllowance time.Duration, progressWriteEveryBars int, replay scriptReplay,
) *backtestRunUseCaseUnderTest {
	t.Helper()

	return newBacktestRunUseCaseCheckingStatusEvery(t, time.Minute, timeAllowance, progressWriteEveryBars, replay)
}

func newBacktestRunUseCaseCheckingStatusEvery(
	t *testing.T, statusCheckInterval time.Duration, timeAllowance time.Duration, progressWriteEveryBars int,
	replay scriptReplay,
) *backtestRunUseCaseUnderTest {
	t.Helper()

	return newBacktestRunUseCaseAllowing(t, statusCheckInterval, timeAllowance, timeAllowance, progressWriteEveryBars, replay)
}

// newBacktestRunUseCaseAllowing gives a single run and a sweep their own time allowances.
func newBacktestRunUseCaseAllowing(
	t *testing.T, statusCheckInterval time.Duration, timeAllowance time.Duration, parameterSweepTimeAllowance time.Duration,
	progressWriteEveryBars int, replay scriptReplay,
) *backtestRunUseCaseUnderTest {
	t.Helper()

	return newBacktestRunUseCaseReading(t, statusCheckInterval, timeAllowance, parameterSweepTimeAllowance,
		progressWriteEveryBars, replay, func(kcandle.KCandleQueryDomain) []kcandle.KCandle {
			kCandles := make([]kcandle.KCandle, 0, 3)
			for hour, closePrice := range []int64{100, 110, 120} {
				price := decimal.NewFromInt(closePrice)
				kCandles = append(kCandles, kcandle.KCandle{
					Symbol: "BTCUSDT", OpenTime: contractBacktestUseCaseStart.Add(time.Duration(hour) * time.Hour),
					Open: price, High: price, Low: price, Close: price,
				})
			}
			return kCandles
		})
}

// newBacktestRunUseCaseReading reads the candles kCandlesFor answers for each read.
func newBacktestRunUseCaseReading(
	t *testing.T, statusCheckInterval time.Duration, timeAllowance time.Duration, parameterSweepTimeAllowance time.Duration,
	progressWriteEveryBars int, replay scriptReplay, kCandlesFor func(kcandle.KCandleQueryDomain) []kcandle.KCandle,
) *backtestRunUseCaseUnderTest {
	t.Helper()
	controller := gomock.NewController(t)
	now := func() time.Time { return backtestRunUseCaseNow }
	kCandleRepository := kcandle.NewMockKCandleRepository(controller)
	kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, query kcandle.KCandleQueryDomain, _ int) ([]kcandle.KCandle, error) {
			return kCandlesFor(query), nil
		}).AnyTimes()
	indicatorScriptProxy := indicator.NewMockIndicatorScriptProxy(t)
	indicatorScriptProxy.EXPECT().
		ExecuteForEachCandle(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(
			executionContext context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain,
			kCandles []kcandle.KCandleVo, _ strategyscript.StrategyScriptParametersDomain, progress indicator.IReplayProgressSink,
		) ([]map[string]indicator.IndicatorValueVo, error) {
			return replay(executionContext, kCandles, progress)
		}).Maybe()
	transactionRepository := NewMockTransactionRepository(controller)
	transactionRepository.EXPECT().Atomically(gomock.Any(), gomock.Any()).
		DoAndReturn(func(executionContext context.Context, work func(context.Context) error) error {
			return work(executionContext)
		}).AnyTimes()

	fixture := &backtestRunUseCaseUnderTest{
		sleep:            testsupport.NeverSleeps(t),
		runRepository:    NewMockBacktestRunRepository(controller),
		resultRepository: NewMockBacktestRunResultRepository(controller),
		stillRunning:     func(BacktestRun) bool { return true },
	}
	fixture.runRepository.EXPECT().UpdateIfRunning(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, write BacktestRun) (bool, error) {
			fixture.writesMutex.Lock()
			defer fixture.writesMutex.Unlock()
			fixture.writes = append(fixture.writes, write)
			return fixture.stillRunning(write), nil
		}).AnyTimes()
	backtestUseCase := NewBacktestUseCase(kCandleRepository, indicatorScriptProxy, now, tradingsymboltest.Unregistered(t), testsupport.CryptoOnlyMarketCatalog(), 1000, 0)
	contractBacktestUseCase := newContractBacktestUseCaseUnderTest(t, func(contractBacktestUseCaseMocks) {})
	parameterSweepUseCase := NewBacktestParameterSweepUseCase(backtestUseCase, contractBacktestUseCase, 100)
	fixture.backtestRunUseCase = NewBacktestRunUseCase(
		fixture.runRepository, fixture.resultRepository, transactionRepository, now, func(pause time.Duration) { fixture.sleep(pause) },
		backtestUseCase, contractBacktestUseCase, parameterSweepUseCase, NewBacktestWalkForwardValidationUseCase(parameterSweepUseCase, now, 100), nil,
		NewBacktestRunAdmissionDomain(3), BacktestRunSettingsDto{
			ReplicaName: "replica-a", TimeAllowance: timeAllowance, ParameterSweepTimeAllowance: parameterSweepTimeAllowance,
			ProgressWriteEveryBars: progressWriteEveryBars, StatusCheckInterval: statusCheckInterval, Retention: 30 * 24 * time.Hour,
		})

	return fixture
}

// queueHolds makes the next claim hand over a run of the given kind and request.
func (fixture *backtestRunUseCaseUnderTest) queueHolds(kind BacktestRunKindVo, request BacktestRunRequestDto) {
	queued := claimedBacktestRun(kind, request, BacktestRunQueued)
	queued.ReplicaName, queued.StartedAt = "", nil
	fixture.runRepository.EXPECT().LockOldestQueued(gomock.Any()).Return(queued, true, nil)
	fixture.runRepository.EXPECT().SaveClaim(gomock.Any(), claimedBacktestRun(kind, request, BacktestRunRunning)).
		Return(nil)
}

func claimedBacktestRun(
	kind BacktestRunKindVo, request BacktestRunRequestDto, status BacktestRunStatusVo,
) BacktestRun {
	startedAt := backtestRunUseCaseNow

	return BacktestRun{
		ID: claimedBacktestRunID, OwnerID: 1, Kind: string(kind), Request: request,
		Status: string(status), ReplicaName: "replica-a", StartedAt: &startedAt, SubmittedAt: backtestRunUseCaseNow,
	}
}

func (fixture *backtestRunUseCaseUnderTest) writtenSoFar() []BacktestRun {
	fixture.writesMutex.Lock()
	defer fixture.writesMutex.Unlock()

	return append([]BacktestRun{}, fixture.writes...)
}

func (fixture *backtestRunUseCaseUnderTest) claim(t *testing.T) {
	t.Helper()
	claimed, err := fixture.backtestRunUseCase.ClaimAndRun(t.Context())
	require.NoError(t, err)
	require.True(t, claimed)
}

func (fixture *backtestRunUseCaseUnderTest) runnerHasEnded() bool {
	return fixture.backtestRunUseCase.RunningCount() == 0
}

func (fixture *backtestRunUseCaseUnderTest) claimAndWaitForTheEnding(t *testing.T) BacktestRun {
	t.Helper()
	claimed, err := fixture.backtestRunUseCase.ClaimAndRun(t.Context())
	require.NoError(t, err)
	require.True(t, claimed)
	require.Eventually(t, func() bool { return fixture.backtestRunUseCase.RunningCount() == 0 },
		5*time.Second, 5*time.Millisecond)

	return fixture.lastWrite(t)
}

func (fixture *backtestRunUseCaseUnderTest) lastWrite(t *testing.T) BacktestRun {
	t.Helper()
	fixture.writesMutex.Lock()
	defer fixture.writesMutex.Unlock()
	require.NotEmpty(t, fixture.writes)

	return fixture.writes[len(fixture.writes)-1]
}

func spotScriptRun() BacktestRunRequestDto {
	return BacktestRunRequestDto{SpotScript: &BacktestRequestDto{
		Symbol: "BTCUSDT", AggregationInterval: "1h",
		StartTime: contractBacktestUseCaseStart, EndTime: contractBacktestUseCaseStart.Add(4 * time.Hour),
		Script: "the script", InitialCapital: decimal.NewFromInt(10000), PositionSizingMode: "allIn",
	}}
}

// buyingThenSelling reports every bar to the sink, buying on the first and selling on the second.
func buyingThenSelling(
	_ context.Context, kCandles []kcandle.KCandleVo, progress indicator.IReplayProgressSink,
) ([]map[string]indicator.IndicatorValueVo, error) {
	perBar := make([]map[string]indicator.IndicatorValueVo, 0, len(kCandles))
	for barIndex := range kCandles {
		signal := position.SignalHold
		switch barIndex {
		case 0:
			signal = position.SignalBuy
		case 1:
			signal = position.SignalSell
		}
		perBar = append(perBar, map[string]indicator.IndicatorValueVo{position.SignalIndicatorKey: {Signal: signal}})
		if progress != nil {
			progress.ReplayAdvanced(barIndex+1, len(kCandles))
		}
	}

	return perBar, nil
}

// waitingForTheEnd blocks like a long replay until its context ends, saying it has started first.
func waitingForTheEnd(started chan<- struct{}) scriptReplay {
	return func(executionContext context.Context, _ []kcandle.KCandleVo, progress indicator.IReplayProgressSink,
	) ([]map[string]indicator.IndicatorValueVo, error) {
		progress.ReplayAdvanced(1, 3)
		close(started)
		<-executionContext.Done()

		return nil, errors.New("算式已中止，因為發動它的請求已經結束")
	}
}

func TestBacktestRunnerStoresTheReportAndTheHeadlineFiguresOfASuccess(t *testing.T) {
	fixture := newBacktestRunUseCaseUnderTest(t, time.Minute, 100, buyingThenSelling)
	fixture.queueHolds(BacktestRunSpotScript, spotScriptRun())
	stored := BacktestRunResult{}
	fixture.resultRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, result BacktestRunResult) error {
			stored = result
			return nil
		})

	ending := fixture.claimAndWaitForTheEnding(t)

	assert.Equal(t, "succeeded", ending.Status)
	require.NotNil(t, ending.TotalReturnRate)
	assert.InDelta(t, 0.1, *ending.TotalReturnRate, 1e-9)
	assert.Equal(t, 1, *ending.TradeCount)
	assert.Equal(t, 3, ending.CompletedBarCount)
	assert.Equal(t, 3, ending.TotalBarCount)
	require.NotNil(t, ending.FinishedAt)
	assert.Equal(t, claimedBacktestRunID, stored.BacktestRunID)
	require.NotNil(t, stored.SpotResult)
	assert.Nil(t, stored.ContractResult)
	assert.Len(t, stored.SpotResult.ClosedTrades, 1)
}

func TestBacktestRunnerReplaysEveryKindItCanBeGiven(t *testing.T) {
	spotRequest := *spotScriptRun().SpotScript
	contractRequest := contractBacktestUseCaseRequest()
	contractStrategyRequest := contractTradingStrategyBacktestUseCaseRequest()
	testCases := []struct {
		name             string
		kind             BacktestRunKindVo
		request          BacktestRunRequestDto
		expectedContract bool
	}{
		{name: "a spot trading strategy", kind: BacktestRunSpotTradingStrategy,
			request: BacktestRunRequestDto{SpotTradingStrategy: &TradingStrategyBacktestRequestDto{
				Symbol: "BTCUSDT", StartTime: spotRequest.StartTime, EndTime: spotRequest.EndTime,
				SignalSources:  []ResolvedSignalSourceDto{{Label: "A", AggregationInterval: "1h", Script: "s"}},
				BuyCondition:   tradingstrategy.TradingStrategyConditionDto{SourceLabel: "A", Signal: "buy"},
				SellCondition:  tradingstrategy.TradingStrategyConditionDto{SourceLabel: "A", Signal: "sell"},
				InitialCapital: decimal.NewFromInt(10000), PositionSizingMode: "allIn",
			}}},
		{name: "a contract script", kind: BacktestRunContractScript,
			request: BacktestRunRequestDto{ContractScript: &contractRequest}, expectedContract: true},
		{name: "a contract trading strategy", kind: BacktestRunContractTradingStrategy,
			request: BacktestRunRequestDto{ContractTradingStrategy: &contractStrategyRequest}, expectedContract: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBacktestRunUseCaseUnderTest(t, time.Minute, 100, buyingThenSelling)
			fixture.queueHolds(testCase.kind, testCase.request)
			stored := BacktestRunResult{}
			fixture.resultRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
				DoAndReturn(func(_ context.Context, result BacktestRunResult) error {
					stored = result
					return nil
				})

			ending := fixture.claimAndWaitForTheEnding(t)

			assert.Equal(t, "succeeded", ending.Status, ending.FailureReason)
			assert.Equal(t, testCase.expectedContract, stored.ContractResult != nil)
			assert.Equal(t, !testCase.expectedContract, stored.SpotResult != nil)
		})
	}
}

func TestBacktestRunnerEndsAFailureWithItsReason(t *testing.T) {
	testCases := []struct {
		name           string
		timeAllowance  time.Duration
		kind           BacktestRunKindVo
		replay         scriptReplay
		expectedReason string
	}{
		{
			name: "the script failing midway keeps its words", timeAllowance: time.Minute, kind: BacktestRunSpotScript,
			replay: func(context.Context, []kcandle.KCandleVo, indicator.IReplayProgressSink) ([]map[string]indicator.IndicatorValueVo, error) {
				return nil, errors.New("算式執行失敗：除以零")
			},
			expectedReason: "算式執行失敗：除以零",
		},
		{
			name: "running past the time allowance", timeAllowance: 20 * time.Millisecond, kind: BacktestRunSpotScript,
			replay: func(executionContext context.Context, _ []kcandle.KCandleVo, _ indicator.IReplayProgressSink) ([]map[string]indicator.IndicatorValueVo, error) {
				<-executionContext.Done()
				return nil, errors.New("stopped")
			},
			expectedReason: "超過時間上限",
		},
		{
			name: "waiting the whole allowance for a compartment", timeAllowance: 20 * time.Millisecond,
			kind: BacktestRunSpotScript,
			replay: func(executionContext context.Context, _ []kcandle.KCandleVo, _ indicator.IReplayProgressSink) ([]map[string]indicator.IndicatorValueVo, error) {
				<-executionContext.Done()
				return nil, fmt.Errorf("%w: 算式隔間目前全數忙碌中，請稍後再試", indicator.ErrIndicatorScriptCompartmentsBusy)
			},
			expectedReason: "超過時間上限",
		},
		{
			name: "the replay breaking down", timeAllowance: time.Minute, kind: BacktestRunSpotScript,
			replay: func(context.Context, []kcandle.KCandleVo, indicator.IReplayProgressSink) ([]map[string]indicator.IndicatorValueVo, error) {
				panic("index out of range")
			},
			expectedReason: "回測服務壞掉了，這筆沒有跑完",
		},
		{
			name: "a kind nobody knows", timeAllowance: time.Minute, kind: "optionScript", replay: buyingThenSelling,
			expectedReason: "認不得的回測種類，這筆沒有跑",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBacktestRunUseCaseUnderTest(t, testCase.timeAllowance, 100, testCase.replay)
			fixture.queueHolds(testCase.kind, spotScriptRun())

			ending := fixture.claimAndWaitForTheEnding(t)

			assert.Equal(t, "failed", ending.Status)
			assert.Equal(t, testCase.expectedReason, ending.FailureReason)
			assert.Nil(t, ending.TotalReturnRate)
			require.NotNil(t, ending.FinishedAt)
		})
	}
}

func TestBacktestRunnerWritesProgressEverySoManyBarsAndAtTheEnd(t *testing.T) {
	fiveBars := func(_ context.Context, _ []kcandle.KCandleVo, progress indicator.IReplayProgressSink,
	) ([]map[string]indicator.IndicatorValueVo, error) {
		for completed := 1; completed <= 5; completed++ {
			progress.ReplayAdvanced(completed, 5)
		}
		return nil, errors.New("stop here")
	}
	fixture := newBacktestRunUseCaseUnderTest(t, time.Minute, 2, fiveBars)
	fixture.queueHolds(BacktestRunSpotScript, spotScriptRun())

	fixture.claimAndWaitForTheEnding(t)

	fixture.writesMutex.Lock()
	defer fixture.writesMutex.Unlock()
	progressWrites := []int{}
	for _, write := range fixture.writes[:len(fixture.writes)-1] {
		assert.Equal(t, "running", write.Status)
		assert.Equal(t, "replica-a", write.ReplicaName)
		progressWrites = append(progressWrites, write.CompletedBarCount)
	}
	assert.Equal(t, []int{2, 4, 5}, progressWrites)
}

func TestBacktestRunnerStopsAndStoresNothingOnceItsRunIsCancelled(t *testing.T) {
	started := make(chan struct{})
	fixture := newBacktestRunUseCaseUnderTest(t, time.Minute, 1, waitingForTheEnd(started))
	fixture.stillRunning = func(BacktestRun) bool { return false }
	fixture.queueHolds(BacktestRunSpotScript, spotScriptRun())

	claimed, err := fixture.backtestRunUseCase.ClaimAndRun(t.Context())
	require.NoError(t, err)
	require.True(t, claimed)

	// No result save is expected, so storing a report would fail the test.
	require.Eventually(t, func() bool { return fixture.backtestRunUseCase.RunningCount() == 0 },
		5*time.Second, 5*time.Millisecond)
}

func TestBacktestRunnerOnAGracefulStopMarksItsRunInterrupted(t *testing.T) {
	started := make(chan struct{})
	fixture := newBacktestRunUseCaseUnderTest(t, time.Minute, 100, waitingForTheEnd(started))
	fixture.queueHolds(BacktestRunSpotScript, spotScriptRun())
	claimed, err := fixture.backtestRunUseCase.ClaimAndRun(t.Context())
	require.NoError(t, err)
	require.True(t, claimed)
	<-started

	fixture.backtestRunUseCase.StopRunners()

	assert.Equal(t, 0, fixture.backtestRunUseCase.RunningCount())
	ending := fixture.lastWrite(t)
	assert.Equal(t, "failed", ending.Status)
	assert.Equal(t, "被重新啟動打斷", ending.FailureReason)
}

func TestBacktestRunUseCaseClaimsNothingFromAnEmptyQueue(t *testing.T) {
	testCases := []struct {
		name          string
		expectations  func(runRepository *MockBacktestRunRepository)
		expectedError error
	}{
		{
			name: "nothing queued",
			expectations: func(runRepository *MockBacktestRunRepository) {
				runRepository.EXPECT().LockOldestQueued(gomock.Any()).Return(BacktestRun{}, false, nil)
			},
		},
		{
			name: "the queue unreadable",
			expectations: func(runRepository *MockBacktestRunRepository) {
				runRepository.EXPECT().LockOldestQueued(gomock.Any()).Return(BacktestRun{}, false, errStorageUnavailable)
			},
			expectedError: errStorageUnavailable,
		},
		{
			name: "the claim not saved",
			expectations: func(runRepository *MockBacktestRunRepository) {
				runRepository.EXPECT().LockOldestQueued(gomock.Any()).
					Return(BacktestRun{ID: claimedBacktestRunID, Status: string(BacktestRunQueued)}, true, nil)
				runRepository.EXPECT().SaveClaim(gomock.Any(), gomock.Any()).Return(errStorageUnavailable)
			},
			expectedError: errStorageUnavailable,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBacktestRunUseCaseUnderTest(t, time.Minute, 100, buyingThenSelling)
			testCase.expectations(fixture.runRepository)

			claimed, err := fixture.backtestRunUseCase.ClaimAndRun(t.Context())

			assert.False(t, claimed)
			assert.ErrorIs(t, err, testCase.expectedError)
			assert.Equal(t, 0, fixture.backtestRunUseCase.RunningCount())
		})
	}
}

func TestBacktestRunUseCaseSweepsAndClearsOut(t *testing.T) {
	t.Run("running runs of vanished replicas fail as interrupted", func(t *testing.T) {
		fixture := newBacktestRunUseCaseUnderTest(t, time.Minute, 100, buyingThenSelling)
		fixture.runRepository.EXPECT().
			FailRunningOutside(gomock.Any(), []string{"replica-b"}, "被重新啟動打斷", backtestRunUseCaseNow).Return(2, nil)

		sweptCount, err := fixture.backtestRunUseCase.FailInterruptedWork(t.Context(), []string{"replica-b"})

		require.NoError(t, err)
		assert.Equal(t, 2, sweptCount)
	})

	t.Run("runs ended longer ago than the retention are deleted", func(t *testing.T) {
		fixture := newBacktestRunUseCaseUnderTest(t, time.Minute, 100, buyingThenSelling)
		fixture.runRepository.EXPECT().
			DeleteFinishedBefore(gomock.Any(), backtestRunUseCaseNow.Add(-30*24*time.Hour)).Return(1, nil)

		deletedCount, err := fixture.backtestRunUseCase.DeleteExpiredRuns(t.Context())

		require.NoError(t, err)
		assert.Equal(t, 1, deletedCount)
	})
}

func TestBacktestRunnerFailsAStretchWithNoCandlesInTheRefusalsOwnWords(t *testing.T) {
	fixture := newBacktestRunUseCaseUnderTest(t, time.Minute, 100, buyingThenSelling)
	emptyStretch := spotScriptRun()
	emptyStretch.SpotScript.StartTime = contractBacktestUseCaseStart.Add(12 * time.Hour)
	emptyStretch.SpotScript.EndTime = contractBacktestUseCaseStart.Add(16 * time.Hour)
	fixture.queueHolds(BacktestRunSpotScript, emptyStretch)

	ending := fixture.claimAndWaitForTheEnding(t)

	assert.Equal(t, "failed", ending.Status)
	assert.Contains(t, ending.FailureReason, "湊不出足夠的 K 線")
}

// progressStillArriving returns once its context ends while a second goroutine, like the proxy's reader, keeps reporting bars.
func progressStillArriving(t *testing.T) scriptReplay {
	return func(executionContext context.Context, _ []kcandle.KCandleVo, progress indicator.IReplayProgressSink,
	) ([]map[string]indicator.IndicatorValueVo, error) {
		stopReporting := make(chan struct{})
		reportingStopped := make(chan struct{})
		go func() {
			defer close(reportingStopped)
			for completedBarCount := 1; ; completedBarCount++ {
				select {
				case <-stopReporting:
					return
				default:
					progress.ReplayAdvanced(completedBarCount, 1_000_000)
				}
			}
		}()
		t.Cleanup(func() {
			close(stopReporting)
			<-reportingStopped
		})
		<-executionContext.Done()

		return nil, errors.New("算式已中止，因為發動它的請求已經結束")
	}
}

func TestBacktestRunnerEndsConsistentlyWhileProgressIsStillArriving(t *testing.T) {
	testCases := []struct {
		name          string
		timeAllowance time.Duration
		stop          func(t *testing.T, fixture *backtestRunUseCaseUnderTest)
		// expectedEnding is the reason of the one closing write, or empty when a cancelled run writes no ending.
		expectedEnding string
	}{
		{
			name: "the allowance running out", timeAllowance: 20 * time.Millisecond,
			stop:           func(*testing.T, *backtestRunUseCaseUnderTest) {},
			expectedEnding: "超過時間上限",
		},
		{
			name: "the owner cancelling", timeAllowance: time.Minute,
			stop: func(t *testing.T, fixture *backtestRunUseCaseUnderTest) {
				fixture.runRepository.EXPECT().FindOneOwned(gomock.Any(), uint(1), claimedBacktestRunID).
					Return(claimedBacktestRun(BacktestRunSpotScript, spotScriptRun(), BacktestRunRunning), true, nil)
				fixture.runRepository.EXPECT().CancelIfActive(gomock.Any(), gomock.Any()).Return(true, nil)
				require.Eventually(t, func() bool { return len(fixture.writtenSoFar()) > 0 },
					5*time.Second, time.Millisecond)

				_, err := fixture.backtestRunUseCase.Cancel(t.Context(), 1, claimedBacktestRunID)
				require.NoError(t, err)
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBacktestRunUseCaseUnderTest(t, testCase.timeAllowance, 1, progressStillArriving(t))
			fixture.queueHolds(BacktestRunSpotScript, spotScriptRun())
			fixture.claim(t)

			testCase.stop(t, fixture)

			require.Eventually(t, fixture.runnerHasEnded, 5*time.Second, time.Millisecond)
			writesAtTheEnd := fixture.writtenSoFar()
			time.Sleep(20 * time.Millisecond)
			assert.Equal(t, writesAtTheEnd, fixture.writtenSoFar(), "nothing is written once the run has ended")
			closingWrites := []BacktestRun{}
			for _, write := range writesAtTheEnd {
				if write.Status != "running" {
					closingWrites = append(closingWrites, write)
				}
			}
			if testCase.expectedEnding == "" {
				assert.Empty(t, closingWrites)
				return
			}
			require.Len(t, closingWrites, 1)
			assert.Equal(t, closingWrites[0], writesAtTheEnd[len(writesAtTheEnd)-1])
			assert.Equal(t, "failed", closingWrites[0].Status)
			assert.Equal(t, testCase.expectedEnding, closingWrites[0].FailureReason)
		})
	}
}

// blockedBeforeAnyProgress waits like a replay stuck for a compartment or on the candle read, reporting nothing.
func blockedBeforeAnyProgress(executionContext context.Context, _ []kcandle.KCandleVo, _ indicator.IReplayProgressSink,
) ([]map[string]indicator.IndicatorValueVo, error) {
	<-executionContext.Done()

	return nil, errors.New("算式已中止，因為發動它的請求已經結束")
}

func TestBacktestRunnerStopsPromptlyOnceItsRunIsCancelled(t *testing.T) {
	testCases := []struct {
		name                string
		statusCheckInterval time.Duration
		cancel              func(t *testing.T, fixture *backtestRunUseCaseUnderTest)
	}{
		{
			name: "cancelled on another replica, seen at the next status check", statusCheckInterval: 20 * time.Millisecond,
			cancel: func(_ *testing.T, fixture *backtestRunUseCaseUnderTest) {
				fixture.runRepository.EXPECT().FindOneOwned(gomock.Any(), uint(1), claimedBacktestRunID).
					Return(claimedBacktestRun(BacktestRunSpotScript, spotScriptRun(), BacktestRunCancelled), true, nil).
					MinTimes(1)
			},
		},
		{
			name: "cancelled on this replica, stopped at once", statusCheckInterval: time.Minute,
			cancel: func(t *testing.T, fixture *backtestRunUseCaseUnderTest) {
				fixture.runRepository.EXPECT().FindOneOwned(gomock.Any(), uint(1), claimedBacktestRunID).
					Return(claimedBacktestRun(BacktestRunSpotScript, spotScriptRun(), BacktestRunRunning), true, nil)
				fixture.runRepository.EXPECT().CancelIfActive(gomock.Any(), gomock.Any()).Return(true, nil)

				_, err := fixture.backtestRunUseCase.Cancel(t.Context(), 1, claimedBacktestRunID)
				require.NoError(t, err)
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBacktestRunUseCaseCheckingStatusEvery(
				t, testCase.statusCheckInterval, time.Minute, 1, blockedBeforeAnyProgress)
			fixture.queueHolds(BacktestRunSpotScript, spotScriptRun())
			fixture.claim(t)

			testCase.cancel(t, fixture)

			require.Eventually(t, fixture.runnerHasEnded, 10*testCase.statusCheckInterval+time.Second, time.Millisecond)
			assert.Empty(t, fixture.writtenSoFar())
		})
	}
}

func TestBacktestRunnerKeepsReplayingWhileItsRunIsStillRunningHere(t *testing.T) {
	fixture := newBacktestRunUseCaseCheckingStatusEvery(t, 5*time.Millisecond, time.Minute, 100,
		func(executionContext context.Context, kCandles []kcandle.KCandleVo, progress indicator.IReplayProgressSink,
		) ([]map[string]indicator.IndicatorValueVo, error) {
			time.Sleep(50 * time.Millisecond)
			return buyingThenSelling(executionContext, kCandles, progress)
		})
	fixture.runRepository.EXPECT().FindOneOwned(gomock.Any(), uint(1), claimedBacktestRunID).
		Return(claimedBacktestRun(BacktestRunSpotScript, spotScriptRun(), BacktestRunRunning), true, nil).
		AnyTimes()
	fixture.resultRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil)
	fixture.queueHolds(BacktestRunSpotScript, spotScriptRun())

	ending := fixture.claimAndWaitForTheEnding(t)

	assert.Equal(t, "succeeded", ending.Status, ending.FailureReason)
}

func TestBacktestRunUseCaseAnswersAWaitingReadOnceWaitingIsStopped(t *testing.T) {
	fixture := newBacktestRunUseCaseUnderTest(t, time.Minute, 100, buyingThenSelling)
	running := claimedBacktestRun(BacktestRunSpotScript, spotScriptRun(), BacktestRunRunning)
	fixture.runRepository.EXPECT().FindOneOwned(gomock.Any(), uint(1), claimedBacktestRunID).
		Return(running, true, nil).Times(3)
	pauses := []time.Duration{}
	fixture.sleep = func(pause time.Duration) {
		pauses = append(pauses, pause)
		if len(pauses) == 2 {
			fixture.backtestRunUseCase.StopWaiting()
		}
	}

	detail, err := fixture.backtestRunUseCase.Get(t.Context(), 1, claimedBacktestRunID, time.Minute)

	require.NoError(t, err)
	assert.Equal(t, "running", detail.Status)
	assert.Nil(t, detail.Result)
	assert.Equal(t, []time.Duration{time.Second, time.Second}, pauses)
}

type backtestRunWorkersUnderTest struct {
	backtestRunUseCase *BacktestRunUseCase
	runRepository      *MockBacktestRunRepository
	// finishOne lets exactly one replay in flight end.
	finishOne chan struct{}
}

// newBacktestRunWorkersUnderTest replays runs whose scripts each wait until told to finish.
func newBacktestRunWorkersUnderTest(t *testing.T, workerCount int) backtestRunWorkersUnderTest {
	controller := gomock.NewController(t)
	now := func() time.Time { return backtestNow }
	kCandleRepository := kcandle.NewMockKCandleRepository(controller)
	kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return([]kcandle.KCandle{storedHourlyCandle(0, "100"), storedHourlyCandle(1, "110")}, nil).AnyTimes()
	finishOne := make(chan struct{})
	indicatorScriptProxy := indicator.NewMockIndicatorScriptProxy(t)
	indicatorScriptProxy.EXPECT().
		ExecuteForEachCandle(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(
			executionContext context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain,
			_ []kcandle.KCandleVo, _ strategyscript.StrategyScriptParametersDomain, _ indicator.IReplayProgressSink,
		) ([]map[string]indicator.IndicatorValueVo, error) {
			select {
			case <-finishOne:
				return nil, errors.New("算式執行失敗")
			case <-executionContext.Done():
				return nil, executionContext.Err()
			}
		}).Maybe()
	runRepository := NewMockBacktestRunRepository(controller)
	runRepository.EXPECT().UpdateIfRunning(gomock.Any(), gomock.Any()).Return(true, nil).AnyTimes()
	transactionRepository := NewMockTransactionRepository(controller)
	transactionRepository.EXPECT().Atomically(gomock.Any(), gomock.Any()).
		DoAndReturn(func(executionContext context.Context, work func(context.Context) error) error {
			return work(executionContext)
		}).AnyTimes()
	backtestUseCase := NewBacktestUseCase(kCandleRepository, indicatorScriptProxy, now, tradingsymboltest.Unregistered(t), testsupport.CryptoOnlyMarketCatalog(), backtestQueryMaxResults, 0)

	return backtestRunWorkersUnderTest{
		backtestRunUseCase: NewBacktestRunUseCase(
			runRepository, NewMockBacktestRunResultRepository(controller), transactionRepository, now, testsupport.NeverSleeps(t),
			backtestUseCase, nil, nil, nil, nil,
			NewBacktestRunAdmissionDomain(3), BacktestRunSettingsDto{
				ReplicaName: "replica-a", TimeAllowance: time.Minute, ProgressWriteEveryBars: 100,
				StatusCheckInterval: time.Minute, WorkerCount: workerCount, Retention: 30 * 24 * time.Hour,
			}),
		runRepository: runRepository,
		finishOne:     finishOne,
	}
}

// queueHoldsRuns hands out this many queued runs, oldest first, then reports the queue empty.
func (underTest backtestRunWorkersUnderTest) queueHoldsRuns(runCount int) {
	nextID := uint(0)
	underTest.runRepository.EXPECT().LockOldestQueued(gomock.Any()).
		DoAndReturn(func(context.Context) (BacktestRun, bool, error) {
			if int(nextID) == runCount {
				return BacktestRun{}, false, nil
			}
			nextID++
			requestDto := replayRequestDto()
			return BacktestRun{
				ID: nextID, Kind: string(BacktestRunSpotScript), Status: string(BacktestRunQueued),
				Request: BacktestRunRequestDto{SpotScript: &requestDto},
			}, true, nil
		}).AnyTimes()
	underTest.runRepository.EXPECT().SaveClaim(gomock.Any(), gomock.Any()).Return(nil).AnyTimes()
}

func TestRunClaimedBacktestsFillsOnlyTheFreeWorkerPlaces(t *testing.T) {
	underTest := newBacktestRunWorkersUnderTest(t, 2)
	underTest.queueHoldsRuns(3)
	t.Cleanup(underTest.backtestRunUseCase.StopRunners)

	firstRound, firstError := underTest.backtestRunUseCase.RunClaimedBacktests(t.Context())
	secondRound, secondError := underTest.backtestRunUseCase.RunClaimedBacktests(t.Context())

	require.NoError(t, firstError)
	require.NoError(t, secondError)
	assert.Equal(t, 2, firstRound)
	assert.Equal(t, 0, secondRound, "the third run waits while both places are taken")

	underTest.finishOne <- struct{}{}
	assert.Eventually(t, func() bool {
		started, _ := underTest.backtestRunUseCase.RunClaimedBacktests(t.Context())
		return started == 1
	}, 5*time.Second, 10*time.Millisecond, "the waiting run starts once a place is free")
}

func TestRunClaimedBacktestsPassesOnAQueueThatCannotBeRead(t *testing.T) {
	underTest := newBacktestRunWorkersUnderTest(t, 2)
	underTest.runRepository.EXPECT().LockOldestQueued(gomock.Any()).
		Return(BacktestRun{}, false, errors.New("storage unavailable"))

	started, err := underTest.backtestRunUseCase.RunClaimedBacktests(t.Context())

	assert.Error(t, err)
	assert.Equal(t, 0, started)
}

func TestDeleteExpiredRunsUsesTheRetention(t *testing.T) {
	underTest := newBacktestRunWorkersUnderTest(t, 2)
	underTest.runRepository.EXPECT().DeleteFinishedBefore(gomock.Any(), backtestNow.Add(-30*24*time.Hour)).Return(3, nil)

	deleted, err := underTest.backtestRunUseCase.DeleteExpiredRuns(t.Context())

	require.NoError(t, err)
	assert.Equal(t, 3, deleted)
}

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

// newQueueingBacktestRunUseCase builds the queue over the mocks with a transaction that simply runs its work.
func newQueueingBacktestRunUseCase(
	t *testing.T,
	controller *gomock.Controller,
	queue backtestRunQueue,
	backtestUseCase *BacktestUseCase,
	contractBacktestUseCase *ContractBacktestUseCase,
) *BacktestRunUseCase {
	t.Helper()
	transactionRepository := NewMockTransactionRepository(controller)
	transactionRepository.EXPECT().Atomically(gomock.Any(), gomock.Any()).
		DoAndReturn(func(executionContext context.Context, work func(context.Context) error) error {
			return work(executionContext)
		}).AnyTimes()
	now := func() time.Time { return backtestNow }
	parameterSweepUseCase := NewBacktestParameterSweepUseCase(
		backtestUseCase, contractBacktestUseCase, parameterSweepMaximumCellCount)

	return NewBacktestRunUseCase(
		queue.runRepository, queue.resultRepository, transactionRepository, now, testsupport.NeverSleeps(t),
		backtestUseCase, contractBacktestUseCase, parameterSweepUseCase, NewBacktestWalkForwardValidationUseCase(parameterSweepUseCase, now, parameterSweepMaximumCellCount), nil,
		NewBacktestRunAdmissionDomain(backtestRunOwnerActiveLimit), BacktestRunSettingsDto{
			ReplicaName: "replica-test", TimeAllowance: 30 * time.Minute, ProgressWriteEveryBars: 100,
			StatusCheckInterval: time.Minute,
		})
}
