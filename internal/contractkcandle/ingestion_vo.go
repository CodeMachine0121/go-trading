package contractkcandle

import (
	"time"

	"github.com/shopspring/decimal"
)

// ContractMarketKCandleVo is one normalized, merged contract K candle; only mark/index/premium are optional because they come from separate answers, and their absence is preserved for the domain to judge.
type ContractMarketKCandleVo struct {
	Symbol              string
	OpenTime            time.Time
	Open                decimal.Decimal
	High                decimal.Decimal
	Low                 decimal.Decimal
	Close               decimal.Decimal
	Volume              decimal.Decimal
	QuoteVolume         decimal.Decimal
	TakerBuyBaseVolume  decimal.Decimal
	TakerBuyQuoteVolume decimal.Decimal
	TradeCount          int64
	MarkOpen            decimal.NullDecimal
	MarkHigh            decimal.NullDecimal
	MarkLow             decimal.NullDecimal
	MarkClose           decimal.NullDecimal
	IndexOpen           decimal.NullDecimal
	IndexHigh           decimal.NullDecimal
	IndexLow            decimal.NullDecimal
	IndexClose          decimal.NullDecimal
	PremiumIndexOpen    decimal.NullDecimal
	PremiumIndexHigh    decimal.NullDecimal
	PremiumIndexLow     decimal.NullDecimal
	PremiumIndexClose   decimal.NullDecimal
}

func (c ContractMarketKCandleVo) OpenedAt() time.Time {
	return c.OpenTime
}

// ToStoredCandle applies the contract K candle rules, the only place a missing mark price turns into a refusal.
func (c ContractMarketKCandleVo) ToStoredCandle(currentTime time.Time) (ContractKCandle, error) {
	contractDomain, validationError := NewContractKCandleDomain(c.ToWriteDto(), currentTime)
	if validationError != nil {
		return ContractKCandle{}, validationError
	}

	return contractDomain.ToEntity(), nil
}

// ToWriteDto converts the candle for validation and storage; all rules are applied downstream.
func (c ContractMarketKCandleVo) ToWriteDto() ContractKCandleWriteDto {
	tradeCount := c.TradeCount

	return ContractKCandleWriteDto{
		Symbol:              c.Symbol,
		OpenTime:            c.OpenTime.UTC(),
		Open:                c.Open,
		High:                c.High,
		Low:                 c.Low,
		Close:               c.Close,
		Volume:              c.Volume,
		QuoteVolume:         decimal.NewNullDecimal(c.QuoteVolume),
		TakerBuyBaseVolume:  decimal.NewNullDecimal(c.TakerBuyBaseVolume),
		TakerBuyQuoteVolume: decimal.NewNullDecimal(c.TakerBuyQuoteVolume),
		TradeCount:          &tradeCount,
		MarkOpen:            c.MarkOpen,
		MarkHigh:            c.MarkHigh,
		MarkLow:             c.MarkLow,
		MarkClose:           c.MarkClose,
		IndexOpen:           c.IndexOpen,
		IndexHigh:           c.IndexHigh,
		IndexLow:            c.IndexLow,
		IndexClose:          c.IndexClose,
		PremiumIndexOpen:    c.PremiumIndexOpen,
		PremiumIndexHigh:    c.PremiumIndexHigh,
		PremiumIndexLow:     c.PremiumIndexLow,
		PremiumIndexClose:   c.PremiumIndexClose,
	}
}
