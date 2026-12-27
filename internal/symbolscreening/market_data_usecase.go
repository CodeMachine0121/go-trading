package symbolscreening

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// SymbolScreeningMarketDataService gets screening data straight from the venue and keeps it apart from the followed minute candles, reusing what is already kept.
type SymbolScreeningMarketDataService struct {
	kCandleStore               symbolScreeningKCandleStore
	settlementStore            symbolScreeningSettlementStore
	contractSymbolLookupProxy  tradingsymbol.IContractSymbolLookupProxy
	maintenanceMarginTierProxy contractmarketdata.IContractMaintenanceMarginTierProxy
	now                        func() time.Time
}

func NewSymbolScreeningMarketDataService(
	kCandleRepository ISymbolScreeningKCandleRepository,
	settlementRepository ISymbolScreeningFundingRateSettlementRepository,
	contractMarketDataProxy contractkcandle.IContractMarketDataProxy,
	contractSymbolLookupProxy tradingsymbol.IContractSymbolLookupProxy,
	contractFundingRateProxy contractmarketdata.IContractFundingRateProxy,
	maintenanceMarginTierProxy contractmarketdata.IContractMaintenanceMarginTierProxy,
	now func() time.Time,
) *SymbolScreeningMarketDataService {
	return &SymbolScreeningMarketDataService{
		kCandleStore: symbolScreeningKCandleStore{
			kCandleRepository: kCandleRepository, contractMarketDataProxy: contractMarketDataProxy,
		},
		settlementStore: symbolScreeningSettlementStore{
			settlementRepository: settlementRepository, contractFundingRateProxy: contractFundingRateProxy,
		},
		contractSymbolLookupProxy:  contractSymbolLookupProxy,
		maintenanceMarginTierProxy: maintenanceMarginTierProxy,
		now:                        now,
	}
}

// MarginTiersBySymbol reads every contract's ladder once per run; without account credentials it is empty, and replays fall back to the base rate.
func (marketDataService *SymbolScreeningMarketDataService) MarginTiersBySymbol(
	executionContext context.Context,
) (map[string][]contractmarketdata.ContractMaintenanceMarginTierVo, error) {
	ladders, fetchError := marketDataService.maintenanceMarginTierProxy.FetchMaintenanceMarginLadders(executionContext)
	if errors.Is(fetchError, contractmarketdata.ErrContractAccountCredentialsMissing) {
		return map[string][]contractmarketdata.ContractMaintenanceMarginTierVo{}, nil
	}
	if fetchError != nil {
		return nil, fetchError
	}

	tiersBySymbol := make(map[string][]contractmarketdata.ContractMaintenanceMarginTierVo, len(ladders))
	for _, ladder := range ladders {
		tiersBySymbol[ladder.Symbol] = ladder.Tiers
	}

	return tiersBySymbol, nil
}

// Prepare answers what the venue says about a symbol: a contract not trading comes back without candles, not as an error.
func (marketDataService *SymbolScreeningMarketDataService) Prepare(
	executionContext context.Context,
	symbol string,
	period SymbolScreeningPeriodDomain,
	marginTiers []contractmarketdata.ContractMaintenanceMarginTierVo,
) (SymbolScreeningMarketDataDomain, error) {
	listing, lookUpError := marketDataService.contractSymbolLookupProxy.LookUpSymbol(executionContext, symbol)
	if lookUpError != nil {
		return SymbolScreeningMarketDataDomain{}, fmt.Errorf("行情取不到：%w", lookUpError)
	}
	if !listing.IsListed {
		return NewSymbolScreeningMarketDataDomain(symbol, listing, nil, backtest.ContractReplayInputDomain{}), nil
	}
	if listing.Specification.Symbol == "" {
		return SymbolScreeningMarketDataDomain{}, errors.New("幣安沒有提供這個合約的交易規格")
	}

	now := marketDataService.now()
	kCandles, kCandlesError := marketDataService.kCandleStore.covering(executionContext, symbol, period, now)
	if kCandlesError != nil {
		return SymbolScreeningMarketDataDomain{}, kCandlesError
	}
	settlements, settlementsError := marketDataService.settlementStore.covering(executionContext, symbol, period, now)
	if settlementsError != nil {
		return SymbolScreeningMarketDataDomain{}, settlementsError
	}

	return NewSymbolScreeningMarketDataDomain(symbol, listing, kCandles, backtest.NewContractReplayInputDomain(
		symbol, listing.Specification, marginTiers, kCandles, settlements, now)), nil
}

// DeleteExpired drops data fetched longer ago than the retention; the next screening fetches it again.
func (marketDataService *SymbolScreeningMarketDataService) DeleteExpired(
	executionContext context.Context, retention time.Duration,
) (int, error) {
	cutoff := marketDataService.now().Add(-retention)
	deletedKCandles, deleteKCandlesError := marketDataService.kCandleStore.kCandleRepository.DeleteFetchedBefore(executionContext, cutoff)
	if deleteKCandlesError != nil {
		return 0, deleteKCandlesError
	}
	deletedSettlements, deleteSettlementsError := marketDataService.settlementStore.settlementRepository.DeleteFetchedBefore(
		executionContext, cutoff)

	return deletedKCandles + deletedSettlements, deleteSettlementsError
}
