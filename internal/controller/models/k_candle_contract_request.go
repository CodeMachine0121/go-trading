package models

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/utilities/submitteddecimal"
)

// KCandleContractRequest's body symbol and open time must match the path on update; the optional prices and trade count keep "left out" distinct from zero, and the domain refuses a missing one.
type KCandleContractRequest struct {
	Symbol              string                                      `json:"symbol"`
	OpenTime            time.Time                                   `json:"openTime"`
	Open                submitteddecimal.SubmittedDecimalVo         `json:"open"`
	High                submitteddecimal.SubmittedDecimalVo         `json:"high"`
	Low                 submitteddecimal.SubmittedDecimalVo         `json:"low"`
	Close               submitteddecimal.SubmittedDecimalVo         `json:"close"`
	Volume              submitteddecimal.SubmittedDecimalVo         `json:"volume"`
	QuoteVolume         submitteddecimal.OptionalSubmittedDecimalVo `json:"quoteVolume"`
	TakerBuyBaseVolume  submitteddecimal.OptionalSubmittedDecimalVo `json:"takerBuyBaseVolume"`
	TakerBuyQuoteVolume submitteddecimal.OptionalSubmittedDecimalVo `json:"takerBuyQuoteVolume"`
	TradeCount          *int64                                      `json:"tradeCount"`
	MarkOpen            submitteddecimal.OptionalSubmittedDecimalVo `json:"markOpen"`
	MarkHigh            submitteddecimal.OptionalSubmittedDecimalVo `json:"markHigh"`
	MarkLow             submitteddecimal.OptionalSubmittedDecimalVo `json:"markLow"`
	MarkClose           submitteddecimal.OptionalSubmittedDecimalVo `json:"markClose"`
	IndexOpen           submitteddecimal.OptionalSubmittedDecimalVo `json:"indexOpen"`
	IndexHigh           submitteddecimal.OptionalSubmittedDecimalVo `json:"indexHigh"`
	IndexLow            submitteddecimal.OptionalSubmittedDecimalVo `json:"indexLow"`
	IndexClose          submitteddecimal.OptionalSubmittedDecimalVo `json:"indexClose"`
	PremiumIndexOpen    submitteddecimal.OptionalSubmittedDecimalVo `json:"premiumIndexOpen"`
	PremiumIndexHigh    submitteddecimal.OptionalSubmittedDecimalVo `json:"premiumIndexHigh"`
	PremiumIndexLow     submitteddecimal.OptionalSubmittedDecimalVo `json:"premiumIndexLow"`
	PremiumIndexClose   submitteddecimal.OptionalSubmittedDecimalVo `json:"premiumIndexClose"`
}

// ToWriteDto takes the candle identity from the arguments rather than the body.
func (kCandleContractRequest KCandleContractRequest) ToWriteDto(
	symbol string, openTime time.Time,
) dto.KCandleContractWriteDto {
	return dto.KCandleContractWriteDto{
		Symbol:              symbol,
		OpenTime:            openTime,
		Open:                kCandleContractRequest.Open.ToDecimal(),
		High:                kCandleContractRequest.High.ToDecimal(),
		Low:                 kCandleContractRequest.Low.ToDecimal(),
		Close:               kCandleContractRequest.Close.ToDecimal(),
		Volume:              kCandleContractRequest.Volume.ToDecimal(),
		QuoteVolume:         kCandleContractRequest.QuoteVolume.ToNullDecimal(),
		TakerBuyBaseVolume:  kCandleContractRequest.TakerBuyBaseVolume.ToNullDecimal(),
		TakerBuyQuoteVolume: kCandleContractRequest.TakerBuyQuoteVolume.ToNullDecimal(),
		TradeCount:          kCandleContractRequest.TradeCount,
		MarkOpen:            kCandleContractRequest.MarkOpen.ToNullDecimal(),
		MarkHigh:            kCandleContractRequest.MarkHigh.ToNullDecimal(),
		MarkLow:             kCandleContractRequest.MarkLow.ToNullDecimal(),
		MarkClose:           kCandleContractRequest.MarkClose.ToNullDecimal(),
		IndexOpen:           kCandleContractRequest.IndexOpen.ToNullDecimal(),
		IndexHigh:           kCandleContractRequest.IndexHigh.ToNullDecimal(),
		IndexLow:            kCandleContractRequest.IndexLow.ToNullDecimal(),
		IndexClose:          kCandleContractRequest.IndexClose.ToNullDecimal(),
		PremiumIndexOpen:    kCandleContractRequest.PremiumIndexOpen.ToNullDecimal(),
		PremiumIndexHigh:    kCandleContractRequest.PremiumIndexHigh.ToNullDecimal(),
		PremiumIndexLow:     kCandleContractRequest.PremiumIndexLow.ToNullDecimal(),
		PremiumIndexClose:   kCandleContractRequest.PremiumIndexClose.ToNullDecimal(),
	}
}
