package _interface

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/tradejournal"
)

//go:generate go tool mockgen -source=i_spot_trade_record_repository.go -destination=mocks/mock_i_spot_trade_record_repository.go -package=mocks

// ISpotTradeRecordRepository stores a spot trade together with its buys, sells, notes and tags; every method sees only trades not deleted, and ownership checks are the domain's job.
type ISpotTradeRecordRepository interface {
	// Create reports a second open trade for the same owner and symbol as ErrSpotTradeOpenHoldingExists, decided by the database.
	Create(
		executionContext context.Context, record tradejournal.SpotTradeRecord,
	) (tradejournal.SpotTradeRecord, error)
	// Save keeps the identifiers of fills that survive, so a fill can be amended by the identifier the person saw.
	Save(
		executionContext context.Context, record tradejournal.SpotTradeRecord,
	) (tradejournal.SpotTradeRecord, error)
	FindOne(executionContext context.Context, id uint) (tradejournal.SpotTradeRecord, error)
	// FindPageByOwner orders newest first buy first and also answers how many match without the limit.
	FindPageByOwner(
		executionContext context.Context, ownerID uint, filter tradejournal.TradeListFilterVo,
	) ([]tradejournal.SpotTradeRecord, int64, error)
	// FindClosedByOwner returns closed and reviewed trades, closed no earlier than closedSince when it is given.
	FindClosedByOwner(
		executionContext context.Context, ownerID uint, closedSince *time.Time,
	) ([]tradejournal.SpotTradeRecord, error)
	FindClosedByOwnerAndTradingStrategy(
		executionContext context.Context, ownerID uint, tradingStrategyID uint,
	) ([]tradejournal.SpotTradeRecord, error)
	FindOpenByOwnerSymbol(
		executionContext context.Context, ownerID uint, symbol string,
	) (tradejournal.SpotTradeRecord, bool, error)
	// MarkDeleted keeps the trade on record as deleted; a trade already deleted is reported as ErrSpotTradeNotFound.
	MarkDeleted(executionContext context.Context, id uint, deletedAt time.Time) error
	CountByTag(executionContext context.Context, tagID uint) (int64, error)
}
