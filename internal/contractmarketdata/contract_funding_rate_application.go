package contractmarketdata

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

type ContractFundingRateApplication struct {
	contractFundingRateService *ContractFundingRateService
}

func NewContractFundingRateApplication(
	contractFundingRateService *ContractFundingRateService,
) *ContractFundingRateApplication {
	return &ContractFundingRateApplication{contractFundingRateService: contractFundingRateService}
}

func (contractFundingRateApplication *ContractFundingRateApplication) RunRound(
	executionContext context.Context,
) (ContractSeriesIngestionReportDto, error) {
	return contractFundingRateApplication.contractFundingRateService.RunRound(executionContext)
}

// GetSettlementsInRange returns settlements earliest first.
func (contractFundingRateApplication *ContractFundingRateApplication) GetSettlementsInRange(
	executionContext context.Context, queryDto kcandle.KCandleQueryDto,
) ([]ContractFundingRateSettlementDto, error) {
	return contractFundingRateApplication.contractFundingRateService.FindSettlementsInRange(
		executionContext, queryDto)
}
