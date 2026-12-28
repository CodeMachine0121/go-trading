package contractmarketdata

import (
	"context"
	"fmt"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// ContractFundingRateUseCase keeps every watched contract's funding settlements complete via one catch-up path (after the last held settlement, or from the first) used by every trigger.
type ContractFundingRateUseCase struct {
	settlementRepository IContractFundingRateSettlementRepository
	seriesRounds         contractSeriesRounds
	fundingRateProxy     IContractFundingRateProxy
	now                  func() time.Time
	queryMaxResults      int
}

func NewContractFundingRateUseCase(
	settlementRepository IContractFundingRateSettlementRepository,
	contractTradingSymbolRepository IContractTradingSymbolReader,
	fundingRateProxy IContractFundingRateProxy,
	now func() time.Time,
	queryMaxResults int,
) *ContractFundingRateUseCase {
	return &ContractFundingRateUseCase{
		settlementRepository: settlementRepository,
		seriesRounds:         contractSeriesRounds{contractTradingSymbols: contractTradingSymbolRepository, now: now},
		fundingRateProxy:     fundingRateProxy,
		now:                  now,
		queryMaxResults:      queryMaxResults,
	}
}

// RunRound catches every watched contract up, reporting per-contract failures instead of returning an error.
func (contractFundingRateUseCase *ContractFundingRateUseCase) RunRound(
	executionContext context.Context,
) (ContractSeriesIngestionReportDto, error) {
	return contractFundingRateUseCase.seriesRounds.runForWatched(executionContext, contractFundingRateUseCase.catchUpSymbol)
}

// RunRoundFor catches one contract up on demand, e.g. when it joins the watchlist.
func (contractFundingRateUseCase *ContractFundingRateUseCase) RunRoundFor(
	executionContext context.Context, symbol string,
) (ContractSeriesSymbolReportDto, error) {
	return contractFundingRateUseCase.seriesRounds.runForOne(
		executionContext, symbol, contractFundingRateUseCase.catchUpSymbol)
}

// ListSettlementsInRange returns one contract's settlements in range, earliest first; a range over the maximum is refused rather than truncated.
func (contractFundingRateUseCase *ContractFundingRateUseCase) ListSettlementsInRange(
	executionContext context.Context, queryDto kcandle.KCandleQueryDto,
) ([]ContractFundingRateSettlementDto, error) {
	queryDomain, validationError := kcandle.NewKCandleQueryDomain(queryDto)
	if validationError != nil {
		// Re-badge the query model's K candle sentinel error as this path's own.
		return nil, fmt.Errorf("%w: %w",
			ErrContractFundingRateSettlementValidation, validationError)
	}

	// Fetch one more than the maximum so "too many" shows without a separate count.
	settlements, findError := contractFundingRateUseCase.settlementRepository.ListInRange(
		executionContext, queryDomain, contractFundingRateUseCase.queryMaxResults+1)
	if findError != nil {
		return nil, findError
	}

	if len(settlements) > contractFundingRateUseCase.queryMaxResults {
		return nil, fmt.Errorf("%w: 時間區間過大，請縮小區間（單次最多 %d 筆）",
			ErrContractFundingRateSettlementValidation, contractFundingRateUseCase.queryMaxResults)
	}

	settlementDtos := make([]ContractFundingRateSettlementDto, 0, len(settlements))
	for _, settlement := range settlements {
		settlementDtos = append(settlementDtos, settlement.ToDto())
	}

	return settlementDtos, nil
}

// catchUpSymbol brings one contract up to date; venue or storage errors end its turn, while a rule-breaking settlement only skips itself.
func (contractFundingRateUseCase *ContractFundingRateUseCase) catchUpSymbol(
	executionContext context.Context,
	contractSymbol tradingsymbol.ContractTradingSymbol,
	currentTime time.Time,
) ContractSeriesSymbolReportDto {
	symbolReport := NewContractSeriesSymbolReportDomain(contractSymbol.Symbol)

	latestSettlement, hasLatest, findError := contractFundingRateUseCase.settlementRepository.
		FindLatest(executionContext, contractSymbol.Symbol)
	if findError != nil {
		symbolReport.NoteFetchFailure(findError.Error())

		return symbolReport.ToDto()
	}

	// A zero moment tells the proxy to start from the contract's first settlement.
	after := time.Time{}
	if hasLatest {
		after = latestSettlement.SettlementTime
	}

	reportedSettlements, fetchError := contractFundingRateUseCase.fundingRateProxy.
		FetchFundingRateSettlements(executionContext, contractSymbol.Symbol, after)
	if fetchError != nil {
		symbolReport.NoteFetchFailure(fetchError.Error())

		return symbolReport.ToDto()
	}

	judgedSettlements := make([]ContractFundingRateSettlement, 0, len(reportedSettlements))
	for _, reportedSettlement := range reportedSettlements {
		settlementDomain, validationError := NewContractFundingRateSettlementDomain(
			reportedSettlement, currentTime)
		if validationError != nil {
			symbolReport.NoteSkipped(reportedSettlement.SettlementTime, validationError.Error())
			continue
		}
		judgedSettlements = append(judgedSettlements, settlementDomain.ToEntity())
	}

	storedCount, saveError := contractFundingRateUseCase.settlementRepository.SaveAllIfAbsent(
		executionContext, judgedSettlements)
	if saveError != nil {
		symbolReport.NoteFetchFailure(saveError.Error())

		return symbolReport.ToDto()
	}
	symbolReport.NoteStored(storedCount)

	return symbolReport.ToDto()
}
