package tradejournal

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/user"
)

// TradeJournalSetting is one person's journal settings; a null fee rate was never set, which is not a rate of zero.
type TradeJournalSetting struct {
	ID           uint                `gorm:"column:id;primaryKey"`
	UserID       uint                `gorm:"column:user_id;not null;uniqueIndex:idx_trade_journal_settings_user_id"`
	MakerFeeRate decimal.NullDecimal `gorm:"column:maker_fee_rate;type:numeric(38,18)"`
	TakerFeeRate decimal.NullDecimal `gorm:"column:taker_fee_rate;type:numeric(38,18)"`
	// DefaultMistakeTagsSeededAt stops the default tags from coming back after the person deletes them.
	DefaultMistakeTagsSeededAt *time.Time `gorm:"column:default_mistake_tags_seeded_at;type:timestamptz"`
	CreatedAt                  time.Time  `gorm:"column:created_at;type:timestamptz;not null"`
	UpdatedAt                  time.Time  `gorm:"column:updated_at;type:timestamptz;not null"`

	User user.User `gorm:"foreignKey:UserID;constraint:fk_TradeJournalSettings_user,OnDelete:CASCADE"`
}

func (t TradeJournalSetting) TableName() string {
	return "TradeJournalSettings"
}

func (t TradeJournalSetting) ToDomain() TradeJournalSettingDomain {
	return TradeJournalSettingDomain{setting: t}
}

func (t TradeJournalSetting) ToDto() TradeJournalSettingDto {
	return TradeJournalSettingDto{
		MakerFeeRate: t.MakerFeeRate,
		TakerFeeRate: t.TakerFeeRate,
	}
}
