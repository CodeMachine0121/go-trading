package watchlist

import (
	"context"
	"errors"
	"log"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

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

// AddToWatchlist also catches the contract up at once, sequentially since the series share a venue allowance; position statistics can't wait because the venue forgets them after thirty days.
// A failed catch-up does not fail the add, since the add itself succeeded and regular rounds will catch up.
func (contractWatchlistUseCase *ContractWatchlistUseCase) AddToWatchlist(
	executionContext context.Context, symbol string,
) error {
	if addError := contractWatchlistUseCase.contractTradingSymbolUseCase.AddToWatchlist(
		executionContext, symbol); addError != nil {
		return addError
	}

	if _, catchUpError := contractWatchlistUseCase.contractKCandleIngestionUseCase.
		CatchUpSymbol(executionContext, symbol); catchUpError != nil {
		log.Printf("contract watchlist: %s was added but its candles could not be caught up: %v",
			symbol, catchUpError)
	}

	fundingRateReport, fundingRateError := contractWatchlistUseCase.contractFundingRateUseCase.
		RunRoundFor(executionContext, symbol)
	contractWatchlistUseCase.noteCatchUpFailure(symbol, "funding rates", fundingRateReport, fundingRateError)

	positionStatisticReport, positionStatisticError := contractWatchlistUseCase.
		contractPositionStatisticUseCase.RunRoundFor(executionContext, symbol)
	contractWatchlistUseCase.noteCatchUpFailure(
		symbol, "position statistics", positionStatisticReport, positionStatisticError)

	// The venue returns every contract's ladder at once, so refresh them all; without an account there is nothing to ask.
	marginReport, marginError := contractWatchlistUseCase.maintenanceMarginTierUseCase.
		RefreshLadders(executionContext)
	switch {
	case errors.Is(marginError, contractmarketdata.ErrContractAccountCredentialsMissing):
	case marginError != nil:
		log.Printf("contract watchlist: %s was added but its maintenance margin ladder could not be fetched: %v",
			symbol, marginError)
	default:
		for _, refusedLadder := range marginReport.RefusedLadders {
			log.Printf("contract watchlist: %s was added but the maintenance margin ladder of %s was kept as it was: %s",
				symbol, refusedLadder.Symbol, refusedLadder.Reason)
		}
	}

	return nil
}

// RemoveFromWatchlist keeps all data already stored for the contract.
func (contractWatchlistUseCase *ContractWatchlistUseCase) RemoveFromWatchlist(
	executionContext context.Context, symbol string,
) error {
	return contractWatchlistUseCase.contractTradingSymbolUseCase.RemoveFromWatchlist(
		executionContext, symbol)
}

// noteCatchUpFailure logs both an outright error and a report of venue/storage failures, since a round reports per-contract failures instead of erroring.
func (contractWatchlistUseCase *ContractWatchlistUseCase) noteCatchUpFailure(
	symbol string, seriesName string, symbolReport contractmarketdata.ContractSeriesSymbolReportDto, catchUpError error,
) {
	if catchUpError != nil {
		log.Printf("contract watchlist: %s was added but its %s could not be caught up: %v",
			symbol, seriesName, catchUpError)

		return
	}

	if symbolReport.FetchFailureReason != "" {
		log.Printf("contract watchlist: %s was added but its %s could not be caught up: %s",
			symbol, seriesName, symbolReport.FetchFailureReason)
	}
}
