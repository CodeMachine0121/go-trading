package persistence

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/CodeMachine0121/go-trading/internal/tradejournal"
)

// spotTradeRecordColumns are the only row columns a save rewrites, so owner, symbol and market never change.
var spotTradeRecordColumns = []string{
	"status", "planned_stop_loss_price", "planned_take_profit_price", "entry_reason",
	"confidence", "review_went_well", "review_went_wrong", "review_next_time", "execution_score",
	"reviewed_at", "opened_at", "closed_at", "updated_at",
}

// spotTradeFillColumns are every fill column but the key, so rewriting a surviving fill in place keeps nothing stale.
var spotTradeFillColumns = []string{
	"spot_trade_record_id", "kind", "filled_at", "price", "quantity", "fee",
}

var closedSpotTradeStatuses = []any{string(tradejournal.SpotTradeStatusClosed), string(tradejournal.SpotTradeStatusReviewed)}

type SpotTradeRecordRepository struct {
	database *gorm.DB
}

func NewSpotTradeRecordRepository(database *gorm.DB) *SpotTradeRecordRepository {
	return &SpotTradeRecordRepository{database: database}
}

func (spotTradeRecordRepository *SpotTradeRecordRepository) Create(
	executionContext context.Context, record tradejournal.SpotTradeRecord,
) (tradejournal.SpotTradeRecord, error) {
	createdID := uint(0)

	transactionError := spotTradeRecordRepository.database.WithContext(executionContext).Transaction(
		func(transaction *gorm.DB) error {
			row := record
			row.ID = 0
			row.Fills = nil
			row.Notes = nil
			row.Tags = nil

			if createError := transaction.Omit(clause.Associations).Create(&row).Error; createError != nil {
				return createError
			}
			createdID = row.ID

			return spotTradeRecordRepository.writeChildren(transaction, row.ID, record)
		})
	if transactionError != nil {
		return tradejournal.SpotTradeRecord{}, spotTradeRecordRepository.writeFailureOf(transactionError)
	}

	return spotTradeRecordRepository.FindOne(executionContext, createdID)
}

func (spotTradeRecordRepository *SpotTradeRecordRepository) Save(
	executionContext context.Context, record tradejournal.SpotTradeRecord,
) (tradejournal.SpotTradeRecord, error) {
	transactionError := spotTradeRecordRepository.database.WithContext(executionContext).Transaction(
		func(transaction *gorm.DB) error {
			row := record
			row.Fills = nil
			row.Notes = nil
			row.Tags = nil

			updated := transaction.Model(&tradejournal.SpotTradeRecord{}).
				Where(clause.Eq{Column: "id", Value: record.ID}).
				Where(clause.Eq{Column: "is_deleted", Value: false}).
				Select(spotTradeRecordColumns).
				Updates(&row)
			if updated.Error != nil {
				return updated.Error
			}
			// A trade deleted since it was read must not have its children rewritten.
			if updated.RowsAffected == 0 {
				return tradejournal.SpotTradeNotFound(record.ID)
			}

			survivingFillIDs := []uint{}
			for _, fill := range record.Fills {
				if fill.ID != 0 {
					survivingFillIDs = append(survivingFillIDs, fill.ID)
				}
			}

			removedFills := transaction.Where(clause.Eq{Column: "spot_trade_record_id", Value: record.ID})
			if len(survivingFillIDs) > 0 {
				removedFills = removedFills.Not(map[string]any{"id": survivingFillIDs})
			}
			if deleteError := removedFills.Delete(&tradejournal.SpotTradeFill{}).Error; deleteError != nil {
				return deleteError
			}

			return spotTradeRecordRepository.writeChildren(transaction, record.ID, record)
		})
	if transactionError != nil {
		return tradejournal.SpotTradeRecord{}, spotTradeRecordRepository.writeFailureOf(transactionError)
	}

	return spotTradeRecordRepository.FindOne(executionContext, record.ID)
}

// writeChildren upserts surviving fills in one statement, inserts new fills and new notes in one statement each, and replaces the tag links.
func (spotTradeRecordRepository *SpotTradeRecordRepository) writeChildren(
	transaction *gorm.DB, recordID uint, record tradejournal.SpotTradeRecord,
) error {
	survivingFills := []tradejournal.SpotTradeFill{}
	newFills := []tradejournal.SpotTradeFill{}
	for _, fill := range record.Fills {
		fill.SpotTradeRecordID = recordID
		if fill.ID == 0 {
			newFills = append(newFills, fill)
			continue
		}
		survivingFills = append(survivingFills, fill)
	}

	if len(survivingFills) > 0 {
		upserted := transaction.Omit(clause.Associations).
			Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "id"}},
				DoUpdates: clause.AssignmentColumns(spotTradeFillColumns),
			}).
			Create(&survivingFills)
		if upserted.Error != nil {
			return upserted.Error
		}
	}

	if len(newFills) > 0 {
		if createError := transaction.Omit(clause.Associations).Create(&newFills).Error; createError != nil {
			return createError
		}
	}

	newNotes := []tradejournal.SpotTradeNote{}
	for _, note := range record.Notes {
		if note.ID != 0 {
			continue
		}
		note.SpotTradeRecordID = recordID
		newNotes = append(newNotes, note)
	}

	if len(newNotes) > 0 {
		if createError := transaction.Omit(clause.Associations).Create(&newNotes).Error; createError != nil {
			return createError
		}
	}

	tags := record.Tags
	if tags == nil {
		tags = []tradejournal.TradeTag{}
	}

	return transaction.Model(&tradejournal.SpotTradeRecord{ID: recordID}).
		Omit("Tags.*").
		Association("Tags").
		Replace(tags)
}

