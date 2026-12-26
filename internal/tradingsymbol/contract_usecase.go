package tradingsymbol

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// ContractTradingSymbolService is the application layer's only entry point for perpetual contracts; it is independent of the spot list, as the same code names a different instrument per venue.
type ContractTradingSymbolService struct {
	contractTradingSymbolRepository IContractTradingSymbolRepository
	contractKCandleSymbolLister     IContractKCandleSymbolLister
	contractSymbolLookupProxy       IContractSymbolLookupProxy
	now                             func() time.Time
}

func NewContractTradingSymbolService(
	contractTradingSymbolRepository IContractTradingSymbolRepository,
	contractKCandleSymbolLister IContractKCandleSymbolLister,
	contractSymbolLookupProxy IContractSymbolLookupProxy,
	now func() time.Time,
) *ContractTradingSymbolService {
	return &ContractTradingSymbolService{
		contractTradingSymbolRepository: contractTradingSymbolRepository,
		contractKCandleSymbolLister:     contractKCandleSymbolLister,
		contractSymbolLookupProxy:       contractSymbolLookupProxy,
		now:                             now,
	}
}

// ListContractTradingSymbols returns registered contracts once each, ordered by name.
func (contractTradingSymbolService *ContractTradingSymbolService) ListContractTradingSymbols(
	executionContext context.Context,
) ([]ContractTradingSymbolDto, error) {
	registeredSymbols, findRegisteredError := contractTradingSymbolService.
		contractTradingSymbolRepository.FindAll(executionContext)
	if findRegisteredError != nil {
		return nil, findRegisteredError
	}

	dtoBySymbol := make(map[string]ContractTradingSymbolDto, len(registeredSymbols))
	for _, registeredSymbol := range registeredSymbols {
		dtoBySymbol[registeredSymbol.Symbol] = registeredSymbol.ToDto()
	}

	symbolNames := make([]string, 0, len(dtoBySymbol))
	for symbolName := range dtoBySymbol {
		symbolNames = append(symbolNames, symbolName)
	}
	slices.Sort(symbolNames)

	contractTradingSymbolDtos := make([]ContractTradingSymbolDto, 0, len(symbolNames))
	for _, symbolName := range symbolNames {
		contractTradingSymbolDtos = append(contractTradingSymbolDtos, dtoBySymbol[symbolName])
	}

	return contractTradingSymbolDtos, nil
}

// RegisterHeldContractTradingSymbols backfills any unregistered contracts that already hold candles as unwatched so list reads need not scan the candle table.
func (contractTradingSymbolService *ContractTradingSymbolService) RegisterHeldContractTradingSymbols(
	executionContext context.Context,
) ([]string, error) {
	registeredSymbols, findRegisteredError := contractTradingSymbolService.
		contractTradingSymbolRepository.FindAll(executionContext)
	if findRegisteredError != nil {
		return nil, findRegisteredError
	}

	heldSymbols, findHeldError := contractTradingSymbolService.
		contractKCandleSymbolLister.FindDistinctSymbols(executionContext)
	if findHeldError != nil {
		return nil, findHeldError
	}

	alreadyRegistered := make(map[string]bool, len(registeredSymbols))
	for _, registeredSymbol := range registeredSymbols {
		alreadyRegistered[registeredSymbol.Symbol] = true
	}

	newcomers := make([]ContractTradingSymbol, 0)
	newcomerNames := make([]string, 0)
	for _, heldSymbol := range heldSymbols {
		if alreadyRegistered[heldSymbol] {
			continue
		}
		alreadyRegistered[heldSymbol] = true
		newcomers = append(newcomers, ContractTradingSymbol{
			Symbol:    heldSymbol,
			IsWatched: false,
		})
		newcomerNames = append(newcomerNames, heldSymbol)
	}

	if len(newcomers) == 0 {
		return newcomerNames, nil
	}

	if registerError := contractTradingSymbolService.contractTradingSymbolRepository.RegisterAll(
		executionContext, newcomers); registerError != nil {
		return nil, registerError
	}

	slices.Sort(newcomerNames)
	return newcomerNames, nil
}

