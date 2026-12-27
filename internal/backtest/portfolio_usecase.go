package backtest

import (
	"context"
	"fmt"

	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/market"
)

// BacktestPortfolioUseCase replays one request over several symbols, one after another, and reports them as one.
type BacktestPortfolioUseCase struct {
	backtestUseCase     *BacktestUseCase
	tradingSymbolReader ITradingSymbolReader
	marketCatalogDomain market.MarketCatalogDomain
}

func NewBacktestPortfolioUseCase(
	backtestUseCase *BacktestUseCase,
	tradingSymbolReader ITradingSymbolReader,
	marketCatalogDomain market.MarketCatalogDomain,
) *BacktestPortfolioUseCase {
	return &BacktestPortfolioUseCase{
		backtestUseCase:     backtestUseCase,
		tradingSymbolReader: tradingSymbolReader,
		marketCatalogDomain: marketCatalogDomain,
	}
}

// ValidatePortfolioBacktest judges every symbol's share exactly as a replay would before reading any candle, so nothing invalid is ever queued.
func (portfolioUseCase *BacktestPortfolioUseCase) ValidatePortfolioBacktest(
	executionContext context.Context, request BacktestRunRequestDto,
) error {
	portfolio, portfolioError := NewBacktestPortfolioDomain(request)
	if portfolioError != nil {
		return portfolioError
	}

	markets := make([]market.MarketDomain, 0, len(portfolio.Symbols()))
	for symbolIndex, symbol := range portfolio.Symbols() {
		if validationError := portfolioUseCase.backtestUseCase.ValidateBacktestSleeve(
			portfolio.SleeveRequest(symbolIndex)); validationError != nil {
			return validationError
		}

		registeredSymbol, _, findSymbolError := portfolioUseCase.tradingSymbolReader.FindBySymbol(
			executionContext, symbol)
		if findSymbolError != nil {
			return findSymbolError
		}
		markets = append(markets, portfolioUseCase.marketCatalogDomain.MarketOf(registeredSymbol.Market))
	}

	return portfolio.RequireOneMarket(markets)
}

// RunPortfolioBacktest gives up on the first symbol that cannot be replayed, naming it, since a portfolio missing one is a different portfolio.
func (portfolioUseCase *BacktestPortfolioUseCase) RunPortfolioBacktest(
	executionContext context.Context,
	requestDto BacktestPortfolioRequestDto,
	progress indicator.IReplayProgressSink,
) (BacktestResultDto, error) {
	allowance := NewReplayAllowanceDomain(requestDto.TimeAllowance)
	portfolioContext, stopReplaying := allowance.Bound(executionContext)
	defer stopReplaying()

	portfolio, portfolioError := NewBacktestPortfolioDomain(requestDto.Request)
	if portfolioError != nil {
		return BacktestResultDto{}, portfolioError
	}

	symbols := portfolio.Symbols()
	sleeves := make([]BacktestSleeveDomain, 0, len(symbols))
	for symbolIndex, symbol := range symbols {
		sleeve, sleeveError := portfolioUseCase.backtestUseCase.RunBacktestSleeve(portfolioContext,
			portfolio.SleeveRequest(symbolIndex), newSweepProgressSink(progress, symbolIndex, len(symbols)))
		if sleeveError != nil {
			return BacktestResultDto{}, allowance.RefusalFor(
				portfolioContext, fmt.Errorf("投資組合裡的 %s 重演不了：%w", symbol, sleeveError))
		}
		sleeves = append(sleeves, sleeve)
	}

	return portfolio.Combined(sleeves), nil
}
