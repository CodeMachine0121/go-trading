package application_test

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// What the comparisons of recorded trades with a replay share, spot and contract.
var comparisonStart = time.Date(2026, 8, 29, 0, 0, 0, 0, time.UTC)

const (
	comparisonViewerID                = uint(1)
	comparedContractScriptID          = uint(21)
	comparedContractTradingStrategyID = uint(31)
)

func aComparedContractTradingStrategy() tradingstrategy.TradingStrategy {
	return tradingstrategy.TradingStrategy{
		ID: comparedContractTradingStrategyID, OwnerID: comparisonViewerID, Name: "合約黃金交叉",
		MarketDataKind: "contractKCandle",
		SignalSources: []tradingstrategy.TradingStrategySignalSource{{
			ID: 40, TradingStrategyID: comparedContractTradingStrategyID,
			Label: "A", StrategyScriptID: comparedContractScriptID, AggregationInterval: "1h",
		}},
		ConditionNodes: []tradingstrategy.TradingStrategyConditionNode{
			{ID: 41, TradingStrategyID: comparedContractTradingStrategyID, Side: "buy", SourceLabel: "A", ExpectedSignal: "buy"},
			{ID: 42, TradingStrategyID: comparedContractTradingStrategyID, Side: "sell", SourceLabel: "A", ExpectedSignal: "sell"},
		},
	}
}
