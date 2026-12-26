package service

import (
	"context"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/contractorderflow"
	domaininterface "github.com/CodeMachine0121/go-trading/internal/domain/interface"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
)

// ContractIndicatorCalculationService is the application layer's only entry point for running indicator scripts over contract bars; request rules are the spot calculation's, with a round-the-clock calendar.
type ContractIndicatorCalculationService struct {
	summarizedSeriesReader                  contractkcandle.KCandleContractSummarizedSeriesReader
	contractFundingRateSettlementRepository contractmarketdata.IContractFundingRateSettlementRepository
	contractPositionStatisticRepository     contractmarketdata.IContractPositionStatisticRepository
	contractIndicatorScriptProxy            domaininterface.IContractIndicatorScriptProxy
	contractOrderFlowService                *contractorderflow.ContractOrderFlowService
	clockProxy                              domaininterface.IClockProxy
	roundTheClockMarket                     market.MarketDomain
	maxCandleCount                          int
}

func NewContractIndicatorCalculationService(
	kCandleContractRepository contractkcandle.IKCandleContractRepository,
	kCandleContractSummaryDayRepository contractkcandle.IKCandleContractSummaryDayRepository,
	contractFundingRateSettlementRepository contractmarketdata.IContractFundingRateSettlementRepository,
	contractPositionStatisticRepository contractmarketdata.IContractPositionStatisticRepository,
	contractIndicatorScriptProxy domaininterface.IContractIndicatorScriptProxy,
	contractOrderFlowService *contractorderflow.ContractOrderFlowService,
	clockProxy domaininterface.IClockProxy,
	marketCatalogDomain market.MarketCatalogDomain,
	maxCandleCount int,
	summaryFlight *kcandle.KCandleSummaryFlight[contractkcandle.KCandleContractSummaryDay],
) *ContractIndicatorCalculationService {
	return &ContractIndicatorCalculationService{
		summarizedSeriesReader: contractkcandle.NewKCandleContractSummarizedSeriesReader(
			kCandleContractRepository, kCandleContractSummaryDayRepository, summaryFlight),
		contractFundingRateSettlementRepository: contractFundingRateSettlementRepository,
		contractPositionStatisticRepository:     contractPositionStatisticRepository,
		contractIndicatorScriptProxy:            contractIndicatorScriptProxy,
		contractOrderFlowService:                contractOrderFlowService,
		clockProxy:                              clockProxy,
		roundTheClockMarket:                     marketCatalogDomain.MarketOf(string(market.MarketCrypto)),
		maxCandleCount:                          maxCandleCount,
	}
}

// CalculateContractIndicator runs the script over the requested number of finished contract bars, reading stored summaries where they exist and the funding and positioning it needs at once; nothing is fetched to fill gaps, except order flow, which is never stored.
func (contractIndicatorCalculationService *ContractIndicatorCalculationService) CalculateContractIndicator(
	executionContext context.Context, requestDto dto.IndicatorCalculationRequestDto,
) (dto.IndicatorCalculationResultDto, error) {
	now := contractIndicatorCalculationService.clockProxy.Now()
	calculationDomain, validationError := domains.NewIndicatorCalculationDomain(
		requestDto,
		contractIndicatorCalculationService.roundTheClockMarket,
		contractIndicatorCalculationService.maxCandleCount,
		now,
	)
	if validationError != nil {
		return dto.IndicatorCalculationResultDto{}, validationError
	}

	sourceKCandleContracts, findCandlesError := contractIndicatorCalculationService.summarizedSeriesReader.
		ReadLatestBuckets(executionContext, calculationDomain.SourceReach(), now)
	if findCandlesError != nil {
		return dto.IndicatorCalculationResultDto{}, findCandlesError
	}

	alignmentDomain, selectionError := calculationDomain.SelectContractInput(sourceKCandleContracts)
	if selectionError != nil {
		return dto.IndicatorCalculationResultDto{}, selectionError
	}

	settlements := make([]contractmarketdata.ContractFundingRateSettlement, 0)
	leadInSettlement := contractmarketdata.ContractFundingRateSettlement{}
	hasLeadIn := false
	statistics := make([]contractmarketdata.ContractPositionStatistic, 0)
	reading, readingContext := errgroup.WithContext(executionContext)
	reading.Go(func() error {
		foundSettlements, findSettlementsError := contractIndicatorCalculationService.
			contractFundingRateSettlementRepository.
			FindInRange(readingContext, alignmentDomain.SettlementQuery(), alignmentDomain.SettlementReadLimit())
		settlements = foundSettlements

		return findSettlementsError
	})
	reading.Go(func() error {
		foundLeadIn, foundHasLeadIn, findLeadInError := contractIndicatorCalculationService.
			contractFundingRateSettlementRepository.
			FindLatestBefore(readingContext, calculationDomain.Symbol(), alignmentDomain.SettlementLeadInCutoff())
		leadInSettlement, hasLeadIn = foundLeadIn, foundHasLeadIn

		return findLeadInError
	})
	reading.Go(func() error {
		statisticTimes, findTimesError := contractIndicatorCalculationService.contractPositionStatisticRepository.
			FindStatisticTimesInRange(readingContext, alignmentDomain.StatisticQuery(), alignmentDomain.StatisticReadLimit())
		if findTimesError != nil {
			return findTimesError
		}

		foundStatistics, findStatisticsError := contractIndicatorCalculationService.contractPositionStatisticRepository.
			FindAtTimes(readingContext, calculationDomain.Symbol(), alignmentDomain.StatisticTimesInUse(statisticTimes))
		statistics = foundStatistics

		return findStatisticsError
	})
	if readingError := reading.Wait(); readingError != nil {
		return dto.IndicatorCalculationResultDto{}, readingError
	}
	if hasLeadIn {
		settlements = append(settlements, leadInSettlement)
	}

	orderFlowReach, reachError := alignmentDomain.DeclaredOrderFlowReach(calculationDomain.Parameters())
	if reachError != nil {
		return dto.IndicatorCalculationResultDto{}, reachError
	}

	contractKCandleVos, attachError := contractIndicatorCalculationService.contractOrderFlowService.AttachFootprints(
		executionContext, orderFlowReach, alignmentDomain.Aligning(settlements, statistics),
		requestDto.OrderFlowPreparationAllowance)
	if attachError != nil {
		return dto.IndicatorCalculationResultDto{}, attachError
	}

	indicatorValues, executionError := contractIndicatorCalculationService.contractIndicatorScriptProxy.Execute(
		executionContext, requestDto.Script, calculationDomain.ResultType(), contractKCandleVos,
		calculationDomain.Parameters())
	if executionError != nil {
		return dto.IndicatorCalculationResultDto{}, executionError
	}

	// Bar open times in script order, so callers can align list values.
	openTimes := make([]time.Time, 0, len(contractKCandleVos))
	for _, contractKCandleVo := range contractKCandleVos {
		openTimes = append(openTimes, time.Unix(contractKCandleVo.OpenTimeUnixSeconds, 0).UTC())
	}

	return calculationDomain.ToResultDto(openTimes, indicatorValues), nil
}
