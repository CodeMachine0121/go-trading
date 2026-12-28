package yaegi

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// IndicatorScriptProxy runs spot indicator scripts, fed K candles, each in its own compartment.
type IndicatorScriptProxy struct {
	compartment indicatorScriptCompartment[kcandle.KCandleVo]
}

func NewIndicatorScriptProxy(isolation IndicatorScriptIsolation) *IndicatorScriptProxy {
	return &IndicatorScriptProxy{
		compartment: indicatorScriptCompartment[kcandle.KCandleVo]{
			isolation: isolation,
			input:     spotIndicatorScriptInput,
		},
	}
}

func (indicatorScriptProxy *IndicatorScriptProxy) Execute(
	executionContext context.Context,
	script string,
	resultType strategyscript.IndicatorResultTypeDomain,
	kCandles []kcandle.KCandleVo,
	parameters strategyscript.StrategyScriptParametersDomain,
) (map[string]indicator.IndicatorValueVo, error) {
	return indicatorScriptProxy.compartment.execute(executionContext, script, resultType, kCandles, parameters)
}

// ExecuteForEachCandle replays the script once per K candle over the candles up to it, no more than the declared look-back, reading it once.
func (indicatorScriptProxy *IndicatorScriptProxy) ExecuteForEachCandle(
	executionContext context.Context,
	script string,
	resultType strategyscript.IndicatorResultTypeDomain,
	kCandles []kcandle.KCandleVo,
	parameters strategyscript.StrategyScriptParametersDomain,
	progress indicator.IReplayProgressSink,
) ([]map[string]indicator.IndicatorValueVo, error) {
	return indicatorScriptProxy.compartment.executeForEachElement(
		executionContext, script, resultType, kCandles, parameters, progress)
}
