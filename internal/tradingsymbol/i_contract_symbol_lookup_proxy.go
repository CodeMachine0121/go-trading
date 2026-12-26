package tradingsymbol

import (
	"context"
)

//go:generate go tool mockgen -source=i_contract_symbol_lookup_proxy.go -destination=i_contract_symbol_lookup_proxy_mock.go -package=tradingsymbol -self_package=github.com/CodeMachine0121/go-trading/internal/tradingsymbol -mock_names=IContractSymbolLookupProxy=MockContractSymbolLookupProxy

// IContractSymbolLookupProxy takes no market because it serves exactly one venue.
type IContractSymbolLookupProxy interface {
	LookUpSymbol(executionContext context.Context, symbol string) (ContractSymbolListingVo, error)
	// FetchTradingSpecifications omits contracts the venue no longer lists as followable.
	FetchTradingSpecifications(executionContext context.Context) ([]ContractTradingSpecificationVo, error)
}
