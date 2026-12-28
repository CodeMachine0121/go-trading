package strategyscript

import (
	"time"
)

// PublishedStrategyScript marks a strategy script as on the marketplace; the unique StrategyScriptID makes a repeat
// publish collide and keeps the first PublishedAt.
type PublishedStrategyScript struct {
	ID               uint `gorm:"column:id;primaryKey"`
	StrategyScriptID uint `gorm:"column:strategy_id;not null;uniqueIndex:idx_published_strategies_strategy"`
	// PublishedAt is when the script first reached the marketplace; republishing does not change it.
	PublishedAt    time.Time      `gorm:"column:published_at;type:timestamptz;not null"`
	StrategyScript StrategyScript `gorm:"foreignKey:StrategyScriptID;constraint:fk_Strategies_publication,OnDelete:CASCADE"`
}

// ToDto is the public view of this publication; it carries no algorithm.
func (p PublishedStrategyScript) ToDto() PublishedStrategyScriptDto {
	return PublishedStrategyScriptDto{
		ID:             p.StrategyScript.ID,
		Name:           p.StrategyScript.Name,
		Description:    p.StrategyScript.Description,
		ResultType:     p.StrategyScript.ResultType,
		MarketDataKind: p.StrategyScript.MarketDataKind,
		Usage:          p.StrategyScript.Usage,
		PublisherEmail: p.StrategyScript.Owner.Email,
		PublishedAt:    p.PublishedAt.UTC(),
		Parameters:     p.StrategyScript.parameterDtos(),
	}
}

// TableName keeps the pre-rename table name; see StrategyScript.TableName.
func (p PublishedStrategyScript) TableName() string {
	return "PublishedStrategies"
}
