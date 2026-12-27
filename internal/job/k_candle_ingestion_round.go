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
func (ingestionRound *kCandleIngestionRound) run(executionContext context.Context) {
	if !ingestionRound.jobLeadershipUseCase.IsLeader() {
		ingestionRound.needsBackfill = true

		return
	}

	if ingestionRound.needsBackfill {
		backfillReport, backfillError := ingestionRound.kCandleIngestionUseCase.RunBackfill(executionContext)
		ingestionRound.report("backfill", backfillReport, backfillError)
		// Kept when the backfill could not run, so the next round tries again instead of leaving the gap.
		ingestionRound.needsBackfill = backfillError != nil

		return
	}

	roundReport, roundError := ingestionRound.kCandleIngestionUseCase.RunScheduledRound(executionContext)
	ingestionRound.report("scheduled round", roundReport, roundError)
}

// report logs only failures.
func (ingestionRound *kCandleIngestionRound) report(
	stage string, ingestionReport kcandle.KCandleIngestionReportDto, runError error,
) {
	if runError != nil {
		log.Printf("%s %s did not run: %v", ingestionRound.seriesName, stage, runError)

		return
	}

	for _, symbolReport := range ingestionReport.SymbolReports {
		if symbolReport.FetchFailureReason != "" {
			log.Printf("%s %s got no answer for %s: %s",
				ingestionRound.seriesName, stage, symbolReport.Symbol, symbolReport.FetchFailureReason)
		}

		for _, skippedKCandle := range symbolReport.SkippedKCandles {
			log.Printf("%s %s skipped %s at %s: %s",
				ingestionRound.seriesName, stage, symbolReport.Symbol,
				skippedKCandle.OpenTime.Format(time.RFC3339), skippedKCandle.Reason)
		}
	}
}
