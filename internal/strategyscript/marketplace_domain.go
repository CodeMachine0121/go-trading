package strategyscript

import (
	"fmt"
	"time"
)

// marketplaceCopyNameMark tells an adopter's copy apart from their own script of the same name when a copy has to be renamed.
const marketplaceCopyNameMark = "市集"

// StrategyScriptMarketplaceCopyDomain builds the snapshot an adopter receives: everything the original is at that
// moment, owned by the adopter and marked as adopted, with no link back.
type StrategyScriptMarketplaceCopyDomain struct {
	original   StrategyScript
	adopterID  uint
	adoptedAt  time.Time
	copiedName string
}

// NewStrategyScriptMarketplaceCopyDomain expects the original with its parameters loaded.
func NewStrategyScriptMarketplaceCopyDomain(
	original StrategyScript, adopterID uint, adoptedAt time.Time,
) StrategyScriptMarketplaceCopyDomain {
	return StrategyScriptMarketplaceCopyDomain{
		original: original, adopterID: adopterID, adoptedAt: adoptedAt, copiedName: original.Name,
	}
}

// NamedAvoiding marks the copy's name, then numbers it, until it clashes with none the adopter holds; it is for
// moving existing adoptions, where refusing is not an option. The original name is shortened so the mark always fits.
func (strategyScriptMarketplaceCopyDomain StrategyScriptMarketplaceCopyDomain) NamedAvoiding(
	takenNames map[string]bool,
) StrategyScriptMarketplaceCopyDomain {
	named := strategyScriptMarketplaceCopyDomain
	baseName := []rune(strategyScriptMarketplaceCopyDomain.original.Name)

	for attempt := 1; takenNames[named.copiedName]; attempt++ {
		mark := fmt.Sprintf("（%s）", marketplaceCopyNameMark)
		if attempt > 1 {
			mark = fmt.Sprintf("（%s %d）", marketplaceCopyNameMark, attempt)
		}

		keptLength := min(len(baseName), strategyScriptNameMaxLength-len([]rune(mark)))
		named.copiedName = string(baseName[:keptLength]) + mark
	}

	return named
}

func (strategyScriptMarketplaceCopyDomain StrategyScriptMarketplaceCopyDomain) ToEntity() StrategyScript {
	original := strategyScriptMarketplaceCopyDomain.original

	parameters := make([]StrategyScriptParameter, 0, len(original.Parameters))
	for _, parameter := range original.Parameters {
		parameters = append(parameters, StrategyScriptParameter{
			Name:         parameter.Name,
			Kind:         parameter.Kind,
			DefaultValue: parameter.DefaultValue,
		})
	}

	adoptedAt := strategyScriptMarketplaceCopyDomain.adoptedAt.UTC()

	return StrategyScript{
		OwnerID:                  strategyScriptMarketplaceCopyDomain.adopterID,
		Name:                     strategyScriptMarketplaceCopyDomain.copiedName,
		Description:              original.Description,
		Script:                   original.Script,
		ResultType:               original.ResultType,
		MarketDataKind:           original.MarketDataKind,
		Usage:                    original.Usage,
		IsAdoptedFromMarketplace: true,
		CreatedAt:                adoptedAt,
		UpdatedAt:                adoptedAt,
		Parameters:               parameters,
	}
}
