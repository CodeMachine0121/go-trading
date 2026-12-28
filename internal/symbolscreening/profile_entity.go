package symbolscreening

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/user"
)

// SymbolScreeningProfile keeps the script by id without a cascade, so deleting the script leaves the profile to be
// refused at the next submission.
type SymbolScreeningProfile struct {
	ID                             uint                                             `gorm:"column:id;primaryKey"`
	OwnerID                        uint                                             `gorm:"column:owner_id;not null;uniqueIndex:idx_symbol_screening_profiles_owner_id_name,priority:1"`
	Name                           string                                           `gorm:"column:name;size:128;not null;uniqueIndex:idx_symbol_screening_profiles_owner_id_name,priority:2"`
	StrategyScriptID               uint                                             `gorm:"column:strategy_script_id;not null"`
	ParameterValues                []strategyscript.StrategyScriptParameterValueDto `gorm:"column:parameter_values;serializer:json;type:jsonb;not null"`
	AggregationInterval            string                                           `gorm:"column:aggregation_interval;size:8;not null"`
	TradingMode                    string                                           `gorm:"column:trading_mode;size:16;not null"`
	Leverage                       decimal.Decimal                                  `gorm:"column:leverage;type:numeric(38,18);not null"`
	EntryCostPercentage            decimal.Decimal                                  `gorm:"column:entry_cost_percentage;type:numeric(38,18);not null"`
	SlippagePercentage             decimal.Decimal                                  `gorm:"column:slippage_percentage;type:numeric(38,18);not null"`
	HistoryDays                    int                                              `gorm:"column:history_days;not null"`
	SegmentCount                   int                                              `gorm:"column:segment_count;not null"`
	MinimumTradeCount              int                                              `gorm:"column:minimum_trade_count;not null"`
	MinimumAverageDailyQuoteVolume decimal.Decimal                                  `gorm:"column:minimum_average_daily_quote_volume;type:numeric(38,18);not null"`
	BaselineSymbols                []string                                         `gorm:"column:baseline_symbols;serializer:json;type:jsonb;not null"`
	CreatedAt                      time.Time                                        `gorm:"column:created_at;type:timestamptz;not null"`
	UpdatedAt                      time.Time                                        `gorm:"column:updated_at;type:timestamptz;not null"`

	Owner user.User `gorm:"foreignKey:OwnerID;constraint:fk_SymbolScreeningProfiles_owner,OnDelete:CASCADE"`
}

func (s SymbolScreeningProfile) TableName() string {
	return "SymbolScreeningProfiles"
}

func (s SymbolScreeningProfile) ToDto() SymbolScreeningProfileDto {
	return SymbolScreeningProfileDto{
		ID:                             s.ID,
		Name:                           s.Name,
		StrategyScriptID:               s.StrategyScriptID,
		ParameterValues:                s.ParameterValues,
		AggregationInterval:            s.AggregationInterval,
		TradingMode:                    s.TradingMode,
		Leverage:                       s.Leverage,
		EntryCostPercentage:            s.EntryCostPercentage,
		SlippagePercentage:             s.SlippagePercentage,
		HistoryDays:                    s.HistoryDays,
		SegmentCount:                   s.SegmentCount,
		MinimumTradeCount:              s.MinimumTradeCount,
		MinimumAverageDailyQuoteVolume: s.MinimumAverageDailyQuoteVolume,
		BaselineSymbols:                s.BaselineSymbols,
		CreatedAt:                      s.CreatedAt.UTC(),
		UpdatedAt:                      s.UpdatedAt.UTC(),
	}
}

// ToWriteDto restates the stored profile as a rewrite, so it can be judged again by the rules that saved it.
func (s SymbolScreeningProfile) ToWriteDto() SymbolScreeningProfileWriteDto {
	return SymbolScreeningProfileWriteDto{
		Name:                           s.Name,
		StrategyScriptID:               s.StrategyScriptID,
		ParameterValues:                s.ParameterValues,
		AggregationInterval:            s.AggregationInterval,
		TradingMode:                    s.TradingMode,
		Leverage:                       &s.Leverage,
		EntryCostPercentage:            &s.EntryCostPercentage,
		SlippagePercentage:             &s.SlippagePercentage,
		HistoryDays:                    &s.HistoryDays,
		SegmentCount:                   &s.SegmentCount,
		MinimumTradeCount:              &s.MinimumTradeCount,
		MinimumAverageDailyQuoteVolume: &s.MinimumAverageDailyQuoteVolume,
		BaselineSymbols:                s.BaselineSymbols,
	}
}
