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
		func(executionContext context.Context) {
			refreshedCount, refreshError := contractTradingSymbolUseCase.
				RefreshTradingSpecifications(executionContext)
			if refreshError != nil {
				log.Printf("contract trading specification refresh did not run: %v", refreshError)

				return
			}

			log.Printf("contract trading specification refresh updated %d contracts", refreshedCount)
		})}
}
