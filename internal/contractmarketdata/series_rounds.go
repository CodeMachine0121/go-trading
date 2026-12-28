package contractmarketdata

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// contractCatchUp brings one contract's series up to date as of the given moment.
type contractCatchUp func(
	executionContext context.Context, contractSymbol tradingsymbol.ContractTradingSymbol, currentTime time.Time,
) ContractSeriesSymbolReportDto

// contractSeriesRounds decides which contracts a series is caught up for; how one is caught up is the series' own.
type contractSeriesRounds struct {
	contractTradingSymbols IContractTradingSymbolReader
	now                    func() time.Time
}

// runForWatched catches every watched contract up at once, reporting per-contract failures instead of returning an error.
func (seriesRounds contractSeriesRounds) runForWatched(
	executionContext context.Context, catchUp contractCatchUp,
) (ContractSeriesIngestionReportDto, error) {
	currentTime := seriesRounds.now()

	watchedSymbols, findError := seriesRounds.contractTradingSymbols.ListWatched(executionContext)
	if findError != nil {
		return ContractSeriesIngestionReportDto{}, findError
	}

	symbolReports := make([]ContractSeriesSymbolReportDto, len(watchedSymbols))

	// A plain WaitGroup, not errgroup, so one failing contract does not cancel the rest.
	var waitGroup sync.WaitGroup
	for index, watchedSymbol := range watchedSymbols {
		waitGroup.Go(func() {
			symbolReports[index] = catchUp(executionContext, watchedSymbol, currentTime)
		})
	}
	waitGroup.Wait()

	return ContractSeriesIngestionReportDto{SymbolReports: symbolReports}, nil
}

// runForOne catches one registered contract up, watched or not.
func (seriesRounds contractSeriesRounds) runForOne(
	executionContext context.Context, symbol string, catchUp contractCatchUp,
) (ContractSeriesSymbolReportDto, error) {
	contractSymbol, symbolError := market.NewTradingSymbolDomain(strings.TrimSpace(symbol))
	if symbolError != nil {
		return ContractSeriesSymbolReportDto{}, fmt.Errorf(
			"%w: %w", tradingsymbol.ErrTradingSymbolNamed, symbolError)
	}

	registeredSymbol, isRegistered, findError := seriesRounds.contractTradingSymbols.FindBySymbol(
		executionContext, contractSymbol.Value())
	if findError != nil {
		return ContractSeriesSymbolReportDto{}, findError
	}
	if !isRegistered {
		return ContractSeriesSymbolReportDto{}, fmt.Errorf(
			"%w: %s", tradingsymbol.ErrTradingSymbolNotRegistered, contractSymbol.Value())
	}

	return catchUp(executionContext, registeredSymbol, seriesRounds.now()), nil
}
