package tradejournal

import (
	"context"
	"time"
)

//go:generate go tool mockgen -source=i_contract_trade_record_repository.go -destination=i_contract_trade_record_repository_mock.go -package=tradejournal -self_package=github.com/CodeMachine0121/go-trading/internal/tradejournal -mock_names=IContractTradeRecordRepository=MockContractTradeRecordRepository

// IContractTradeRecordRepository stores a trade together with its fills, notes and tags; every method sees only trades not deleted, and ownership checks are the domain's job.
type IContractTradeRecordRepository interface {
	// Create reports a second open trade for the same owner, symbol and direction as ErrContractTradeOpenPositionExists, decided by the database.
	Create(
		executionContext context.Context, record ContractTradeRecord,
	) (ContractTradeRecord, error)
	// Save keeps the identifiers of fills that survive, so a fill can be amended by the identifier the person saw.
	Save(
		executionContext context.Context, record ContractTradeRecord,
	) (ContractTradeRecord, error)
	FindOne(executionContext context.Context, id uint) (ContractTradeRecord, error)
	// FindPageByOwner orders newest first entry first and also answers how many match without the limit.
	FindPageByOwner(
		executionContext context.Context, ownerID uint, filter TradeListFilterVo,
	) ([]ContractTradeRecord, int64, error)
	// FindClosedByOwner returns closed and reviewed trades, closed no earlier than closedSince when it is given.
	FindClosedByOwner(
		executionContext context.Context, ownerID uint, closedSince *time.Time,
	) ([]ContractTradeRecord, error)
	FindClosedByOwnerAndTradingStrategy(
		executionContext context.Context, ownerID uint, tradingStrategyID uint,
	) ([]ContractTradeRecord, error)
	FindOpenByOwnerSymbolDirection(
		executionContext context.Context, ownerID uint, symbol string, direction string,
	) (ContractTradeRecord, bool, error)
	// MarkDeleted keeps the trade on record as deleted; a trade already deleted is reported as ErrContractTradeNotFound.
	MarkDeleted(executionContext context.Context, id uint, deletedAt time.Time) error
	CountByTag(executionContext context.Context, tagID uint) (int64, error)
}