// writeFailureOf maps a broken open-holding index to its business meaning; anything else stays a fault.
func (spotTradeRecordRepository *SpotTradeRecordRepository) writeFailureOf(writeError error) error {
	postgresError, isPostgresError := errors.AsType[*pgconn.PgError](writeError)
	if isPostgresError &&
		postgresError.Code == uniqueViolationCode &&
		postgresError.ConstraintName == SpotTradeOneOpenPerSymbolIndex {
		return tradejournal.SpotTradeOpenHoldingExists("這個標的", 0)
	}

	return fmt.Errorf("save spot trade record: %w", writeError)
}

func (spotTradeRecordRepository *SpotTradeRecordRepository) FindOne(
	executionContext context.Context, id uint,
) (tradejournal.SpotTradeRecord, error) {
	record := tradejournal.SpotTradeRecord{}

	result := spotTradeRecordRepository.preloadTags(spotTradeRecordRepository.preloadFills(
		spotTradeRecordRepository.notDeleted(executionContext))).
		Preload("Notes", func(notes *gorm.DB) *gorm.DB { return notes.Order("created_at ASC").Order("id ASC") }).
		Where(clause.Eq{Column: "id", Value: id}).
		First(&record)
	if errors.Is(result.Error, gorm.ErrRecordNotFound) {
		return tradejournal.SpotTradeRecord{}, tradejournal.SpotTradeNotFound(id)
	}
	if result.Error != nil {
		return tradejournal.SpotTradeRecord{}, fmt.Errorf("find spot trade record: %w", result.Error)
	}

	return record, nil
}

func (spotTradeRecordRepository *SpotTradeRecordRepository) FindPageByOwner(
	executionContext context.Context, ownerID uint, filter tradejournal.TradeListFilterVo,
) ([]tradejournal.SpotTradeRecord, int64, error) {
	matching := spotTradeRecordRepository.notDeleted(executionContext).
		Where(clause.Eq{Column: "owner_id", Value: ownerID})
	if filter.Status != "" {
		matching = matching.Where(clause.Eq{Column: "status", Value: filter.Status})
	}
	if filter.Symbol != "" {
		matching = matching.Where(clause.Eq{Column: "symbol", Value: filter.Symbol})
	}
	if filter.Market != "" {
		matching = matching.Where(clause.Eq{Column: "market", Value: filter.Market})
	}
	if filter.OpenedSince != nil {
		matching = matching.Where(clause.Gte{Column: "opened_at", Value: filter.OpenedSince.UTC()})
	}

	totalCount := int64(0)
	if countError := matching.Session(&gorm.Session{}).Count(&totalCount).Error; countError != nil {
		return nil, 0, fmt.Errorf("count spot trade records: %w", countError)
	}

	records := []tradejournal.SpotTradeRecord{}
	// The list leaves notes out; only the detail shows them.
	result := spotTradeRecordRepository.preloadTags(spotTradeRecordRepository.preloadFills(matching.Session(&gorm.Session{}))).
		Order("opened_at DESC").Order("id DESC").
		Limit(filter.Limit).
		Find(&records)
	if result.Error != nil {
		return nil, 0, fmt.Errorf("list spot trade records: %w", result.Error)
	}

	return records, totalCount, nil
}

func (spotTradeRecordRepository *SpotTradeRecordRepository) FindClosedByOwner(
	executionContext context.Context, ownerID uint, closedSince *time.Time,
) ([]tradejournal.SpotTradeRecord, error) {
	// Statistics read only the mistake tags, never notes or setup tags.
	query := spotTradeRecordRepository.preloadFills(spotTradeRecordRepository.notDeleted(executionContext)).
		Preload("Tags", func(tags *gorm.DB) *gorm.DB {
			return tags.Where(clause.Eq{Column: "kind", Value: string(tradejournal.TradeTagKindMistake)}).Order("name ASC")
		}).
		Where(clause.Eq{Column: "owner_id", Value: ownerID}).
		Where(clause.IN{Column: clause.Column{Name: "status"}, Values: closedSpotTradeStatuses})
	if closedSince != nil {
		query = query.Where(clause.Gte{Column: "closed_at", Value: closedSince.UTC()})
	}

	records := []tradejournal.SpotTradeRecord{}
	if findError := query.Order("closed_at ASC").Order("id ASC").Find(&records).Error; findError != nil {
		return nil, fmt.Errorf("list closed spot trade records: %w", findError)
	}

	return records, nil
}

