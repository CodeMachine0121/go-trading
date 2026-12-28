package tradingstrategy

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/position"
)

func comparing(sourceLabel string, signal position.SignalVo) TradingStrategyConditionDto {
	return TradingStrategyConditionDto{SourceLabel: sourceLabel, Signal: string(signal)}
}

func joining(
	operator ConditionOperatorVo, conditions ...TradingStrategyConditionDto,
) TradingStrategyConditionDto {
	return TradingStrategyConditionDto{Operator: string(operator), Conditions: conditions}
}

// nestedToDepth builds a condition nested exactly depth levels deep.
func nestedToDepth(depth int) TradingStrategyConditionDto {
	condition := comparing("A", position.SignalBuy)
	for level := 1; level < depth; level++ {
		condition = joining(ConditionOperatorAnd, condition, comparing("B", position.SignalBuy))
	}

	return condition
}

func TestTradingStrategyConditionDomain_Holds(t *testing.T) {
	testCases := []struct {
		name           string
		condition      TradingStrategyConditionDto
		signalsByLabel map[string]position.SignalVo
		expectedToHold bool
	}{
		{
			name:           "a comparison holds when that source said that signal",
			condition:      comparing("A", position.SignalBuy),
			signalsByLabel: map[string]position.SignalVo{"A": position.SignalBuy},
			expectedToHold: true,
		},
		{
			name:           "a comparison does not hold when that source said something else",
			condition:      comparing("A", position.SignalBuy),
			signalsByLabel: map[string]position.SignalVo{"A": position.SignalSell},
			expectedToHold: false,
		},
		{
			// Hold is an ordinary signal value, not "nothing happened".
			name:           "hold is a value a condition may compare against",
			condition:      comparing("A", position.SignalHold),
			signalsByLabel: map[string]position.SignalVo{"A": position.SignalHold},
			expectedToHold: true,
		},
		{
			name:      "and holds only when every condition inside holds",
			condition: joining(ConditionOperatorAnd, comparing("A", position.SignalBuy), comparing("B", position.SignalBuy)),
			signalsByLabel: map[string]position.SignalVo{
				"A": position.SignalBuy, "B": position.SignalBuy,
			},
			expectedToHold: true,
		},
		{
			name:      "and does not hold when one of them does not",
			condition: joining(ConditionOperatorAnd, comparing("A", position.SignalBuy), comparing("B", position.SignalBuy)),
			signalsByLabel: map[string]position.SignalVo{
				"A": position.SignalBuy, "B": position.SignalHold,
			},
			expectedToHold: false,
		},
		{
			name:      "or holds as soon as one of them does",
			condition: joining(ConditionOperatorOr, comparing("A", position.SignalBuy), comparing("B", position.SignalBuy)),
			signalsByLabel: map[string]position.SignalVo{
				"A": position.SignalSell, "B": position.SignalBuy,
			},
			expectedToHold: true,
		},
		{
			name:      "or does not hold when none of them does",
			condition: joining(ConditionOperatorOr, comparing("A", position.SignalBuy), comparing("B", position.SignalBuy)),
			signalsByLabel: map[string]position.SignalVo{
				"A": position.SignalSell, "B": position.SignalHold,
			},
			expectedToHold: false,
		},
		{
			// The bracketed half fails but the other side of the or still carries it.
			name: "a nested group is read as the brackets say",
			condition: joining(ConditionOperatorOr,
				joining(ConditionOperatorAnd, comparing("A", position.SignalBuy), comparing("B", position.SignalBuy)),
				comparing("C", position.SignalBuy)),
			signalsByLabel: map[string]position.SignalVo{
				"A": position.SignalHold, "B": position.SignalHold, "C": position.SignalBuy,
			},
			expectedToHold: true,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			condition, err := NewTradingStrategyConditionDomain(
				testCase.condition, []string{"A", "B", "C"})
			require.NoError(t, err)

			assert.Equal(t, testCase.expectedToHold, condition.Holds(testCase.signalsByLabel))
		})
	}
}

