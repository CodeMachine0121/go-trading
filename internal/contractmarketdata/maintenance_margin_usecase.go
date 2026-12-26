package contractmarketdata

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// ContractMaintenanceMarginTierService keeps every contract's maintenance margin ladder current; without an account the refresh returns ErrContractAccountCredentialsMissing, which is not a failure.
type ContractMaintenanceMarginTierService struct {
	tierRepository                  IContractMaintenanceMarginTierRepository
	contractTradingSymbolRepository IContractTradingSymbolReader
	tierProxy                       IContractMaintenanceMarginTierProxy
	now                             func() time.Time
}

func NewContractMaintenanceMarginTierService(
	tierRepository IContractMaintenanceMarginTierRepository,
	contractTradingSymbolRepository IContractTradingSymbolReader,
	tierProxy IContractMaintenanceMarginTierProxy,
	now func() time.Time,
) *ContractMaintenanceMarginTierService {
	return &ContractMaintenanceMarginTierService{
		tierRepository:                  tierRepository,
		contractTradingSymbolRepository: contractTradingSymbolRepository,
		tierProxy:                       tierProxy,
		now:                             now,
	}
}

// RefreshLadders replaces each contract's ladder when the venue reports a valid one; unreported or invalid ladders are kept (invalid ones are named in the report), and a venue failure changes nothing.
func (tierService *ContractMaintenanceMarginTierService) RefreshLadders(
	executionContext context.Context,
) (ContractMaintenanceMarginRefreshReportDto, error) {
	reportedLadders, fetchError := tierService.tierProxy.FetchMaintenanceMarginLadders(executionContext)
	if errors.Is(fetchError, ErrContractAccountCredentialsMissing) {
		return ContractMaintenanceMarginRefreshReportDto{}, fetchError
	}
	if fetchError != nil {
		return ContractMaintenanceMarginRefreshReportDto{}, fmt.Errorf(
			"%w: %w", tradingsymbol.ErrMarketDataSourceUnavailable, fetchError)
	}

	registeredSymbols, findError := tierService.contractTradingSymbolRepository.FindAll(executionContext)
	if findError != nil {
		return ContractMaintenanceMarginRefreshReportDto{}, findError
	}
	isRegistered := make(map[string]bool, len(registeredSymbols))
	for _, registeredSymbol := range registeredSymbols {
		isRegistered[registeredSymbol.Symbol] = true
	}

	confirmedAt := tierService.now()
	laddersBySymbol := make(map[string][]ContractMaintenanceMarginTier)
	refusedLadders := make([]RefusedMaintenanceLadderDto, 0)
	for _, reportedLadder := range reportedLadders {
		if !isRegistered[reportedLadder.Symbol] {
			continue
		}

		ladderDomain, validationError := NewContractMaintenanceMarginLadderDomain(reportedLadder)
		if validationError != nil {
			refusedLadders = append(refusedLadders, RefusedMaintenanceLadderDto{
				Symbol: reportedLadder.Symbol, Reason: validationError.Error(),
			})
			continue
		}
		laddersBySymbol[ladderDomain.Symbol()] = ladderDomain.ToEntities(confirmedAt)
	}

	if len(laddersBySymbol) > 0 {
		if replaceError := tierService.tierRepository.ReplaceLadders(
			executionContext, laddersBySymbol); replaceError != nil {
			return ContractMaintenanceMarginRefreshReportDto{}, replaceError
		}
	}

	return ContractMaintenanceMarginRefreshReportDto{
		RefreshedCount: len(laddersBySymbol),
		RefusedLadders: refusedLadders,
	}, nil
}

// FindTiers returns one contract's ladder, first tier first; none held is not an error.
func (tierService *ContractMaintenanceMarginTierService) FindTiers(
	executionContext context.Context, symbol string,
) ([]ContractMaintenanceMarginTierDto, error) {
	contractSymbol, symbolError := market.NewTradingSymbolDomain(strings.TrimSpace(symbol))
	if symbolError != nil {
		return nil, fmt.Errorf("%w: %w", ErrContractMaintenanceMarginTierValidation, symbolError)
	}

	tiers, findError := tierService.tierRepository.FindBySymbol(executionContext, contractSymbol.Value())
	if findError != nil {
		return nil, findError
	}

	tierDtos := make([]ContractMaintenanceMarginTierDto, 0, len(tiers))
	for _, tier := range tiers {
		tierDtos = append(tierDtos, tier.ToDto())
	}

	return tierDtos, nil
}

type ContractMaintenanceMarginTierApplication struct {
	tierService *ContractMaintenanceMarginTierService
}

func NewContractMaintenanceMarginTierApplication(
	tierService *ContractMaintenanceMarginTierService,
) *ContractMaintenanceMarginTierApplication {
	return &ContractMaintenanceMarginTierApplication{tierService: tierService}
}

func (tierApplication *ContractMaintenanceMarginTierApplication) RefreshLadders(
	executionContext context.Context,
) (ContractMaintenanceMarginRefreshReportDto, error) {
	return tierApplication.tierService.RefreshLadders(executionContext)
}

// GetTiers returns one contract's ladder, first tier first.
func (tierApplication *ContractMaintenanceMarginTierApplication) GetTiers(
	executionContext context.Context, symbol string,
) ([]ContractMaintenanceMarginTierDto, error) {
	return tierApplication.tierService.FindTiers(executionContext, symbol)
}
