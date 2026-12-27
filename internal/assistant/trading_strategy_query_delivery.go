package assistant

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// TradingStrategyListAssistantQuery lets the assistant find the person's existing trading
// strategies, e.g. to resume "the one we built yesterday".
type TradingStrategyListAssistantQuery struct {
	tradingStrategyUseCase *tradingstrategy.TradingStrategyUseCase
}

func NewTradingStrategyListAssistantQuery(
	tradingStrategyUseCase *tradingstrategy.TradingStrategyUseCase,
) *TradingStrategyListAssistantQuery {
	return &TradingStrategyListAssistantQuery{tradingStrategyUseCase: tradingStrategyUseCase}
}

func (tradingStrategyListAssistantQuery *TradingStrategyListAssistantQuery) Name() string {
	return "list_trading_strategies"
}

func (tradingStrategyListAssistantQuery *TradingStrategyListAssistantQuery) Description() string {
	return "列出使用者自己的每一份交易策略：識別碼、名稱、來源代號與各來源的彙總刻度。" +
		"不含條件樹與參數值——要看完整內容請用 get_trading_strategy 指名一份。" +
		"刻度帶在這裡，是為了讓你一眼看出哪一份的來源刻度不一致、因而重演不了。"
}

func (tradingStrategyListAssistantQuery *TradingStrategyListAssistantQuery) ArgumentSchema() string {
	return `{"type":"object","properties":{},"additionalProperties":false}`
}

// tradingStrategyDigest lists a trading strategy without its trees.
type tradingStrategyDigest struct {
	ID           uint     `json:"id"`
	Name         string   `json:"name"`
	SourceLabels []string `json:"sourceLabels"`
	// AggregationIntervals lists each source's interval in order; more than one distinct value means
	// the strategy cannot be replayed.
	AggregationIntervals []string `json:"aggregationIntervals"`
}

// Run lists every trading strategy the asker owns; holding none is an answer, not a refusal.
func (tradingStrategyListAssistantQuery *TradingStrategyListAssistantQuery) Run(
	executionContext context.Context, origin AssistantQueryOriginVo, _ string,
) (string, error) {
	tradingStrategyDtos, listError := tradingStrategyListAssistantQuery.tradingStrategyUseCase.
		ListTradingStrategies(executionContext, origin.ViewerID)
	if listError != nil {
		return "", listError
	}

	digests := make([]tradingStrategyDigest, 0, len(tradingStrategyDtos))
	for _, tradingStrategyDto := range tradingStrategyDtos {
		sourceLabels := make([]string, 0, len(tradingStrategyDto.SignalSources))
		aggregationIntervals := make([]string, 0, len(tradingStrategyDto.SignalSources))
		for _, signalSource := range tradingStrategyDto.SignalSources {
			sourceLabels = append(sourceLabels, signalSource.Label)
			aggregationIntervals = append(aggregationIntervals, signalSource.AggregationInterval)
		}

		digests = append(digests, tradingStrategyDigest{
			ID:                   tradingStrategyDto.ID,
			Name:                 tradingStrategyDto.Name,
			SourceLabels:         sourceLabels,
			AggregationIntervals: aggregationIntervals,
		})
	}

	return renderedOutcome("trading strategies", struct {
		TradingStrategies []tradingStrategyDigest `json:"tradingStrategies"`
	}{TradingStrategies: digests})
}

type tradingStrategyGetAssistantArguments struct {
	TradingStrategyID uint `json:"tradingStrategyId"`
}

// TradingStrategyGetAssistantQuery hands over a trading strategy in full so a rewrite can send the
// rest back unchanged; someone else's reads exactly like a missing one, so IDs reveal no owners.
type TradingStrategyGetAssistantQuery struct {
	tradingStrategyUseCase *tradingstrategy.TradingStrategyUseCase
}

func NewTradingStrategyGetAssistantQuery(
	tradingStrategyUseCase *tradingstrategy.TradingStrategyUseCase,
) *TradingStrategyGetAssistantQuery {
	return &TradingStrategyGetAssistantQuery{tradingStrategyUseCase: tradingStrategyUseCase}
}

func (tradingStrategyGetAssistantQuery *TradingStrategyGetAssistantQuery) Name() string {
	return "get_trading_strategy"
}

func (tradingStrategyGetAssistantQuery *TradingStrategyGetAssistantQuery) Description() string {
	return "以識別碼讀一份交易策略的完整內容：每個信號來源（代號、指名哪支腳本、彙總刻度、參數值）" +
		"與買入、賣出兩棵條件樹。要改一份交易策略之前一定要先讀，因為 update_trading_strategy 是整包覆蓋。"
}

func (tradingStrategyGetAssistantQuery *TradingStrategyGetAssistantQuery) ArgumentSchema() string {
	return `{"type":"object","properties":{` +
		`"tradingStrategyId":{"type":"integer","description":"交易策略識別碼"}` +
		`},"required":["tradingStrategyId"],"additionalProperties":false}`
}

func (tradingStrategyGetAssistantQuery *TradingStrategyGetAssistantQuery) Run(
	executionContext context.Context, origin AssistantQueryOriginVo, arguments string,
) (string, error) {
	getArguments, argumentsError := decodedArguments[tradingStrategyGetAssistantArguments](arguments)
	if argumentsError != nil {
		return "", argumentsError
	}

	tradingStrategyDto, findError := tradingStrategyGetAssistantQuery.tradingStrategyUseCase.
		GetTradingStrategy(executionContext, origin.ViewerID, getArguments.TradingStrategyID)
	if findError != nil {
		return "", findError
	}

	return renderedOutcome("trading strategy", tradingStrategyDto)
}
