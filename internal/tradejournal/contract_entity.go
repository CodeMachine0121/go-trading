package tradejournal

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/user"
)

// ContractTradeRecord is one trade the person placed by hand on the venue; its fills and notes live and die with it.
type ContractTradeRecord struct {
	ID        uint            `gorm:"column:id;primaryKey;index:idx_contract_trade_records_owner_live_opened,priority:4,sort:desc;index:idx_contract_trade_records_owner_live_closed,priority:4"`
	OwnerID   uint            `gorm:"column:owner_id;not null;index:idx_contract_trade_records_owner_live_opened,priority:1;index:idx_contract_trade_records_owner_live_closed,priority:1;index:idx_contract_trade_records_owner_live_strategy,priority:1"`
	Symbol    string          `gorm:"column:symbol;size:64;not null"`
	Direction string          `gorm:"column:direction;size:8;not null"`
	Leverage  decimal.Decimal `gorm:"column:leverage;type:numeric(38,18);not null"`
	Status    string          `gorm:"column:status;size:16;not null"`

	PlannedStopLossPrice   decimal.NullDecimal `gorm:"column:planned_stop_loss_price;type:numeric(38,18)"`
	PlannedTakeProfitPrice decimal.NullDecimal `gorm:"column:planned_take_profit_price;type:numeric(38,18)"`
	EntryReason            string              `gorm:"column:entry_reason;type:text;not null;default:''"`
	Confidence             *int                `gorm:"column:confidence"`

	// TradingStrategyID has no foreign key so deleting the strategy leaves the trade intact.
	TradingStrategyID *uint `gorm:"column:trading_strategy_id;index:idx_contract_trade_records_owner_live_strategy,priority:3"`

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

	OpenedAt  time.Time  `gorm:"column:opened_at;type:timestamptz;not null;index:idx_contract_trade_records_owner_live_opened,priority:3,sort:desc"`
	ClosedAt  *time.Time `gorm:"column:closed_at;type:timestamptz;index:idx_contract_trade_records_owner_live_closed,priority:3"`
	CreatedAt time.Time  `gorm:"column:created_at;type:timestamptz;not null"`
	UpdatedAt time.Time  `gorm:"column:updated_at;type:timestamptz;not null"`

	// IsDeleted keeps a deleted trade on record instead of erasing it; every read skips it.
	IsDeleted bool       `gorm:"column:is_deleted;not null;default:false;index:idx_contract_trade_records_owner_live_opened,priority:2;index:idx_contract_trade_records_owner_live_closed,priority:2;index:idx_contract_trade_records_owner_live_strategy,priority:2"`
	DeletedAt *time.Time `gorm:"column:deleted_at;type:timestamptz"`

	Owner user.User           `gorm:"foreignKey:OwnerID;constraint:fk_ContractTradeRecords_owner,OnDelete:CASCADE"`
	Fills []ContractTradeFill `gorm:"foreignKey:ContractTradeRecordID;constraint:fk_ContractTradeRecords_fills,OnDelete:CASCADE"`
	Notes []ContractTradeNote `gorm:"foreignKey:ContractTradeRecordID;constraint:fk_ContractTradeRecords_notes,OnDelete:CASCADE"`
	// Tags' two join-table foreign keys are named after the Go types and no tag can pin them: before ContractTradeRecord or TradeTag is renamed, the join table needs an entity of its own.
	Tags []TradeTag `gorm:"many2many:contract_trade_record_tags;joinForeignKey:contract_trade_record_id;joinReferences:trade_tag_id;constraint:OnDelete:CASCADE"`
}

func (contractTradeRecord ContractTradeRecord) TableName() string {
	return "ContractTradeRecords"
}

