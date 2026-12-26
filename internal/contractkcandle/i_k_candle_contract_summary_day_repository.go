package contractkcandle

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

//go:generate go tool mockgen -source=i_k_candle_contract_summary_day_repository.go -destination=i_k_candle_contract_summary_day_repository_mock.go -package=contractkcandle -self_package=github.com/CodeMachine0121/go-trading/internal/contractkcandle -mock_names=IKCandleContractSummaryDayRepository=MockKCandleContractSummaryDayRepository

type IKCandleContractSummaryDayRepository interface {
	FindDaysInRange(
		executionContext context.Context,
		symbol string,
		interval market.AggregationIntervalVo,
		startTime time.Time,
		endTime time.Time,
	) ([]KCandleContractSummaryDay, error)
	SaveSummarized(
		executionContext context.Context, summaryDay KCandleContractSummaryDay,
	) (bool, error)
}
