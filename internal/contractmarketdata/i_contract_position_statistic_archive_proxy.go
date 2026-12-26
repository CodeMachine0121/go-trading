package contractmarketdata

import (
	"context"
	"time"
)

//go:generate go tool mockgen -source=i_contract_position_statistic_archive_proxy.go -destination=i_contract_position_statistic_archive_proxy_mock.go -package=contractmarketdata -self_package=github.com/CodeMachine0121/go-trading/internal/contractmarketdata -mock_names=IContractPositionStatisticArchiveProxy=MockContractPositionStatisticArchiveProxy

// IContractPositionStatisticArchiveProxy reads one UTC day's archive file per call, returned raw (ratios, blanks absent) for the domain to interpret.
// A missing file returns found = false with no error; an error means the archive failed or was unreadable.
type IContractPositionStatisticArchiveProxy interface {
	FetchDailyPositionStatistics(
		executionContext context.Context, symbol string, day time.Time,
	) (statistics []ContractPositionStatisticArchiveVo, found bool, fetchError error)
}
