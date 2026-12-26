package contractmarketdata

import (
	"errors"
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// ErrContractFundingRateSettlementValidation marks a failed settlement or settlement query rule; the wrapped message names it.
var ErrContractFundingRateSettlementValidation = errors.New("contract funding rate settlement validation failed")

// ContractFundingRateSettlementDomain is a validated settlement; any funding rate sign is accepted (positive means longs pay shorts).
type ContractFundingRateSettlementDomain struct {
	symbol         string
	settlementTime time.Time
	fundingRate    decimal.Decimal
	markPrice      decimal.NullDecimal
}

// NewContractFundingRateSettlementDomain refuses settlements after currentTime.
func NewContractFundingRateSettlementDomain(
	settlementVo ContractFundingRateSettlementVo, currentTime time.Time,
) (ContractFundingRateSettlementDomain, error) {
	contractSymbol, symbolError := market.NewTradingSymbolDomain(settlementVo.Symbol)
	if symbolError != nil {
		return ContractFundingRateSettlementDomain{}, fmt.Errorf(
			"%w: %w", ErrContractFundingRateSettlementValidation, symbolError)
	}

	if settlementVo.SettlementTime.After(currentTime) {
		return ContractFundingRateSettlementDomain{}, fmt.Errorf(
			"%w: 結算時間不得指向未來", ErrContractFundingRateSettlementValidation)
	}

	// An absent mark price is allowed (early settlements lack one), but a present one must be positive.
	if settlementVo.MarkPrice.Valid && !settlementVo.MarkPrice.Decimal.IsPositive() {
		return ContractFundingRateSettlementDomain{}, fmt.Errorf(
			"%w: 結算當下的標記價格必須大於零", ErrContractFundingRateSettlementValidation)
	}

	return ContractFundingRateSettlementDomain{
		symbol:         contractSymbol.Value(),
		settlementTime: settlementVo.SettlementTime.UTC(),
		fundingRate:    settlementVo.FundingRate,
		markPrice:      settlementVo.MarkPrice,
	}, nil
}

func (settlementDomain ContractFundingRateSettlementDomain) ToEntity() ContractFundingRateSettlement {
	return ContractFundingRateSettlement{
		Symbol:         settlementDomain.symbol,
		SettlementTime: settlementDomain.settlementTime,
		FundingRate:    settlementDomain.fundingRate,
		MarkPrice:      settlementDomain.markPrice,
	}
}

// FundingSettlementScheduleDomain knows when a contract settles funding: every interval hours on the UTC clock.
type FundingSettlementScheduleDomain struct {
	interval time.Duration
}

func NewFundingSettlementScheduleDomain(contractTradingSymbol tradingsymbol.ContractTradingSymbol) FundingSettlementScheduleDomain {
	intervalHours := tradingsymbol.DefaultFundingIntervalHours
	if contractTradingSymbol.FundingIntervalHours != nil && *contractTradingSymbol.FundingIntervalHours > 0 {
		intervalHours = *contractTradingSymbol.FundingIntervalHours
	}

	return FundingSettlementScheduleDomain{interval: time.Duration(intervalHours) * time.Hour}
}

// IsDueBetween tells whether a settlement time falls after start and no later than end.
func (scheduleDomain FundingSettlementScheduleDomain) IsDueBetween(start time.Time, end time.Time) bool {
	nextSettlement := start.UTC().Truncate(scheduleDomain.interval).Add(scheduleDomain.interval)

	return !nextSettlement.After(end.UTC())
}
