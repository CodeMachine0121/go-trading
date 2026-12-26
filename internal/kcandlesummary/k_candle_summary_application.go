package kcandlesummary

import (
	"context"
)

type KCandleSummaryApplication struct {
	kCandleSummaryService *KCandleSummaryService
}

func NewKCandleSummaryApplication(kCandleSummaryService *KCandleSummaryService) *KCandleSummaryApplication {
	return &KCandleSummaryApplication{kCandleSummaryService: kCandleSummaryService}
}

func (kCandleSummaryApplication *KCandleSummaryApplication) RunRound(executionContext context.Context) error {
	return kCandleSummaryApplication.kCandleSummaryService.SummarizeRecentDays(executionContext)
}
