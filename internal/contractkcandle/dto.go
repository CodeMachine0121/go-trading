package contractkcandle

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

// ContractKCandleDto has nil index price and premium index only on candles stored before
// those lines existed.
type ContractKCandleDto struct {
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

// ToVo is the bar a script reads: a missing index price or premium index reads as zero, and the funding and positioning
// are left for whoever lines them up with the bar.
func (c ContractKCandleDto) ToVo() ContractKCandleVo {
	return ContractKCandleVo{
		KCandleVo: kcandle.KCandleVo{
			Symbol:              c.Symbol,
			OpenTimeUnixSeconds: c.OpenTime.Unix(),
			Open:                c.Open.InexactFloat64(),
			High:                c.High.InexactFloat64(),
			Low:                 c.Low.InexactFloat64(),
			Close:               c.Close.InexactFloat64(),
			Volume:              c.Volume.InexactFloat64(),
			QuoteVolume:         c.QuoteVolume.InexactFloat64(),
			TakerBuyBaseVolume:  c.TakerBuyBaseVolume.InexactFloat64(),
			TakerBuyQuoteVolume: c.TakerBuyQuoteVolume.InexactFloat64(),
		},
		TradeCount: c.TradeCount,
		Mark: PriceLineVo{
			Open:  c.MarkOpen.InexactFloat64(),
			High:  c.MarkHigh.InexactFloat64(),
			Low:   c.MarkLow.InexactFloat64(),
			Close: c.MarkClose.InexactFloat64(),
		},
		Index: PriceLineVo{
			Open:  kcandle.NewOptionalFigureDomain(c.IndexOpen).AsScriptFigure(),
			High:  kcandle.NewOptionalFigureDomain(c.IndexHigh).AsScriptFigure(),
			Low:   kcandle.NewOptionalFigureDomain(c.IndexLow).AsScriptFigure(),
			Close: kcandle.NewOptionalFigureDomain(c.IndexClose).AsScriptFigure(),
		},
		PremiumIndex: PriceLineVo{
			Open:  kcandle.NewOptionalFigureDomain(c.PremiumIndexOpen).AsScriptFigure(),
			High:  kcandle.NewOptionalFigureDomain(c.PremiumIndexHigh).AsScriptFigure(),
			Low:   kcandle.NewOptionalFigureDomain(c.PremiumIndexLow).AsScriptFigure(),
			Close: kcandle.NewOptionalFigureDomain(c.PremiumIndexClose).AsScriptFigure(),
		},
	}
}

// ContractKCandleWriteDto uses optional figures so the domain alone rejects missing ones,
// whether omitted by a caller or missing from a partial market source response.
type ContractKCandleWriteDto struct {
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
