package contractmarketdata

import (
	"context"
	"fmt"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// ContractFundingRateUseCase keeps every watched contract's funding settlements complete via one catch-up path (after
// the last held settlement, or from the first) used by every trigger.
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
func (u *ContractFundingRateUseCase) RunRound(
	ctx context.Context,
) (ContractSeriesIngestionReportDto, error) {
	return u.seriesRounds.runForWatched(ctx, u.catchUpSymbol)
}

// RunRoundFor catches one contract up on demand, e.g. when it joins the watchlist.
func (u *ContractFundingRateUseCase) RunRoundFor(
	ctx context.Context, symbol string,
) (ContractSeriesSymbolReportDto, error) {
	return u.seriesRounds.runForOne(
		ctx, symbol, u.catchUpSymbol)
}

// ListSettlementsInRange returns one contract's settlements in range, earliest first; a range over the maximum is
// refused rather than truncated.
func (u *ContractFundingRateUseCase) ListSettlementsInRange(
	ctx context.Context, queryDto kcandle.KCandleQueryDto,
) ([]ContractFundingRateSettlementDto, error) {
	queryDomain, err := kcandle.NewKCandleQueryDomain(queryDto)
	if err != nil {
		// Re-badge the query model's K candle sentinel error as this path's own.
		return nil, fmt.Errorf("%w: %w",
			ErrContractFundingRateSettlementValidation, err)
	}

	// Fetch one more than the maximum so "too many" shows without a separate count.
	settlements, err := u.settlementRepository.ListInRange(
		ctx, queryDomain, u.queryMaxResults+1)
	if err != nil {
		return nil, err
	}

	if len(settlements) > u.queryMaxResults {
		return nil, fmt.Errorf("%w: 時間區間過大，請縮小區間（單次最多 %d 筆）",
			ErrContractFundingRateSettlementValidation, u.queryMaxResults)
	}

	settlementDtos := make([]ContractFundingRateSettlementDto, 0, len(settlements))
	for _, settlement := range settlements {
		settlementDtos = append(settlementDtos, settlement.ToDto())
	}

	return settlementDtos, nil
}

// catchUpSymbol brings one contract up to date; venue or storage errors end its turn, while a rule-breaking settlement
// only skips itself.
func (u *ContractFundingRateUseCase) catchUpSymbol(
	ctx context.Context,
	contractSymbol tradingsymbol.ContractTradingSymbol,
	currentTime time.Time,
) ContractSeriesSymbolReportDto {
	symbolReport := NewContractSeriesSymbolReportDomain(contractSymbol.Symbol)

	latestSettlement, hasLatest, err := u.settlementRepository.
		FindLatest(ctx, contractSymbol.Symbol)
	if err != nil {
		symbolReport.NoteFetchFailure(err.Error())

		return symbolReport.ToDto()
	}

	// A zero moment tells the proxy to start from the contract's first settlement.
	after := time.Time{}
	if hasLatest {
		after = latestSettlement.SettlementTime
	}

	reportedSettlements, err := u.fundingRateProxy.
		FetchFundingRateSettlements(ctx, contractSymbol.Symbol, after)
	if err != nil {
		symbolReport.NoteFetchFailure(err.Error())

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

	storedCount, err := u.settlementRepository.SaveAllIfAbsent(
		ctx, judgedSettlements)
	if err != nil {
		symbolReport.NoteFetchFailure(err.Error())

		return symbolReport.ToDto()
	}
	symbolReport.NoteStored(storedCount)

	return symbolReport.ToDto()
}
