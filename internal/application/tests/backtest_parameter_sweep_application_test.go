package application_test

import (
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

const parameterSweepMaximumCellCount = 100

var errSymbolsUnreadable = errors.New("storage down")

func sweepingRange(field string, name string, from int64, to int64, step int64) backtest.ParameterSweepAxisDto {
	fromValue, toValue, stepValue := decimal.NewFromInt(from), decimal.NewFromInt(to), decimal.NewFromInt(step)

	return backtest.ParameterSweepAxisDto{
		Field: field, StrategyScriptParameterName: name, From: &fromValue, To: &toValue, Step: &stepValue,
	}
}

func sweepingValues(field string, values ...int64) backtest.ParameterSweepAxisDto {
	decimals := make([]decimal.Decimal, 0, len(values))
	for _, value := range values {
		decimals = append(decimals, decimal.NewFromInt(value))
	}

	return backtest.ParameterSweepAxisDto{Field: field, Values: decimals}
}

func sweepingDecimals(field string, values ...string) backtest.ParameterSweepAxisDto {
	decimals := make([]decimal.Decimal, 0, len(values))
	for _, value := range values {
		decimals = append(decimals, decimal.RequireFromString(value))
	}

	return backtest.ParameterSweepAxisDto{Field: field, Values: decimals}
}

// leverageAgainstEntryCost pairs leverage 1 and 20 with an entry cost of 0.05% and 1%: each value is affordable beside the
// other axis as submitted, but leverage 20 at a 1% entry cost charges 20% of the margin, so a 90% stake never opens.
func leverageAgainstEntryCost() *backtest.ParameterSweepDto {
	return sweeping(sweepingDecimals("leverage", "1", "20"), sweepingDecimals("entryCostPercentage", "0.05", "1"))
}

func sweeping(axes ...backtest.ParameterSweepAxisDto) *backtest.ParameterSweepDto {
	return &backtest.ParameterSweepDto{Axes: axes}
}

// carryingALookback runs an unsaved algorithm that declares the look-back 均線週期.
func carryingALookback(t *testing.T) strategyscript.RunSubjectDomain {
	t.Helper()
	runSubjectDomain, subjectError := strategyscript.NewRunSubjectDomain(0, "the script", "",
		[]strategyscript.StrategyScriptParameterWriteDto{{Name: "均線週期", Kind: "lookbackCount", DefaultValue: 10}})
	require.NoError(t, subjectError)

	return runSubjectDomain
}

func TestSubmitBacktestWithAParameterSweep(t *testing.T) {
	t.Run("a two-axis sweep is queued at once as one run describing its axes and cells", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		saved := fixture.runQueue.acceptsOneRun(0)

		runDto, err := fixture.backtestApplication.SubmitBacktest(t.Context(), backtestViewerID, carryingALookback(t),
			backtestRequestDto(), sweeping(
				sweepingRange("strategyScriptParameter", "均線週期", 10, 30, 10),
				sweepingValues("stopLossPercentage", 1, 2)), nil, nil)

		require.NoError(t, err)
		assert.Equal(t, "queued", runDto.Status)
		require.NotNil(t, runDto.ParameterSweep)
		assert.Equal(t, 6, runDto.ParameterSweep.CellCount)
		require.Len(t, runDto.ParameterSweep.Axes, 2)
		assert.Equal(t, "均線週期", runDto.ParameterSweep.Axes[0].Label)
		assert.Equal(t, "回測止損距離", runDto.ParameterSweep.Axes[1].Label)
		assert.Nil(t, runDto.TotalReturnRate)
		require.NotNil(t, saved.Request.ParameterSweep)
		require.NotNil(t, saved.Request.SpotScript)
		assert.Equal(t, "the script", saved.Request.SpotScript.Script)
	})

	t.Run("a sweep of exactly the maximum takes one of the owner's places", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		// Two runs already active; the whole sweep is saved as exactly one more.
		saved := fixture.runQueue.acceptsOneRun(backtestRunOwnerActiveLimit - 1)

		runDto, err := fixture.backtestApplication.SubmitBacktest(t.Context(), backtestViewerID, carryingALookback(t),
			backtestRequestDto(), sweeping(
				sweepingRange("strategyScriptParameter", "均線週期", 1, 10, 1),
				sweepingRange("stopLossPercentage", "", 1, 10, 1)), nil, nil)

		require.NoError(t, err)
		assert.Equal(t, 100, runDto.ParameterSweep.CellCount)
		require.NotNil(t, saved.Request.ParameterSweep)
		assert.Len(t, saved.Request.ParameterSweep.Axes, 2)
	})

	t.Run("a sweep is refused once the owner's places are all taken", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.runQueue.refusesAtTheLimit()

		_, err := fixture.backtestApplication.SubmitBacktest(t.Context(), backtestViewerID, carryingALookback(t),
			backtestRequestDto(), sweeping(sweepingValues("stopLossPercentage", 1, 2)), nil, nil)

		ownerActiveLimit, limitReached := domains.BacktestRunOwnerLimit(err)
		require.True(t, limitReached)
		assert.Equal(t, backtestRunOwnerActiveLimit, ownerActiveLimit)
	})

	refusals := []struct {
		name            string
		requestDto      func() backtest.BacktestRequestDto
		sweep           *backtest.ParameterSweepDto
		expectedReasons []string
	}{
		{name: "a start after its end", requestDto: backtestRequestDto,
			sweep:           sweeping(sweepingRange("stopLossPercentage", "", 30, 10, 1)),
			expectedReasons: []string{"起點不能大於終點"}},
		{name: "more cells than the maximum", requestDto: backtestRequestDto,
			sweep: sweeping(
				sweepingRange("strategyScriptParameter", "均線週期", 1, 11, 1),
				sweepingRange("stopLossPercentage", "", 1, 10, 1)),
			expectedReasons: []string{"100", "110"}},
		{name: "a look-back of zero", requestDto: backtestRequestDto,
			sweep:           sweeping(sweepingRange("strategyScriptParameter", "均線週期", 0, 20, 10)),
			expectedReasons: []string{"均線週期 的 0 不合法"}},
	}
	for _, refusal := range refusals {
		t.Run("refused and nothing queued: "+refusal.name, func(t *testing.T) {
			fixture := newContractBacktestUnderTest(t)
			fixture.runQueue.queuesNothing()

			_, err := fixture.backtestApplication.SubmitBacktest(t.Context(), backtestViewerID, carryingALookback(t),
				refusal.requestDto(), refusal.sweep, nil, nil)

			require.ErrorIs(t, err, domains.ErrParameterSweepInvalid)
			for _, expectedReason := range refusal.expectedReasons {
				assert.Contains(t, err.Error(), expectedReason)
			}
		})
	}

	t.Run("a broken base request is refused as it is today, before the sweep is judged", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.runQueue.queuesNothing()
		requestDto := backtestRequestDto()
		requestDto.EndTime = requestDto.StartTime.Add(-4 * time.Hour)

		_, err := fixture.backtestApplication.SubmitBacktest(t.Context(), backtestViewerID, carryingALookback(t),
			requestDto, sweeping(sweepingRange("stopLossPercentage", "", 30, 10, 1)), nil, nil)

		fieldName, namesField := domains.BacktestFieldName(err)
		require.True(t, namesField)
		assert.Equal(t, domains.BacktestTimeRangeField, fieldName)
		assert.NotErrorIs(t, err, domains.ErrParameterSweepInvalid)
	})
}

