package indicator

import (
	"context"

	"golang.org/x/sync/errgroup"

	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
)

// contractAlignmentRecordReader reads the stored records contract bars are lined up with, several at once.
type contractAlignmentRecordReader struct {
	contractFundingRateSettlementRepository contractmarketdata.IContractFundingRateSettlementRepository
	contractPositionStatisticRepository     contractmarketdata.IContractPositionStatisticRepository
}

func newContractAlignmentRecordReader(
	contractFundingRateSettlementRepository contractmarketdata.IContractFundingRateSettlementRepository,
	contractPositionStatisticRepository contractmarketdata.IContractPositionStatisticRepository,
) contractAlignmentRecordReader {
	return contractAlignmentRecordReader{
		contractFundingRateSettlementRepository: contractFundingRateSettlementRepository,
		contractPositionStatisticRepository:     contractPositionStatisticRepository,
	}
}

// read hands back the settlements the bars span, followed by the one in force at their start when there is one, and only the
// statistics a bar takes its figures from. The first read that fails stops the others.
func (recordReader contractAlignmentRecordReader) read(
	executionContext context.Context, alignmentDomain ContractKCandleAlignmentDomain,
) ([]contractmarketdata.ContractFundingRateSettlement, []contractmarketdata.ContractPositionStatistic, error) {
	settlements := make([]contractmarketdata.ContractFundingRateSettlement, 0)
	leadInSettlement := contractmarketdata.ContractFundingRateSettlement{}
	hasLeadIn := false
	statistics := make([]contractmarketdata.ContractPositionStatistic, 0)
	symbol := alignmentDomain.StatisticQuery().Symbol()

	reading, readingContext := errgroup.WithContext(executionContext)
	reading.Go(func() error {
		foundSettlements, findSettlementsError := recordReader.contractFundingRateSettlementRepository.
			ListInRange(readingContext, alignmentDomain.SettlementQuery(), alignmentDomain.SettlementReadLimit())
		settlements = foundSettlements

		return findSettlementsError
	})
	reading.Go(func() error {
		foundLeadIn, foundHasLeadIn, findLeadInError := recordReader.contractFundingRateSettlementRepository.
			FindLatestBefore(readingContext, symbol, alignmentDomain.SettlementLeadInCutoff())
		leadInSettlement, hasLeadIn = foundLeadIn, foundHasLeadIn

		return findLeadInError
	})
	reading.Go(func() error {
		statisticTimes, findTimesError := recordReader.contractPositionStatisticRepository.
			ListStatisticTimesInRange(readingContext, alignmentDomain.StatisticQuery(), alignmentDomain.StatisticReadLimit())
		if findTimesError != nil {
			return findTimesError
		}

		foundStatistics, findStatisticsError := recordReader.contractPositionStatisticRepository.
			ListAtTimes(readingContext, symbol, alignmentDomain.StatisticTimesInUse(statisticTimes))
		statistics = foundStatistics

		return findStatisticsError
	})
	if readingError := reading.Wait(); readingError != nil {
		return nil, nil, readingError
	}
	if hasLeadIn {
		settlements = append(settlements, leadInSettlement)
	}

	return settlements, statistics, nil
}