func (spotTradeRecordRepository *SpotTradeRecordRepository) FindClosedByOwnerAndTradingStrategy(
	executionContext context.Context, ownerID uint, tradingStrategyID uint,
) ([]tradejournal.SpotTradeRecord, error) {
	records := []tradejournal.SpotTradeRecord{}

	result := spotTradeRecordRepository.preloadFills(spotTradeRecordRepository.notDeleted(executionContext)).
		Where(clause.Eq{Column: "owner_id", Value: ownerID}).
		Where(clause.Eq{Column: "trading_strategy_id", Value: tradingStrategyID}).
		Where(clause.IN{Column: clause.Column{Name: "status"}, Values: closedSpotTradeStatuses}).
		Order("closed_at ASC").Order("id ASC").
		Find(&records)
	if result.Error != nil {
		return nil, fmt.Errorf("list spot trade records of a trading strategy: %w", result.Error)
	}

	return records, nil
}

func (spotTradeRecordRepository *SpotTradeRecordRepository) FindOpenByOwnerSymbol(
	executionContext context.Context, ownerID uint, symbol string,
) (tradejournal.SpotTradeRecord, bool, error) {
	records := []tradejournal.SpotTradeRecord{}

	result := spotTradeRecordRepository.preloadFills(spotTradeRecordRepository.notDeleted(executionContext)).
		Where(clause.Eq{Column: "owner_id", Value: ownerID}).
		Where(clause.Eq{Column: "symbol", Value: symbol}).
		Where(clause.Eq{Column: "status", Value: string(tradejournal.SpotTradeStatusOpen)}).
		Limit(1).
		Find(&records)
	if result.Error != nil {
		return tradejournal.SpotTradeRecord{}, false, fmt.Errorf("find open spot trade record: %w", result.Error)
	}
	if len(records) == 0 {
		return tradejournal.SpotTradeRecord{}, false, nil
	}

	return records[0], true, nil
}

// MarkDeleted only touches a trade not yet deleted, so a second delete neither succeeds nor moves the deletion time.
func (spotTradeRecordRepository *SpotTradeRecordRepository) MarkDeleted(
	executionContext context.Context, id uint, deletedAt time.Time,
) error {
	result := spotTradeRecordRepository.notDeleted(executionContext).
		Where(clause.Eq{Column: "id", Value: id}).
		Updates(map[string]any{"is_deleted": true, "deleted_at": deletedAt.UTC()})
	if result.Error != nil {
		return fmt.Errorf("mark spot trade record deleted: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return tradejournal.SpotTradeNotFound(id)
	}

	return nil
}

// CountByTag counts only trades not deleted, reading the tag links first so no join has to be spelled out.
func (spotTradeRecordRepository *SpotTradeRecordRepository) CountByTag(
	executionContext context.Context, tagID uint,
) (int64, error) {
	taggedRecordIDs := []uint{}
	linkResult := spotTradeRecordRepository.database.WithContext(executionContext).
		Table("spot_trade_record_tags").
		Where(clause.Eq{Column: "trade_tag_id", Value: tagID}).
		Pluck("spot_trade_record_id", &taggedRecordIDs)
	if linkResult.Error != nil {
		return 0, fmt.Errorf("find trades carrying a tag: %w", linkResult.Error)
	}
	if len(taggedRecordIDs) == 0 {
		return 0, nil
	}

	count := int64(0)
	countResult := spotTradeRecordRepository.notDeleted(executionContext).
		Where(map[string]any{"id": taggedRecordIDs}).
		Count(&count)
	if countResult.Error != nil {
		return 0, fmt.Errorf("count trades carrying a tag: %w", countResult.Error)
	}

	return count, nil
}

// notDeleted is where every read starts, so a deleted trade is invisible without each query remembering it.
func (spotTradeRecordRepository *SpotTradeRecordRepository) notDeleted(executionContext context.Context) *gorm.DB {
	return spotTradeRecordRepository.database.WithContext(executionContext).
		Model(&tradejournal.SpotTradeRecord{}).
		Where(clause.Eq{Column: "is_deleted", Value: false})
}

func (spotTradeRecordRepository *SpotTradeRecordRepository) preloadFills(query *gorm.DB) *gorm.DB {
	return query.Preload("Fills", func(fills *gorm.DB) *gorm.DB { return fills.Order("filled_at ASC").Order("id ASC") })
}

func (spotTradeRecordRepository *SpotTradeRecordRepository) preloadTags(query *gorm.DB) *gorm.DB {
	return query.Preload("Tags", func(tags *gorm.DB) *gorm.DB { return tags.Order("kind ASC").Order("name ASC") })
}
