package assistantqueries_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// The stored contents below are rows as they were written, every key given. A pending revision is read back days after
// the assistant wrote it, by a reader that refuses a key it does not know, so none of these keys may ever change.
const (
	aStoredStrategyScriptRevision = `{
  "strategyScriptId": 1,
  "name": "六十根均線",
  "description": "收盤價的六十根均線",
  "script": "func Calculate() {}",
  "resultType": "floatList",
  "parameters": [
    {"name": "lookback", "kind": "lookbackCount", "defaultValue": 60},
    {"name": "threshold", "kind": "number", "defaultValue": 0.5}
  ]
}`
	aStoredTradingStrategyRevision = `{
  "tradingStrategyId": 11,
  "name": "動能追蹤二",
  "signalSources": [
    {"label": "A", "strategyScriptId": 9, "aggregationInterval": "1h",
     "parameterValues": [{"name": "lookback", "value": 30}]},
    {"label": "B", "strategyScriptId": 10, "aggregationInterval": "1h"}
  ],
  "buyCondition": {"operator": "and", "conditions": [
    {"sourceLabel": "A", "signal": "buy"},
    {"sourceLabel": "B", "signal": "hold"}
  ]},
  "sellCondition": {"sourceLabel": "A", "signal": "sell"}
}`
)

func aStoredPendingRevision(
	subjectKind vo.AssistantRevisionSubjectKindVo, subjectID uint, content string,
) entities.AssistantPendingRevision {
	return entities.AssistantPendingRevision{
		ID: proposedPendingRevisionID, OwnerID: assistantViewerID, SubjectKind: string(subjectKind), SubjectID: subjectID,
		Content: content, Status: string(vo.AssistantPendingRevisionPending),
	}
}

func TestAStoredStrategyScriptRevisionIsWrittenAsItWasProposed(t *testing.T) {
	fixture := newStrategyScriptAssistantQueriesUnderTest(t)
	fixture.expectTheStoredScript()
	proposal := aStoredPendingRevision(vo.AssistantRevisionSubjectStrategyScript, 1, aStoredStrategyScriptRevision)
	proposal.SubjectUpdatedAt = scriptLastChangedAt
	fixture.expectTheProposal(proposal)
	fixture.expectStatusMove("pending", "confirmed", true)
	written := strategyscript.StrategyScript{}
	fixture.strategyScriptRepository.EXPECT().Update(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, strategyScript strategyscript.StrategyScript) (strategyscript.StrategyScript, error) {
			written = strategyScript

			return strategyScript, nil
		})

	_, confirmError := fixture.revision.application.ConfirmPendingRevision(
		t.Context(), assistantViewerID, proposedPendingRevisionID)

	require.NoError(t, confirmError)
	assert.Equal(t, strategyscript.StrategyScript{
		ID: 1, OwnerID: assistantViewerID, Name: "六十根均線", Description: "收盤價的六十根均線",
		Script: "func Calculate() {}", ResultType: "floatList", MarketDataKind: "kCandle", Usage: "chart",
		Parameters: []strategyscript.StrategyScriptParameter{
			{Name: "lookback", Kind: "lookbackCount", DefaultValue: 60},
			{Name: "threshold", Kind: "number", DefaultValue: 0.5},
		},
	}, written)
}

func TestAStoredTradingStrategyRevisionIsWrittenAsItWasProposed(t *testing.T) {
	fixture := newTradingStrategyAssistantQueriesUnderTest(t)
	storedStrategy := aStoredTradingStrategy(assistantTradingStrategyID, "動能追蹤", assistantViewerID)
	fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), assistantTradingStrategyID).
		Return(storedStrategy, nil).AnyTimes()
	fixture.strategyBotRepository.EXPECT().FindAllByTradingStrategy(gomock.Any(), assistantTradingStrategyID).
		Return([]strategybot.StrategyBot{}, nil).AnyTimes()
	proposal := aStoredPendingRevision(
		vo.AssistantRevisionSubjectTradingStrategy, assistantTradingStrategyID, aStoredTradingStrategyRevision)
	proposal.SubjectUpdatedAt = storedStrategy.UpdatedAt
	fixture.revision.pendingRevisionRepository.EXPECT().FindOne(gomock.Any(), proposedPendingRevisionID).
		Return(proposal, nil).AnyTimes()
	fixture.revision.pendingRevisionRepository.EXPECT().
		TransitionStatus(gomock.Any(), proposedPendingRevisionID, "pending", "confirmed").Return(true, nil)
	written := tradingstrategy.TradingStrategy{}
	fixture.tradingStrategyRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, tradingStrategy tradingstrategy.TradingStrategy) (tradingstrategy.TradingStrategy, error) {
			written = tradingStrategy

			return tradingStrategy, nil
		})

	_, confirmError := fixture.revision.application.ConfirmPendingRevision(
		t.Context(), assistantViewerID, proposedPendingRevisionID)

	require.NoError(t, confirmError)
	noChildren := []tradingstrategy.TradingStrategyConditionNode{}
	assert.Equal(t, tradingstrategy.TradingStrategy{
		ID: assistantTradingStrategyID, OwnerID: assistantViewerID, Name: "動能追蹤二", MarketDataKind: "kCandle",
		SignalSources: []tradingstrategy.TradingStrategySignalSource{
			{
				Label: "A", StrategyScriptID: 9, AggregationInterval: "1h",
				ParameterValues: []tradingstrategy.TradingStrategySignalSourceParameterValue{{Name: "lookback", Value: 30}},
			},
			{
				Label: "B", StrategyScriptID: 10, AggregationInterval: "1h",
				ParameterValues: []tradingstrategy.TradingStrategySignalSourceParameterValue{},
			},
		},
		ConditionNodes: []tradingstrategy.TradingStrategyConditionNode{
			{Side: "buy", Operator: "and", Children: []tradingstrategy.TradingStrategyConditionNode{
				{Side: "buy", Position: 0, SourceLabel: "A", ExpectedSignal: "buy", Children: noChildren},
				{Side: "buy", Position: 1, SourceLabel: "B", ExpectedSignal: "hold", Children: noChildren},
			}},
			{Side: "sell", SourceLabel: "A", ExpectedSignal: "sell", Children: noChildren},
		},
	}, written)
}
