package application

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
)

type ContractTradingSymbolApplication struct {
	contractTradingSymbolService *service.ContractTradingSymbolService
}

func NewContractTradingSymbolApplication(
	contractTradingSymbolService *service.ContractTradingSymbolService,
) *ContractTradingSymbolApplication {
	return &ContractTradingSymbolApplication{contractTradingSymbolService: contractTradingSymbolService}
}

func (contractTradingSymbolApplication *ContractTradingSymbolApplication) ListContractTradingSymbols(
	executionContext context.Context,
) ([]dto.ContractTradingSymbolDto, error) {
	return contractTradingSymbolApplication.contractTradingSymbolService.
		ListContractTradingSymbols(executionContext)
}

func (contractTradingSymbolApplication *ContractTradingSymbolApplication) RegisterHeldContractTradingSymbols(
	executionContext context.Context,
) ([]string, error) {
	return contractTradingSymbolApplication.contractTradingSymbolService.
		RegisterHeldContractTradingSymbols(executionContext)
}

func (contractTradingSymbolApplication *ContractTradingSymbolApplication) RefreshTradingSpecifications(
	executionContext context.Context,
) (int, error) {
	return contractTradingSymbolApplication.contractTradingSymbolService.
		RefreshTradingSpecifications(executionContext)
}
