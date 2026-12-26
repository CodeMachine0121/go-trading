package symbolscreening

import (
	"context"
	"time"
)

//go:generate go tool mockgen -source=i_symbol_screening_funding_rate_settlement_repository.go -destination=i_symbol_screening_funding_rate_settlement_repository_mock.go -package=symbolscreening -self_package=github.com/CodeMachine0121/go-trading/internal/symbolscreening -mock_names=ISymbolScreeningFundingRateSettlementRepository=MockSymbolScreeningFundingRateSettlementRepository

type ISymbolScreeningFundingRateSettlementRepository interface {
	// FindInRange includes the start and excludes the end, oldest first.
	FindInRange(
		executionContext context.Context, symbol string, startTime time.Time, endTime time.Time,
	) ([]SymbolScreeningFundingRateSettlement, error)
	SaveAll(executionContext context.Context, settlements []SymbolScreeningFundingRateSettlement) error
	DeleteFetchedBefore(executionContext context.Context, cutoff time.Time) (int, error)
}
