package assistantqueries

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// TradingSymbolListAssistantQuery lists known markets so the assistant need not guess names, since
// a guessed name comes back empty just like a market with no data.
type TradingSymbolListAssistantQuery struct {
	tradingSymbolApplication *tradingsymbol.TradingSymbolApplication
}

func NewTradingSymbolListAssistantQuery(
	tradingSymbolApplication *tradingsymbol.TradingSymbolApplication,
) *TradingSymbolListAssistantQuery {
	return &TradingSymbolListAssistantQuery{tradingSymbolApplication: tradingSymbolApplication}
}

func (tradingSymbolListAssistantQuery *TradingSymbolListAssistantQuery) Name() string {
	return "list_trading_symbols"
}

func (tradingSymbolListAssistantQuery *TradingSymbolListAssistantQuery) Description() string {
	return "列出系統認得的每一個交易標的（市場代號，例如 BTCUSDT）。" +
		"任何要查行情或算指標的問題都先用這個確認代號存在，不要自己猜代號。"
}

func (tradingSymbolListAssistantQuery *TradingSymbolListAssistantQuery) ArgumentSchema() string {
	return `{"type":"object","properties":{},"additionalProperties":false}`
}

// Run lists every known market; holding none is an answer, since a fresh system knows of none.
func (tradingSymbolListAssistantQuery *TradingSymbolListAssistantQuery) Run(
	executionContext context.Context, _ vo.AssistantQueryOriginVo, _ string,
) (string, error) {
	tradingSymbolDtos, listError := tradingSymbolListAssistantQuery.tradingSymbolApplication.ListTradingSymbols(
		executionContext)
	if listError != nil {
		return "", listError
	}

	symbols := make([]string, 0, len(tradingSymbolDtos))
	for _, tradingSymbolDto := range tradingSymbolDtos {
		symbols = append(symbols, tradingSymbolDto.Symbol)
	}

	payload, marshalError := json.Marshal(struct {
		Symbols []string `json:"symbols"`
	}{Symbols: symbols})
	if marshalError != nil {
		return "", fmt.Errorf("render trading symbols: %w", marshalError)
	}

	return string(payload), nil
}
