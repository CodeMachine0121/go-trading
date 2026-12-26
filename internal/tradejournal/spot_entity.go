package tradejournal

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/user"
)

// SpotTradeRecord is one spot trade the person bought and sold by hand; it lives apart from contract trades even on the same symbol.
type SpotTradeRecord struct {
	ID      uint   `gorm:"column:id;primaryKey;index:idx_spot_trade_records_owner_live_opened,priority:4,sort:desc;index:idx_spot_trade_records_owner_live_closed,priority:4"`
	OwnerID uint   `gorm:"column:owner_id;not null;index:idx_spot_trade_records_owner_live_opened,priority:1;index:idx_spot_trade_records_owner_live_closed,priority:1;index:idx_spot_trade_records_owner_live_strategy,priority:1"`
	Symbol  string `gorm:"column:symbol;size:64;not null"`
	Market  string `gorm:"column:market;size:32;not null"`
	Status  string `gorm:"column:status;size:16;not null"`

	PlannedStopLossPrice   decimal.NullDecimal `gorm:"column:planned_stop_loss_price;type:numeric(38,18)"`
	PlannedTakeProfitPrice decimal.NullDecimal `gorm:"column:planned_take_profit_price;type:numeric(38,18)"`
	EntryReason            string              `gorm:"column:entry_reason;type:text;not null;default:''"`
	Confidence             *int                `gorm:"column:confidence"`

	// TradingStrategyID has no foreign key so deleting the strategy leaves the trade intact.
	TradingStrategyID *uint `gorm:"column:trading_strategy_id;index:idx_spot_trade_records_owner_live_strategy,priority:3"`

	SourceStrategyBotID            *uint               `gorm:"column:source_strategy_bot_id"`
	SourceStrategyBotName          string              `gorm:"column:source_strategy_bot_name;size:128;not null;default:''"`
	SourceRunNumber                *int                `gorm:"column:source_run_number"`
	SourceReferencePrice           decimal.NullDecimal `gorm:"column:source_reference_price;type:numeric(38,18)"`
	SourceSuggestedStopLossPrice   decimal.NullDecimal `gorm:"column:source_suggested_stop_loss_price;type:numeric(38,18)"`
	SourceSuggestedTakeProfitPrice decimal.NullDecimal `gorm:"column:source_suggested_take_profit_price;type:numeric(38,18)"`

	ReviewWentWell  string     `gorm:"column:review_went_well;type:text;not null;default:''"`
	ReviewWentWrong string     `gorm:"column:review_went_wrong;type:text;not null;default:''"`
	ReviewNextTime  string     `gorm:"column:review_next_time;type:text;not null;default:''"`
	ExecutionScore  *int       `gorm:"column:execution_score"`
	ReviewedAt      *time.Time `gorm:"column:reviewed_at;type:timestamptz"`

	OpenedAt  time.Time  `gorm:"column:opened_at;type:timestamptz;not null;index:idx_spot_trade_records_owner_live_opened,priority:3,sort:desc"`
	ClosedAt  *time.Time `gorm:"column:closed_at;type:timestamptz;index:idx_spot_trade_records_owner_live_closed,priority:3"`
	CreatedAt time.Time  `gorm:"column:created_at;type:timestamptz;not null"`
	UpdatedAt time.Time  `gorm:"column:updated_at;type:timestamptz;not null"`

	// IsDeleted keeps a deleted trade on record instead of erasing it; every read skips it.
	IsDeleted bool       `gorm:"column:is_deleted;not null;default:false;index:idx_spot_trade_records_owner_live_opened,priority:2;index:idx_spot_trade_records_owner_live_closed,priority:2;index:idx_spot_trade_records_owner_live_strategy,priority:2"`
	DeletedAt *time.Time `gorm:"column:deleted_at;type:timestamptz"`

	Owner user.User       `gorm:"foreignKey:OwnerID;constraint:fk_SpotTradeRecords_owner,OnDelete:CASCADE"`
	Fills []SpotTradeFill `gorm:"foreignKey:SpotTradeRecordID;constraint:fk_SpotTradeRecords_fills,OnDelete:CASCADE"`
	Notes []SpotTradeNote `gorm:"foreignKey:SpotTradeRecordID;constraint:fk_SpotTradeRecords_notes,OnDelete:CASCADE"`
	// Tags' two join-table foreign keys are named after the Go types and no tag can pin them: before SpotTradeRecord or TradeTag is renamed, the join table needs an entity of its own.
	Tags []TradeTag `gorm:"many2many:spot_trade_record_tags;joinForeignKey:spot_trade_record_id;joinReferences:trade_tag_id;constraint:OnDelete:CASCADE"`
}

func (spotTradeRecord SpotTradeRecord) TableName() string {
	return "SpotTradeRecords"
}

