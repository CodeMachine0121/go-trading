package yaegi

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// ContractIndicatorScriptProxy runs indicator scripts fed perpetual contract bars.
type ContractIndicatorScriptProxy struct {
	compartment indicatorScriptCompartment[contractkcandle.ContractKCandleVo]
}

func NewContractIndicatorScriptProxy(isolation IndicatorScriptIsolation) *ContractIndicatorScriptProxy {
	return &ContractIndicatorScriptProxy{
		compartment: indicatorScriptCompartment[contractkcandle.ContractKCandleVo]{
			isolation: isolation,
			input:     contractIndicatorScriptInput,
		},
	}
}

func (contractIndicatorScriptProxy *ContractIndicatorScriptProxy) Execute(
	executionContext context.Context,
	script string,
	resultType strategyscript.IndicatorResultTypeDomain,
	contractKCandles []contractkcandle.ContractKCandleVo,
	parameters strategyscript.StrategyScriptParametersDomain,
) (map[string]indicator.IndicatorValueVo, error) {
	return contractIndicatorScriptProxy.compartment.execute(
		executionContext, script, resultType, contractKCandles, parameters)
}

// ExecuteForEachCandle replays the script once per contract bar over the bars up to it, no more than the declared look-back, reading it once.
func (contractIndicatorScriptProxy *ContractIndicatorScriptProxy) ExecuteForEachCandle(
	executionContext context.Context,
	script string,
	resultType strategyscript.IndicatorResultTypeDomain,
	contractKCandles []contractkcandle.ContractKCandleVo,
	parameters strategyscript.StrategyScriptParametersDomain,
	progress indicator.IReplayProgressSink,
) ([]map[string]indicator.IndicatorValueVo, error) {
	return contractIndicatorScriptProxy.compartment.executeForEachElement(
		executionContext, script, resultType, contractKCandles, parameters, progress)
}
