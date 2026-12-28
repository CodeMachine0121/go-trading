package backtest

import (
	"bytes"
	"context"
	"errors"
	"log"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

func TestBacktestRunUseCaseHandsOnEveryFailedReadAndWrite(t *testing.T) {
	running := claimedBacktestRun(BacktestRunSpotScript, spotScriptRun(), BacktestRunRunning)
	succeeded := claimedBacktestRun(BacktestRunSpotScript, spotScriptRun(), BacktestRunSucceeded)
	newFixture := func(t *testing.T) *backtestRunUseCaseUnderTest {
		return newBacktestRunUseCaseUnderTest(t, time.Minute, 1, buyingThenSelling)
	}

	t.Run("a run that cannot be read is neither shown nor cancelled", func(t *testing.T) {
		fixture := newFixture(t)
		fixture.runRepository.EXPECT().FindByOwnerAndID(mock.Anything, uint(1), claimedBacktestRunID).
			Return(BacktestRun{}, false, errStorageUnavailable).Times(2)

		_, getError := fixture.backtestRunUseCase.Get(t.Context(), 1, claimedBacktestRunID, 0)
		_, cancelError := fixture.backtestRunUseCase.Cancel(t.Context(), 1, claimedBacktestRunID)

		require.ErrorIs(t, getError, errStorageUnavailable)
		require.ErrorIs(t, cancelError, errStorageUnavailable)
	})

	t.Run("a report that cannot be read is an error, not a run without one", func(t *testing.T) {
		fixture := newFixture(t)
		fixture.runRepository.EXPECT().FindByOwnerAndID(mock.Anything, uint(1), claimedBacktestRunID).Return(succeeded, true, nil).Once()
		fixture.resultRepository.EXPECT().FindByRun(mock.Anything, claimedBacktestRunID).
			Return(BacktestRunResult{}, false, errStorageUnavailable).Once()

		_, err := fixture.backtestRunUseCase.Get(t.Context(), 1, claimedBacktestRunID, 0)

		require.ErrorIs(t, err, errStorageUnavailable)
	})

	t.Run("a succeeded run whose report is gone is shown without it", func(t *testing.T) {
		fixture := newFixture(t)
		fixture.runRepository.EXPECT().FindByOwnerAndID(mock.Anything, uint(1), claimedBacktestRunID).Return(succeeded, true, nil).Once()
		fixture.resultRepository.EXPECT().FindByRun(mock.Anything, claimedBacktestRunID).Return(BacktestRunResult{}, false, nil).Once()

		detail, err := fixture.backtestRunUseCase.Get(t.Context(), 1, claimedBacktestRunID, 0)

		require.NoError(t, err)
		assert.Equal(t, "succeeded", detail.Status)
		assert.Nil(t, detail.Result)
	})

	t.Run("a cancel that cannot be written is an error", func(t *testing.T) {
		fixture := newFixture(t)
		fixture.runRepository.EXPECT().FindByOwnerAndID(mock.Anything, uint(1), claimedBacktestRunID).Return(running, true, nil).Once()
		fixture.runRepository.EXPECT().CancelIfActive(mock.Anything, mock.Anything).Return(false, errStorageUnavailable).Once()

		_, err := fixture.backtestRunUseCase.Cancel(t.Context(), 1, claimedBacktestRunID)

		require.ErrorIs(t, err, errStorageUnavailable)
	})

	t.Run("a submission without its request is refused before the owner's runs are counted", func(t *testing.T) {
		fixture := newFixture(t)

		_, err := fixture.backtestRunUseCase.Submit(t.Context(), 1, BacktestRunSubmissionDto{Kind: string(BacktestRunSpotScript)})

		require.EqualError(t, err, "backtest validation failed: 現貨腳本回測沒有帶請求")
	})
}

// loggedWhile answers what the work logged; the log is the only place a failed background write shows up.
func loggedWhile(work func()) string {
	written := &lockedBuffer{}
	log.SetOutput(written)
	defer log.SetOutput(os.Stderr)
	work()

	return written.String()
}

type lockedBuffer struct {
	mutex  sync.Mutex
	buffer bytes.Buffer
}

func (locked *lockedBuffer) Write(line []byte) (int, error) {
	locked.mutex.Lock()
	defer locked.mutex.Unlock()

	return locked.buffer.Write(line)
}

func (locked *lockedBuffer) String() string {
	locked.mutex.Lock()
	defer locked.mutex.Unlock()

	return locked.buffer.String()
}

func TestBacktestRunnerOutlivesWritesThatFail(t *testing.T) {
	fixture := newBacktestRunUseCaseUnderTest(t, time.Minute, 1, buyingThenSelling)
	fixture.queueHolds(BacktestRunSpotScript, spotScriptRun())
	failing := NewMockBacktestRunRepository(t)
	failing.EXPECT().LockOldestQueued(mock.Anything).RunAndReturn(fixture.runRepository.LockOldestQueued).Once()
	failing.EXPECT().SaveClaim(mock.Anything, mock.Anything).RunAndReturn(fixture.runRepository.SaveClaim).Once()
	attempts := []string{}
	failing.EXPECT().UpdateIfRunning(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, write BacktestRun) (bool, error) {
			attempts = append(attempts, write.Status)

			return false, errStorageUnavailable
		}).Maybe()
	fixture.backtestRunUseCase.backtestRunRepository = failing

	logged := loggedWhile(func() {
		fixture.claim(t)
		require.Eventually(t, fixture.runnerHasEnded, 5*time.Second, 5*time.Millisecond)
	})

	// Every bar is still tried, and the ending after them.
	assert.Equal(t, []string{"running", "running", "running", "succeeded"}, attempts)
	assert.Contains(t, logged, "backtest run 23 progress could not be written: "+errStorageUnavailable.Error())
	assert.Contains(t, logged, "backtest run 23 ending could not be written: "+errStorageUnavailable.Error())
}

