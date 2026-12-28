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

// ContractMaintenanceMarginTierUseCase keeps every contract's maintenance margin ladder current; without an account the
// refresh returns ErrContractAccountCredentialsMissing, which is not a failure.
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

// RefreshLadders replaces each contract's ladder when the venue reports a valid one; unreported or invalid ladders are
// kept (invalid ones are named in the report), and a venue failure changes nothing.
func (u *ContractMaintenanceMarginTierUseCase) RefreshLadders(
	ctx context.Context,
) (ContractMaintenanceMarginRefreshReportDto, error) {
	reportedLadders, err := u.tierProxy.FetchMaintenanceMarginLadders(ctx)
	if errors.Is(err, ErrContractAccountCredentialsMissing) {
		return ContractMaintenanceMarginRefreshReportDto{}, err
	}
	if err != nil {
		return ContractMaintenanceMarginRefreshReportDto{}, fmt.Errorf(
			"%w: %w", tradingsymbol.ErrMarketDataSourceUnavailable, err)
	}

	registeredSymbols, err := u.contractTradingSymbolRepository.List(ctx)
	if err != nil {
		return ContractMaintenanceMarginRefreshReportDto{}, err
	}
	isRegistered := make(map[string]bool, len(registeredSymbols))
	for _, registeredSymbol := range registeredSymbols {
		isRegistered[registeredSymbol.Symbol] = true
	}

	confirmedAt := u.now()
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
		if replaceError := u.tierRepository.ReplaceLadders(
			ctx, laddersBySymbol); replaceError != nil {
			return ContractMaintenanceMarginRefreshReportDto{}, replaceError
		}
	}

	return ContractMaintenanceMarginRefreshReportDto{
		RefreshedCount: len(laddersBySymbol),
		RefusedLadders: refusedLadders,
	}, nil
}

// List returns one contract's ladder, first tier first; none held is not an error.
func (u *ContractMaintenanceMarginTierUseCase) List(
	ctx context.Context, symbol string,
) ([]ContractMaintenanceMarginTierDto, error) {
	contractSymbol, err := market.NewTradingSymbolDomain(strings.TrimSpace(symbol))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrContractMaintenanceMarginTierValidation, err)
	}

	tiers, err := u.tierRepository.ListBySymbol(ctx, contractSymbol.Value())
	if err != nil {
		return nil, err
	}

	tierDtos := make([]ContractMaintenanceMarginTierDto, 0, len(tiers))
	for _, tier := range tiers {
		tierDtos = append(tierDtos, tier.ToDto())
	}

	return tierDtos, nil
}