// AddToWatchlist verifies the contract with the venue before writing, so a typo never becomes a permanently failing entry; an unreachable venue changes nothing, and re-adding is idempotent.
func (contractTradingSymbolService *ContractTradingSymbolService) AddToWatchlist(
	executionContext context.Context, symbol string,
) error {
	contractSymbol, symbolError := market.NewTradingSymbolDomain(strings.TrimSpace(symbol))
	if symbolError != nil {
		return fmt.Errorf("%w: %w", ErrWatchlistEntryValidation, symbolError)
	}

	listing, lookupError := contractTradingSymbolService.contractSymbolLookupProxy.LookUpSymbol(
		executionContext, contractSymbol.Value())
	if lookupError != nil {
		return fmt.Errorf("%w: %w", ErrMarketDataSourceUnavailable, lookupError)
	}

	if !listing.IsListed {
		return fmt.Errorf("%w: 永續合約找不到 %s 這個代號",
			ErrTradingSymbolNotInMarket, contractSymbol.Value())
	}

	watchedSymbol := ContractTradingSymbol{Symbol: contractSymbol.Value(), IsWatched: true}

	// Record the specification from the same answer; an unparsable one does not block following and is fixed by the daily refresh.
	specificationDomain, specificationError := NewContractTradingSpecificationDomain(
		listing.Specification)
	if specificationError == nil {
		watchedSymbol = specificationDomain.ApplyTo(watchedSymbol, contractTradingSymbolService.now())
	}

	return contractTradingSymbolService.contractTradingSymbolRepository.Save(executionContext, watchedSymbol)
}

// RefreshTradingSpecifications updates every registered contract (watched or not) and returns how many changed; unlisted contracts keep their last confirmed specification.
func (contractTradingSymbolService *ContractTradingSymbolService) RefreshTradingSpecifications(
	executionContext context.Context,
) (int, error) {
	registeredSymbols, findError := contractTradingSymbolService.contractTradingSymbolRepository.
		FindAll(executionContext)
	if findError != nil {
		return 0, findError
	}

	reportedSpecifications, fetchError := contractTradingSymbolService.contractSymbolLookupProxy.
		FetchTradingSpecifications(executionContext)
	if fetchError != nil {
		return 0, fmt.Errorf("%w: %w", ErrMarketDataSourceUnavailable, fetchError)
	}

	specificationsBySymbol := make(map[string]ContractTradingSpecificationDomain, len(reportedSpecifications))
	for _, reportedSpecification := range reportedSpecifications {
		specificationDomain, specificationError := NewContractTradingSpecificationDomain(
			reportedSpecification)
		if specificationError != nil {
			continue
		}
		specificationsBySymbol[reportedSpecification.Symbol] = specificationDomain
	}

	confirmedAt := contractTradingSymbolService.now()
	refreshedSymbols := make([]ContractTradingSymbol, 0, len(registeredSymbols))
	for _, registeredSymbol := range registeredSymbols {
		specificationDomain, isListed := specificationsBySymbol[registeredSymbol.Symbol]
		if !isListed {
			continue
		}
		refreshedSymbols = append(refreshedSymbols, specificationDomain.ApplyTo(registeredSymbol, confirmedAt))
	}

	if len(refreshedSymbols) == 0 {
		return 0, nil
	}

	if saveError := contractTradingSymbolService.contractTradingSymbolRepository.SaveTradingSpecifications(
		executionContext, refreshedSymbols); saveError != nil {
		return 0, saveError
	}

	return len(refreshedSymbols), nil
}

// RemoveFromWatchlist stops following a contract but keeps its registration and candles; removing an unwatched one is not an error.
func (contractTradingSymbolService *ContractTradingSymbolService) RemoveFromWatchlist(
	executionContext context.Context, symbol string,
) error {
	contractSymbol, symbolError := market.NewTradingSymbolDomain(strings.TrimSpace(symbol))
	if symbolError != nil {
		return fmt.Errorf("%w: %w", ErrWatchlistEntryValidation, symbolError)
	}

	registeredSymbol, isRegistered, findError := contractTradingSymbolService.
		contractTradingSymbolRepository.FindBySymbol(executionContext, contractSymbol.Value())
	if findError != nil {
		return findError
	}

	if !isRegistered || !registeredSymbol.IsWatched {
		return nil
	}

	registeredSymbol.IsWatched = false

	return contractTradingSymbolService.contractTradingSymbolRepository.Save(
		executionContext, registeredSymbol)
}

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
