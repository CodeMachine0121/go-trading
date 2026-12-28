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

// ContractIndicatorCalculationUseCase is the only entry point for running an already resolved script over contract
// bars; request rules are the spot calculation's, with a round-the-clock calendar.
type ContractIndicatorCalculationUseCase struct {
	summarizedSeriesReader       contractkcandle.ContractKCandleSummarizedSeriesReader
	alignmentRecordReader        contractAlignmentRecordReader
	contractIndicatorScriptProxy IContractIndicatorScriptProxy
	contractOrderFlowUseCase     *contractorderflow.ContractOrderFlowUseCase
	now                          func() time.Time
	roundTheClockMarket          market.MarketDomain
	maxCandleCount               int
}

func NewContractIndicatorCalculationUseCase(
	contractKCandleRepository contractkcandle.IContractKCandleRepository,
	contractKCandleSummaryDayRepository contractkcandle.IContractKCandleSummaryDayRepository,
	contractFundingRateSettlementRepository contractmarketdata.IContractFundingRateSettlementRepository,
	contractPositionStatisticRepository contractmarketdata.IContractPositionStatisticRepository,
	contractIndicatorScriptProxy IContractIndicatorScriptProxy,
	contractOrderFlowUseCase *contractorderflow.ContractOrderFlowUseCase,
	now func() time.Time,
	marketCatalogDomain market.MarketCatalogDomain,
	maxCandleCount int,
	summaryFlight *kcandle.KCandleSummaryFlight[contractkcandle.ContractKCandleSummaryDay],
) *ContractIndicatorCalculationUseCase {
	return &ContractIndicatorCalculationUseCase{
		summarizedSeriesReader: contractkcandle.NewContractKCandleSummarizedSeriesReader(
			contractKCandleRepository, contractKCandleSummaryDayRepository, summaryFlight),
		alignmentRecordReader: newContractAlignmentRecordReader(
			contractFundingRateSettlementRepository, contractPositionStatisticRepository),
		contractIndicatorScriptProxy: contractIndicatorScriptProxy,
		contractOrderFlowUseCase:     contractOrderFlowUseCase,
		now:                          now,
		roundTheClockMarket:          marketCatalogDomain.MarketOf(string(market.MarketCrypto)),
		maxCandleCount:               maxCandleCount,
	}
}

// Calculate runs the script over the requested number of finished contract bars, reading stored summaries where they
// exist and the funding and positioning it needs at once; nothing is fetched to fill gaps, except order flow, which is
// never stored.
func (u *ContractIndicatorCalculationUseCase) Calculate(
	ctx context.Context, requestDto IndicatorCalculationRequestDto,
) (IndicatorCalculationResultDto, error) {
	now := u.now()
	calculationDomain, err := NewIndicatorCalculationDomain(
		requestDto,
		u.roundTheClockMarket,
		u.maxCandleCount,
		now,
	)
	if err != nil {
		return IndicatorCalculationResultDto{}, err
	}

	sourceContractKCandles, err := u.summarizedSeriesReader.
		ReadLatestBuckets(ctx, calculationDomain.SourceReach(), now)
	if err != nil {
		return IndicatorCalculationResultDto{}, err
	}

	alignmentDomain, err := calculationDomain.SelectContractInput(sourceContractKCandles)
	if err != nil {
		return IndicatorCalculationResultDto{}, err
	}

	settlements, statistics, err := u.alignmentRecordReader.read(
		ctx, alignmentDomain)
	if err != nil {
		return IndicatorCalculationResultDto{}, err
	}

	orderFlowReach, err := alignmentDomain.DeclaredOrderFlowReach(calculationDomain.Parameters())
	if err != nil {
		return IndicatorCalculationResultDto{}, err
	}

	contractKCandleVos, err := u.contractOrderFlowUseCase.AttachFootprints(
		ctx, orderFlowReach, alignmentDomain.Aligning(settlements, statistics),
		requestDto.OrderFlowPreparationAllowance)
	if err != nil {
		return IndicatorCalculationResultDto{}, err
	}

	indicatorValues, err := u.contractIndicatorScriptProxy.Execute(
		ctx, requestDto.Script, calculationDomain.ResultType(), contractKCandleVos,
		calculationDomain.Parameters())
	if err != nil {
		return IndicatorCalculationResultDto{}, err
	}

	return calculationDomain.ToResultDto(alignmentDomain.OpenTimes(), indicatorValues), nil
}