func TestTradingStrategyConditionDomain_Refusals(t *testing.T) {
	testCases := []struct {
		name            string
		condition       TradingStrategyConditionDto
		expectedMessage string
	}{
		{
			name:            "a condition that is neither a comparison nor a group",
			condition:       TradingStrategyConditionDto{},
			expectedMessage: "條件必須指名一個信號來源",
		},
		{
			name:            "a comparison naming a source that was never declared",
			condition:       comparing("D", position.SignalBuy),
			expectedMessage: "沒有宣告的信號來源",
		},
		{
			name:            "a comparison against something that is not a signal",
			condition:       TradingStrategyConditionDto{SourceLabel: "A", Signal: "maybe"},
			expectedMessage: "只能是買入、賣出或持有",
		},
		{
			name:            "an operator that is neither and nor or",
			condition:       joining("xor", comparing("A", position.SignalBuy), comparing("B", position.SignalBuy)),
			expectedMessage: "只能是「且」或「或」",
		},
		{
			// A single-child group would allow endless spellings of one condition.
			name:            "a group joining only one condition",
			condition:       joining(ConditionOperatorAnd, comparing("A", position.SignalBuy)),
			expectedMessage: "至少要 2 個子條件",
		},
		{
			name:            "a group joining nothing at all",
			condition:       joining(ConditionOperatorOr),
			expectedMessage: "至少要 2 個子條件",
		},
		{
			name:            "nesting one level deeper than allowed",
			condition:       nestedToDepth(6),
			expectedMessage: "巢狀深度上限是 5 層",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := NewTradingStrategyConditionDomain(
				testCase.condition, []string{"A", "B", "C"})

			require.ErrorIs(t, err, ErrTradingStrategyValidation)
			assert.ErrorContains(t, err, testCase.expectedMessage)
		})
	}
}

func TestTradingStrategyConditionDomain_AcceptsTheDeepestAllowedNesting(t *testing.T) {
	condition, err := NewTradingStrategyConditionDomain(
		nestedToDepth(5), []string{"A", "B"})

	require.NoError(t, err)
	assert.Equal(t, 5, condition.Depth())
}

func TestTradingStrategyConditionDomain_RefusesATreeWithTooManyNodes(t *testing.T) {
	// 32 comparisons in one group is 33 nodes: one over the ceiling at only two levels deep.
	comparisons := make([]TradingStrategyConditionDto, 0, 32)
	for range 32 {
		comparisons = append(comparisons, comparing("A", position.SignalBuy))
	}

	_, err := NewTradingStrategyConditionDomain(
		joining(ConditionOperatorOr, comparisons...), []string{"A"})

	require.ErrorIs(t, err, ErrTradingStrategyValidation)
	assert.ErrorContains(t, err, "節點數上限是 32 個")
}

func TestTradingStrategyConditionDomain_NodeCountCountsEveryConditionIncludingItself(t *testing.T) {
	condition, err := NewTradingStrategyConditionDomain(
		joining(ConditionOperatorOr,
			joining(ConditionOperatorAnd, comparing("A", position.SignalBuy), comparing("B", position.SignalBuy)),
			comparing("C", position.SignalBuy)),
		[]string{"A", "B", "C"})
	require.NoError(t, err)

	assert.Equal(t, 5, condition.NodeCount())
}

func TestTradingStrategyConditionNode_TradingStrategyConditionToEntityKeepsTheShapeAndTheOrder(t *testing.T) {
	condition, err := NewTradingStrategyConditionDomain(
		joining(ConditionOperatorOr, comparing("A", position.SignalBuy), comparing("B", position.SignalSell)),
		[]string{"A", "B"})
	require.NoError(t, err)

	rootNode := condition.ToEntity(TradingStrategyConditionSideBuy, 0)

	assert.Equal(t, string(TradingStrategyConditionSideBuy), rootNode.Side)
	assert.Equal(t, string(ConditionOperatorOr), rootNode.Operator)
	assert.True(t, rootNode.IsGroup())
	require.Len(t, rootNode.Children, 2)

	assert.Equal(t, "A", rootNode.Children[0].SourceLabel)
	assert.Equal(t, string(position.SignalBuy), rootNode.Children[0].ExpectedSignal)
	assert.Equal(t, 0, rootNode.Children[0].Position)
	assert.False(t, rootNode.Children[0].IsGroup())

	assert.Equal(t, "B", rootNode.Children[1].SourceLabel)
	assert.Equal(t, string(position.SignalSell), rootNode.Children[1].ExpectedSignal)
	assert.Equal(t, 1, rootNode.Children[1].Position)
}

// A group is refused for what is wrong inside it, before its own depth or size is looked at.
func TestTradingStrategyConditionDomain_AConditionGroupIsRefusedForTheFirstConditionInsideThatIsWrong(t *testing.T) {
	_, err := NewTradingStrategyConditionDomain(TradingStrategyConditionDto{
		Operator: "and",
		Conditions: []TradingStrategyConditionDto{
			{SourceLabel: "A", Signal: "buy"},
			{SourceLabel: "nobody", Signal: "buy"},
			{SourceLabel: "A", Signal: "maybe"},
		},
	}, []string{"A"})

	require.ErrorIs(t, err, ErrTradingStrategyValidation)
	assert.Contains(t, err.Error(), `條件指到了一個沒有宣告的信號來源 "nobody"`)
}
