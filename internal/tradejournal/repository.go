package tradejournal

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

//go:generate go tool mockgen -source=repository.go -destination=repository_mock.go -package=tradejournal -self_package=github.com/CodeMachine0121/go-trading/internal/tradejournal -mock_names=IContractTradeRecordRepository=MockContractTradeRecordRepository,ISpotTradeRecordRepository=MockSpotTradeRecordRepository,ITradeJournalSettingRepository=MockTradeJournalSettingRepository,ITradeTagRepository=MockTradeTagRepository,IContractTradingSymbolReader=MockContractTradingSymbolReader,ITradingSymbolReader=MockTradingSymbolReader -exclude_interfaces=ITradeFill,ITradeResult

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

// ISpotTradeRecordRepository stores a spot trade together with its buys, sells, notes and tags; every method sees only trades not deleted, and ownership checks are the domain's job.
type ISpotTradeRecordRepository interface {
	// Create reports a second open trade for the same owner and symbol as ErrSpotTradeOpenHoldingExists, decided by the database.
	Create(
		executionContext context.Context, record SpotTradeRecord,
	) (SpotTradeRecord, error)
	// Save keeps the identifiers of fills that survive, so a fill can be amended by the identifier the person saw.
	Save(
		executionContext context.Context, record SpotTradeRecord,
	) (SpotTradeRecord, error)
	FindOne(executionContext context.Context, id uint) (SpotTradeRecord, error)
	// FindPageByOwner orders newest first buy first and also answers how many match without the limit.
	FindPageByOwner(
		executionContext context.Context, ownerID uint, filter TradeListFilterVo,
	) ([]SpotTradeRecord, int64, error)
	// FindClosedByOwner returns closed and reviewed trades, closed no earlier than closedSince when it is given.
	FindClosedByOwner(
		executionContext context.Context, ownerID uint, closedSince *time.Time,
	) ([]SpotTradeRecord, error)
	FindClosedByOwnerAndTradingStrategy(
		executionContext context.Context, ownerID uint, tradingStrategyID uint,
	) ([]SpotTradeRecord, error)
	FindOpenByOwnerSymbol(
		executionContext context.Context, ownerID uint, symbol string,
	) (SpotTradeRecord, bool, error)
	// MarkDeleted keeps the trade on record as deleted; a trade already deleted is reported as ErrSpotTradeNotFound.
	MarkDeleted(executionContext context.Context, id uint, deletedAt time.Time) error
	CountByTag(executionContext context.Context, tagID uint) (int64, error)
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
	FindOneByUser(
		executionContext context.Context, userID uint,
	) (TradeJournalSetting, bool, error)
	// SaveFeeRates writes only the rates, so it never undoes the default-tag marker.
	SaveFeeRates(
		executionContext context.Context, setting TradeJournalSetting,
	) (TradeJournalSetting, error)
	MarkDefaultMistakeTagsSeeded(executionContext context.Context, userID uint, seededAt time.Time) error
}

// ITradeTagRepository leaves ownership checks to the domain; lookups by identifier return any owner's tag.
type ITradeTagRepository interface {
	// FindAllByOwner orders by kind, then name.
	FindAllByOwner(executionContext context.Context, ownerID uint) ([]TradeTag, error)
	FindOne(executionContext context.Context, id uint) (TradeTag, error)
	FindByIDs(executionContext context.Context, ids []uint) ([]TradeTag, error)
	// Create reports a name already used by the same owner for the same kind as a name conflict.
	Create(executionContext context.Context, tag TradeTag) (TradeTag, error)
	// CreateIfAbsent skips names the owner already has, so seeding twice is harmless.
	CreateIfAbsent(executionContext context.Context, tags []TradeTag) error
	Rename(executionContext context.Context, id uint, name string) (TradeTag, error)
	Delete(executionContext context.Context, id uint) error
}

// IContractTradingSymbolReader tells the contract journal how the contracts it names are registered.
type IContractTradingSymbolReader interface {
	// FindBySymbol returns false when nobody registered the contract.
	FindBySymbol(executionContext context.Context, symbol string) (tradingsymbol.ContractTradingSymbol, bool, error)
	// FindBySymbols reads several contracts in one call; unregistered symbols are simply absent and an empty list reads nothing.
	FindBySymbols(executionContext context.Context, symbols []string) ([]tradingsymbol.ContractTradingSymbol, error)
}

// ITradingSymbolReader tells the spot journal which market a symbol is registered on.
type ITradingSymbolReader interface {
	// FindBySymbol returns false when nobody registered the symbol.
	FindBySymbol(executionContext context.Context, symbol string) (tradingsymbol.TradingSymbol, bool, error)
}
