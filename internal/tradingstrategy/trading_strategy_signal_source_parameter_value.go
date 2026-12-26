package tradingstrategy

import (
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// TradingStrategySignalSourceParameterValue is one parameter value inside one signal source; it has no kind because the kind is the strategy script's to declare.
type TradingStrategySignalSourceParameterValue struct {
	ID                            uint    `gorm:"column:id;primaryKey"`
	TradingStrategySignalSourceID uint    `gorm:"column:trading_strategy_signal_source_id;not null;index:idx_trading_strategy_source_parameter_values_source"`
	Name                          string  `gorm:"column:name;size:64;not null"`
	Value                         float64 `gorm:"column:value;not null"`
}

func (parameterValue TradingStrategySignalSourceParameterValue) TableName() string {
	return "TradingStrategySignalSourceParameterValues"
}

func (parameterValue TradingStrategySignalSourceParameterValue) ToDto() strategyscript.StrategyScriptParameterValueDto {
	return strategyscript.StrategyScriptParameterValueDto{
		Name:  parameterValue.Name,
		Value: parameterValue.Value,
	}
}
