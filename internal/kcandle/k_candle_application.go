package kcandle

import (
	"context"
	"time"
)

type KCandleApplication struct {
	kCandleService *KCandleService
}

func NewKCandleApplication(kCandleService *KCandleService) *KCandleApplication {
	return &KCandleApplication{kCandleService: kCandleService}
}

func (kCandleApplication *KCandleApplication) SaveKCandle(
	executionContext context.Context, writeDto KCandleWriteDto,
) (KCandleDto, error) {
	return kCandleApplication.kCandleService.SaveKCandle(executionContext, writeDto)
}

func (kCandleApplication *KCandleApplication) GetKCandlesInRange(
	executionContext context.Context, queryDto KCandleQueryDto,
) ([]KCandleDto, error) {
	return kCandleApplication.kCandleService.GetKCandlesInRange(executionContext, queryDto)
}

func (kCandleApplication *KCandleApplication) GetKCandleSeries(
	executionContext context.Context, seriesQueryDto KCandleSeriesQueryDto,
) (KCandleSeriesDto, error) {
	return kCandleApplication.kCandleService.GetKCandleSeries(executionContext, seriesQueryDto)
}

func (kCandleApplication *KCandleApplication) GetKCandle(
	executionContext context.Context, symbol string, openTime time.Time,
) (KCandleDto, error) {
	return kCandleApplication.kCandleService.GetKCandle(executionContext, symbol, openTime)
}

func (kCandleApplication *KCandleApplication) UpdateKCandle(
	executionContext context.Context, writeDto KCandleWriteDto,
) (KCandleDto, error) {
	return kCandleApplication.kCandleService.UpdateKCandle(executionContext, writeDto)
}

func (kCandleApplication *KCandleApplication) DeleteKCandle(
	executionContext context.Context, symbol string, openTime time.Time,
) error {
	return kCandleApplication.kCandleService.DeleteKCandle(executionContext, symbol, openTime)
}
