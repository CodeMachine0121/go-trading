package tradingsymbol

import (
	"context"
)

type ContractTradingSymbolApplication struct {
	contractTradingSymbolService *ContractTradingSymbolService
}

func NewContractTradingSymbolApplication(
	contractTradingSymbolService *ContractTradingSymbolService,
) *ContractTradingSymbolApplication {
	return &ContractTradingSymbolApplication{contractTradingSymbolService: contractTradingSymbolService}
}

func (contractTradingSymbolApplication *ContractTradingSymbolApplication) ListContractTradingSymbols(
	executionContext context.Context,
) ([]ContractTradingSymbolDto, error) {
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
