package backtest

import (
	"fmt"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// ContractReplayInputDomain is market data prepared outside the stored minute candles, so a replay can run on candles the venue already aggregated.
type ContractReplayInputDomain struct {
	symbol        string
	specification tradingsymbol.ContractTradingSpecificationVo
	marginTiers   []contractmarketdata.ContractMaintenanceMarginTierVo
	kCandles      []contractkcandle.KCandleContract
	settlements   []contractmarketdata.ContractFundingRateSettlement
	confirmedAt   time.Time
}

func NewContractReplayInputDomain(
	symbol string,
	specification tradingsymbol.ContractTradingSpecificationVo,
	marginTiers []contractmarketdata.ContractMaintenanceMarginTierVo,
	kCandles []contractkcandle.KCandleContract,
	settlements []contractmarketdata.ContractFundingRateSettlement,
	confirmedAt time.Time,
) ContractReplayInputDomain {
	return ContractReplayInputDomain{
		symbol:        symbol,
		specification: specification,
		marginTiers:   marginTiers,
		kCandles:      kCandles,
		settlements:   settlements,
		confirmedAt:   confirmedAt.UTC(),
	}
}

// NewReplayContractTradingRulesDomain is NewContractTradingRulesDomain for a replay, which is refused when the contract has no trading rules.
func NewReplayContractTradingRulesDomain(
	contractTradingSymbol tradingsymbol.ContractTradingSymbol,
	isRegistered bool,
	maintenanceMarginTiers []contractmarketdata.ContractMaintenanceMarginTier,
) (position.ContractTradingRulesDomain, error) {
	tradingRules, rulesError := position.NewContractTradingRulesDomain(contractTradingSymbol, isRegistered, maintenanceMarginTiers)
	if rulesError != nil {
		return position.ContractTradingRulesDomain{}, fmt.Errorf("%w: %w", ErrBacktestValidation, rulesError)
	}

	return tradingRules, nil
}

// TradingRules falls back to the specification's base rate when the margin ladder is missing or unreadable, as a replay of a followed contract does.
func (replayInputDomain ContractReplayInputDomain) TradingRules() (position.ContractTradingRulesDomain, error) {
	specificationDomain, specificationError := tradingsymbol.NewContractTradingSpecificationDomain(replayInputDomain.specification)
	if specificationError != nil {
		return position.ContractTradingRulesDomain{}, specificationError
	}
	contractTradingSymbol := specificationDomain.ApplyTo(
		tradingsymbol.ContractTradingSymbol{Symbol: replayInputDomain.symbol}, replayInputDomain.confirmedAt)

	storedTiers := []contractmarketdata.ContractMaintenanceMarginTier{}
	if ladderDomain, ladderError := contractmarketdata.NewContractMaintenanceMarginLadderDomain(contractmarketdata.ContractMaintenanceMarginLadderVo{
		Symbol: replayInputDomain.symbol, Tiers: replayInputDomain.marginTiers,
	}); ladderError == nil {
		storedTiers = ladderDomain.ToEntities(replayInputDomain.confirmedAt)
	}

	return NewReplayContractTradingRulesDomain(contractTradingSymbol, true, storedTiers)
}

func (replayInputDomain ContractReplayInputDomain) CandlesIn(query kcandle.KCandleQueryDomain) []contractkcandle.KCandleContract {
	inside := make([]contractkcandle.KCandleContract, 0, len(replayInputDomain.kCandles))
	for _, kCandle := range replayInputDomain.kCandles {
		if !kCandle.OpenTime.Before(query.StartTime()) && !kCandle.OpenTime.After(query.EndTime()) {
			inside = append(inside, kCandle)
		}
	}

	return inside
}

func (replayInputDomain ContractReplayInputDomain) SettlementsIn(
	query kcandle.KCandleQueryDomain,
) []contractmarketdata.ContractFundingRateSettlement {
	inside := make([]contractmarketdata.ContractFundingRateSettlement, 0, len(replayInputDomain.settlements))
	for _, settlement := range replayInputDomain.settlements {
		if !settlement.SettlementTime.Before(query.StartTime()) && !settlement.SettlementTime.After(query.EndTime()) {
			inside = append(inside, settlement)
		}
	}

	return inside
}

func (replayInputDomain ContractReplayInputDomain) LatestSettlementBefore(
	cutoff time.Time,
) (contractmarketdata.ContractFundingRateSettlement, bool) {
	latest := contractmarketdata.ContractFundingRateSettlement{}
	found := false
	for _, settlement := range replayInputDomain.settlements {
		if settlement.SettlementTime.Before(cutoff) && (!found || settlement.SettlementTime.After(latest.SettlementTime)) {
			latest, found = settlement, true
		}
	}

	return latest, found
}
