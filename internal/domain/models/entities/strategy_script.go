package entities

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/user"
)

// StrategyScript is one saved algorithm and its owner; names are unique per owner via an index, not a read-then-write check.
type StrategyScript struct {
	ID uint `gorm:"column:id;primaryKey"`
	// OwnerID is never on the rewrite column list, so a script cannot change hands.
	OwnerID uint   `gorm:"column:owner_id;not null;index:idx_strategies_owner;uniqueIndex:idx_strategies_owner_name"`
	Name    string `gorm:"column:name;size:128;not null;uniqueIndex:idx_strategies_owner_name"`
	// Description is the only thing marketplace users can judge by, since the script itself is never handed out.
	Description string `gorm:"column:description;type:text;not null;default:''"`
	Script      string `gorm:"column:script;type:text;not null"`
	ResultType  string `gorm:"column:result_type;size:32;not null"`
	// MarketDataKind is fixed at creation; the default matches scripts saved before the choice existed.
	MarketDataKind string `gorm:"column:market_data_kind;size:32;not null;default:'kCandle'"`
	// Usage is chart or calculation; the default makes every script stored before the choice existed a calculation script, as the owner decided.
	Usage string `gorm:"column:usage;size:16;not null;default:'calculation'"`
	// IsAdoptedFromMarketplace marks a copy made on adoption; it keeps no link to the original, which may change or vanish.
	IsAdoptedFromMarketplace bool      `gorm:"column:is_adopted_from_marketplace;not null;default:false"`
	CreatedAt                time.Time `gorm:"column:created_at;type:timestamptz;not null"`
	UpdatedAt                time.Time `gorm:"column:updated_at;type:timestamptz;not null"`
	Owner                    user.User `gorm:"foreignKey:OwnerID;constraint:fk_Strategies_owner,OnDelete:CASCADE"`
	// Publication cascades so deleting a script removes it from the marketplace.
	Publication *PublishedStrategyScript  `gorm:"foreignKey:StrategyScriptID;constraint:fk_Strategies_publication,OnDelete:CASCADE"`
	Parameters  []StrategyScriptParameter `gorm:"foreignKey:StrategyScriptID;constraint:fk_Strategies_parameters,OnDelete:CASCADE"`
}

// TableName keeps the pre-rename "Strategies" table because AutoMigrate would create a new table rather than move the data.
func (strategyScript StrategyScript) TableName() string {
	return "Strategies"
}

// ToDto never carries a marketplace copy's algorithm, which stays its author's.
func (strategyScript StrategyScript) ToDto() dto.StrategyScriptDto {
	script := strategyScript.Script
	if strategyScript.IsAdoptedFromMarketplace {
		script = ""
	}

	return dto.StrategyScriptDto{
		ID:                       strategyScript.ID,
		IsAdoptedFromMarketplace: strategyScript.IsAdoptedFromMarketplace,
		Name:                     strategyScript.Name,
		Description:              strategyScript.Description,
		Script:                   script,
		ResultType:               strategyScript.ResultType,
		MarketDataKind:           strategyScript.MarketDataKind,
		Usage:                    strategyScript.Usage,
		Published:                strategyScript.Publication != nil,
		CreatedAt:                strategyScript.CreatedAt.UTC(),
		UpdatedAt:                strategyScript.UpdatedAt.UTC(),
		Parameters:               strategyScript.parameterDtos(),
	}
}

// parameterDtos always returns a non-nil list.
func (strategyScript StrategyScript) parameterDtos() []dto.StrategyScriptParameterDto {
	parameterDtos := make([]dto.StrategyScriptParameterDto, 0, len(strategyScript.Parameters))
	for _, parameter := range strategyScript.Parameters {
		parameterDtos = append(parameterDtos, parameter.ToDto())
	}

	return parameterDtos
}
