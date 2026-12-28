package strategyscript

// StrategyScriptParameter is one tunable number of a strategy script; a single float64 suffices because look-back
// counts stay far below 2^53.
type StrategyScriptParameter struct {
	ID               uint   `gorm:"column:id;primaryKey"`
	StrategyScriptID uint   `gorm:"column:strategy_id;not null;index:idx_strategy_parameters_strategy"`
	Name             string `gorm:"column:name;size:64;not null"`
	// Kind is stored already normalized by the domain.
	Kind         string  `gorm:"column:kind;size:32;not null"`
	DefaultValue float64 `gorm:"column:default_value;not null"`
}

// TableName keeps the pre-rename table name; see StrategyScript.TableName.
func (s StrategyScriptParameter) TableName() string {
	return "StrategyParameters"
}

func (s StrategyScriptParameter) ToDto() StrategyScriptParameterDto {
	return StrategyScriptParameterDto{
		Name:         s.Name,
		Kind:         s.Kind,
		DefaultValue: s.DefaultValue,
	}
}