func TestSubmitContractBacktestWithAParameterSweep(t *testing.T) {
	t.Run("one leverage axis is one row of three cells", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.runQueue.acceptsOneRun(0)
		// The symbol is read for the base request and once more for the whole sweep.
		for range 2 {
			fixture.expectTheSymbolIsSpecified()
		}

		runDto, err := fixture.backtestApplication.SubmitContractBacktest(t.Context(), backtestViewerID,
			namingStrategyScript(t, contractReplayScriptID), contractBacktestRequestDto(),
			sweeping(sweepingValues("leverage", 2, 3, 5)), nil)

		require.NoError(t, err)
		require.NotNil(t, runDto.ParameterSweep)
		assert.Equal(t, 3, runDto.ParameterSweep.CellCount)
		assert.Equal(t, "槓桿", runDto.ParameterSweep.Axes[0].Label)
	})

	t.Run("a refused sweep queues nothing", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.runQueue.queuesNothing()
		fixture.expectTheSymbolIsSpecified()

		_, err := fixture.backtestApplication.SubmitContractBacktest(t.Context(), backtestViewerID,
			namingStrategyScript(t, contractReplayScriptID), contractBacktestRequestDto(),
			sweeping(sweepingValues("leverage", 2, 2)), nil)

		require.ErrorIs(t, err, domains.ErrParameterSweepInvalid)
		assert.Contains(t, err.Error(), "重複")
	})
}

