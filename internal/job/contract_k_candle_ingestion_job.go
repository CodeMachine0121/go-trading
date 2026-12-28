package job

import (
	"time"
)

// ContractKCandleIngestionJob backfills before keeping up, and is separate from the spot job so one venue's failures
// cannot stall the other. Like the spot job it works only on duty and backfills again on every return to duty.
type ContractKCandleIngestionJob struct {
	*repeatingRound
}

// NewContractKCandleIngestionJob reads the watched contracts afresh each round.
func NewContractKCandleIngestionJob(
	contractKCandleIngestionUseCase IKCandleIngestionRunner,
	jobLeadershipUseCase IJobLeadershipReader,
	interval time.Duration,
) *ContractKCandleIngestionJob {
	return &ContractKCandleIngestionJob{repeatingRound: newRepeatingRound(interval,
		newKCandleIngestionRound("contract k candle", contractKCandleIngestionUseCase, jobLeadershipUseCase).run)}
}
