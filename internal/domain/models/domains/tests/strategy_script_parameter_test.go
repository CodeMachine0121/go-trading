package domains_test

import "github.com/CodeMachine0121/go-trading/internal/strategyscript"

func numberParameter(name string, defaultValue float64) strategyscript.StrategyScriptParameterWriteDto {
	return strategyscript.StrategyScriptParameterWriteDto{Name: name, Kind: "number", DefaultValue: defaultValue}
}

func orderFlowPriceStepParameter(name string, defaultValue float64) strategyscript.StrategyScriptParameterWriteDto {
	return strategyscript.StrategyScriptParameterWriteDto{Name: name, Kind: "orderFlowPriceStep", DefaultValue: defaultValue}
}
