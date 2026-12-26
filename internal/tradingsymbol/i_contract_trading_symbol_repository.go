package tradingsymbol

import (
	"context"
)

//go:generate go tool mockgen -source=i_contract_trading_symbol_repository.go -destination=i_contract_trading_symbol_repository_mock.go -package=tradingsymbol -self_package=github.com/CodeMachine0121/go-trading/internal/tradingsymbol -mock_names=IContractTradingSymbolRepository=MockContractTradingSymbolRepository

// IContractTradingSymbolRepository is separate from ITradingSymbolRepository because the same name (e.g. BTCUSDT) is a different instrument on each venue.
type IContractTradingSymbolRepository interface {
	FindAll(executionContext context.Context) ([]ContractTradingSymbol, error)
	// FindWatched is re-read every round so watch changes take effect without a restart.
	FindWatched(executionContext context.Context) ([]ContractTradingSymbol, error)
	FindBySymbol(
		executionContext context.Context, symbol string,
	) (ContractTradingSymbol, bool, error)
	// Save leaves the stored trading specification unchanged when the contract carries none.
	Save(executionContext context.Context, contractTradingSymbol ContractTradingSymbol) error
	// SaveTradingSpecifications writes only specifications, leaving watch state alone, and never creates unregistered contracts.
	SaveTradingSpecifications(
		executionContext context.Context, contractTradingSymbols []ContractTradingSymbol,
	) error
	// RegisterAll inserts unregistered contracts and skips existing rows without altering watch state or specifications.
	RegisterAll(
		executionContext context.Context, contractTradingSymbols []ContractTradingSymbol,
	) error
	// FindBySymbols reads several contracts in one call; unregistered symbols are simply absent and an empty list reads nothing.
	FindBySymbols(
		executionContext context.Context, symbols []string,
	) ([]ContractTradingSymbol, error)
}
