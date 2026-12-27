package job

import (
	"context"
	"log"
	"time"
)

// StrategyBotScanJob periodically runs due bots, reading state from the store each scan so restarts cost at most one interval instead of stopping bots.
type StrategyBotScanJob struct {
	*repeatingRound
}

// NewStrategyBotScanJob scans on start, so bots due during downtime run right away, and counts its interval from then: a
// scan that outlasts it is followed by the next one at once.
func NewStrategyBotScanJob(
	strategyBotRoundUseCase IStrategyBotRoundRunner, interval time.Duration,
) *StrategyBotScanJob {
	return &StrategyBotScanJob{repeatingRound: newRepeatingRoundFromStart(interval,
		func(executionContext context.Context) {
			roundsRun, scanError := strategyBotRoundUseCase.RunDueRounds(executionContext)
			if scanError != nil {
				log.Printf("strategy bot scan failed: %v", scanError)

				return
			}

			if roundsRun > 0 {
				log.Printf("strategy bot scan ran %d round(s)", roundsRun)
			}
		})}
}
