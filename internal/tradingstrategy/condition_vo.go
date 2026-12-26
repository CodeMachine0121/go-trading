package tradingstrategy

// ConditionOperatorVo is how a condition group joins its children; evaluation lives in TradingStrategyConditionDomain.
type ConditionOperatorVo string

const (
	ConditionOperatorAnd ConditionOperatorVo = "and"
	ConditionOperatorOr  ConditionOperatorVo = "or"
)

// TradingStrategyConditionSideVo says which of the two condition trees (buy or sell) a stored node belongs to.
type TradingStrategyConditionSideVo string

const (
	TradingStrategyConditionSideBuy  TradingStrategyConditionSideVo = "buy"
	TradingStrategyConditionSideSell TradingStrategyConditionSideVo = "sell"
)
