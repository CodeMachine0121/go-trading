package tradejournal

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// IContractTradeRecordRepository stores a trade together with its fills, notes and tags; every method sees only trades
// not deleted, and ownership checks are the domain's job.
type IContractTradeRecordRepository interface {
	// Create reports a second open trade for the same owner, symbol and direction as
	// ErrContractTradeOpenPositionExists, decided by the database.
	Create(
		ctx context.Context, record ContractTradeRecord,
	) (ContractTradeRecord, error)
	// Save keeps the identifiers of fills that survive, so a fill can be amended by the identifier the person saw.
	Save(
		ctx context.Context, record ContractTradeRecord,
	) (ContractTradeRecord, error)
	// FindByID returns ErrContractTradeNotFound when there is none.
	FindByID(ctx context.Context, id uint) (ContractTradeRecord, error)
	// ListPageByOwner orders newest first entry first and also answers how many match without the limit.
	ListPageByOwner(
		ctx context.Context, ownerID uint, filter TradeListFilterVo,
	) ([]ContractTradeRecord, int64, error)
	// ListClosedByOwner returns closed and reviewed trades, closed no earlier than closedSince when it is given.
	ListClosedByOwner(
		ctx context.Context, ownerID uint, closedSince *time.Time,
	) ([]ContractTradeRecord, error)
	// ListClosedByOwnerAndTradingStrategy answers the trades by when they closed, earliest first.
	ListClosedByOwnerAndTradingStrategy(
		ctx context.Context, ownerID uint, tradingStrategyID uint,
	) ([]ContractTradeRecord, error)
	// FindOpenByOwnerSymbolDirection returns false when no such trade is open.
	FindOpenByOwnerSymbolDirection(
		ctx context.Context, ownerID uint, symbol string, direction string,
	) (ContractTradeRecord, bool, error)
	// MarkDeleted keeps the trade on record as deleted; a trade already deleted is reported as
	// ErrContractTradeNotFound.
	MarkDeleted(ctx context.Context, id uint, deletedAt time.Time) error
	// CountByTag counts only trades not deleted.
	CountByTag(ctx context.Context, tagID uint) (int64, error)
}

// ISpotTradeRecordRepository stores a spot trade together with its buys, sells, notes and tags; every method sees only
// trades not deleted, and ownership checks are the domain's job.
type ISpotTradeRecordRepository interface {
	// Create reports a second open trade for the same owner and symbol as ErrSpotTradeOpenHoldingExists, decided by the
	// database.
	Create(
		ctx context.Context, record SpotTradeRecord,
	) (SpotTradeRecord, error)
	// Save keeps the identifiers of fills that survive, so a fill can be amended by the identifier the person saw.
	Save(
		ctx context.Context, record SpotTradeRecord,
	) (SpotTradeRecord, error)
	// FindByID returns ErrSpotTradeNotFound when there is none.
	FindByID(ctx context.Context, id uint) (SpotTradeRecord, error)
	// ListPageByOwner orders newest first buy first and also answers how many match without the limit.
	ListPageByOwner(
		ctx context.Context, ownerID uint, filter TradeListFilterVo,
	) ([]SpotTradeRecord, int64, error)
	// ListClosedByOwner returns closed and reviewed trades, closed no earlier than closedSince when it is given.
	ListClosedByOwner(
		ctx context.Context, ownerID uint, closedSince *time.Time,
	) ([]SpotTradeRecord, error)
	// ListClosedByOwnerAndTradingStrategy answers the trades by when they closed, earliest first.
	ListClosedByOwnerAndTradingStrategy(
		ctx context.Context, ownerID uint, tradingStrategyID uint,
	) ([]SpotTradeRecord, error)
	// FindOpenByOwnerSymbol returns false when no such trade is open.
	FindOpenByOwnerSymbol(
		ctx context.Context, ownerID uint, symbol string,
	) (SpotTradeRecord, bool, error)
	// MarkDeleted keeps the trade on record as deleted; a trade already deleted is reported as ErrSpotTradeNotFound.
	MarkDeleted(ctx context.Context, id uint, deletedAt time.Time) error
	// CountByTag counts only trades not deleted.
	CountByTag(ctx context.Context, tagID uint) (int64, error)
}

// ITradeFill is a recorded fill of either journal, handed over as the ledger reads it.
type ITradeFill interface {
	ToTradeLedgerFillVo() TradeLedgerFillVo
}

// ITradeResult is a closed trade of either journal, handed over as summing up trades reads it.
type ITradeResult interface {
	ToTradeResultVo() TradeResultVo
}

// ITradeJournalSettingRepository keys every method by user, since each person has at most one setting.
type ITradeJournalSettingRepository interface {
	// FindByUser returns false when the person never saved any.
	FindByUser(
		ctx context.Context, userID uint,
	) (TradeJournalSetting, bool, error)
	// SaveFeeRates writes only the rates, so it never undoes the default-tag marker.
	SaveFeeRates(
		ctx context.Context, setting TradeJournalSetting,
	) (TradeJournalSetting, error)
	MarkDefaultMistakeTagsSeeded(ctx context.Context, userID uint, seededAt time.Time) error
}

// ITradeTagRepository leaves ownership checks to the domain; lookups by identifier return any owner's tag.
type ITradeTagRepository interface {
	// ListByOwner orders by kind, then name.
	ListByOwner(ctx context.Context, ownerID uint) ([]TradeTag, error)
	// FindByID returns ErrTradeTagNotFound when there is none.
	FindByID(ctx context.Context, id uint) (TradeTag, error)
	// ListByIDs leaves out the identifiers it does not find.
	ListByIDs(ctx context.Context, ids []uint) ([]TradeTag, error)
	// Create reports a name already used by the same owner for the same kind as a name conflict.
	Create(ctx context.Context, tag TradeTag) (TradeTag, error)
	// CreateIfAbsent skips names the owner already has, so seeding twice is harmless.
	CreateIfAbsent(ctx context.Context, tags []TradeTag) error
	Rename(ctx context.Context, id uint, name string) (TradeTag, error)
	Delete(ctx context.Context, id uint) error
}

// IContractTradingSymbolReader tells the contract journal how the contracts it names are registered.
type IContractTradingSymbolReader interface {
	// FindBySymbol returns false when nobody registered the contract.
	FindBySymbol(ctx context.Context, symbol string) (tradingsymbol.ContractTradingSymbol, bool, error)
	// ListBySymbols reads several contracts in one call; unregistered symbols are simply absent and an empty list reads
	// nothing.
	ListBySymbols(ctx context.Context, symbols []string) ([]tradingsymbol.ContractTradingSymbol, error)
}

// ITradingSymbolReader tells the spot journal which market a symbol is registered on.
type ITradingSymbolReader interface {
	// FindBySymbol returns false when nobody registered the symbol.
	FindBySymbol(ctx context.Context, symbol string) (tradingsymbol.TradingSymbol, bool, error)
}