func TestSubmitContractBacktestJudgesEveryCombinationOfAParameterSweep(t *testing.T) {
	stakingNinetyPercent := func() backtest.ContractBacktestRequestDto {
		requestDto := contractBacktestRequestDto()
		requestDto.Leverage = decimal.NewFromInt(1)
		requestDto.EntryCostPercentage = decimal.RequireFromString("0.05")
		requestDto.PositionSizingMode = "percentage"
		requestDto.PositionSizingValue = decimal.NewFromInt(90)

		return requestDto
	}

	t.Run("a combination that never opens anything is refused and nothing is queued", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.runQueue.queuesNothing()
		fixture.expectTheSymbolIsSpecified()
		fixture.expectTheSymbolIsSpecified()

		_, err := fixture.backtestApplication.SubmitContractBacktest(t.Context(), backtestViewerID,
			namingStrategyScript(t, contractReplayScriptID), stakingNinetyPercent(), leverageAgainstEntryCost(), nil)

		require.ErrorIs(t, err, domains.ErrParameterSweepInvalid)
		assert.Contains(t, err.Error(), "槓桿 20 × 進場成本率 1 這一格 不合法")
	})

	t.Run("venue rules that cannot be read are not called a refused sweep", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.runQueue.queuesNothing()
		fixture.expectTheSymbolIsSpecified()
		fixture.contractTradingSymbolReader.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
			Return(tradingsymbol.ContractTradingSymbol{}, false, errSymbolsUnreadable)

		_, err := fixture.backtestApplication.SubmitContractBacktest(t.Context(), backtestViewerID,
			namingStrategyScript(t, contractReplayScriptID), stakingNinetyPercent(), leverageAgainstEntryCost(), nil)

		require.ErrorIs(t, err, errSymbolsUnreadable)
		assert.NotErrorIs(t, err, domains.ErrParameterSweepInvalid)
		assert.NotErrorIs(t, err, domains.ErrBacktestValidation)
	})
}

func TestSubmitContractTradingStrategyBacktestJudgesEveryCombinationOfAParameterSweep(t *testing.T) {
	stakingNinetyPercent := contractTradingStrategyBacktestRequestDto()
	stakingNinetyPercent.Leverage = decimal.NewFromInt(1)
	stakingNinetyPercent.EntryCostPercentage = decimal.RequireFromString("0.05")
	stakingNinetyPercent.PositionSizingMode = "percentage"
	stakingNinetyPercent.PositionSizingValue = decimal.NewFromInt(90)

	t.Run("a combination that never opens anything is refused and nothing is queued", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), contractReplayTradingStrategyID).
			Return(aContractTradingStrategy("contractKCandle"), nil)
		fixture.runQueue.queuesNothing()
		fixture.expectTheSymbolIsSpecified()
		fixture.expectTheSymbolIsSpecified()

		_, err := fixture.tradingStrategyBacktestApplication.SubmitContractTradingStrategyBacktest(
			t.Context(), backtestViewerID, contractReplayTradingStrategyID, stakingNinetyPercent,
			leverageAgainstEntryCost(), nil)

		require.ErrorIs(t, err, domains.ErrParameterSweepInvalid)
		assert.Contains(t, err.Error(), "槓桿 20 × 進場成本率 1 這一格 不合法")
	})

	t.Run("venue rules that cannot be read are not called a refused sweep", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), contractReplayTradingStrategyID).
			Return(aContractTradingStrategy("contractKCandle"), nil)
		fixture.runQueue.queuesNothing()
		fixture.expectTheSymbolIsSpecified()
		fixture.contractTradingSymbolReader.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
			Return(tradingsymbol.ContractTradingSymbol{}, false, errSymbolsUnreadable)

		_, err := fixture.tradingStrategyBacktestApplication.SubmitContractTradingStrategyBacktest(
			t.Context(), backtestViewerID, contractReplayTradingStrategyID, stakingNinetyPercent,
			leverageAgainstEntryCost(), nil)

		require.ErrorIs(t, err, errSymbolsUnreadable)
		assert.NotErrorIs(t, err, domains.ErrParameterSweepInvalid)
	})
}

