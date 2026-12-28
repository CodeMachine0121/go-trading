package job

import (
	"context"
	"log"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

// kCandleIngestionRound backfills before keeping up, and again on every return to duty to close the handover gap.
type kCandleIngestionRound struct {
	// seriesName opens every line it logs.
	seriesName              string
	kCandleIngestionUseCase IKCandleIngestionRunner
	jobLeadershipUseCase    IJobLeadershipReader
	// needsBackfill is touched only by the job's own goroutine.
	needsBackfill bool
}

func newKCandleIngestionRound(
	seriesName string, kCandleIngestionUseCase IKCandleIngestionRunner, jobLeadershipUseCase IJobLeadershipReader,
) *kCandleIngestionRound {
	return &kCandleIngestionRound{
		seriesName:              seriesName,
		kCandleIngestionUseCase: kCandleIngestionUseCase,
		jobLeadershipUseCase:    jobLeadershipUseCase,
		needsBackfill:           true,
	}
}

// run backfills on the first round on duty and keeps up afterwards; off duty it only remembers to backfill.
func (k *kCandleIngestionRound) run(executionContext context.Context) {
	if !k.jobLeadershipUseCase.IsLeader() {
		k.needsBackfill = true

		return
	}

	if k.needsBackfill {
		backfillReport, backfillError := k.kCandleIngestionUseCase.RunBackfill(executionContext)
		k.report("backfill", backfillReport, backfillError)
		// Kept when the backfill could not run, so the next round tries again instead of leaving the gap.
		k.needsBackfill = backfillError != nil

		return
	}

	roundReport, roundError := k.kCandleIngestionUseCase.RunScheduledRound(executionContext)
	k.report("scheduled round", roundReport, roundError)
}

// report logs only failures.
func (k *kCandleIngestionRound) report(
	stage string, ingestionReport kcandle.KCandleIngestionReportDto, runError error,
) {
	if runError != nil {
		log.Printf("%s %s did not run: %v", k.seriesName, stage, runError)

		return
	}

	for _, symbolReport := range ingestionReport.SymbolReports {
		if symbolReport.FetchFailureReason != "" {
			log.Printf("%s %s got no answer for %s: %s",
				k.seriesName, stage, symbolReport.Symbol, symbolReport.FetchFailureReason)
		}

		for _, skippedKCandle := range symbolReport.SkippedKCandles {
			log.Printf("%s %s skipped %s at %s: %s",
				k.seriesName, stage, symbolReport.Symbol,
				skippedKCandle.OpenTime.Format(time.RFC3339), skippedKCandle.Reason)
		}
	}
}
