package service

import (
	"context"
	"fmt"

	domaininterface "github.com/CodeMachine0121/go-trading/internal/domain/interface"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// BacktestPortfolioService replays one request over several symbols, one after another, and reports them as one.
type BacktestPortfolioService struct {
	backtestService         *BacktestService
	tradingSymbolRepository tradingsymbol.ITradingSymbolRepository
	marketCatalogDomain     market.MarketCatalogDomain
}

func NewBacktestPortfolioService(
	backtestService *BacktestService,
	tradingSymbolRepository tradingsymbol.ITradingSymbolRepository,
	marketCatalogDomain market.MarketCatalogDomain,
) *BacktestPortfolioService {
	return &BacktestPortfolioService{
		backtestService:         backtestService,
		tradingSymbolRepository: tradingSymbolRepository,
		marketCatalogDomain:     marketCatalogDomain,
	}
}

// ValidatePortfolioBacktest judges every symbol's share exactly as a replay would before reading any candle, so nothing invalid is ever queued.
func (portfolioService *BacktestPortfolioService) ValidatePortfolioBacktest(
	executionContext context.Context, request dto.BacktestRunRequestDto,
) error {
	portfolio, portfolioError := domains.NewBacktestPortfolioDomain(request)
	if portfolioError != nil {
		return portfolioError
	}

	markets := make([]market.MarketDomain, 0, len(portfolio.Symbols()))
	for symbolIndex, symbol := range portfolio.Symbols() {
		sleeveRequest := portfolio.SleeveRequest(symbolIndex)
		if sleeveRequest.SpotScript != nil {
			if validationError := portfolioService.backtestService.ValidateBacktest(
				*sleeveRequest.SpotScript); validationError != nil {
				return validationError
			}
		}
		if sleeveRequest.SpotTradingStrategy != nil {
			if validationError := portfolioService.backtestService.ValidateTradingStrategyBacktest(
				*sleeveRequest.SpotTradingStrategy); validationError != nil {
				return validationError
			}
		}

		registeredSymbol, _, findSymbolError := portfolioService.tradingSymbolRepository.FindBySymbol(
			executionContext, symbol)
		if findSymbolError != nil {
			return findSymbolError
		}
		markets = append(markets, portfolioService.marketCatalogDomain.MarketOf(registeredSymbol.Market))
	}

	return portfolio.RequireOneMarket(markets)
}

// RunPortfolioBacktest gives up on the first symbol that cannot be replayed, naming it, since a portfolio missing one is a different portfolio.
func (portfolioService *BacktestPortfolioService) RunPortfolioBacktest(
	executionContext context.Context,
	requestDto dto.BacktestPortfolioRequestDto,
	progress domaininterface.IReplayProgressSink,
) (dto.BacktestResultDto, error) {
	allowance := domains.NewReplayAllowanceDomain(requestDto.TimeAllowance)
	portfolioContext, stopReplaying := allowance.Bound(executionContext)
	defer stopReplaying()

	portfolio, portfolioError := domains.NewBacktestPortfolioDomain(requestDto.Request)
	if portfolioError != nil {
		return dto.BacktestResultDto{}, portfolioError
	}

	symbols := portfolio.Symbols()
	sleeves := make([]domains.BacktestSleeveDomain, 0, len(symbols))
	for symbolIndex, symbol := range symbols {
		sleeveRequest := portfolio.SleeveRequest(symbolIndex)
		sleeveProgress := newSweepProgressSink(progress, symbolIndex, len(symbols))
		var sleeve domains.BacktestSleeveDomain
		var sleeveError error
		if sleeveRequest.SpotScript != nil {
			sleeve, sleeveError = portfolioService.backtestService.RunBacktestSleeve(
				portfolioContext, *sleeveRequest.SpotScript, sleeveProgress)
		} else {
			sleeve, sleeveError = portfolioService.backtestService.RunTradingStrategyBacktestSleeve(
				portfolioContext, *sleeveRequest.SpotTradingStrategy, sleeveProgress)
		}
		if sleeveError != nil {
			return dto.BacktestResultDto{}, allowance.RefusalFor(
				portfolioContext, fmt.Errorf("投資組合裡的 %s 重演不了：%w", symbol, sleeveError))
		}
		sleeves = append(sleeves, sleeve)
	}

	return portfolio.Combined(sleeves), nil
}
