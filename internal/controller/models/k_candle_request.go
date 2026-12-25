package models

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
)

// KCandleRequest's body symbol and open time must match the path on update.
type KCandleRequest struct {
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
}

// ToWriteDto takes the candle identity from the arguments rather than the body.
func (kCandleRequest KCandleRequest) ToWriteDto(symbol string, openTime time.Time) dto.KCandleWriteDto {
	return dto.KCandleWriteDto{
		Symbol:              symbol,
		OpenTime:            openTime,
		Open:                kCandleRequest.Open.ToDecimal(),
		High:                kCandleRequest.High.ToDecimal(),
		Low:                 kCandleRequest.Low.ToDecimal(),
		Close:               kCandleRequest.Close.ToDecimal(),
		Volume:              kCandleRequest.Volume.ToDecimal(),
		QuoteVolume:         kCandleRequest.QuoteVolume.ToNullDecimal(),
		TakerBuyBaseVolume:  kCandleRequest.TakerBuyBaseVolume.ToNullDecimal(),
		TakerBuyQuoteVolume: kCandleRequest.TakerBuyQuoteVolume.ToNullDecimal(),
	}
}
