package contractmarketdata

import (
	"context"
	"time"
)

//go:generate go tool mockgen -source=i_contract_position_statistic_proxy.go -destination=i_contract_position_statistic_proxy_mock.go -package=contractmarketdata -self_package=github.com/CodeMachine0121/go-trading/internal/contractmarketdata -mock_names=IContractPositionStatisticProxy=MockContractPositionStatisticProxy

// IContractPositionStatisticProxy returns five-minute statistics from startTime to endTime inclusive, oldest first, merged from three venue endpoints.
// A moment missing one of the long-short splits comes back with it absent; whether to store it is the domain's rule.
type IContractPositionStatisticProxy interface {
	FetchPositionStatistics(
		executionContext context.Context, symbol string, startTime time.Time, endTime time.Time,
	) ([]ContractPositionStatisticVo, error)
}
