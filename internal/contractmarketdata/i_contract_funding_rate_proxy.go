package contractmarketdata

import (
	"context"
	"time"
)

//go:generate go tool mockgen -source=i_contract_funding_rate_proxy.go -destination=i_contract_funding_rate_proxy_mock.go -package=contractmarketdata -self_package=github.com/CodeMachine0121/go-trading/internal/contractmarketdata -mock_names=IContractFundingRateProxy=MockContractFundingRateProxy

// IContractFundingRateProxy returns every settlement strictly after the given moment (zero means from the first ever), oldest first, hiding venue paging.
// A settlement with no recorded mark price comes back with it absent; judging that is the domain's job.
type IContractFundingRateProxy interface {
	FetchFundingRateSettlements(
		executionContext context.Context, symbol string, after time.Time,
	) ([]ContractFundingRateSettlementVo, error)
}
