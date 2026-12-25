package models

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
)

// KCandleContractRequest's body symbol and open time must match the path on update; the optional prices and trade count keep "left out" distinct from zero, and the domain refuses a missing one.
type KCandleContractRequest struct {
	Symbol              string                        `json:"symbol"`
	OpenTime            time.Time                     `json:"openTime"`
	Open                vo.SubmittedDecimalVo         `json:"open"`
	High                vo.SubmittedDecimalVo         `json:"high"`
	Low                 vo.SubmittedDecimalVo         `json:"low"`
	Close               vo.SubmittedDecimalVo         `json:"close"`
	Volume              vo.SubmittedDecimalVo         `json:"volume"`
	QuoteVolume         vo.OptionalSubmittedDecimalVo `json:"quoteVolume"`
	TakerBuyBaseVolume  vo.OptionalSubmittedDecimalVo `json:"takerBuyBaseVolume"`
	TakerBuyQuoteVolume vo.OptionalSubmittedDecimalVo `json:"takerBuyQuoteVolume"`
	TradeCount          *int64                        `json:"tradeCount"`
	MarkOpen            vo.OptionalSubmittedDecimalVo `json:"markOpen"`
	MarkHigh            vo.OptionalSubmittedDecimalVo `json:"markHigh"`
	MarkLow             vo.OptionalSubmittedDecimalVo `json:"markLow"`
	MarkClose           vo.OptionalSubmittedDecimalVo `json:"markClose"`
	IndexOpen           vo.OptionalSubmittedDecimalVo `json:"indexOpen"`
	IndexHigh           vo.OptionalSubmittedDecimalVo `json:"indexHigh"`
	IndexLow            vo.OptionalSubmittedDecimalVo `json:"indexLow"`
	IndexClose          vo.OptionalSubmittedDecimalVo `json:"indexClose"`
	PremiumIndexOpen    vo.OptionalSubmittedDecimalVo `json:"premiumIndexOpen"`
	PremiumIndexHigh    vo.OptionalSubmittedDecimalVo `json:"premiumIndexHigh"`
	PremiumIndexLow     vo.OptionalSubmittedDecimalVo `json:"premiumIndexLow"`
	PremiumIndexClose   vo.OptionalSubmittedDecimalVo `json:"premiumIndexClose"`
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
