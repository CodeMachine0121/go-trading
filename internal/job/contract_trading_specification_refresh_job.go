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
	contractTradingSymbolApplication IContractTradingSpecificationRefresher,
	jobLeadershipApplication IJobLeadershipReader,
	interval time.Duration,
) *ContractTradingSpecificationRefreshJob {
	return &ContractTradingSpecificationRefreshJob{repeatingRound: newRepeatingRound(interval,
		func(executionContext context.Context) {
			if !jobLeadershipApplication.IsLeader() {
				return
			}

			refreshedCount, refreshError := contractTradingSymbolApplication.
				RefreshTradingSpecifications(executionContext)
			if refreshError != nil {
				log.Printf("contract trading specification refresh did not run: %v", refreshError)

				return
			}

			log.Printf("contract trading specification refresh updated %d contracts", refreshedCount)
		})}
}
