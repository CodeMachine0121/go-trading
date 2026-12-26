package contractkcandle

import (
	"time"

	"github.com/shopspring/decimal"
)

// KCandleContractDto has nil index price and premium index only on candles stored before
// those lines existed.
type KCandleContractDto struct {
	Symbol              string              `json:"symbol"`
	OpenTime            time.Time           `json:"openTime"`
	Open                decimal.Decimal     `json:"open"`
	High                decimal.Decimal     `json:"high"`
	Low                 decimal.Decimal     `json:"low"`
	Close               decimal.Decimal     `json:"close"`
	Volume              decimal.Decimal     `json:"volume"`
	QuoteVolume         decimal.Decimal     `json:"quoteVolume"`
	TakerBuyBaseVolume  decimal.Decimal     `json:"takerBuyBaseVolume"`
	TakerBuyQuoteVolume decimal.Decimal     `json:"takerBuyQuoteVolume"`
	TradeCount          int64               `json:"tradeCount"`
	MarkOpen            decimal.Decimal     `json:"markOpen"`
	MarkHigh            decimal.Decimal     `json:"markHigh"`
	MarkLow             decimal.Decimal     `json:"markLow"`
	MarkClose           decimal.Decimal     `json:"markClose"`
	IndexOpen           decimal.NullDecimal `json:"indexOpen"`
	IndexHigh           decimal.NullDecimal `json:"indexHigh"`
	IndexLow            decimal.NullDecimal `json:"indexLow"`
	IndexClose          decimal.NullDecimal `json:"indexClose"`
	PremiumIndexOpen    decimal.NullDecimal `json:"premiumIndexOpen"`
	PremiumIndexHigh    decimal.NullDecimal `json:"premiumIndexHigh"`
	PremiumIndexLow     decimal.NullDecimal `json:"premiumIndexLow"`
	PremiumIndexClose   decimal.NullDecimal `json:"premiumIndexClose"`
}

// KCandleContractWriteDto uses optional figures so the domain alone rejects missing ones,
// whether omitted by a caller or missing from a partial market source response.
type KCandleContractWriteDto struct {
	Symbol              string
	OpenTime            time.Time
	Open                decimal.Decimal
	High                decimal.Decimal
	Low                 decimal.Decimal
	Close               decimal.Decimal
	Volume              decimal.Decimal
	QuoteVolume         decimal.NullDecimal
	TakerBuyBaseVolume  decimal.NullDecimal
	TakerBuyQuoteVolume decimal.NullDecimal
	TradeCount          *int64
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
