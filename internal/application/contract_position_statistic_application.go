package application

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

type ContractPositionStatisticApplication struct {
	contractPositionStatisticService *service.ContractPositionStatisticService
}

func NewContractPositionStatisticApplication(
	contractPositionStatisticService *service.ContractPositionStatisticService,
) *ContractPositionStatisticApplication {
	return &ContractPositionStatisticApplication{
		contractPositionStatisticService: contractPositionStatisticService,
	}
}

func (positionStatisticApplication *ContractPositionStatisticApplication) RunRound(
	executionContext context.Context,
) (dto.ContractSeriesIngestionReportDto, error) {
	return positionStatisticApplication.contractPositionStatisticService.RunRound(executionContext)
}

// GetStatisticsInRange returns statistics earliest first.
func (positionStatisticApplication *ContractPositionStatisticApplication) GetStatisticsInRange(
	executionContext context.Context, queryDto kcandle.KCandleQueryDto,
) ([]dto.ContractPositionStatisticDto, error) {
	return positionStatisticApplication.contractPositionStatisticService.FindStatisticsInRange(
		executionContext, queryDto)
}
