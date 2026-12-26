package backtest

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

const orderFlowOnlyForContracts = "訂單流價位寬度只提供給合約行情種類的策略腳本"

func TestASpotReplayRefusesAnOrderFlowDeclaration(t *testing.T) {
	requestDto := backtestRequest()
	requestDto.Parameters = []strategyscript.StrategyScriptParameterWriteDto{orderFlowPriceStepParameter("寬", 10)}
	backtestDomain, validationError := NewBacktestDomain(requestDto, backtestMaxCandleCount, submittedBacktestNow)
	require.NoError(t, validationError)

	spotError := backtestDomain.RequireSpotParameters()

	require.ErrorIs(t, spotError, ErrBacktestValidation)
	assert.Contains(t, spotError.Error(), orderFlowOnlyForContracts)
}

func TestASpotTradingStrategyReplayRefusesASourceDeclaringOrderFlow(t *testing.T) {
	requestDto := tradingStrategyBacktestRequest()
	requestDto.SignalSources[0].Parameters = []strategyscript.StrategyScriptParameterWriteDto{
		orderFlowPriceStepParameter("寬", 10)}

	_, validationError := NewTradingStrategyBacktestDomain(requestDto, backtestMaxCandleCount, submittedBacktestNow)

	require.ErrorIs(t, validationError, ErrBacktestValidation)
	assert.Contains(t, validationError.Error(), orderFlowOnlyForContracts)
}
