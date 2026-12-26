package job

import (
	"context"
	"log"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
)

// ContractMaintenanceMarginTierRefreshJob refreshes maintenance margin tiers on start and every interval; it is only assembled when an account is configured.
// It works only while this replica is on duty.
type ContractMaintenanceMarginTierRefreshJob struct {
	*repeatingRound
}

func NewContractMaintenanceMarginTierRefreshJob(
	tierApplication *contractmarketdata.ContractMaintenanceMarginTierApplication,
	jobLeadershipApplication *application.JobLeadershipApplication,
	interval time.Duration,
) *ContractMaintenanceMarginTierRefreshJob {
	return &ContractMaintenanceMarginTierRefreshJob{repeatingRound: newRepeatingRound(interval,
		func(executionContext context.Context) {
			if !jobLeadershipApplication.IsLeader() {
				return
			}

			refreshReport, refreshError := tierApplication.RefreshLadders(executionContext)
			if refreshError != nil {
				log.Printf("contract maintenance margin refresh did not run: %v", refreshError)

				return
			}

			for _, refusedLadder := range refreshReport.RefusedLadders {
				log.Printf("contract maintenance margin refresh kept %s as it was: %s",
					refusedLadder.Symbol, refusedLadder.Reason)
			}
			log.Printf("contract maintenance margin refresh updated %d contracts", refreshReport.RefreshedCount)
		})}
}
