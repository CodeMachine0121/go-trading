package entities

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
)

// ContractFundingRateSettlement is its own table rather than a candle column because
// settlements happen only a few times a day.
type ContractFundingRateSettlement struct {
	ID     uint   `gorm:"column:id;primaryKey"`
	Symbol string `gorm:"column:symbol;size:64;not null;uniqueIndex:idx_contract_funding_rate_settlements_symbol_settlement_time,priority:1"`
	// SettlementTime keeps the venue's millisecond precision, since the venue sometimes
	// stamps a millisecond past the hour.
	SettlementTime time.Time       `gorm:"column:settlement_time;type:timestamptz;not null;uniqueIndex:idx_contract_funding_rate_settlements_symbol_settlement_time,priority:2"`
	FundingRate    decimal.Decimal `gorm:"column:funding_rate;type:numeric(38,18);not null"`
	// MarkPrice is nullable because the venue's earliest settlements recorded none.
	MarkPrice decimal.NullDecimal `gorm:"column:mark_price;type:numeric(38,18)"`
}

func (contractFundingRateSettlement ContractFundingRateSettlement) TableName() string {
	return "ContractFundingRateSettlements"
}

// ToDto returns times in UTC regardless of the zone they were read back in.
func (contractFundingRateSettlement ContractFundingRateSettlement) ToDto() dto.ContractFundingRateSettlementDto {
	return dto.ContractFundingRateSettlementDto{
		Symbol:         contractFundingRateSettlement.Symbol,
		SettlementTime: contractFundingRateSettlement.SettlementTime.UTC(),
		FundingRate:    contractFundingRateSettlement.FundingRate,
		MarkPrice:      contractFundingRateSettlement.MarkPrice,
	}
}
