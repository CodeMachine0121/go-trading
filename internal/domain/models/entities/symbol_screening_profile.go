package entities

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/user"
)

// SymbolScreeningProfile keeps the script by id without a cascade, so deleting the script leaves the profile to be refused at the next submission.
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

func (symbolScreeningProfile SymbolScreeningProfile) TableName() string {
	return "SymbolScreeningProfiles"
}

func (symbolScreeningProfile SymbolScreeningProfile) ToDto() dto.SymbolScreeningProfileDto {
	return dto.SymbolScreeningProfileDto{
		ID:                             symbolScreeningProfile.ID,
		Name:                           symbolScreeningProfile.Name,
		StrategyScriptID:               symbolScreeningProfile.StrategyScriptID,
		ParameterValues:                symbolScreeningProfile.ParameterValues,
		AggregationInterval:            symbolScreeningProfile.AggregationInterval,
		TradingMode:                    symbolScreeningProfile.TradingMode,
		Leverage:                       symbolScreeningProfile.Leverage,
		EntryCostPercentage:            symbolScreeningProfile.EntryCostPercentage,
		SlippagePercentage:             symbolScreeningProfile.SlippagePercentage,
		HistoryDays:                    symbolScreeningProfile.HistoryDays,
		SegmentCount:                   symbolScreeningProfile.SegmentCount,
		MinimumTradeCount:              symbolScreeningProfile.MinimumTradeCount,
		MinimumAverageDailyQuoteVolume: symbolScreeningProfile.MinimumAverageDailyQuoteVolume,
		BaselineSymbols:                symbolScreeningProfile.BaselineSymbols,
		CreatedAt:                      symbolScreeningProfile.CreatedAt.UTC(),
		UpdatedAt:                      symbolScreeningProfile.UpdatedAt.UTC(),
	}
}

// ToWriteDto restates the stored profile as a rewrite, so it can be judged again by the rules that saved it.
func (symbolScreeningProfile SymbolScreeningProfile) ToWriteDto() dto.SymbolScreeningProfileWriteDto {
	return dto.SymbolScreeningProfileWriteDto{
		Name:                           symbolScreeningProfile.Name,
		StrategyScriptID:               symbolScreeningProfile.StrategyScriptID,
		ParameterValues:                symbolScreeningProfile.ParameterValues,
		AggregationInterval:            symbolScreeningProfile.AggregationInterval,
		TradingMode:                    symbolScreeningProfile.TradingMode,
		Leverage:                       &symbolScreeningProfile.Leverage,
		EntryCostPercentage:            &symbolScreeningProfile.EntryCostPercentage,
		SlippagePercentage:             &symbolScreeningProfile.SlippagePercentage,
		HistoryDays:                    &symbolScreeningProfile.HistoryDays,
		SegmentCount:                   &symbolScreeningProfile.SegmentCount,
		MinimumTradeCount:              &symbolScreeningProfile.MinimumTradeCount,
		MinimumAverageDailyQuoteVolume: &symbolScreeningProfile.MinimumAverageDailyQuoteVolume,
		BaselineSymbols:                symbolScreeningProfile.BaselineSymbols,
	}
}
