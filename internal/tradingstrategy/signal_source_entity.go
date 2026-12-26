package tradingstrategy

import "github.com/CodeMachine0121/go-trading/internal/strategyscript"

// TradingStrategySignalSource is one strategy script running inside one trading strategy; the label is unique per trading strategy because conditions refer to sources by it.
type TradingStrategySignalSource struct {
	ID                uint   `gorm:"column:id;primaryKey"`
	TradingStrategyID uint   `gorm:"column:trading_strategy_id;not null;index:idx_trading_strategy_signal_sources_strategy;uniqueIndex:idx_trading_strategy_signal_sources_strategy_label"`
	Label             string `gorm:"column:label;size:32;not null;uniqueIndex:idx_trading_strategy_signal_sources_strategy_label"`
	// StrategyScriptID deliberately has no cascade: deleting a script should halt the bots using it, not silently gut their strategies.
	StrategyScriptID    uint   `gorm:"column:strategy_id;not null;index:idx_trading_strategy_signal_sources_script"`
	AggregationInterval string `gorm:"column:aggregation_interval;size:16;not null"`

	ParameterValues []TradingStrategySignalSourceParameterValue `gorm:"foreignKey:TradingStrategySignalSourceID;constraint:fk_TradingStrategySignalSources_parameter_values,OnDelete:CASCADE"`
}

func (tradingStrategySignalSource TradingStrategySignalSource) TableName() string {
	return "TradingStrategySignalSources"
}

func (tradingStrategySignalSource TradingStrategySignalSource) ToDto() TradingStrategySignalSourceDto {
	return TradingStrategySignalSourceDto{
		Label:               tradingStrategySignalSource.Label,
		StrategyScriptID:    tradingStrategySignalSource.StrategyScriptID,
		AggregationInterval: tradingStrategySignalSource.AggregationInterval,
		ParameterValues:     tradingStrategySignalSource.parameterValueDtos(),
	}
}

// parameterValueDtos always returns a non-nil list.
func (tradingStrategySignalSource TradingStrategySignalSource) parameterValueDtos() []strategyscript.StrategyScriptParameterValueDto {
	parameterValueDtos := make(
		[]strategyscript.StrategyScriptParameterValueDto, 0, len(tradingStrategySignalSource.ParameterValues))
	for _, parameterValue := range tradingStrategySignalSource.ParameterValues {
		parameterValueDtos = append(parameterValueDtos, parameterValue.ToDto())
	}

	return parameterValueDtos
}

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
