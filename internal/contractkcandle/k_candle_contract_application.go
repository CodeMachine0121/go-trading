package contractkcandle

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

type KCandleContractApplication struct {
	kCandleContractService *KCandleContractService
}

func NewKCandleContractApplication(
	kCandleContractService *KCandleContractService,
) *KCandleContractApplication {
	return &KCandleContractApplication{kCandleContractService: kCandleContractService}
}

func (kCandleContractApplication *KCandleContractApplication) SaveKCandleContract(
	executionContext context.Context, writeDto KCandleContractWriteDto,
) (KCandleContractDto, error) {
	return kCandleContractApplication.kCandleContractService.SaveKCandleContract(
		executionContext, writeDto)
}

func (kCandleContractApplication *KCandleContractApplication) GetKCandleContractSeries(
	executionContext context.Context, seriesQueryDto kcandle.KCandleSeriesQueryDto,
) (KCandleContractSeriesDto, error) {
	return kCandleContractApplication.kCandleContractService.GetKCandleContractSeries(
		executionContext, seriesQueryDto)
}

func (kCandleContractApplication *KCandleContractApplication) GetKCandleContractsInRange(
	executionContext context.Context, queryDto kcandle.KCandleQueryDto,
) ([]KCandleContractDto, error) {
	return kCandleContractApplication.kCandleContractService.GetKCandleContractsInRange(
		executionContext, queryDto)
}

func (kCandleContractApplication *KCandleContractApplication) GetKCandleContract(
	executionContext context.Context, symbol string, openTime time.Time,
) (KCandleContractDto, error) {
	return kCandleContractApplication.kCandleContractService.GetKCandleContract(
		executionContext, symbol, openTime)
}

func (kCandleContractApplication *KCandleContractApplication) UpdateKCandleContract(
	executionContext context.Context, writeDto KCandleContractWriteDto,
) (KCandleContractDto, error) {
	return kCandleContractApplication.kCandleContractService.UpdateKCandleContract(
		executionContext, writeDto)
}

func (kCandleContractApplication *KCandleContractApplication) DeleteKCandleContract(
	executionContext context.Context, symbol string, openTime time.Time,
) error {
	return kCandleContractApplication.kCandleContractService.DeleteKCandleContract(
		executionContext, symbol, openTime)
}
