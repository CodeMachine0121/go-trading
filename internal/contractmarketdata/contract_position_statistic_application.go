package contractmarketdata

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

type ContractPositionStatisticApplication struct {
	contractPositionStatisticService *ContractPositionStatisticService
}

func NewContractPositionStatisticApplication(
	contractPositionStatisticService *ContractPositionStatisticService,
) *ContractPositionStatisticApplication {
	return &ContractPositionStatisticApplication{
		contractPositionStatisticService: contractPositionStatisticService,
	}
}

func (positionStatisticApplication *ContractPositionStatisticApplication) RunRound(
	executionContext context.Context,
) (ContractSeriesIngestionReportDto, error) {
	return positionStatisticApplication.contractPositionStatisticService.RunRound(executionContext)
}

// GetStatisticsInRange returns statistics earliest first.
func (positionStatisticApplication *ContractPositionStatisticApplication) GetStatisticsInRange(
	executionContext context.Context, queryDto kcandle.KCandleQueryDto,
) ([]ContractPositionStatisticDto, error) {
	return positionStatisticApplication.contractPositionStatisticService.FindStatisticsInRange(
		executionContext, queryDto)
}