// ToDto leaves the figures worked out from fills and market data to the domain.
func (contractTradeRecord ContractTradeRecord) ToDto() ContractTradeRecordDto {
	fillDtos := make([]ContractTradeFillDto, 0, len(contractTradeRecord.Fills))
	for _, fill := range contractTradeRecord.Fills {
		fillDtos = append(fillDtos, fill.ToDto())
	}

	noteDtos := make([]ContractTradeNoteDto, 0, len(contractTradeRecord.Notes))
	for _, note := range contractTradeRecord.Notes {
		noteDtos = append(noteDtos, note.ToDto())
	}

	setupTagDtos := []TradeTagDto{}
	mistakeTagDtos := []TradeTagDto{}
	for _, tag := range contractTradeRecord.Tags {
		if tag.Kind == string(TradeTagKindMistake) {
			mistakeTagDtos = append(mistakeTagDtos, tag.ToDto())
			continue
		}
		setupTagDtos = append(setupTagDtos, tag.ToDto())
	}

	recordDto := ContractTradeRecordDto{
		ID:        contractTradeRecord.ID,
		Symbol:    contractTradeRecord.Symbol,
		Direction: contractTradeRecord.Direction,
		Leverage:  contractTradeRecord.Leverage,
		Status:    contractTradeRecord.Status,
		Plan: ContractTradePlanDto{
			PlannedStopLossPrice:   contractTradeRecord.PlannedStopLossPrice,
			PlannedTakeProfitPrice: contractTradeRecord.PlannedTakeProfitPrice,
			EntryReason:            contractTradeRecord.EntryReason,
			Confidence:             contractTradeRecord.Confidence,
			Locked:                 contractTradeRecord.Status != string(ContractTradeStatusOpen),
		},
		Fills:             fillDtos,
		Notes:             noteDtos,
		SetupTags:         setupTagDtos,
		MistakeTags:       mistakeTagDtos,
		TradingStrategyID: contractTradeRecord.TradingStrategyID,
		OpenedAt:          contractTradeRecord.OpenedAt.UTC(),
	}

	if contractTradeRecord.ClosedAt != nil {
		closedAt := contractTradeRecord.ClosedAt.UTC()
		recordDto.ClosedAt = &closedAt
	}

	if contractTradeRecord.SourceStrategyBotID != nil && contractTradeRecord.SourceRunNumber != nil {
		recordDto.Source = &ContractTradeSourceDto{
			StrategyBotID:            *contractTradeRecord.SourceStrategyBotID,
			StrategyBotName:          contractTradeRecord.SourceStrategyBotName,
			RunNumber:                *contractTradeRecord.SourceRunNumber,
			ReferencePrice:           contractTradeRecord.SourceReferencePrice,
			SuggestedStopLossPrice:   contractTradeRecord.SourceSuggestedStopLossPrice,
			SuggestedTakeProfitPrice: contractTradeRecord.SourceSuggestedTakeProfitPrice,
		}
	}

	if contractTradeRecord.ReviewedAt != nil && contractTradeRecord.ExecutionScore != nil {
		recordDto.Review = &ContractTradeReviewDto{
			WentWell:       contractTradeRecord.ReviewWentWell,
			WentWrong:      contractTradeRecord.ReviewWentWrong,
			NextTime:       contractTradeRecord.ReviewNextTime,
			ExecutionScore: *contractTradeRecord.ExecutionScore,
			ReviewedAt:     contractTradeRecord.ReviewedAt.UTC(),
		}
	}

	return recordDto
}

type ContractTradeFill struct {
	ID                    uint            `gorm:"column:id;primaryKey"`
	ContractTradeRecordID uint            `gorm:"column:contract_trade_record_id;not null;index:idx_ContractTradeFills_contract_trade_record_id"`
	Kind                  string          `gorm:"column:kind;size:8;not null"`
	FilledAt              time.Time       `gorm:"column:filled_at;type:timestamptz;not null"`
	Price                 decimal.Decimal `gorm:"column:price;type:numeric(38,18);not null"`
	Quantity              decimal.Decimal `gorm:"column:quantity;type:numeric(38,18);not null"`
	Liquidity             string          `gorm:"column:liquidity;size:8;not null"`
	Fee                   decimal.Decimal `gorm:"column:fee;type:numeric(38,18);not null"`
	FeeRateMissing        bool            `gorm:"column:fee_rate_missing;not null;default:false"`
}

func (contractTradeFill ContractTradeFill) TableName() string {
	return "ContractTradeFills"
}

func (contractTradeFill ContractTradeFill) ToDto() ContractTradeFillDto {
	return ContractTradeFillDto{
		ID:             contractTradeFill.ID,
		Kind:           contractTradeFill.Kind,
		FilledAt:       contractTradeFill.FilledAt.UTC(),
		Price:          contractTradeFill.Price,
		Quantity:       contractTradeFill.Quantity,
		Liquidity:      contractTradeFill.Liquidity,
		Fee:            contractTradeFill.Fee,
		FeeRateMissing: contractTradeFill.FeeRateMissing,
	}
}

func (contractTradeFill ContractTradeFill) ToTradeLedgerFillVo() TradeLedgerFillVo {
	return TradeLedgerFillVo{
		ID:       contractTradeFill.ID,
		Kind:     ContractTradeFillKindVo(contractTradeFill.Kind),
		FilledAt: contractTradeFill.FilledAt,
		Price:    contractTradeFill.Price,
		Quantity: contractTradeFill.Quantity,
		Fee:      contractTradeFill.Fee,
	}
}

type ContractTradeNote struct {
	ID                    uint      `gorm:"column:id;primaryKey"`
	ContractTradeRecordID uint      `gorm:"column:contract_trade_record_id;not null;index:idx_ContractTradeNotes_contract_trade_record_id"`
	Content               string    `gorm:"column:content;type:text;not null"`
	CreatedAt             time.Time `gorm:"column:created_at;type:timestamptz;not null"`
}

func (contractTradeNote ContractTradeNote) TableName() string {
	return "ContractTradeNotes"
}

func (contractTradeNote ContractTradeNote) ToDto() ContractTradeNoteDto {
	return ContractTradeNoteDto{
		ID:        contractTradeNote.ID,
		Content:   contractTradeNote.Content,
		CreatedAt: contractTradeNote.CreatedAt.UTC(),
	}
}
