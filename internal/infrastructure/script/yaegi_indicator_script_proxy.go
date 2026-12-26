package script

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// YaegiIndicatorScriptProxy runs spot indicator scripts, fed K candles, each in its own compartment.
type YaegiIndicatorScriptProxy struct {
	compartment indicatorScriptCompartment[kcandle.KCandleVo]
}

func NewYaegiIndicatorScriptProxy(isolation IndicatorScriptIsolation) *YaegiIndicatorScriptProxy {
	return &YaegiIndicatorScriptProxy{
		compartment: indicatorScriptCompartment[kcandle.KCandleVo]{
			isolation: isolation,
			input:     spotIndicatorScriptInput,
		},
	}
}

func (yaegiIndicatorScriptProxy *YaegiIndicatorScriptProxy) Execute(
	executionContext context.Context,
	script string,
	resultType strategyscript.IndicatorResultTypeDomain,
	kCandles []kcandle.KCandleVo,
	parameters strategyscript.StrategyScriptParametersDomain,
) (map[string]indicator.IndicatorValueVo, error) {
	return yaegiIndicatorScriptProxy.compartment.execute(executionContext, script, resultType, kCandles, parameters)
}

// ExecuteForEachCandle replays the script once per K candle over the candles up to it, no more than the declared look-back, reading it once.
func (yaegiIndicatorScriptProxy *YaegiIndicatorScriptProxy) ExecuteForEachCandle(
	executionContext context.Context,
	script string,
	resultType strategyscript.IndicatorResultTypeDomain,
	kCandles []kcandle.KCandleVo,
	parameters strategyscript.StrategyScriptParametersDomain,
	progress indicator.IReplayProgressSink,
) ([]map[string]indicator.IndicatorValueVo, error) {
	return yaegiIndicatorScriptProxy.compartment.executeForEachElement(
		executionContext, script, resultType, kCandles, parameters, progress)
}
