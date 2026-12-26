package script

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	domaininterface "github.com/CodeMachine0121/go-trading/internal/domain/interface"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// YaegiContractIndicatorScriptProxy runs indicator scripts fed perpetual contract bars.
type YaegiContractIndicatorScriptProxy struct {
	compartment indicatorScriptCompartment[contractkcandle.ContractKCandleVo]
}

func NewYaegiContractIndicatorScriptProxy(isolation IndicatorScriptIsolation) *YaegiContractIndicatorScriptProxy {
	return &YaegiContractIndicatorScriptProxy{
		compartment: indicatorScriptCompartment[contractkcandle.ContractKCandleVo]{
			isolation: isolation,
			input:     contractIndicatorScriptInput,
		},
	}
}

func (yaegiContractIndicatorScriptProxy *YaegiContractIndicatorScriptProxy) Execute(
	executionContext context.Context,
	script string,
	resultType strategyscript.IndicatorResultTypeDomain,
	contractKCandles []contractkcandle.ContractKCandleVo,
	parameters strategyscript.StrategyScriptParametersDomain,
) (map[string]vo.IndicatorValueVo, error) {
	return yaegiContractIndicatorScriptProxy.compartment.execute(
		executionContext, script, resultType, contractKCandles, parameters)
}

// ExecuteForEachCandle replays the script once per contract bar over the bars up to it, no more than the declared look-back, reading it once.
func (yaegiContractIndicatorScriptProxy *YaegiContractIndicatorScriptProxy) ExecuteForEachCandle(
	executionContext context.Context,
	script string,
	resultType strategyscript.IndicatorResultTypeDomain,
	contractKCandles []contractkcandle.ContractKCandleVo,
	parameters strategyscript.StrategyScriptParametersDomain,
	progress domaininterface.IReplayProgressSink,
) ([]map[string]vo.IndicatorValueVo, error) {
	return yaegiContractIndicatorScriptProxy.compartment.executeForEachElement(
		executionContext, script, resultType, contractKCandles, parameters, progress)
}
