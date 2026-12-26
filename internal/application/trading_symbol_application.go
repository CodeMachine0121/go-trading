package application

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
)

type TradingSymbolApplication struct {
	tradingSymbolService *service.TradingSymbolService
}

func NewTradingSymbolApplication(tradingSymbolService *service.TradingSymbolService) *TradingSymbolApplication {
	return &TradingSymbolApplication{tradingSymbolService: tradingSymbolService}
}

func (tradingSymbolApplication *TradingSymbolApplication) ListTradingSymbols(
	executionContext context.Context,
) ([]dto.TradingSymbolDto, error) {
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