func TestBacktestRunnerChecksAgainAfterAStatusItCouldNotRead(t *testing.T) {
	fixture := newBacktestRunUseCaseCheckingStatusEvery(t, 5*time.Millisecond, time.Minute, 1, blockedBeforeAnyProgress)
	fixture.queueHolds(BacktestRunSpotScript, spotScriptRun())
	cancelled := claimedBacktestRun(BacktestRunSpotScript, spotScriptRun(), BacktestRunCancelled)
	mock.InOrder(
		fixture.runRepository.EXPECT().FindByOwnerAndID(mock.Anything, uint(1), claimedBacktestRunID).
			Return(BacktestRun{}, false, errStorageUnavailable).Once(),
		fixture.runRepository.EXPECT().FindByOwnerAndID(mock.Anything, uint(1), claimedBacktestRunID).Return(cancelled, true, nil).Once(),
	)

	logged := loggedWhile(func() {
		fixture.claim(t)
		require.Eventually(t, fixture.runnerHasEnded, 5*time.Second, 5*time.Millisecond)
	})

	assert.Contains(t, logged, "backtest run 23 could not be checked for a cancel: "+errStorageUnavailable.Error())
	assert.Empty(t, fixture.writtenSoFar(), "a cancelled run writes nothing more")
}

func TestContractBacktestUseCaseReplaysMarketDataPreparedByTheCaller(t *testing.T) {
	start := contractBacktestUseCaseStart
	fundingIntervalHours := 8
	specification := tradingsymbol.ContractTradingSpecificationVo{
		Symbol: "BTCUSDT", TickSize: decimal.RequireFromString("0.01"), QuantityStep: decimal.RequireFromString("0.001"),
		MinimumQuantity: decimal.RequireFromString("0.001"), MinimumNotional: decimal.NewFromInt(5),
		MaintenanceMarginRate: decimal.RequireFromString("0.005"), LiquidationFeeRate: decimal.RequireFromString("0.005"),
		FundingIntervalHours: &fundingIntervalHours,
	}
	candles := make([]contractkcandle.ContractKCandle, 0, 6)
	for hour := range 6 {
		price := decimal.NewFromInt(int64(100 + 10*hour))
		candles = append(candles, contractkcandle.ContractKCandle{
			Symbol: "BTCUSDT", OpenTime: start.Add(time.Duration(hour-2) * time.Hour),
			Open: price, High: price, Low: price, Close: price, MarkOpen: price, MarkHigh: price, MarkLow: price, MarkClose: price,
		})
	}
	settlementAt := func(hours time.Duration, rate string) contractmarketdata.ContractFundingRateSettlement {
		return contractmarketdata.ContractFundingRateSettlement{
			Symbol: "BTCUSDT", SettlementTime: start.Add(hours * time.Hour), FundingRate: decimal.RequireFromString(rate),
			MarkPrice: decimal.NewNullDecimal(decimal.NewFromInt(120)),
		}
	}
	settlements := []contractmarketdata.ContractFundingRateSettlement{
		settlementAt(-16, "0.5"), settlementAt(-8, "0.02"), settlementAt(1, "0.001"), settlementAt(300, "0.9"),
	}
	inputOf := func(specification tradingsymbol.ContractTradingSpecificationVo, tiers []contractmarketdata.ContractMaintenanceMarginTierVo,
	) ContractReplayInputDomain {
		return NewContractReplayInputDomain("BTCUSDT", specification, tiers, candles, settlements, start)
	}
	readsNothing := func(contractBacktestUseCaseMocks) {}

	t.Run("only what falls in the stretch is replayed, and only funding inside it is paid", func(t *testing.T) {
		requestDto := contractBacktestUseCaseRequest()
		requestDto.EndTime = start.Add(2 * time.Hour)

		resultDto, err := newContractBacktestUseCaseUnderTest(t, readsNothing).
			RunContractBacktestOn(t.Context(), requestDto, inputOf(specification, nil), nil)

		require.NoError(t, err)
		assert.Equal(t, 2, resultDto.UsedCandleCount)
		assert.Equal(t, 1, resultDto.Summary.PositionOpenCount)
		// 83.333 units bought at 120 pay one tenth of a percent once.
		assert.Equal(t, "9.99996", resultDto.Summary.TotalFundingFee.String())
	})

	refusals := []struct {
		name          string
		arrange       func(contractBacktestUseCaseMocks)
		specification tradingsymbol.ContractTradingSpecificationVo
		change        func(*ContractBacktestRequestDto)
		expectedError error
	}{
		{name: "a specification that cannot be read", arrange: readsNothing,
			specification: tradingsymbol.ContractTradingSpecificationVo{TickSize: decimal.NewFromInt(-1)},
			change:        func(*ContractBacktestRequestDto) {}, expectedError: tradingsymbol.ErrContractTradingSpecificationValidation},
		{name: "a request its rules refuse", arrange: readsNothing, specification: specification,
			change: func(requestDto *ContractBacktestRequestDto) { requestDto.TradingMode = "sideways" }, expectedError: ErrBacktestValidation},
		{name: "a stretch the prepared candles do not reach", arrange: readsNothing, specification: specification,
			change: func(requestDto *ContractBacktestRequestDto) {
				requestDto.StartTime, requestDto.EndTime = start.Add(10*time.Hour), start.Add(12*time.Hour)
			}, expectedError: ErrBacktestValidation},
		{name: "a script that fails", specification: specification,
			arrange: func(boundaries contractBacktestUseCaseMocks) {
				boundaries.contractIndicatorScriptProxy.EXPECT().
					ExecuteForEachCandle(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
					Return(nil, strategyscript.ErrIndicatorScriptFailed).Once()
			},
			change: func(*ContractBacktestRequestDto) {}, expectedError: strategyscript.ErrIndicatorScriptFailed},
	}
	for _, testCase := range refusals {
		t.Run(testCase.name+" is handed on", func(t *testing.T) {
			requestDto := contractBacktestUseCaseRequest()
			testCase.change(&requestDto)

			_, err := newContractBacktestUseCaseUnderTest(t, testCase.arrange).
				RunContractBacktestOn(t.Context(), requestDto, inputOf(testCase.specification, nil), nil)

			require.ErrorIs(t, err, testCase.expectedError)
		})
	}

	t.Run("the ladder given with the data bounds the leverage", func(t *testing.T) {
		requestDto := contractBacktestUseCaseRequest()
		requestDto.Leverage = decimal.NewFromInt(20)
		tiers := []contractmarketdata.ContractMaintenanceMarginTierVo{{
			Tier: 1, NotionalFloor: decimal.Zero, NotionalCap: decimal.NewFromInt(1000000),
			MaintenanceMarginRate: decimal.RequireFromString("0.01"), MaximumLeverage: 10}}

		_, err := newContractBacktestUseCaseUnderTest(t, readsNothing).
			RunContractBacktestOn(t.Context(), requestDto, inputOf(specification, tiers), nil)

		require.EqualError(t, err, "backtest validation failed: 這個合約標的最高只能開 10 倍槓桿")
	})
}

func TestReplaysThatRunOutOfTimeSaySoWhateverStoppedThem(t *testing.T) {
	const allowance = time.Nanosecond
	expected := BacktestTimeAllowanceSpent(allowance).Error()

	t.Run("a contract script", func(t *testing.T) {
		requestDto := contractBacktestUseCaseRequest()
		requestDto.TimeAllowance = allowance
		contractBacktestUseCase := newContractBacktestUseCaseUnderTest(t, func(boundaries contractBacktestUseCaseMocks) {
			boundaries.tradingSymbolReader.EXPECT().FindBySymbol(mock.Anything, mock.Anything).
				Return(tradingsymbol.ContractTradingSymbol{}, false, errors.New("context deadline exceeded")).Once()
		})

		_, err := contractBacktestUseCase.RunContractBacktest(t.Context(), requestDto, nil)

		require.EqualError(t, err, expected)
	})

	t.Run("one that finished all the same keeps its report", func(t *testing.T) {
		requestDto := contractBacktestUseCaseRequest()
		requestDto.TimeAllowance = allowance

		resultDto, err := newContractBacktestUseCaseUnderTest(t, func(contractBacktestUseCaseMocks) {}).
			RunContractBacktest(t.Context(), requestDto, nil)

		require.NoError(t, err)
		assert.Equal(t, string(position.ContractTradingModeLongShort), resultDto.TradingMode)
	})

	t.Run("a refusal by the rules keeps its own words", func(t *testing.T) {
		requestDto := contractBacktestUseCaseRequest()
		requestDto.TimeAllowance = allowance
		requestDto.TradingMode = "sideways"

		_, err := newContractBacktestUseCaseUnderTest(t, func(contractBacktestUseCaseMocks) {}).
			RunContractBacktest(t.Context(), requestDto, nil)

		require.ErrorIs(t, err, ErrBacktestValidation)
	})
}
