package tradingsymbol

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

//go:generate go tool mockgen -source=repository.go -destination=repository_mock.go -package=tradingsymbol -self_package=github.com/CodeMachine0121/go-trading/internal/tradingsymbol -mock_names=ITradingSymbolRepository=MockTradingSymbolRepository,IContractTradingSymbolRepository=MockContractTradingSymbolRepository,ISymbolLookupProxy=MockSymbolLookupProxy,IContractSymbolLookupProxy=MockContractSymbolLookupProxy,IKCandleSymbolLister=MockKCandleSymbolLister,IContractKCandleSymbolLister=MockContractKCandleSymbolLister

// ITradingSymbolRepository stores and retrieves the markets the system knows about.
type ITradingSymbolRepository interface {
	// FindAll is ordered by name.
	FindAll(executionContext context.Context) ([]TradingSymbol, error)
	// FindWatched is ordered by registration time (how follow-limited markets allocate places), ties broken by name.
	FindWatched(executionContext context.Context) ([]TradingSymbol, error)
	FindBySymbol(executionContext context.Context, symbol string) (TradingSymbol, bool, error)
	// Save replaces any symbol with the same name, making re-adding a no-op.
	Save(executionContext context.Context, tradingSymbol TradingSymbol) error
	// RegisterAll ignores already-registered symbols so concurrent migrations do not fail.
	RegisterAll(executionContext context.Context, tradingSymbols []TradingSymbol) error
}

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

// ISymbolLookupProxy validates a symbol against the market so typos are refused up front, returning the venue's listing (including its display name).
// An unknown symbol is an unlisted result, not an error; an error means the market could not be reached.
type ISymbolLookupProxy interface {
	LookUpSymbol(
		executionContext context.Context, market market.MarketVo, symbol string,
	) (SymbolListingVo, error)
}

// IContractSymbolLookupProxy takes no market because it serves exactly one venue.
type IContractSymbolLookupProxy interface {
	LookUpSymbol(executionContext context.Context, symbol string) (ContractSymbolListingVo, error)
	// FetchTradingSpecifications omits contracts the venue no longer lists as followable.
	FetchTradingSpecifications(executionContext context.Context) ([]ContractTradingSpecificationVo, error)
}

// IKCandleSymbolLister names the symbols the system holds spot K candles of.
type IKCandleSymbolLister interface {
	// FindDistinctSymbols returns each symbol with stored candles once, ordered by name.
	FindDistinctSymbols(executionContext context.Context) ([]string, error)
}

// IContractKCandleSymbolLister names the symbols the system holds contract K candles of.
type IContractKCandleSymbolLister interface {
	// FindDistinctSymbols returns each symbol with stored candles once, ordered by name.
	FindDistinctSymbols(executionContext context.Context) ([]string, error)
}
