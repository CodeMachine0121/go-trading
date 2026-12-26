package contractmarketdata

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

//go:generate go tool mockgen -source=i_contract_funding_rate_settlement_repository.go -destination=i_contract_funding_rate_settlement_repository_mock.go -package=contractmarketdata -self_package=github.com/CodeMachine0121/go-trading/internal/contractmarketdata -mock_names=IContractFundingRateSettlementRepository=MockContractFundingRateSettlementRepository

type IContractFundingRateSettlementRepository interface {
	// SaveAllIfAbsent returns how many were stored; an already-held settlement is left unchanged because the venue never revises one.
	SaveAllIfAbsent(
		executionContext context.Context, settlements []ContractFundingRateSettlement,
	) (int, error)
	FindLatest(
		executionContext context.Context, symbol string,
	) (ContractFundingRateSettlement, bool, error)
	// FindLatestBefore returns the latest settlement strictly before cutoffTime, i.e. the rate already in force when a stretch of bars opens.
	FindLatestBefore(
		executionContext context.Context, symbol string, cutoffTime time.Time,
	) (ContractFundingRateSettlement, bool, error)
	// FindInRange includes both ends, earliest first, at most limit.
	FindInRange(
		executionContext context.Context, query kcandle.KCandleQueryDomain, limit int,
	) ([]ContractFundingRateSettlement, error)
	// FindInSymbolWindows returns every settlement inside each symbol's own window, both ends included, ordered by symbol then time, with no cap.
	FindInSymbolWindows(
		executionContext context.Context, windows []kcandle.SymbolTimeWindowVo,
	) ([]ContractFundingRateSettlement, error)
}
