package contractmarketdata

import (
	"context"
	"fmt"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// ContractPositionStatisticUseCase records every watched contract's five-minute position statistics, since the venue keeps only thirty days; every trigger fetches from an hour before the last held statistic.
type ContractPositionStatisticUseCase struct {
	statisticRepository    IContractPositionStatisticRepository
	seriesRounds           contractSeriesRounds
	positionStatisticProxy IContractPositionStatisticProxy
	// positionStatisticArchiveProxy reads the venue's multi-year archive; only contract history syncs use it.
	positionStatisticArchiveProxy IContractPositionStatisticArchiveProxy
	now                           func() time.Time
	queryMaxResults               int
}

func NewContractPositionStatisticUseCase(
	statisticRepository IContractPositionStatisticRepository,
	contractTradingSymbolRepository IContractTradingSymbolReader,
	positionStatisticProxy IContractPositionStatisticProxy,
	positionStatisticArchiveProxy IContractPositionStatisticArchiveProxy,
	now func() time.Time,
	queryMaxResults int,
) *ContractPositionStatisticUseCase {
	return &ContractPositionStatisticUseCase{
		statisticRepository:           statisticRepository,
		seriesRounds:                  contractSeriesRounds{contractTradingSymbols: contractTradingSymbolRepository, now: now},
		positionStatisticProxy:        positionStatisticProxy,
		positionStatisticArchiveProxy: positionStatisticArchiveProxy,
		now:                           now,
		queryMaxResults:               queryMaxResults,
	}
}

// RunRound records new statistics for every watched contract, reporting per-contract failures instead of returning an error.
func (contractPositionStatisticUseCase *ContractPositionStatisticUseCase) RunRound(
	executionContext context.Context,
) (ContractSeriesIngestionReportDto, error) {
	return contractPositionStatisticUseCase.seriesRounds.runForWatched(executionContext, contractPositionStatisticUseCase.recordSymbol)
}

// RunRoundFor records new statistics for one contract, e.g. one that just joined the watchlist.
func (contractPositionStatisticUseCase *ContractPositionStatisticUseCase) RunRoundFor(
	executionContext context.Context, symbol string,
) (ContractSeriesSymbolReportDto, error) {
	return contractPositionStatisticUseCase.seriesRounds.runForOne(
		executionContext, symbol, contractPositionStatisticUseCase.recordSymbol)
}

// GetStatisticsInRange returns one contract's statistics in range, earliest first; a range over the maximum is refused rather than truncated.
func (contractPositionStatisticUseCase *ContractPositionStatisticUseCase) GetStatisticsInRange(
	executionContext context.Context, queryDto kcandle.KCandleQueryDto,
) ([]ContractPositionStatisticDto, error) {
	queryDomain, validationError := kcandle.NewKCandleQueryDomain(queryDto)
	if validationError != nil {
		return nil, fmt.Errorf("%w: %w", ErrContractPositionStatisticValidation, validationError)
	}

	statistics, findError := contractPositionStatisticUseCase.statisticRepository.FindInRange(
		executionContext, queryDomain, contractPositionStatisticUseCase.queryMaxResults+1)
	if findError != nil {
		return nil, findError
	}

	if len(statistics) > contractPositionStatisticUseCase.queryMaxResults {
		return nil, fmt.Errorf("%w: 時間區間過大，請縮小區間（單次最多 %d 筆）",
			ErrContractPositionStatisticValidation, contractPositionStatisticUseCase.queryMaxResults)
	}

	statisticDtos := make([]ContractPositionStatisticDto, 0, len(statistics))
	for _, statistic := range statistics {
		statisticDtos = append(statisticDtos, statistic.ToDto())
	}

	return statisticDtos, nil
}

// SyncHistory is the statistics half of a contract history sync: it walks the archive day by day, skipping complete days and missing files; an archive refusal is recorded rather than returned, and only internal failures are errors.
func (contractPositionStatisticUseCase *ContractPositionStatisticUseCase) SyncHistory(
	executionContext context.Context,
	symbol string,
	historyDomain ContractPositionStatisticHistoryDomain,
	recordProgress func(progress ContractPositionStatisticSyncProgressDto),
) error {
	currentTime := contractPositionStatisticUseCase.now()
	days := historyDomain.Days()
	symbolReport := NewContractSeriesSymbolReportDomain(symbol)
	progressAt := func(completedDays int) ContractPositionStatisticSyncProgressDto {
		report := symbolReport.ToDto()

		return ContractPositionStatisticSyncProgressDto{
			TotalDays:          len(days),
			CompletedDays:      completedDays,
			StoredCount:        report.StoredCount,
			SkippedCount:       report.SkippedCount,
			FetchFailureReason: report.FetchFailureReason,
		}
	}

	for dayIndex, day := range days {
		recordProgress(progressAt(dayIndex))

		heldCount, countError := contractPositionStatisticUseCase.statisticRepository.CountInRange(
			executionContext, symbol, day.FirstStatisticTime, day.LastStatisticTime)
		if countError != nil {
			return countError
		}
		if historyDomain.IsDayComplete(heldCount) {
			continue
		}

		archivedStatistics, found, fetchError := contractPositionStatisticUseCase.
			positionStatisticArchiveProxy.FetchDailyPositionStatistics(executionContext, symbol, day.Day)
		if fetchError != nil {
			// Abandon the remaining days: an archive that refused one will refuse the rest.
			symbolReport.NoteFetchFailure(fetchError.Error())
			recordProgress(progressAt(dayIndex))

			return nil
		}
		if !found {
			continue
		}

		judgedStatistics := make([]ContractPositionStatistic, 0, len(archivedStatistics))
		for _, archivedStatistic := range archivedStatistics {
			archiveDomain, validationError := NewContractPositionStatisticArchiveDomain(
				archivedStatistic, currentTime)
			if validationError != nil {
				symbolReport.NoteSkipped(archivedStatistic.StatisticTime, validationError.Error())
				continue
			}
			judgedStatistics = append(judgedStatistics, archiveDomain.ToEntity())
		}

		storedCount, saveError := contractPositionStatisticUseCase.statisticRepository.SaveAllIfAbsent(
			executionContext, judgedStatistics)
		if saveError != nil {
			return saveError
		}
		symbolReport.NoteStored(storedCount)
	}

	recordProgress(progressAt(len(days)))

	return nil
}

// recordSymbol brings one contract up to date; venue or storage errors end its turn, while a rule-breaking statistic only skips itself and is retried by the next round's one-hour overlap.
func (contractPositionStatisticUseCase *ContractPositionStatisticUseCase) recordSymbol(
	executionContext context.Context,
	contractSymbol tradingsymbol.ContractTradingSymbol,
	currentTime time.Time,
) ContractSeriesSymbolReportDto {
	symbolReport := NewContractSeriesSymbolReportDomain(contractSymbol.Symbol)

	latestStatistic, hasLatest, findError := contractPositionStatisticUseCase.statisticRepository.
		FindLatest(executionContext, contractSymbol.Symbol)
	if findError != nil {
		symbolReport.NoteFetchFailure(findError.Error())

		return symbolReport.ToDto()
	}

	window := NewContractPositionStatisticWindowDomain(
		currentTime, latestStatistic.StatisticTime, hasLatest)
	if window.IsEmpty() {
		return symbolReport.ToDto()
	}

	reportedStatistics, fetchError := contractPositionStatisticUseCase.positionStatisticProxy.
		FetchPositionStatistics(executionContext, contractSymbol.Symbol, window.StartTime(), window.EndTime())
	if fetchError != nil {
		symbolReport.NoteFetchFailure(fetchError.Error())

		return symbolReport.ToDto()
	}

	judgedStatistics := make([]ContractPositionStatistic, 0, len(reportedStatistics))
	for _, reportedStatistic := range reportedStatistics {
		statisticDomain, validationError := NewContractPositionStatisticDomain(
			reportedStatistic, currentTime)
		if validationError != nil {
			symbolReport.NoteSkipped(reportedStatistic.StatisticTime, validationError.Error())
			continue
		}
		judgedStatistics = append(judgedStatistics, statisticDomain.ToEntity())
	}

	storedCount, saveError := contractPositionStatisticUseCase.statisticRepository.SaveAllIfAbsent(
		executionContext, judgedStatistics)
	if saveError != nil {
		symbolReport.NoteFetchFailure(saveError.Error())

		return symbolReport.ToDto()
	}
	symbolReport.NoteStored(storedCount)

	return symbolReport.ToDto()
}
