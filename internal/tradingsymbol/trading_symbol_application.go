package tradingsymbol

import (
	"context"
)

type TradingSymbolApplication struct {
	tradingSymbolService *TradingSymbolService
}

func NewTradingSymbolApplication(tradingSymbolService *TradingSymbolService) *TradingSymbolApplication {
	return &TradingSymbolApplication{tradingSymbolService: tradingSymbolService}
}

func (tradingSymbolApplication *TradingSymbolApplication) ListTradingSymbols(
	executionContext context.Context,
) ([]TradingSymbolDto, error) {
	return tradingSymbolApplication.tradingSymbolService.ListTradingSymbols(executionContext)
}

func (tradingSymbolApplication *TradingSymbolApplication) RegisterDefaultTradingSymbols(
	executionContext context.Context,
) ([]string, error) {
	return tradingSymbolApplication.tradingSymbolService.RegisterDefaultTradingSymbols(executionContext)
}

func (tradingSymbolApplication *TradingSymbolApplication) RegisterHeldTradingSymbols(
	executionContext context.Context,
) ([]string, error) {
	return tradingSymbolApplication.tradingSymbolService.RegisterHeldTradingSymbols(executionContext)
}
