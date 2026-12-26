package symbolscreening

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
)

type SymbolScreeningFundingRateSettlement struct {
	ID             uint                `gorm:"column:id;primaryKey"`
	Symbol         string              `gorm:"column:symbol;size:64;not null;uniqueIndex:idx_symbol_screening_funding_rate_settlements_symbol_time,priority:1"`
	SettlementTime time.Time           `gorm:"column:settlement_time;type:timestamptz;not null;uniqueIndex:idx_symbol_screening_funding_rate_settlements_symbol_time,priority:2"`
	FundingRate    decimal.Decimal     `gorm:"column:funding_rate;type:numeric(38,18);not null"`
	MarkPrice      decimal.NullDecimal `gorm:"column:mark_price;type:numeric(38,18)"`
	FetchedAt      time.Time           `gorm:"column:fetched_at;type:timestamptz;not null;index:idx_SymbolScreeningFundingRateSettlements_fetched_at"`
}

func (symbolScreeningFundingRateSettlement SymbolScreeningFundingRateSettlement) TableName() string {
	return "SymbolScreeningFundingRateSettlements"
}

func (symbolScreeningFundingRateSettlement SymbolScreeningFundingRateSettlement) ToContractFundingRateSettlement() contractmarketdata.ContractFundingRateSettlement {
	return contractmarketdata.ContractFundingRateSettlement{
		Symbol:         symbolScreeningFundingRateSettlement.Symbol,
		SettlementTime: symbolScreeningFundingRateSettlement.SettlementTime.UTC(),
		FundingRate:    symbolScreeningFundingRateSettlement.FundingRate,
		MarkPrice:      symbolScreeningFundingRateSettlement.MarkPrice,
	}
}
