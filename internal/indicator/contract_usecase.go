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

// ContractIndicatorCalculationUseCase is the only entry point for running an already resolved script over contract bars; request rules are the spot calculation's, with a round-the-clock calendar.
type ContractIndicatorCalculationUseCase struct {
	summarizedSeriesReader       contractkcandle.KCandleContractSummarizedSeriesReader
	alignmentRecordReader        contractAlignmentRecordReader
	contractIndicatorScriptProxy IContractIndicatorScriptProxy
	contractOrderFlowUseCase     *contractorderflow.ContractOrderFlowUseCase
	now                          func() time.Time
	roundTheClockMarket          market.MarketDomain
	maxCandleCount               int
}

func NewContractIndicatorCalculationUseCase(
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
) *ContractIndicatorCalculationUseCase {
	return &ContractIndicatorCalculationUseCase{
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
func (contractIndicatorCalculationUseCase *ContractIndicatorCalculationUseCase) CalculateContractIndicator(
	executionContext context.Context, requestDto IndicatorCalculationRequestDto,
) (IndicatorCalculationResultDto, error) {
	now := contractIndicatorCalculationUseCase.now()
	calculationDomain, validationError := NewIndicatorCalculationDomain(
		requestDto,
		contractIndicatorCalculationUseCase.roundTheClockMarket,
		contractIndicatorCalculationUseCase.maxCandleCount,
		now,
	)
	if validationError != nil {
		return IndicatorCalculationResultDto{}, validationError
	}

	sourceKCandleContracts, findCandlesError := contractIndicatorCalculationUseCase.summarizedSeriesReader.
		ReadLatestBuckets(executionContext, calculationDomain.SourceReach(), now)
	if findCandlesError != nil {
		return IndicatorCalculationResultDto{}, findCandlesError
	}

	alignmentDomain, selectionError := calculationDomain.SelectContractInput(sourceKCandleContracts)
	if selectionError != nil {
		return IndicatorCalculationResultDto{}, selectionError
	}

	settlements, statistics, readingError := contractIndicatorCalculationUseCase.alignmentRecordReader.read(
		executionContext, alignmentDomain)
	if readingError != nil {
		return IndicatorCalculationResultDto{}, readingError
	}

	orderFlowReach, reachError := alignmentDomain.DeclaredOrderFlowReach(calculationDomain.Parameters())
	if reachError != nil {
		return IndicatorCalculationResultDto{}, reachError
	}

	contractKCandleVos, attachError := contractIndicatorCalculationUseCase.contractOrderFlowUseCase.AttachFootprints(
		executionContext, orderFlowReach, alignmentDomain.Aligning(settlements, statistics),
		requestDto.OrderFlowPreparationAllowance)
	if attachError != nil {
		return IndicatorCalculationResultDto{}, attachError
	}

	indicatorValues, executionError := contractIndicatorCalculationUseCase.contractIndicatorScriptProxy.Execute(
		executionContext, requestDto.Script, calculationDomain.ResultType(), contractKCandleVos,
		calculationDomain.Parameters())
	if executionError != nil {
		return IndicatorCalculationResultDto{}, executionError
	}

	return calculationDomain.ToResultDto(alignmentDomain.OpenTimes(), indicatorValues), nil
}
