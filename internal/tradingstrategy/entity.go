package tradingstrategy

import (
	"cmp"
	"slices"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/user"
)

// TradingStrategy is a set of rules (signal sources and buy/sell conditions); it holds no symbol or schedule so several
// bots can share it.
type TradingStrategy struct {
	ID uint `gorm:"column:id;primaryKey"`
	// OwnerID is never on the rewrite column list, so a trading strategy cannot change hands.
	OwnerID uint   `gorm:"column:owner_id;not null;index:idx_trading_strategies_owner;uniqueIndex:idx_trading_strategies_owner_name"`
	Name    string `gorm:"column:name;size:128;not null;uniqueIndex:idx_trading_strategies_owner_name"`
	// MarketDataKind blank means a row stored before the choice existed, i.e. K candle.
	MarketDataKind string    `gorm:"column:market_data_kind;size:32;not null;default:kCandle"`
	CreatedAt      time.Time `gorm:"column:created_at;type:timestamptz;not null"`
	UpdatedAt      time.Time `gorm:"column:updated_at;type:timestamptz;not null"`

	Owner          user.User                      `gorm:"foreignKey:OwnerID;constraint:fk_TradingStrategies_owner,OnDelete:CASCADE"`
	SignalSources  []TradingStrategySignalSource  `gorm:"foreignKey:TradingStrategyID;constraint:fk_TradingStrategies_signal_sources,OnDelete:CASCADE"`
	ConditionNodes []TradingStrategyConditionNode `gorm:"foreignKey:TradingStrategyID;constraint:fk_TradingStrategies_condition_nodes,OnDelete:CASCADE"`
}

func (t TradingStrategy) TableName() string {
	return "TradingStrategies"
}

// ToDto nests the two condition trees back out of their flat rows; this is the only place the tree is reassembled.
func (t TradingStrategy) ToDto() TradingStrategyDto {
	marketDataKind := t.MarketDataKind
	if marketDataKind == "" {
		marketDataKind = string(market.MarketDataKindKCandle)
	}
	// A list even when there is no source.
	signalSourceDtos := make([]TradingStrategySignalSourceDto, 0, len(t.SignalSources))
	for _, signalSource := range t.SignalSources {
		signalSourceDtos = append(signalSourceDtos, signalSource.ToDto())
	}

	return TradingStrategyDto{
		ID:             t.ID,
		OwnerID:        t.OwnerID,
		Name:           t.Name,
		MarketDataKind: marketDataKind,
		SignalSources:  signalSourceDtos,
		BuyCondition:   t.conditionDto(TradingStrategyConditionSideBuy),
		SellCondition:  t.conditionDto(TradingStrategyConditionSideSell),
		CreatedAt:      t.CreatedAt.UTC(),
		UpdatedAt:      t.UpdatedAt.UTC(),
	}
}

// conditionDto rebuilds one tree by indexing children by parent once, rather than rescanning all rows at every node.
func (t TradingStrategy) conditionDto(
	side TradingStrategyConditionSideVo,
) TradingStrategyConditionDto {
	childrenByParent := map[uint][]TradingStrategyConditionNode{}
	root := TradingStrategyConditionNode{}
	hasRoot := false

	for _, node := range t.ConditionNodes {
		if TradingStrategyConditionSideVo(node.Side) != side {
			continue
		}

		if node.ParentID == nil {
			root = node
			hasRoot = true

			continue
		}

		childrenByParent[*node.ParentID] = append(childrenByParent[*node.ParentID], node)
	}

	if !hasRoot {
		return TradingStrategyConditionDto{}
	}

	return root.toDto(childrenByParent)
}

func (t TradingStrategyConditionNode) toDto(
	childrenByParent map[uint][]TradingStrategyConditionNode,
) TradingStrategyConditionDto {
	if !t.IsGroup() {
		return TradingStrategyConditionDto{
			SourceLabel: t.SourceLabel,
			Signal:      t.ExpectedSignal,
		}
	}

	// Sort siblings so the tree reads back in the order it was written, whatever order the rows arrived in.
	children := childrenByParent[t.ID]
	slices.SortFunc(children, func(left TradingStrategyConditionNode, right TradingStrategyConditionNode) int {
		return cmp.Compare(left.Position, right.Position)
	})

	conditionDtos := make([]TradingStrategyConditionDto, 0, len(children))
	for _, child := range children {
		conditionDtos = append(conditionDtos, child.toDto(childrenByParent))
	}

	return TradingStrategyConditionDto{
		Operator:   t.Operator,
		Conditions: conditionDtos,
	}
}
