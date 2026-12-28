package job

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// KCandleIngestionInterval must equal the K candle length or candles would be skipped; it is not a tuning knob.
const KCandleIngestionInterval = market.KCandleInterval

// KCandleIngestionJob backfills before keeping up, in one job so the two never write the same candle.
// It works only while this replica is on duty, and backfills again on every return to duty to close the handover gap.
type KCandleIngestionJob struct {
	*repeatingRound
}

// NewKCandleIngestionJob reads the watched markets afresh each round.
func NewKCandleIngestionJob(
	kCandleIngestionUseCase IKCandleIngestionRunner,
	jobLeadershipUseCase IJobLeadershipReader,
	interval time.Duration,
) *KCandleIngestionJob {
	return &KCandleIngestionJob{repeatingRound: newRepeatingRound(interval,
		newKCandleIngestionRound("k candle", kCandleIngestionUseCase, jobLeadershipUseCase).run)}
}
