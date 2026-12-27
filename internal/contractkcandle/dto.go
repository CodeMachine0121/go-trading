package contractkcandle

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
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

// ToVo is the bar a script reads: a missing index price or premium index reads as zero, and the funding and positioning are
// left for whoever lines them up with the bar.
func (kCandleContractDto KCandleContractDto) ToVo() ContractKCandleVo {
	return ContractKCandleVo{
		KCandleVo: kcandle.KCandleVo{
			Symbol:              kCandleContractDto.Symbol,
			OpenTimeUnixSeconds: kCandleContractDto.OpenTime.Unix(),
			Open:                kCandleContractDto.Open.InexactFloat64(),
			High:                kCandleContractDto.High.InexactFloat64(),
			Low:                 kCandleContractDto.Low.InexactFloat64(),
			Close:               kCandleContractDto.Close.InexactFloat64(),
			Volume:              kCandleContractDto.Volume.InexactFloat64(),
			QuoteVolume:         kCandleContractDto.QuoteVolume.InexactFloat64(),
			TakerBuyBaseVolume:  kCandleContractDto.TakerBuyBaseVolume.InexactFloat64(),
			TakerBuyQuoteVolume: kCandleContractDto.TakerBuyQuoteVolume.InexactFloat64(),
		},
		TradeCount: kCandleContractDto.TradeCount,
		Mark: PriceLineVo{
			Open:  kCandleContractDto.MarkOpen.InexactFloat64(),
			High:  kCandleContractDto.MarkHigh.InexactFloat64(),
			Low:   kCandleContractDto.MarkLow.InexactFloat64(),
			Close: kCandleContractDto.MarkClose.InexactFloat64(),
		},
		Index: PriceLineVo{
			Open:  kcandle.NewOptionalFigureDomain(kCandleContractDto.IndexOpen).AsScriptFigure(),
			High:  kcandle.NewOptionalFigureDomain(kCandleContractDto.IndexHigh).AsScriptFigure(),
			Low:   kcandle.NewOptionalFigureDomain(kCandleContractDto.IndexLow).AsScriptFigure(),
			Close: kcandle.NewOptionalFigureDomain(kCandleContractDto.IndexClose).AsScriptFigure(),
		},
		PremiumIndex: PriceLineVo{
			Open:  kcandle.NewOptionalFigureDomain(kCandleContractDto.PremiumIndexOpen).AsScriptFigure(),
			High:  kcandle.NewOptionalFigureDomain(kCandleContractDto.PremiumIndexHigh).AsScriptFigure(),
			Low:   kcandle.NewOptionalFigureDomain(kCandleContractDto.PremiumIndexLow).AsScriptFigure(),
			Close: kcandle.NewOptionalFigureDomain(kCandleContractDto.PremiumIndexClose).AsScriptFigure(),
		},
	}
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
