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

// ContractMaintenanceMarginTierUseCase keeps every contract's maintenance margin ladder current; without an account the refresh returns ErrContractAccountCredentialsMissing, which is not a failure.
type ContractMaintenanceMarginTierUseCase struct {
	tierRepository                  IContractMaintenanceMarginTierRepository
	contractTradingSymbolRepository IContractTradingSymbolReader
	tierProxy                       IContractMaintenanceMarginTierProxy
	now                             func() time.Time
}

func NewContractMaintenanceMarginTierUseCase(
	tierRepository IContractMaintenanceMarginTierRepository,
	contractTradingSymbolRepository IContractTradingSymbolReader,
	tierProxy IContractMaintenanceMarginTierProxy,
	now func() time.Time,
) *ContractMaintenanceMarginTierUseCase {
	return &ContractMaintenanceMarginTierUseCase{
		tierRepository:                  tierRepository,
		contractTradingSymbolRepository: contractTradingSymbolRepository,
		tierProxy:                       tierProxy,
		now:                             now,
	}
}

// RefreshLadders replaces each contract's ladder when the venue reports a valid one; unreported or invalid ladders are kept (invalid ones are named in the report), and a venue failure changes nothing.
func (tierUseCase *ContractMaintenanceMarginTierUseCase) RefreshLadders(
	executionContext context.Context,
) (ContractMaintenanceMarginRefreshReportDto, error) {
	reportedLadders, fetchError := tierUseCase.tierProxy.FetchMaintenanceMarginLadders(executionContext)
	if errors.Is(fetchError, ErrContractAccountCredentialsMissing) {
		return ContractMaintenanceMarginRefreshReportDto{}, fetchError
	}
	if fetchError != nil {
		return ContractMaintenanceMarginRefreshReportDto{}, fmt.Errorf(
			"%w: %w", tradingsymbol.ErrMarketDataSourceUnavailable, fetchError)
	}

	registeredSymbols, findError := tierUseCase.contractTradingSymbolRepository.FindAll(executionContext)
	if findError != nil {
		return ContractMaintenanceMarginRefreshReportDto{}, findError
	}
	isRegistered := make(map[string]bool, len(registeredSymbols))
	for _, registeredSymbol := range registeredSymbols {
		isRegistered[registeredSymbol.Symbol] = true
	}

	confirmedAt := tierUseCase.now()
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
		if replaceError := tierUseCase.tierRepository.ReplaceLadders(
			executionContext, laddersBySymbol); replaceError != nil {
			return ContractMaintenanceMarginRefreshReportDto{}, replaceError
		}
	}

	return ContractMaintenanceMarginRefreshReportDto{
		RefreshedCount: len(laddersBySymbol),
		RefusedLadders: refusedLadders,
	}, nil
}

// GetTiers returns one contract's ladder, first tier first; none held is not an error.
func (tierUseCase *ContractMaintenanceMarginTierUseCase) GetTiers(
	executionContext context.Context, symbol string,
) ([]ContractMaintenanceMarginTierDto, error) {
	contractSymbol, symbolError := market.NewTradingSymbolDomain(strings.TrimSpace(symbol))
	if symbolError != nil {
		return nil, fmt.Errorf("%w: %w", ErrContractMaintenanceMarginTierValidation, symbolError)
	}

	tiers, findError := tierUseCase.tierRepository.FindBySymbol(executionContext, contractSymbol.Value())
	if findError != nil {
		return nil, findError
	}

	tierDtos := make([]ContractMaintenanceMarginTierDto, 0, len(tiers))
	for _, tier := range tiers {
		tierDtos = append(tierDtos, tier.ToDto())
	}

	return tierDtos, nil
}
