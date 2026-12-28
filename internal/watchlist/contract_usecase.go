package watchlist

import (
	"context"
	"errors"
	"log"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// ContractWatchlistUseCase decides which contracts are kept up to date, and catches a newly added one up at once.
type ContractWatchlistUseCase struct {
	contractTradingSymbolUseCase     *tradingsymbol.ContractTradingSymbolUseCase
	contractKCandleIngestionUseCase  *contractkcandle.ContractKCandleIngestionUseCase
	contractFundingRateUseCase       *contractmarketdata.ContractFundingRateUseCase
	contractPositionStatisticUseCase *contractmarketdata.ContractPositionStatisticUseCase
	maintenanceMarginTierUseCase     *contractmarketdata.ContractMaintenanceMarginTierUseCase
}

func NewContractWatchlistUseCase(
	contractTradingSymbolUseCase *tradingsymbol.ContractTradingSymbolUseCase,
	contractKCandleIngestionUseCase *contractkcandle.ContractKCandleIngestionUseCase,
	contractFundingRateUseCase *contractmarketdata.ContractFundingRateUseCase,
	contractPositionStatisticUseCase *contractmarketdata.ContractPositionStatisticUseCase,
	maintenanceMarginTierUseCase *contractmarketdata.ContractMaintenanceMarginTierUseCase,
) *ContractWatchlistUseCase {
	return &ContractWatchlistUseCase{
		contractTradingSymbolUseCase:     contractTradingSymbolUseCase,
		contractKCandleIngestionUseCase:  contractKCandleIngestionUseCase,
		contractFundingRateUseCase:       contractFundingRateUseCase,
		contractPositionStatisticUseCase: contractPositionStatisticUseCase,
		maintenanceMarginTierUseCase:     maintenanceMarginTierUseCase,
	}
}

// AddToWatchlist also catches the contract up at once, sequentially since the series share a venue allowance; position
// statistics can't wait because the venue forgets them after thirty days. A failed catch-up does not fail the add,
// since the add itself succeeded and regular rounds will catch up.
func (u *ContractWatchlistUseCase) AddToWatchlist(
	ctx context.Context, symbol string,
) error {
	if err := u.contractTradingSymbolUseCase.AddToWatchlist(
		ctx, symbol); err != nil {
		return err
	}

	if _, err := u.contractKCandleIngestionUseCase.
		CatchUpSymbol(ctx, symbol); err != nil {
		log.Printf("contract watchlist: %s was added but its candles could not be caught up: %v",
			symbol, err)
	}

	fundingRateReport, err := u.contractFundingRateUseCase.
		RunRoundFor(ctx, symbol)
	u.noteCatchUpFailure(symbol, "funding rates", fundingRateReport, err)

	positionStatisticReport, err := u.
		contractPositionStatisticUseCase.RunRoundFor(ctx, symbol)
	u.noteCatchUpFailure(
		symbol, "position statistics", positionStatisticReport, err)

	// The venue returns every contract's ladder at once, so refresh them all; without an account there is nothing to
	// ask.
	marginReport, err := u.maintenanceMarginTierUseCase.
		RefreshLadders(ctx)
	switch {
	case errors.Is(err, contractmarketdata.ErrContractAccountCredentialsMissing):
	case err != nil:
		log.Printf("contract watchlist: %s was added but its maintenance margin ladder could not be fetched: %v",
			symbol, err)
	default:
		for _, refusedLadder := range marginReport.RefusedLadders {
			log.Printf("contract watchlist: %s was added but the maintenance margin ladder of %s was kept as it was: %s",
				symbol, refusedLadder.Symbol, refusedLadder.Reason)
		}
	}

	return nil
}

// RemoveFromWatchlist keeps all data already stored for the contract.
func (u *ContractWatchlistUseCase) RemoveFromWatchlist(
	ctx context.Context, symbol string,
) error {
	return u.contractTradingSymbolUseCase.RemoveFromWatchlist(
		ctx, symbol)
}

// noteCatchUpFailure logs both an outright error and a report of venue/storage failures, since a round reports
// per-contract failures instead of erroring.
func (u *ContractWatchlistUseCase) noteCatchUpFailure(
	symbol string, seriesName string, symbolReport contractmarketdata.ContractSeriesSymbolReportDto, err error,
) {
	if err != nil {
		log.Printf("contract watchlist: %s was added but its %s could not be caught up: %v",
			symbol, seriesName, err)

		return
	}

	if symbolReport.FetchFailureReason != "" {
		log.Printf("contract watchlist: %s was added but its %s could not be caught up: %s",
			symbol, seriesName, symbolReport.FetchFailureReason)
	}
}
