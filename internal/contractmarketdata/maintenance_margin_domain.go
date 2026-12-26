package contractmarketdata

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// ErrContractAccountCredentialsMissing is not a failure: the system runs without account keys and callers simply skip account-only data.
var ErrContractAccountCredentialsMissing = errors.New("contract account credentials are not configured")

// ErrContractAccountCredentialsRefused covers a wrong, expired or under-permissioned key.
var ErrContractAccountCredentialsRefused = errors.New("contract account credentials were refused")

// ErrContractMaintenanceMarginTierValidation marks a failed ladder or ladder query rule; the wrapped message names it.
var ErrContractMaintenanceMarginTierValidation = errors.New("contract maintenance margin tier validation failed")

// ContractMaintenanceMarginLadderDomain is a validated whole ladder (at least one tier, ordered, no overlaps), since a gap or overlap would silently place positions on no tier or two.
type ContractMaintenanceMarginLadderDomain struct {
	symbol string
	tiers  []ContractMaintenanceMarginTierVo
}

func NewContractMaintenanceMarginLadderDomain(
	ladder ContractMaintenanceMarginLadderVo,
) (ContractMaintenanceMarginLadderDomain, error) {
	contractSymbol, symbolError := market.NewTradingSymbolDomain(ladder.Symbol)
	if symbolError != nil {
		return ContractMaintenanceMarginLadderDomain{}, fmt.Errorf(
			"%w: %w", ErrContractMaintenanceMarginTierValidation, symbolError)
	}

	if len(ladder.Tiers) == 0 {
		return ContractMaintenanceMarginLadderDomain{}, fmt.Errorf(
			"%w: 至少要有一級", ErrContractMaintenanceMarginTierValidation)
	}

	tiers := slices.Clone(ladder.Tiers)
	slices.SortFunc(tiers, func(earlier, later ContractMaintenanceMarginTierVo) int {
		return cmp.Compare(earlier.Tier, later.Tier)
	})

	for index, tier := range tiers {
		if tier.Tier < 1 {
			return ContractMaintenanceMarginLadderDomain{}, fmt.Errorf(
				"%w: 級數至少是第一級", ErrContractMaintenanceMarginTierValidation)
		}
		if tier.NotionalFloor.IsNegative() {
			return ContractMaintenanceMarginLadderDomain{}, fmt.Errorf(
				"%w: 第 %d 級的名目下限不得為負", ErrContractMaintenanceMarginTierValidation, tier.Tier)
		}
		if !tier.NotionalCap.GreaterThan(tier.NotionalFloor) {
			return ContractMaintenanceMarginLadderDomain{}, fmt.Errorf(
				"%w: 第 %d 級的名目上限必須大於下限", ErrContractMaintenanceMarginTierValidation, tier.Tier)
		}
		if tier.MaintenanceMarginRate.IsNegative() || tier.MaintenanceMarginRate.GreaterThan(decimal.NewFromInt(1)) {
			return ContractMaintenanceMarginLadderDomain{}, fmt.Errorf(
				"%w: 第 %d 級的維持保證金率必須介於零與一之間", ErrContractMaintenanceMarginTierValidation, tier.Tier)
		}
		if tier.MaintenanceAmount.IsNegative() {
			return ContractMaintenanceMarginLadderDomain{}, fmt.Errorf(
				"%w: 第 %d 級的維持保證金速算額不得為負", ErrContractMaintenanceMarginTierValidation, tier.Tier)
		}
		if tier.MaximumLeverage < 1 {
			return ContractMaintenanceMarginLadderDomain{}, fmt.Errorf(
				"%w: 第 %d 級的最高槓桿至少一倍", ErrContractMaintenanceMarginTierValidation, tier.Tier)
		}

		if index == 0 {
			continue
		}
		previous := tiers[index-1]
		if tier.Tier == previous.Tier {
			return ContractMaintenanceMarginLadderDomain{}, fmt.Errorf(
				"%w: 第 %d 級出現兩次", ErrContractMaintenanceMarginTierValidation, tier.Tier)
		}
		if tier.NotionalFloor.LessThan(previous.NotionalCap) {
			return ContractMaintenanceMarginLadderDomain{}, fmt.Errorf(
				"%w: 第 %d 級與第 %d 級的分級重疊", ErrContractMaintenanceMarginTierValidation,
				previous.Tier, tier.Tier)
		}
	}

	return ContractMaintenanceMarginLadderDomain{symbol: contractSymbol.Value(), tiers: tiers}, nil
}

func (ladderDomain ContractMaintenanceMarginLadderDomain) Symbol() string {
	return ladderDomain.symbol
}

// ToEntities stamps every tier with when the ladder was confirmed.
func (ladderDomain ContractMaintenanceMarginLadderDomain) ToEntities(
	confirmedAt time.Time,
) []ContractMaintenanceMarginTier {
	storedTiers := make([]ContractMaintenanceMarginTier, 0, len(ladderDomain.tiers))
	for _, tier := range ladderDomain.tiers {
		storedTiers = append(storedTiers, ContractMaintenanceMarginTier{
			Symbol:                ladderDomain.symbol,
			Tier:                  tier.Tier,
			NotionalFloor:         tier.NotionalFloor,
			NotionalCap:           tier.NotionalCap,
			MaintenanceMarginRate: tier.MaintenanceMarginRate,
			MaintenanceAmount:     tier.MaintenanceAmount,
			MaximumLeverage:       tier.MaximumLeverage,
			ConfirmedAt:           confirmedAt.UTC(),
		})
	}

	return storedTiers
}
