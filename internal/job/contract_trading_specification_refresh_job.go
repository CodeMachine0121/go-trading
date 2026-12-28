package job

import (
	"context"
	"log"
	"time"
)

// ContractTradingSpecificationRefreshJob refreshes trading specifications on start and every interval.
// It works only while this replica is on duty.
type ContractTradingSpecificationRefreshJob struct {
	*repeatingRound
}

func NewContractTradingSpecificationRefreshJob(
	contractTradingSymbolUseCase IContractTradingSpecificationRefresher,
	jobLeadershipUseCase IJobLeadershipReader,
	interval time.Duration,
) *ContractTradingSpecificationRefreshJob {
	return &ContractTradingSpecificationRefreshJob{repeatingRound: newRepeatingRoundOnDuty(jobLeadershipUseCase, interval,
		func(ctx context.Context) {
			refreshedCount, err := contractTradingSymbolUseCase.
				RefreshTradingSpecifications(ctx)
			if err != nil {
				log.Printf("contract trading specification refresh did not run: %v", err)

				return
			}

			log.Printf("contract trading specification refresh updated %d contracts", refreshedCount)
		})}
}