func TestSubmitTradingStrategyBacktestWithAParameterSweep(t *testing.T) {
	t.Run("a contract trading strategy sweep is queued", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), contractReplayTradingStrategyID).
			Return(aContractTradingStrategy("contractKCandle"), nil)
		for range 2 {
			fixture.expectTheSymbolIsSpecified()
		}
		fixture.runQueue.acceptsOneRun(0)

		runDto, err := fixture.tradingStrategyBacktestApplication.SubmitContractTradingStrategyBacktest(
			t.Context(), backtestViewerID, contractReplayTradingStrategyID, contractTradingStrategyBacktestRequestDto(),
			sweeping(sweepingValues("stopLossPercentage", 1, 2)), nil)

		require.NoError(t, err)
		assert.Equal(t, 2, runDto.ParameterSweep.CellCount)
	})

	t.Run("a contract trading strategy parameter with no signal source is refused", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), contractReplayTradingStrategyID).
			Return(aContractTradingStrategy("contractKCandle"), nil)
		fixture.expectTheSymbolIsSpecified()
		fixture.runQueue.queuesNothing()

		_, err := fixture.tradingStrategyBacktestApplication.SubmitContractTradingStrategyBacktest(
			t.Context(), backtestViewerID, contractReplayTradingStrategyID, contractTradingStrategyBacktestRequestDto(),
			sweeping(sweepingRange("strategyScriptParameter", "均線週期", 10, 20, 10)), nil)

		require.ErrorIs(t, err, domains.ErrParameterSweepInvalid)
		assert.Contains(t, err.Error(), "要指明是哪一個信號來源")
	})

	t.Run("a sweep over someone else's trading strategy is not found and queues nothing", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), contractReplayTradingStrategyID).
			Return(tradingstrategy.TradingStrategy{}, tradingstrategy.ErrTradingStrategyNotFound)
		fixture.runQueue.queuesNothing()

		_, err := fixture.tradingStrategyBacktestApplication.SubmitContractTradingStrategyBacktest(
			t.Context(), backtestViewerID, contractReplayTradingStrategyID, contractTradingStrategyBacktestRequestDto(),
			sweeping(sweepingValues("stopLossPercentage", 1, 2)), nil)

		require.ErrorIs(t, err, tradingstrategy.ErrTradingStrategyNotFound)
	})

	spotTradingStrategy := aContractTradingStrategy("")
	spotTradingStrategy.SignalSources[0].StrategyScriptID = contractReplayKCandleScriptID

	t.Run("a spot trading strategy sweep is queued", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), contractReplayTradingStrategyID).
			Return(spotTradingStrategy, nil)
		fixture.runQueue.acceptsOneRun(0)

		runDto, err := fixture.tradingStrategyBacktestApplication.SubmitTradingStrategyBacktest(
			t.Context(), backtestViewerID, contractReplayTradingStrategyID, tradingStrategyBacktestRequestDto(),
			sweeping(sweepingValues("takeProfitPercentage", 3, 5, 8)), nil, nil)

		require.NoError(t, err)
		assert.Equal(t, 3, runDto.ParameterSweep.CellCount)
	})

	t.Run("a spot trading strategy cannot sweep leverage", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), contractReplayTradingStrategyID).
			Return(spotTradingStrategy, nil)
		fixture.runQueue.queuesNothing()

		_, err := fixture.tradingStrategyBacktestApplication.SubmitTradingStrategyBacktest(
			t.Context(), backtestViewerID, contractReplayTradingStrategyID, tradingStrategyBacktestRequestDto(),
			sweeping(sweepingValues("leverage", 2, 3)), nil, nil)

		require.ErrorIs(t, err, domains.ErrParameterSweepInvalid)
		assert.Contains(t, err.Error(), "現貨回測不能掃槓桿")
	})
}
