package symbolscreening

import (
	"context"
	"fmt"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
)

// symbolScreeningKCandleStore keeps the candles screening needs apart from the followed minute candles, and asks the
// venue only for what it lacks.
type symbolScreeningKCandleStore struct {
	kCandleRepository       ISymbolScreeningKCandleRepository
	contractMarketDataProxy contractkcandle.IContractMarketDataProxy
}

// covering answers the symbol's candles from the period's warm-up to its end, stamping what it had to fetch with now.
func (s symbolScreeningKCandleStore) covering(
	ctx context.Context, symbol string, period SymbolScreeningPeriodDomain, now time.Time,
) ([]contractkcandle.ContractKCandle, error) {
	window := period.FetchWindow(symbol)
	stored, err := s.kCandleRepository.ListInRange(
		ctx, symbol, window.Interval, window.StartTime, period.EndTime())
	if err != nil {
		return nil, err
	}

	kept := NewSymbolScreeningKeptKCandlesDomain(stored, window)
	missingWindow, isMissingSome := kept.MissingWindow(period.EndTime())
	if !isMissingSome {
		return kept.CompletedWith(nil), nil
	}

	venueKCandles, err := s.contractMarketDataProxy.FetchAggregatedKCandles(ctx, missingWindow)
	if err != nil {
		return nil, fmt.Errorf("行情取不到：%w", err)
	}
	fetched := kept.Fetched(venueKCandles, now)
	if saveError := s.kCandleRepository.SaveAll(ctx, fetched); saveError != nil {
		return nil, saveError
	}

	return kept.CompletedWith(fetched), nil
}

// symbolScreeningSettlementStore keeps the funding settlements screening needs, and asks the venue only for what it
// lacks.
type symbolScreeningSettlementStore struct {
	settlementRepository     ISymbolScreeningFundingRateSettlementRepository
	contractFundingRateProxy contractmarketdata.IContractFundingRateProxy
}

// covering answers the symbol's settlements from the period's lead-in to its end, stamping what it had to fetch with
// now.
func (s symbolScreeningSettlementStore) covering(
	ctx context.Context, symbol string, period SymbolScreeningPeriodDomain, now time.Time,
) ([]contractmarketdata.ContractFundingRateSettlement, error) {
	stored, err := s.settlementRepository.ListInRange(
		ctx, symbol, period.SettlementStartTime(), period.EndTime())
	if err != nil {
		return nil, err
	}

	kept := NewSymbolScreeningKeptSettlementsDomain(stored, period)
	missingAfter, isMissingSome := kept.MissingAfter()
	if !isMissingSome {
		return kept.CompletedWith(nil), nil
	}

	venueSettlements, err := s.contractFundingRateProxy.FetchFundingRateSettlements(
		ctx, symbol, missingAfter)
	if err != nil {
		return nil, fmt.Errorf("資金費率取不到：%w", err)
	}
	fetched := kept.Fetched(symbol, venueSettlements, now)
	if saveError := s.settlementRepository.SaveAll(ctx, fetched); saveError != nil {
		return nil, saveError
	}

	return kept.CompletedWith(fetched), nil
}
