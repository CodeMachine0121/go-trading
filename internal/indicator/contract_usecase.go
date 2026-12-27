package indicator

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/contractorderflow"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
)

// ContractIndicatorCalculationService is the application layer's only entry point for running indicator scripts over contract bars; request rules are the spot calculation's, with a round-the-clock calendar.
type ContractIndicatorCalculationService struct {
	summarizedSeriesReader       contractkcandle.KCandleContractSummarizedSeriesReader
	alignmentRecordReader        contractAlignmentRecordReader
	contractIndicatorScriptProxy IContractIndicatorScriptProxy
	contractOrderFlowUseCase     *contractorderflow.ContractOrderFlowUseCase
	now                          func() time.Time
	roundTheClockMarket          market.MarketDomain
	maxCandleCount               int
}

func NewContractIndicatorCalculationService(
	kCandleContractRepository contractkcandle.IKCandleContractRepository,
	kCandleContractSummaryDayRepository contractkcandle.IKCandleContractSummaryDayRepository,
	contractFundingRateSettlementRepository contractmarketdata.IContractFundingRateSettlementRepository,
	contractPositionStatisticRepository contractmarketdata.IContractPositionStatisticRepository,
	contractIndicatorScriptProxy IContractIndicatorScriptProxy,
	contractOrderFlowUseCase *contractorderflow.ContractOrderFlowUseCase,
	now func() time.Time,
	marketCatalogDomain market.MarketCatalogDomain,
	maxCandleCount int,
	summaryFlight *kcandle.KCandleSummaryFlight[contractkcandle.KCandleContractSummaryDay],
) *ContractIndicatorCalculationService {
	return &ContractIndicatorCalculationService{
		summarizedSeriesReader: contractkcandle.NewKCandleContractSummarizedSeriesReader(
			kCandleContractRepository, kCandleContractSummaryDayRepository, summaryFlight),
		alignmentRecordReader: newContractAlignmentRecordReader(
			contractFundingRateSettlementRepository, contractPositionStatisticRepository),
		contractIndicatorScriptProxy: contractIndicatorScriptProxy,
		contractOrderFlowUseCase:     contractOrderFlowUseCase,
		now:                          now,
		roundTheClockMarket:          marketCatalogDomain.MarketOf(string(market.MarketCrypto)),
		maxCandleCount:               maxCandleCount,
	}
}

// CalculateContractIndicator runs the script over the requested number of finished contract bars, reading stored summaries where they exist and the funding and positioning it needs at once; nothing is fetched to fill gaps, except order flow, which is never stored.
func (contractIndicatorCalculationService *ContractIndicatorCalculationService) CalculateContractIndicator(
	executionContext context.Context, requestDto IndicatorCalculationRequestDto,
) (IndicatorCalculationResultDto, error) {
	now := contractIndicatorCalculationService.now()
	calculationDomain, validationError := NewIndicatorCalculationDomain(
		requestDto,
		contractIndicatorCalculationService.roundTheClockMarket,
		contractIndicatorCalculationService.maxCandleCount,
		now,
	)
	if validationError != nil {
		return IndicatorCalculationResultDto{}, validationError
	}

	sourceKCandleContracts, findCandlesError := contractIndicatorCalculationService.summarizedSeriesReader.
		ReadLatestBuckets(executionContext, calculationDomain.SourceReach(), now)
	if findCandlesError != nil {
		return IndicatorCalculationResultDto{}, findCandlesError
	}

	alignmentDomain, selectionError := calculationDomain.SelectContractInput(sourceKCandleContracts)
	if selectionError != nil {
		return IndicatorCalculationResultDto{}, selectionError
	}

	settlements, statistics, readingError := contractIndicatorCalculationService.alignmentRecordReader.read(
		executionContext, alignmentDomain)
	if readingError != nil {
		return IndicatorCalculationResultDto{}, readingError
	}

	orderFlowReach, reachError := alignmentDomain.DeclaredOrderFlowReach(calculationDomain.Parameters())
	if reachError != nil {
		return IndicatorCalculationResultDto{}, reachError
	}

	contractKCandleVos, attachError := contractIndicatorCalculationService.contractOrderFlowUseCase.AttachFootprints(
		executionContext, orderFlowReach, alignmentDomain.Aligning(settlements, statistics),
		requestDto.OrderFlowPreparationAllowance)
	if attachError != nil {
		return IndicatorCalculationResultDto{}, attachError
	}

	indicatorValues, executionError := contractIndicatorCalculationService.contractIndicatorScriptProxy.Execute(
		executionContext, requestDto.Script, calculationDomain.ResultType(), contractKCandleVos,
		calculationDomain.Parameters())
	if executionError != nil {
		return IndicatorCalculationResultDto{}, executionError
	}

	return calculationDomain.ToResultDto(alignmentDomain.OpenTimes(), indicatorValues), nil
}
