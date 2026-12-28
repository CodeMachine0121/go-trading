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
	ctx context.Context, contractSymbol tradingsymbol.ContractTradingSymbol, currentTime time.Time,
) ContractSeriesSymbolReportDto

// contractSeriesRounds decides which contracts a series is caught up for; how one is caught up is the series' own.
type contractSeriesRounds struct {
	contractTradingSymbols IContractTradingSymbolReader
	now                    func() time.Time
}

// runForWatched catches every watched contract up at once, reporting per-contract failures instead of returning an
// error.
func (c contractSeriesRounds) runForWatched(
	ctx context.Context, catchUp contractCatchUp,
) (ContractSeriesIngestionReportDto, error) {
	currentTime := c.now()

	watchedSymbols, err := c.contractTradingSymbols.ListWatched(ctx)
	if err != nil {
		return ContractSeriesIngestionReportDto{}, err
	}

	symbolReports := make([]ContractSeriesSymbolReportDto, len(watchedSymbols))

	// A plain WaitGroup, not errgroup, so one failing contract does not cancel the rest.
	var waitGroup sync.WaitGroup
	for index, watchedSymbol := range watchedSymbols {
		waitGroup.Go(func() {
			symbolReports[index] = catchUp(ctx, watchedSymbol, currentTime)
		})
	}
	waitGroup.Wait()

	return ContractSeriesIngestionReportDto{SymbolReports: symbolReports}, nil
}

// runForOne catches one registered contract up, watched or not.
func (c contractSeriesRounds) runForOne(
	ctx context.Context, symbol string, catchUp contractCatchUp,
) (ContractSeriesSymbolReportDto, error) {
	contractSymbol, err := market.NewTradingSymbolDomain(strings.TrimSpace(symbol))
	if err != nil {
		return ContractSeriesSymbolReportDto{}, fmt.Errorf(
			"%w: %w", tradingsymbol.ErrTradingSymbolNamed, err)
	}

	registeredSymbol, isRegistered, err := c.contractTradingSymbols.FindBySymbol(
		ctx, contractSymbol.Value())
	if err != nil {
		return ContractSeriesSymbolReportDto{}, err
	}
	if !isRegistered {
		return ContractSeriesSymbolReportDto{}, fmt.Errorf(
			"%w: %s", tradingsymbol.ErrTradingSymbolNotRegistered, contractSymbol.Value())
	}

	return catchUp(ctx, registeredSymbol, c.now()), nil
}
