package kcandlesummary

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
)

// recentSummaryWindow is how far back each round looks: the last two finished days, so yesterday is summarized again after late corrections to its final minutes voided it.
const recentSummaryWindow = 48 * time.Hour

// KCandleSummaryService fills watched symbols' recently finished days ahead of viewers; older gaps are filled when someone looks at them.
type KCandleSummaryService struct {
	summarizedSeriesReader             kcandle.KCandleSummarizedSeriesReader
	contractSummarizedSeriesReader     contractkcandle.KCandleContractSummarizedSeriesReader
	watchedTradingSymbolLister         IWatchedTradingSymbolLister
	watchedContractTradingSymbolLister IWatchedContractTradingSymbolLister
	now                                func() time.Time
	marketCatalogDomain                market.MarketCatalogDomain
}

func NewKCandleSummaryService(
	kCandleRepository kcandle.IKCandleRepository,
	kCandleSummaryDayRepository kcandle.IKCandleSummaryDayRepository,
	kCandleContractRepository contractkcandle.IKCandleContractRepository,
	kCandleContractSummaryDayRepository contractkcandle.IKCandleContractSummaryDayRepository,
	watchedTradingSymbolLister IWatchedTradingSymbolLister,
	watchedContractTradingSymbolLister IWatchedContractTradingSymbolLister,
	now func() time.Time,
	marketCatalogDomain market.MarketCatalogDomain,
	spotSummaryFlight *kcandle.KCandleSummaryFlight[kcandle.KCandleSummaryDay],
	contractSummaryFlight *kcandle.KCandleSummaryFlight[contractkcandle.KCandleContractSummaryDay],
) *KCandleSummaryService {
	return &KCandleSummaryService{
		summarizedSeriesReader: kcandle.NewKCandleSummarizedSeriesReader(
			kCandleRepository, kCandleSummaryDayRepository, spotSummaryFlight),
		contractSummarizedSeriesReader: contractkcandle.NewKCandleContractSummarizedSeriesReader(
			kCandleContractRepository, kCandleContractSummaryDayRepository, contractSummaryFlight),
		watchedTradingSymbolLister:         watchedTradingSymbolLister,
		watchedContractTradingSymbolLister: watchedContractTradingSymbolLister,
		now:                                now,
		marketCatalogDomain:                marketCatalogDomain,
	}
}

// SummarizeRecentDays keeps going past a symbol that fails, so one unreadable symbol does not starve the rest, and reports every failure together.
func (kCandleSummaryService *KCandleSummaryService) SummarizeRecentDays(executionContext context.Context) error {
	todayStart := kCandleSummaryService.now().UTC().Truncate(kcandle.KCandleSummaryDayLength)
	recentDays := kcandle.KCandleSeriesQueryDto{
		StartTime: todayStart.Add(-recentSummaryWindow),
		EndTime:   todayStart,
		Interval:  string(market.AggregationIntervalOneDay),
	}
	recentDayCount := int(recentSummaryWindow/kcandle.KCandleSummaryDayLength) + 1

	watchedSymbols, findError := kCandleSummaryService.watchedTradingSymbolLister.FindWatched(executionContext)
	if findError != nil {
		return findError
	}
	watchedContracts, findContractsError := kCandleSummaryService.watchedContractTradingSymbolLister.
		FindWatched(executionContext)
	if findContractsError != nil {
		return findContractsError
	}

	symbolErrors := make([]error, 0)
	for _, watchedSymbol := range watchedSymbols {
		recentDays.Symbol = watchedSymbol.Symbol
		seriesQueryDomain, summarizeError := kcandle.NewKCandleSeriesQueryDomain(recentDays,
			kCandleSummaryService.marketCatalogDomain.MarketOf(watchedSymbol.Market), recentDayCount)
		if summarizeError == nil {
			_, summarizeError = kCandleSummaryService.summarizedSeriesReader.Summaries(executionContext,
				kcandle.NewKCandleSummaryPlanDomain(seriesQueryDomain, todayStart))
		}
		if summarizeError != nil {
			symbolErrors = append(symbolErrors, fmt.Errorf("summarize %s: %w", watchedSymbol.Symbol, summarizeError))
		}
	}
	for _, watchedContract := range watchedContracts {
		recentDays.Symbol = watchedContract.Symbol
		seriesQueryDomain, summarizeError := kcandle.NewKCandleSeriesQueryDomain(recentDays,
			kCandleSummaryService.marketCatalogDomain.MarketOf(string(market.MarketCrypto)), recentDayCount)
		if summarizeError == nil {
			_, summarizeError = kCandleSummaryService.contractSummarizedSeriesReader.Summaries(executionContext,
				kcandle.NewKCandleSummaryPlanDomain(seriesQueryDomain, todayStart))
		}
		if summarizeError != nil {
			symbolErrors = append(symbolErrors,
				fmt.Errorf("summarize contract %s: %w", watchedContract.Symbol, summarizeError))
		}
	}

	return errors.Join(symbolErrors...)
}

type KCandleSummaryApplication struct {
	kCandleSummaryService *KCandleSummaryService
}

func NewKCandleSummaryApplication(kCandleSummaryService *KCandleSummaryService) *KCandleSummaryApplication {
	return &KCandleSummaryApplication{kCandleSummaryService: kCandleSummaryService}
}

func (kCandleSummaryApplication *KCandleSummaryApplication) RunRound(executionContext context.Context) error {
	return kCandleSummaryApplication.kCandleSummaryService.SummarizeRecentDays(executionContext)
}