// ToDto leaves the currency and the figures worked out from fills and market data to the domain.
func (spotTradeRecord SpotTradeRecord) ToDto() SpotTradeRecordDto {
	fillDtos := make([]SpotTradeFillDto, 0, len(spotTradeRecord.Fills))
	for _, fill := range spotTradeRecord.Fills {
		fillDtos = append(fillDtos, fill.ToDto())
	}

	noteDtos := make([]SpotTradeNoteDto, 0, len(spotTradeRecord.Notes))
	for _, note := range spotTradeRecord.Notes {
		noteDtos = append(noteDtos, note.ToDto())
	}

	setupTagDtos := []TradeTagDto{}
	mistakeTagDtos := []TradeTagDto{}
	for _, tag := range spotTradeRecord.Tags {
		if tag.Kind == string(TradeTagKindMistake) {
			mistakeTagDtos = append(mistakeTagDtos, tag.ToDto())
			continue
		}
		setupTagDtos = append(setupTagDtos, tag.ToDto())
	}

	recordDto := SpotTradeRecordDto{
		ID:     spotTradeRecord.ID,
		Symbol: spotTradeRecord.Symbol,
		Market: spotTradeRecord.Market,
		Status: spotTradeRecord.Status,
		Plan: SpotTradePlanDto{
			PlannedStopLossPrice:   spotTradeRecord.PlannedStopLossPrice,
			PlannedTakeProfitPrice: spotTradeRecord.PlannedTakeProfitPrice,
			EntryReason:            spotTradeRecord.EntryReason,
			Confidence:             spotTradeRecord.Confidence,
			Locked:                 spotTradeRecord.Status != string(SpotTradeStatusOpen),
		},
		Fills:             fillDtos,
		Notes:             noteDtos,
		SetupTags:         setupTagDtos,
		MistakeTags:       mistakeTagDtos,
		TradingStrategyID: spotTradeRecord.TradingStrategyID,
		OpenedAt:          spotTradeRecord.OpenedAt.UTC(),
	}

	if spotTradeRecord.ClosedAt != nil {
		closedAt := spotTradeRecord.ClosedAt.UTC()
		recordDto.ClosedAt = &closedAt
	}

	if spotTradeRecord.SourceStrategyBotID != nil && spotTradeRecord.SourceRunNumber != nil {
		recordDto.Source = &SpotTradeSourceDto{
			StrategyBotID:            *spotTradeRecord.SourceStrategyBotID,
			StrategyBotName:          spotTradeRecord.SourceStrategyBotName,
			RunNumber:                *spotTradeRecord.SourceRunNumber,
			ReferencePrice:           spotTradeRecord.SourceReferencePrice,
			SuggestedStopLossPrice:   spotTradeRecord.SourceSuggestedStopLossPrice,
			SuggestedTakeProfitPrice: spotTradeRecord.SourceSuggestedTakeProfitPrice,
		}
	}

	if spotTradeRecord.ReviewedAt != nil && spotTradeRecord.ExecutionScore != nil {
		recordDto.Review = &SpotTradeReviewDto{
			WentWell:       spotTradeRecord.ReviewWentWell,
			WentWrong:      spotTradeRecord.ReviewWentWrong,
			NextTime:       spotTradeRecord.ReviewNextTime,
			ExecutionScore: *spotTradeRecord.ExecutionScore,
			ReviewedAt:     spotTradeRecord.ReviewedAt.UTC(),
		}
	}

	return recordDto
}

type SpotTradeFill struct {
	ID                uint            `gorm:"column:id;primaryKey"`
	SpotTradeRecordID uint            `gorm:"column:spot_trade_record_id;not null;index:idx_SpotTradeFills_spot_trade_record_id"`
	Kind              string          `gorm:"column:kind;size:8;not null"`
	FilledAt          time.Time       `gorm:"column:filled_at;type:timestamptz;not null"`
	Price             decimal.Decimal `gorm:"column:price;type:numeric(38,18);not null"`
	Quantity          decimal.Decimal `gorm:"column:quantity;type:numeric(38,18);not null"`
	Fee               decimal.Decimal `gorm:"column:fee;type:numeric(38,18);not null"`
}

func (spotTradeFill SpotTradeFill) TableName() string {
	return "SpotTradeFills"
}

func (spotTradeFill SpotTradeFill) ToDto() SpotTradeFillDto {
	return SpotTradeFillDto{
		ID:       spotTradeFill.ID,
		Kind:     spotTradeFill.Kind,
		FilledAt: spotTradeFill.FilledAt.UTC(),
		Price:    spotTradeFill.Price,
		Quantity: spotTradeFill.Quantity,
		Fee:      spotTradeFill.Fee,
	}
}

// ToTradeLedgerFillVo reads a buy as the ledger's entry and a sell as its exit; any other kind, contract ones included, becomes a kind the ledger refuses.
func (spotTradeFill SpotTradeFill) ToTradeLedgerFillVo() TradeLedgerFillVo {
	kind := ContractTradeFillKindVo("")
	switch SpotTradeFillKindVo(spotTradeFill.Kind) {
	case SpotTradeFillKindBuy:
		kind = ContractTradeFillKindEntry
	case SpotTradeFillKindSell:
		kind = ContractTradeFillKindExit
	}

	return TradeLedgerFillVo{
		ID:       spotTradeFill.ID,
		Kind:     kind,
		FilledAt: spotTradeFill.FilledAt,
		Price:    spotTradeFill.Price,
		Quantity: spotTradeFill.Quantity,
		Fee:      spotTradeFill.Fee,
	}
}

type SpotTradeNote struct {
	ID                uint      `gorm:"column:id;primaryKey"`
	SpotTradeRecordID uint      `gorm:"column:spot_trade_record_id;not null;index:idx_SpotTradeNotes_spot_trade_record_id"`
	Content           string    `gorm:"column:content;type:text;not null"`
	CreatedAt         time.Time `gorm:"column:created_at;type:timestamptz;not null"`
}

func (spotTradeNote SpotTradeNote) TableName() string {
	return "SpotTradeNotes"
}

func (spotTradeNote SpotTradeNote) ToDto() SpotTradeNoteDto {
	return SpotTradeNoteDto{
		ID:        spotTradeNote.ID,
		Content:   spotTradeNote.Content,
		CreatedAt: spotTradeNote.CreatedAt.UTC(),
	}
}
