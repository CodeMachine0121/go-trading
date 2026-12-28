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

// SymbolScreeningMarketDataUseCase gets screening data straight from the venue and keeps it apart from the followed
// minute candles, reusing what is already kept.
type SymbolScreeningMarketDataUseCase struct {
	kCandleStore               symbolScreeningKCandleStore
	settlementStore            symbolScreeningSettlementStore
	contractSymbolLookupProxy  tradingsymbol.IContractSymbolLookupProxy
	maintenanceMarginTierProxy contractmarketdata.IContractMaintenanceMarginTierProxy
	now                        func() time.Time
}

func NewSymbolScreeningMarketDataUseCase(
	kCandleRepository ISymbolScreeningKCandleRepository,
	settlementRepository ISymbolScreeningFundingRateSettlementRepository,
	contractMarketDataProxy contractkcandle.IContractMarketDataProxy,
	contractSymbolLookupProxy tradingsymbol.IContractSymbolLookupProxy,
	contractFundingRateProxy contractmarketdata.IContractFundingRateProxy,
	maintenanceMarginTierProxy contractmarketdata.IContractMaintenanceMarginTierProxy,
	now func() time.Time,
) *SymbolScreeningMarketDataUseCase {
	return &SymbolScreeningMarketDataUseCase{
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

// MarginTiersBySymbol reads every contract's ladder once per run; without account credentials it is empty, and replays
// fall back to the base rate.
func (u *SymbolScreeningMarketDataUseCase) MarginTiersBySymbol(
	ctx context.Context,
) (map[string][]contractmarketdata.ContractMaintenanceMarginTierVo, error) {
	ladders, err := u.maintenanceMarginTierProxy.FetchMaintenanceMarginLadders(ctx)
	if errors.Is(err, contractmarketdata.ErrContractAccountCredentialsMissing) {
		return map[string][]contractmarketdata.ContractMaintenanceMarginTierVo{}, nil
	}
	if err != nil {
		return nil, err
	}

	tiersBySymbol := make(map[string][]contractmarketdata.ContractMaintenanceMarginTierVo, len(ladders))
	for _, ladder := range ladders {
		tiersBySymbol[ladder.Symbol] = ladder.Tiers
	}

	return tiersBySymbol, nil
}

// Prepare answers what the venue says about a symbol: a contract not trading comes back without candles, not as an
// error.
func (u *SymbolScreeningMarketDataUseCase) Prepare(
	ctx context.Context,
	symbol string,
	period SymbolScreeningPeriodDomain,
	marginTiers []contractmarketdata.ContractMaintenanceMarginTierVo,
) (SymbolScreeningMarketDataDomain, error) {
	listing, err := u.contractSymbolLookupProxy.LookUpSymbol(ctx, symbol)
	if err != nil {
		return SymbolScreeningMarketDataDomain{}, fmt.Errorf("行情取不到：%w", err)
	}
	if !listing.IsListed {
		return NewSymbolScreeningMarketDataDomain(symbol, listing, nil, backtest.ContractReplayInputDomain{}), nil
	}
	if listing.Specification.Symbol == "" {
		return SymbolScreeningMarketDataDomain{}, errors.New("幣安沒有提供這個合約的交易規格")
	}

	now := u.now()
	kCandles, err := u.kCandleStore.covering(ctx, symbol, period, now)
	if err != nil {
		return SymbolScreeningMarketDataDomain{}, err
	}
	settlements, err := u.settlementStore.covering(ctx, symbol, period, now)
	if err != nil {
		return SymbolScreeningMarketDataDomain{}, err
	}

	return NewSymbolScreeningMarketDataDomain(symbol, listing, kCandles, backtest.NewContractReplayInputDomain(
		symbol, listing.Specification, marginTiers, kCandles, settlements, now)), nil
}

// DeleteExpired drops data fetched longer ago than the retention; the next screening fetches it again.
func (u *SymbolScreeningMarketDataUseCase) DeleteExpired(
	ctx context.Context, retention time.Duration,
) (int, error) {
	cutoff := u.now().Add(-retention)
	deletedKCandles, err := u.kCandleStore.kCandleRepository.DeleteFetchedBefore(ctx, cutoff)
	if err != nil {
		return 0, err
	}
	deletedSettlements, err := u.settlementStore.settlementRepository.DeleteFetchedBefore(
		ctx, cutoff)

	return deletedKCandles + deletedSettlements, err
}
